package meet

import (
	"github.com/EverUniver/Agent/internal/i18n"
	"github.com/EverUniver/Agent/internal/telegram"
	"github.com/ever-guild/time_for_meet_bot/api"
	"github.com/ever-guild/time_for_meet_bot/client"

	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

func fmtRange(lang i18n.Lang, start, dur int64, loc *time.Location) string {
	s, e := local(start, loc), local(start+dur, loc)
	if s.YearDay() == e.YearDay() {
		return fmt.Sprintf("%s %s–%s", dayLabel(lang, s), s.Format("15:04"), e.Format("15:04"))
	}
	return fmt.Sprintf("%s %s – %s %s", dayLabel(lang, s), s.Format("15:04"), dayLabel(lang, e), e.Format("15:04"))
}

func (b *Feature) cardText(lang i18n.Lang, p *api.Poll, responded int) string {
	loc, err := time.LoadLocation(p.TZ)
	if err != nil {
		loc = time.UTC
	}
	if p.State == api.StateFinalized && p.Final != nil {
		return tt(lang, "card.final", p.Title, fmtRange(lang, p.Final.Start, p.Final.Dur, loc), p.TZ)
	}
	if p.State == api.StateCancelled {
		return tt(lang, "card.cancelled", p.Title)
	}
	s := tt(lang, "card.open", p.Title, durLabel(lang, p.Dmin*15), p.TZ, responded)
	if p.Deadline > 0 {
		dl := time.Unix(p.Deadline, 0).In(loc)
		if b.Now().Unix() >= p.Deadline {
			s += tt(lang, "card.closed")
		} else {
			s += tt(lang, "card.until") + dayLabel(lang, dl) + " " + dl.Format("15:04")
		}
	}
	return s + tt(lang, "card.hint")
}

// touchCard schedules one refresh of the group card, at most once per CardDelay per poll
type cardEdit struct {
	last  time.Time
	timer *time.Timer
}

func (b *Feature) touchCard(poll string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.edits[poll]
	if e == nil {
		e = &cardEdit{}
		b.edits[poll] = e
	}
	if e.timer != nil {
		return
	}
	wait := b.CardDelay - b.Now().Sub(e.last)
	if wait < 0 {
		wait = 0
	}
	e.timer = time.AfterFunc(wait, func() {
		b.mu.Lock()
		e.timer = nil
		e.last = b.Now()
		b.mu.Unlock()
		b.refreshCard(context.Background(), poll)
	})
}

func (b *Feature) refreshCard(ctx context.Context, poll string) {
	defer b.lock("card:" + poll)() // fetch and edit as one step, so a slow refresh cannot overwrite a newer one
	card := b.State.Card(poll)
	if card == nil {
		return
	}
	v, err := b.TFM.GetPoll(ctx, card.OrganizerID, poll)
	if err != nil {
		slog.Warn("refresh card: get poll", "err", err)
		return
	}
	var kb telegram.Keyboard
	lang := cardLang(card)
	text := b.cardText(lang, v.Poll, v.RespondedN)
	switch {
	case card.Superseded:
		text = tt(lang, "card.superseded", card.Title)
	case v.State == api.StateOpen && card.Awaiting:
		loc, _ := time.LoadLocation(v.TZ)
		if loc == nil {
			loc = time.UTC
		}
		text = tt(lang, "card.awaiting", v.Title, fmtRange(lang, card.PropStart, card.PropDur, loc), v.TZ)
	case v.State == api.StateOpen:
		kb = b.cardKeyboard(lang, poll)
	}
	if err := b.TG.EditText(ctx, card.ChatID, card.MessageID, text, kb); err != nil && !isNotModified(err) {
		slog.Warn("refresh card: edit", "err", err)
	}
}

func (b *Feature) candidatesText(lang i18n.Lang, v *api.PollView, cs *api.CandidatesResult) string {
	loc, _ := time.LoadLocation(v.TZ)
	if loc == nil {
		loc = time.UTC
	}
	if len(cs.Candidates) == 0 {
		return tt(lang, "summary.none", v.Title, v.RespondedN)
	}
	var sb strings.Builder
	sb.WriteString(tt(lang, "summary.head", v.Title, v.RespondedN, v.TZ))
	for i, c := range cs.Candidates {
		fmt.Fprintf(&sb, "\n%d. %s – ✅ %d, ❓ %d", i+1, fmtRange(lang, c.Start, c.Dur, loc), c.YesN, c.MaybeN)
		if len(c.Yes) > 0 {
			fmt.Fprintf(&sb, "\n   ✅ %s", strings.Join(c.Yes, ", "))
		}
		if len(c.Maybe) > 0 {
			fmt.Fprintf(&sb, "\n   ❓ %s", strings.Join(c.Maybe, ", "))
		}
		if len(c.Cant) > 0 {
			fmt.Fprintf(&sb, "\n   ✕ %s", strings.Join(c.Cant, ", "))
		}
	}
	return sb.String()
}

func candArg(start, dur int64) string {
	return strconv.FormatInt(start, 36) + "." + strconv.FormatInt(dur, 36)
}

func parseCandArg(s string) (start, dur int64, ok bool) {
	a, d, found := strings.Cut(s, ".")
	if !found {
		return 0, 0, false
	}
	st, e1 := strconv.ParseInt(a, 36, 64)
	du, e2 := strconv.ParseInt(d, 36, 64)
	return st, du, e1 == nil && e2 == nil
}

func (b *Feature) showSummary(ctx context.Context, q *telegram.CallbackQuery, c Callback, note string) {
	v, err := b.TFM.GetPoll(ctx, q.From.ID, c.Poll)
	if err != nil {
		_ = b.TG.Answer(ctx, q.ID, tfmMessage(langOf(q.From), err), true)
		return
	}
	cs, err := b.TFM.Candidates(ctx, q.From.ID, c.Poll, 5)
	if err != nil {
		_ = b.TG.Answer(ctx, q.ID, tq(q, "err.summaryorg"), true)
		return
	}
	text := b.candidatesText(langOf(q.From), v, cs)
	if note != "" {
		text = note + "\n\n" + text
	}
	var kb telegram.Keyboard
	if v.Role == "organizer" && v.State == api.StateOpen {
		var row []telegram.Button
		for i, cand := range cs.Candidates {
			row = append(row, telegram.Button{Text: itoa(i + 1), Data: Callback{c.Poll, OpPick, candArg(cand.Start, cand.Dur)}.Encode()})
		}
		if len(row) > 0 {
			kb = append(kb, row)
		}
		kb = append(kb, []telegram.Button{{Text: tq(q, "btn.refresh"), Data: Callback{c.Poll, OpSummary, ""}.Encode()}})
	}
	b.sendOrEdit(ctx, q, text, kb)
}

// sendOrEdit edits the ephemeral message the tap came from, or opens a new one in reply to the tap
func (b *Feature) sendOrEdit(ctx context.Context, q *telegram.CallbackQuery, text string, kb telegram.Keyboard) {
	if q.Message != nil && q.Message.EphemeralMessageID != 0 {
		_ = b.TG.Answer(ctx, q.ID, "", false)
		if err := b.TG.EditEphemeralText(ctx, q.Message.Chat.ID, q.From.ID, q.Message.EphemeralMessageID, text, kb); err != nil && !isNotModified(err) {
			slog.Warn("edit summary", "err", err)
		}
		return
	}
	_, err := b.TG.Send(ctx, telegram.SendParams{ChatID: q.Message.Chat.ID, ThreadID: q.Message.ThreadID, Text: text, Keyboard: kb,
		Ephemeral: &telegram.Ephemeral{ReceiverUserID: q.From.ID, CallbackQueryID: q.ID}})
	if err != nil {
		slog.Error("send summary", "err", err)
		_ = b.TG.Answer(ctx, q.ID, tq(q, "err.opensummary"), true)
		return
	}
	_ = b.TG.Answer(ctx, q.ID, "", false)
}

func (b *Feature) onSummary(ctx context.Context, q *telegram.CallbackQuery, c Callback) {
	switch c.Op {
	case OpSummary:
		b.showSummary(ctx, q, c, "")
	case OpPick:
		start, dur, ok := parseCandArg(c.Arg)
		if !ok {
			_ = b.TG.Answer(ctx, q.ID, tq(q, "err.stale"), true)
			return
		}
		v, err := b.TFM.GetPoll(ctx, q.From.ID, c.Poll)
		if err != nil {
			_ = b.TG.Answer(ctx, q.ID, tfmMessage(langOf(q.From), err), true)
			return
		}
		loc, _ := time.LoadLocation(v.TZ)
		if loc == nil {
			loc = time.UTC
		}
		kb := telegram.Keyboard{{{Text: tq(q, "btn.assign"), Data: Callback{c.Poll, OpConfirm, c.Arg}.Encode()}, {Text: tq(q, "btn.back"), Data: Callback{c.Poll, OpSummary, ""}.Encode()}}}
		b.sendOrEdit(ctx, q, tq(q, "confirm.text", v.Title, fmtRange(langOf(q.From), start, dur, loc), v.TZ), kb)
	case OpConfirm:
		b.propose(ctx, q, c)
	case OpCancel:
		b.cancelMeeting(ctx, q, c)
	case OpRestart:
		b.restartMeeting(ctx, q, c)
	}
}

// doFinalize fixes the time in tfm. A revision conflict is retried once with the fresh revision
func (b *Feature) doFinalize(ctx context.Context, user int64, poll string, start, dur int64) (*api.FinalizeResult, error) {
	cs, err := b.TFM.Candidates(ctx, user, poll, 20)
	if err != nil {
		return nil, err
	}
	res, err := b.TFM.Finalize(ctx, user, poll, api.FinalizeInput{Start: start, Dur: dur, ExpectRev: cs.Rev})
	if client.IsCode(err, "rev_conflict") {
		if cs2, e2 := b.TFM.Candidates(ctx, user, poll, 20); e2 == nil {
			res, err = b.TFM.Finalize(ctx, user, poll, api.FinalizeInput{Start: start, Dur: dur, ExpectRev: cs2.Rev})
		}
	}
	return res, err
}

// propose records the time the organizer picked and asks for the Luma event link
func (b *Feature) propose(ctx context.Context, q *telegram.CallbackQuery, c Callback) {
	start, dur, ok := parseCandArg(c.Arg)
	if !ok {
		_ = b.TG.Answer(ctx, q.ID, tq(q, "err.stale"), true)
		return
	}
	v, err := b.TFM.GetPoll(ctx, q.From.ID, c.Poll)
	if err != nil || v.Role != "organizer" {
		_ = b.TG.Answer(ctx, q.ID, tq(q, "err.assignorg"), true)
		return
	}
	card := b.State.Card(c.Poll)
	if card == nil {
		_ = b.TG.Answer(ctx, q.ID, tq(q, "err.nocard"), true)
		return
	}
	card.Awaiting, card.PropStart, card.PropDur = true, start, dur
	b.State.PutCard(card)
	b.touchCard(c.Poll)
	loc, _ := time.LoadLocation(v.TZ)
	if loc == nil {
		loc = time.UTC
	}
	kb := telegram.Keyboard{
		{{Text: tq(q, "btn.restart"), Data: Callback{c.Poll, OpRestart, ""}.Encode()}},
		{{Text: tq(q, "btn.cancelmeet"), Data: Callback{c.Poll, OpCancel, ""}.Encode()}, {Text: tq(q, "btn.tooptions"), Data: Callback{c.Poll, OpSummary, ""}.Encode()}},
	}
	b.sendOrEdit(ctx, q, tq(q, "luma.ask", fmtRange(langOf(q.From), start, dur, loc), v.TZ), kb)
}

func (b *Feature) cancelMeeting(ctx context.Context, q *telegram.CallbackQuery, c Callback) {
	if _, err := b.TFM.Cancel(ctx, q.From.ID, c.Poll); err != nil {
		_ = b.TG.Answer(ctx, q.ID, tfmMessage(langOf(q.From), err), true)
		return
	}
	if card := b.State.Card(c.Poll); card != nil {
		card.Awaiting = false
		b.State.PutCard(card)
	}
	b.touchCard(c.Poll)
	b.sendOrEdit(ctx, q, tq(q, "meet.cancelled"), nil)
}

// restartMeeting closes the old poll and opens the wizard again for the same meeting
func (b *Feature) restartMeeting(ctx context.Context, q *telegram.CallbackQuery, c Callback) {
	v, err := b.TFM.GetPoll(ctx, q.From.ID, c.Poll)
	if err != nil || v.Role != "organizer" {
		_ = b.TG.Answer(ctx, q.ID, tq(q, "err.restartorg"), true)
		return
	}
	card := b.State.Card(c.Poll)
	if card == nil || b.AppLink == "" {
		_ = b.TG.Answer(ctx, q.ID, tq(q, "err.nocard"), true)
		return
	}
	if _, err := b.TFM.Cancel(ctx, q.From.ID, c.Poll); err != nil {
		_ = b.TG.Answer(ctx, q.ID, tfmMessage(langOf(q.From), err), true)
		return
	}
	card.Awaiting, card.Superseded = false, true
	b.State.PutCard(card)
	b.refreshCard(ctx, c.Poll)
	w := b.newWizard(langOf(q.From), q.From, card.ChatID, card.ThreadID, card.Title)
	w.Dur = v.Dmin * 15
	_, err = b.TG.Send(ctx, telegram.SendParams{ChatID: w.ChatID, ThreadID: w.ThreadID, Text: tq(q, "restart.open", card.Title),
		Keyboard: b.setupKeyboard(w), Ephemeral: &telegram.Ephemeral{ReceiverUserID: q.From.ID, CallbackQueryID: q.ID}})
	if err != nil {
		slog.Error("restart wizard", "err", err)
		_ = b.TG.Answer(ctx, q.ID, tq(q, "err.opensetup"), true)
		return
	}
	_ = b.TG.Answer(ctx, q.ID, "", false)
}

// onLumaLink handles the organizer's message with the Luma event link: fixes the time and posts the result
func (b *Feature) onLumaLink(ctx context.Context, m *telegram.Message) bool {
	link, _, ok := FindLumaLink(m.Text)
	if !ok || m.From == nil {
		return false
	}
	reply := 0
	if m.ReplyToMessage != nil {
		reply = m.ReplyToMessage.MessageID
	}
	card := b.State.AwaitingFor(m.Chat.ID, m.From.ID, reply)
	if card == nil {
		return false
	}
	defer b.lock("fin:" + card.PollID)()
	res, err := b.doFinalize(ctx, card.OrganizerID, card.PollID, card.PropStart, card.PropDur)
	if err != nil {
		b.reply(ctx, m, tm(m, "luma.fail", tfmMessage(msgLang(m), err)))
		return true
	}
	p := res.Poll
	loc, _ := time.LoadLocation(p.TZ)
	if loc == nil {
		loc = time.UTC
	}
	card.Awaiting = false
	b.State.PutCard(card)
	text := fmt.Sprintf("✅ %s\n\n🕒 %s (%s)", p.Title, fmtRange(cardLang(card), p.Final.Start, p.Final.Dur, loc), p.TZ)
	text += "\n🔗 " + link
	if err := b.TG.EditText(ctx, card.ChatID, card.MessageID, text, nil); err != nil && !isNotModified(err) {
		slog.Warn("final: edit card", "err", err)
	}
	desc := p.Agenda
	if desc != "" {
		desc += "\n"
	}
	ics := ICS(p.ID, p.Title, desc+link, p.Final.Start, p.Final.Dur, b.Now())
	if _, err := b.TG.Send(ctx, telegram.SendParams{ChatID: card.ChatID, ThreadID: card.ThreadID, ReplyTo: card.MessageID, Text: text}); err != nil {
		slog.Warn("final: post", "err", err)
	}
	if err := b.TG.SendDocument(ctx, card.ChatID, card.ThreadID, "meeting.ics", tt(cardLang(card), "ics.caption"), ics); err != nil {
		slog.Warn("final: ics", "err", err)
	}
	return true
}

// RunScheduler closes polls at their deadline: it edits the card and posts a regular group message,
// because an ephemeral message cannot be pushed to someone
func (b *Feature) RunScheduler(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		b.CheckDeadlines(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (b *Feature) CheckDeadlines(ctx context.Context) {
	polls, err := b.TFM.ListOpen(ctx, scanUser, 0)
	if err != nil {
		slog.Warn("scheduler: list", "err", err)
		return
	}
	b.State.Adopt(polls) // after a restart the cards come back from the poll meta
	for _, p := range polls {
		if p.Deadline == 0 || b.Now().Unix() < p.Deadline {
			continue
		}
		card := b.State.Card(p.ID)
		if card == nil || card.Notified {
			continue
		}
		card.Notified = true
		b.State.PutCard(card)
		b.refreshCard(ctx, p.ID)
		kb := telegram.Keyboard{{{Text: tt(cardLang(card), "btn.summary"), Data: Callback{p.ID, OpSummary, ""}.Encode()}}}
		if _, err := b.TG.Send(ctx, telegram.SendParams{ChatID: card.ChatID, ThreadID: card.ThreadID, ReplyTo: card.MessageID,
			Text: tt(cardLang(card), "deadline.msg", card.Title), Keyboard: kb}); err != nil {
			slog.Warn("scheduler: notify", "err", err)
		}
	}
}

func local(minutes int64, loc *time.Location) time.Time {
	return time.Unix(minutes*60, 0).In(loc)
}
