package meet

import (
	"github.com/EverUniver/Agent/internal/i18n"
	"github.com/EverUniver/Agent/internal/telegram"
	"github.com/ever-guild/time_for_meet_bot/api"
	"strconv"

	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"
)

type wizard struct {
	TZKnown   bool // false while the zone of the organizer is not read from a device yet
	Lang      i18n.Lang
	ID        string
	Organizer int64
	Name      string
	ChatID    int64
	ThreadID  int
	Title     string
	Dur       int // minutes
	Preset    string
	Days      map[int]bool // offsets from today in the poll zone
	Deadline  int          // hours, 0 = none
	TZ        string
	EphID     int64
	Published bool
}

type window struct {
	From, To int
}

var presets = map[string]window{
	"m": {9, 12}, "d": {12, 18}, "e": {18, 21}, "f": {9, 21},
}

var durations = []int{30, 60, 120}

func dayLabel(lang i18n.Lang, t time.Time) string {
	return fmt.Sprintf("%s %d %s", tt(lang, "weekday."+strconv.Itoa(int(t.Weekday()))), t.Day(), tt(lang, "month."+strconv.Itoa(int(t.Month()))))
}

func (b *Feature) wiz(id string) *wizard {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.wizards[id]
}

func wcb(op, id, arg string) string {
	s := "w|" + op + "|" + id
	if arg != "" {
		s += "|" + arg
	}
	return s
}

func (w *wizard) text(loc *time.Location, now time.Time) string {
	var days []string
	var offs []int
	for o := range w.Days {
		offs = append(offs, o)
	}
	sort.Ints(offs)
	for _, o := range offs {
		days = append(days, dayLabel(w.Lang, now.In(loc).AddDate(0, 0, o)))
	}
	ds := tt(w.Lang, "wiz.nodays")
	if len(days) > 0 {
		ds = strings.Join(days, ", ")
	}
	dl := tt(w.Lang, "wiz.nodeadline")
	if w.Deadline > 0 {
		dl = tt(w.Lang, "wiz.deadline", w.Deadline)
	}
	s := tt(w.Lang, "wiz.summary", w.Title, durLabel(w.Lang, w.Dur), ds, tt(w.Lang, "preset."+w.Preset), loc, dl)
	if !w.TZKnown {
		s += "\n\n" + tt(w.Lang, "wiz.tzhint", loc)
	}
	return s
}

func durLabel(lang i18n.Lang, m int) string {
	for _, d := range durations {
		if d == m {
			return tt(lang, "dur."+strconv.Itoa(m))
		}
	}
	return tt(lang, "dur.other", m)
}

func (b *Feature) wizardKeyboard(w *wizard, loc *time.Location, now time.Time) telegram.Keyboard {
	var kb telegram.Keyboard
	var row []telegram.Button
	for _, d := range durations {
		l := durLabel(w.Lang, d)
		if d == w.Dur {
			l = "• " + l
		}
		row = append(row, telegram.Button{Text: l, Data: wcb("u", w.ID, itoa(d))})
	}
	kb = append(kb, row)
	row = nil
	for o := 0; o < 7; o++ {
		l := dayLabel(w.Lang, now.In(loc).AddDate(0, 0, o))
		if w.Days[o] {
			l = "✅ " + l
		}
		row = append(row, telegram.Button{Text: l, Data: wcb("y", w.ID, itoa(o))})
		if len(row) == 3 {
			kb = append(kb, row)
			row = nil
		}
	}
	if len(row) > 0 {
		kb = append(kb, row)
	}
	row = nil
	for _, k := range []string{"m", "d", "e", "f"} {
		l := tt(w.Lang, "preset."+k)
		if k == w.Preset {
			l = "• " + l
		}
		row = append(row, telegram.Button{Text: l, Data: wcb("p", w.ID, k)})
	}
	kb = append(kb, row)
	row = nil
	for _, d := range []struct {
		L string
		H int
	}{{tt(w.Lang, "wiz.dl.none"), 0}, {tt(w.Lang, "wiz.dl.24"), 24}, {tt(w.Lang, "wiz.dl.72"), 72}} {
		l := d.L
		if d.H == w.Deadline {
			l = "• " + l
		}
		row = append(row, telegram.Button{Text: l, Data: wcb("l", w.ID, itoa(d.H))})
	}
	kb = append(kb, row)
	kb = append(kb, []telegram.Button{{Text: tt(w.Lang, "btn.publish"), Data: wcb("g", w.ID, "")}})
	return kb
}

func (b *Feature) onWizard(ctx context.Context, q *telegram.CallbackQuery) {
	parts := strings.Split(q.Data, "|")
	if len(parts) < 3 {
		_ = b.TG.Answer(ctx, q.ID, "", false)
		return
	}
	op, id, arg := parts[1], parts[2], ""
	if len(parts) > 3 {
		arg = parts[3]
	}
	w := b.wiz(id)
	if w == nil || w.Published {
		_ = b.TG.Answer(ctx, q.ID, tq(q, "wiz.stale"), true)
		return
	}
	if q.From.ID != w.Organizer {
		_ = b.TG.Answer(ctx, q.ID, tq(q, "wiz.configuring", w.Name), true)
		return
	}
	defer b.lock("wiz:" + id)()
	b.syncWizardTZ(w)
	if op == "s" { // open the ephemeral wizard
		loc, _ := time.LoadLocation(w.TZ)
		text, kb := w.text(loc, b.Now()), b.wizardKeyboard(w, loc, b.Now())
		s, err := b.TG.Send(ctx, telegram.SendParams{ChatID: w.ChatID, ThreadID: w.ThreadID, Text: text, Keyboard: kb,
			Ephemeral: &telegram.Ephemeral{ReceiverUserID: q.From.ID, CallbackQueryID: q.ID}})
		if err != nil {
			slog.Error("open wizard", "err", err)
			_ = b.TG.Answer(ctx, q.ID, tq(q, "wiz.openfail"), true)
			return
		}
		w.EphID = s.EphemeralMessageID
		_ = b.TG.Answer(ctx, q.ID, "", false)
		return
	}
	if q.Message != nil && q.Message.EphemeralMessageID != 0 {
		w.EphID = q.Message.EphemeralMessageID
	}
	switch op {
	case "t": // refresh: the zone may have been read from the device in the meantime
	case "u":
		if m := atoi(arg); m == 30 || m == 60 || m == 120 {
			w.Dur = m
		}
	case "y":
		if o := atoi(arg); o >= 0 && o < 7 {
			if w.Days[o] {
				delete(w.Days, o)
			} else {
				w.Days[o] = true
			}
		}
	case "p":
		if _, ok := presets[arg]; ok {
			w.Preset = arg
		}
	case "l":
		if h := atoi(arg); h == 0 || h == 24 || h == 72 {
			w.Deadline = h
		}
	case "g":
		b.publish(ctx, q, w)
		return
	}
	_ = b.TG.Answer(ctx, q.ID, "", false)
	b.renderWizard(ctx, w)
}

// syncWizardTZ takes the zone of the organizer from their device (saved by the Mini App), UTC is the labeled default until then
func (b *Feature) syncWizardTZ(w *wizard) {
	if tz := b.State.TZ(w.Organizer); tz != "" {
		w.TZ, w.TZKnown = tz, true
		return
	}
	w.TZ, w.TZKnown = "UTC", false // the wizard without the Mini App has no device to ask
}

func (b *Feature) renderWizard(ctx context.Context, w *wizard) {
	loc, err := time.LoadLocation(w.TZ)
	if err != nil {
		loc = time.UTC
	}
	text, kb := w.text(loc, b.Now()), b.wizardKeyboard(w, loc, b.Now())
	if err := b.TG.EditEphemeralText(ctx, w.ChatID, w.Organizer, w.EphID, text, kb); err != nil && !isNotModified(err) {
		slog.Error("edit wizard", "err", err)
	}
}

func atoi(s string) int {
	n := 0
	neg := false
	for i, r := range s {
		if i == 0 && r == '-' {
			neg = true
			continue
		}
		if r < '0' || r > '9' {
			return -1
		}
		n = n*10 + int(r-'0')
	}
	if neg {
		return -n
	}
	return n
}

// wizardSlots turns the chosen days and window into slot starts (minutes since epoch), skipping the past
func wizardSlots(w *wizard, loc *time.Location, now time.Time) []int64 {
	win := presets[w.Preset]
	var out []int64
	today := now.In(loc)
	for o := 0; o < 7; o++ {
		if !w.Days[o] {
			continue
		}
		d := today.AddDate(0, 0, o)
		for h := win.From; h < win.To; h++ {
			t := time.Date(d.Year(), d.Month(), d.Day(), h, 0, 0, 0, loc)
			if t.After(now.Add(time.Hour)) {
				out = append(out, t.Unix()/60)
			}
		}
	}
	return out
}

func (b *Feature) publish(ctx context.Context, q *telegram.CallbackQuery, w *wizard) {
	loc, err := time.LoadLocation(w.TZ)
	if err != nil {
		_ = b.TG.Answer(ctx, q.ID, tq(q, "wiz.needtz"), true)
		return
	}
	if msg, ok := b.createFromWizard(ctx, w, loc); !ok {
		_ = b.TG.Answer(ctx, q.ID, msg, true)
		return
	}
	_ = b.TG.Answer(ctx, q.ID, tq(q, "wiz.published"), false)
	if err := b.TG.EditEphemeralText(ctx, w.ChatID, w.Organizer, w.EphID, tt(w.Lang, "wiz.publishedtext"), nil); err != nil && !isNotModified(err) {
		slog.Warn("close wizard", "err", err)
	}
}

// createFromWizard creates the poll of a wizard, posts the card in the group and publishes the poll
// On a refusal it returns the text for the user and false
func (b *Feature) createFromWizard(ctx context.Context, w *wizard, loc *time.Location) (string, bool) {
	slots := wizardSlots(w, loc, b.Now())
	if len(slots) == 0 {
		return tt(w.Lang, "wiz.needdays"), false
	}
	in := api.CreateInput{Title: w.Title, TZ: w.TZ, Dmin: w.Dur / 15, Dmax: w.Dur / 15, SlotStep: 60, Align: 30,
		Slots: slots, Reveal: api.RevealOrganizer, OrganizerName: w.Name}
	if w.Deadline > 0 {
		in.Deadline = b.Now().Add(time.Duration(w.Deadline) * time.Hour).Unix()
	}
	p, err := b.TFM.CreatePoll(ctx, w.Organizer, in)
	if err != nil {
		slog.Error("create poll", "err", err)
		return tfmMessage(w.Lang, err), false
	}
	card := &Card{Lang: w.Lang, PollID: p.ID, ChatID: w.ChatID, ThreadID: w.ThreadID, OrganizerID: w.Organizer, Title: w.Title}
	s, err := b.TG.Send(ctx, telegram.SendParams{ChatID: w.ChatID, ThreadID: w.ThreadID, Text: b.cardText(w.Lang, p, 0), Keyboard: b.cardKeyboard(w.Lang, p.ID)})
	if err != nil {
		slog.Error("send card", "err", err)
		return tt(w.Lang, "wiz.publishfail"), false
	}
	card.MessageID = s.MessageID
	if _, err := b.TFM.Publish(ctx, w.Organizer, p.ID, fmt.Sprintf("chat:%d/msg:%d", w.ChatID, s.MessageID)); err != nil {
		slog.Error("publish poll", "err", err)
		return tfmMessage(w.Lang, err), false
	}
	b.State.PutCard(card)
	w.Published = true
	return "", true
}

func (b *Feature) cardKeyboard(lang i18n.Lang, poll string) telegram.Keyboard {
	k := telegram.Keyboard{{{Text: tt(lang, "btn.pick"), Data: Callback{poll, OpOpen, ""}.Encode()}, {Text: tt(lang, "btn.summary"), Data: Callback{poll, OpSummary, ""}.Encode()}}}
	if b.AppLink != "" {
		k = append(k, []telegram.Button{{Text: tt(lang, "btn.calendar"), Data: telegram.URLPrefix + b.AppLink + "?startapp=" + poll}})
	}
	return k
}
