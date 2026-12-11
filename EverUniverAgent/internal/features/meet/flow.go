package meet

import (
	"github.com/EverUniver/Agent/internal/telegram"
	"github.com/ever-guild/time_for_meet_bot/api"
	"github.com/ever-guild/time_for_meet_bot/client"

	"context"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"
)

type picker struct {
	ephID int64
	poll  PickerPoll
	title string
	tz    string
	pollT string // poll zone
	dur   int
	day   int
	marks Marks

	// taps are applied to the screen at once and sent to tfm in one PATCH after PatchDelay
	pending map[int64]*string
	needRow bool
	name    string
	timer   *time.Timer
}

func pkey(poll string, user int64) string { return poll + "|" + strconv.FormatInt(user, 10) }

func fmtRange(start, dur int64, loc *time.Location) string {
	s, e := local(start, loc), local(start+dur, loc)
	if s.YearDay() == e.YearDay() {
		return fmt.Sprintf("%s %s–%s", dayLabel(s), s.Format("15:04"), e.Format("15:04"))
	}
	return fmt.Sprintf("%s %s – %s %s", dayLabel(s), s.Format("15:04"), dayLabel(e), e.Format("15:04"))
}

func (b *Feature) cardText(p *api.Poll, responded int) string {
	loc, err := time.LoadLocation(p.TZ)
	if err != nil {
		loc = time.UTC
	}
	if p.State == api.StateFinalized && p.Final != nil {
		return fmt.Sprintf("✅ %s\n\nВстреча назначена: %s (%s)", p.Title, fmtRange(p.Final.Start, p.Final.Dur, loc), p.TZ)
	}
	if p.State == api.StateCancelled {
		return fmt.Sprintf("🚫 %s\n\nВстреча отменена.", p.Title)
	}
	s := fmt.Sprintf("📅 %s\n\nДлительность: %s\nПояс организатора: %s\nОтветили: %d", p.Title, durLabel(p.Dmin*15), p.TZ, responded)
	if p.Deadline > 0 {
		dl := time.Unix(p.Deadline, 0).In(loc)
		if b.Now().Unix() >= p.Deadline {
			s += "\n⏰ Приём ответов закрыт"
		} else {
			s += "\nОтветить до: " + dayLabel(dl) + " " + dl.Format("15:04")
		}
	}
	return s + "\n\nНажмите «Выбрать время», вашу отметку увидит только организатор."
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
	text := b.cardText(v.Poll, v.RespondedN)
	switch {
	case card.Superseded:
		text = "🔁 " + card.Title + "\n\nОрганизатор запустил выбор времени заново, новая карточка ниже."
	case v.State == api.StateOpen && card.Awaiting:
		loc, _ := time.LoadLocation(v.TZ)
		if loc == nil {
			loc = time.UTC
		}
		text = fmt.Sprintf("⏳ %s\n\nВремя выбрано: %s (%s). Организатор создаёт событие в Luma, итог появится здесь.", v.Title, fmtRange(card.PropStart, card.PropDur, loc), v.TZ)
	case v.State == api.StateOpen:
		kb = b.cardKeyboard(poll)
	}
	if err := b.TG.EditText(ctx, card.ChatID, card.MessageID, text, kb); err != nil && !isNotModified(err) {
		slog.Warn("refresh card: edit", "err", err)
	}
}

func (b *Feature) loadPicker(ctx context.Context, q *telegram.CallbackQuery, c Callback) (*picker, bool) {
	v, err := b.TFM.GetPoll(ctx, q.From.ID, c.Poll)
	if err != nil {
		_ = b.TG.Answer(ctx, q.ID, tfmMessage(err), true)
		return nil, false
	}
	if v.State != api.StateOpen {
		_ = b.TG.Answer(ctx, q.ID, "Приём ответов закрыт", true)
		return nil, false
	}
	if v.Deadline > 0 && b.Now().Unix() >= v.Deadline {
		_ = b.TG.Answer(ctx, q.ID, "Время для ответов вышло", true)
		return nil, false
	}
	p := &picker{poll: PickerPoll{ID: v.ID, Slots: v.Slots, SlotStep: v.SlotStep}, title: v.Title, pollT: v.TZ, dur: v.Dmin * 15, marks: Marks{}}
	p.tz = b.State.TZ(q.From.ID)
	if p.tz == "" {
		p.tz = v.TZ
	}
	if v.MyResponse != nil {
		for _, m := range v.MyResponse.Marks {
			if m.Mark != nil {
				p.marks[m.Start] = *m.Mark
			}
		}
	}
	return p, true
}

func (p *picker) loc() *time.Location {
	l, err := time.LoadLocation(p.tz)
	if err != nil {
		return time.UTC
	}
	return l
}

func (p *picker) text() string {
	return fmt.Sprintf("📅 %s\nДлительность: %s. Пояс: %s\n\nНажимайте на время: ✅ подходит, ❓ если придётся, ✕ не подходит. Нужно хотя бы одно время или «Не смогу».",
		p.title, durLabel(p.dur), p.tz)
}

func (b *Feature) openPicker(ctx context.Context, q *telegram.CallbackQuery, c Callback) {
	defer b.lock(pkey(c.Poll, q.From.ID))()
	p, ok := b.loadPicker(ctx, q, c)
	if !ok {
		return
	}
	s, err := b.TG.Send(ctx, telegram.SendParams{ChatID: q.Message.Chat.ID, ThreadID: q.Message.ThreadID, Text: p.text(),
		Keyboard: Picker(p.poll, p.marks, p.loc(), 0), Ephemeral: &telegram.Ephemeral{ReceiverUserID: q.From.ID, CallbackQueryID: q.ID}})
	if err != nil {
		slog.Error("open picker", "err", err)
		_ = b.TG.Answer(ctx, q.ID, "Не получилось открыть выбор времени", true)
		return
	}
	p.ephID = s.EphemeralMessageID
	b.mu.Lock()
	b.pickers[pkey(c.Poll, q.From.ID)] = p
	b.mu.Unlock()
	_ = b.TG.Answer(ctx, q.ID, "", false)
}

func (b *Feature) onPicker(ctx context.Context, q *telegram.CallbackQuery, c Callback) {
	defer b.lock(pkey(c.Poll, q.From.ID))()
	b.mu.Lock()
	p := b.pickers[pkey(c.Poll, q.From.ID)]
	b.mu.Unlock()
	if p == nil { // after a restart the picker is rebuilt from tfm
		var ok bool
		if p, ok = b.loadPicker(ctx, q, c); !ok {
			return
		}
		b.mu.Lock()
		b.pickers[pkey(c.Poll, q.From.ID)] = p
		b.mu.Unlock()
	}
	if q.Message != nil && q.Message.EphemeralMessageID != 0 {
		p.ephID = q.Message.EphemeralMessageID
	}
	chat := int64(0)
	if q.Message != nil {
		chat = q.Message.Chat.ID
	}
	var set []api.Mark
	setMark := func(start int64, m string) {
		var mp *string
		if m != "" {
			mm := m
			mp = &mm
		}
		set = append(set, api.Mark{Start: start, Mark: mp})
	}
	days := Days(p.poll, p.loc())
	idx := atoi(c.Arg)
	patch := false
	toast := ""
	switch c.Op {
	case OpDay:
		if idx >= 0 && idx < len(days) {
			p.day = idx
		}
	case OpToggle:
		if idx < 0 || idx >= len(p.poll.Slots) {
			_ = b.TG.Answer(ctx, q.ID, "Кнопка устарела", true)
			return
		}
		start := p.poll.Slots[idx]
		setMark(start, CycleMark(p.marks[start]))
		p.day = DayOf(p.poll, p.loc(), idx)
		patch = true
	case OpAllDay, OpReset:
		if idx < 0 || idx >= len(days) {
			return
		}
		p.day = idx
		for _, si := range days[idx].Slots {
			if c.Op == OpAllDay {
				setMark(p.poll.Slots[si], "yes")
			} else {
				setMark(p.poll.Slots[si], "")
			}
		}
		patch = true
	case OpCant:
		for start := range p.marks {
			setMark(start, "")
		}
		patch, toast = true, "Записал: вы не сможете"
	case OpDone:
		if len(p.marks) == 0 && !p.needRow {
			_ = b.TG.Answer(ctx, q.ID, "Отметьте хотя бы одно время или нажмите «Не смогу»", true)
			return
		}
		if err := b.flushLocked(ctx, c.Poll, q.From.ID, p); err != nil {
			_ = b.TG.Answer(ctx, q.ID, tfmMessage(err), true)
			return
		}
		_ = b.TG.Answer(ctx, q.ID, "Ответ сохранён", false)
		if err := b.TG.EditEphemeralText(ctx, chat, q.From.ID, p.ephID, "✅ Спасибо, ответ сохранён. Его можно изменить, пока приём открыт: нажмите «Выбрать время» на карточке.", nil); err != nil {
			slog.Warn("close picker", "err", err)
		}
		return
	case OpTZ:
		next := 0
		for i, ct := range cities {
			if ct.Zone == p.tz {
				next = (i + 1) % len(cities)
			}
		}
		p.tz = cities[next].Zone
		b.State.SetTZ(q.From.ID, p.tz)
		p.day = 0
	}
	if patch {
		p.name = q.From.DisplayName()
		if p.pending == nil {
			p.pending = map[int64]*string{}
		}
		p.needRow = true
		for _, m := range set {
			p.pending[m.Start] = m.Mark
			if m.Mark == nil {
				delete(p.marks, m.Start)
			} else {
				p.marks[m.Start] = *m.Mark
			}
		}
		b.schedulePatch(c.Poll, q.From.ID, chat, p)
	}
	_ = b.TG.Answer(ctx, q.ID, toast, false)
	if p.day >= len(Days(p.poll, p.loc())) {
		p.day = 0
	}
	if err := b.TG.EditEphemeralText(ctx, chat, q.From.ID, p.ephID, p.text(), Picker(p.poll, p.marks, p.loc(), p.day)); err != nil && !isNotModified(err) {
		slog.Warn("edit picker", "err", err)
	}
}

func (b *Feature) candidatesText(v *api.PollView, cs *api.CandidatesResult) string {
	loc, _ := time.LoadLocation(v.TZ)
	if loc == nil {
		loc = time.UTC
	}
	if len(cs.Candidates) == 0 {
		return fmt.Sprintf("📅 %s\n\nОтветили: %d. Общего времени пока нет. Подождите ответов или создайте встречу с более широкими окнами.", v.Title, v.RespondedN)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "📅 %s\nОтветили: %d. Лучшие варианты (пояс %s):\n", v.Title, v.RespondedN, v.TZ)
	for i, c := range cs.Candidates {
		fmt.Fprintf(&sb, "\n%d. %s – ✅ %d, ❓ %d", i+1, fmtRange(c.Start, c.Dur, loc), c.YesN, c.MaybeN)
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
		_ = b.TG.Answer(ctx, q.ID, tfmMessage(err), true)
		return
	}
	cs, err := b.TFM.Candidates(ctx, q.From.ID, c.Poll, 5)
	if err != nil {
		_ = b.TG.Answer(ctx, q.ID, "Итоги видит организатор встречи", true)
		return
	}
	text := b.candidatesText(v, cs)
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
		kb = append(kb, []telegram.Button{{Text: "Обновить", Data: Callback{c.Poll, OpSummary, ""}.Encode()}})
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
		_ = b.TG.Answer(ctx, q.ID, "Не получилось открыть итоги", true)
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
			_ = b.TG.Answer(ctx, q.ID, "Кнопка устарела", true)
			return
		}
		v, err := b.TFM.GetPoll(ctx, q.From.ID, c.Poll)
		if err != nil {
			_ = b.TG.Answer(ctx, q.ID, tfmMessage(err), true)
			return
		}
		loc, _ := time.LoadLocation(v.TZ)
		if loc == nil {
			loc = time.UTC
		}
		kb := telegram.Keyboard{{{Text: "Назначить", Data: Callback{c.Poll, OpConfirm, c.Arg}.Encode()}, {Text: "Назад", Data: Callback{c.Poll, OpSummary, ""}.Encode()}}}
		b.sendOrEdit(ctx, q, fmt.Sprintf("Назначить встречу «%s» на %s (%s)?\n\nВ группе появится сообщение, участникам уйдёт файл календаря.", v.Title, fmtRange(start, dur, loc), v.TZ), kb)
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
		_ = b.TG.Answer(ctx, q.ID, "Кнопка устарела", true)
		return
	}
	v, err := b.TFM.GetPoll(ctx, q.From.ID, c.Poll)
	if err != nil || v.Role != "organizer" {
		_ = b.TG.Answer(ctx, q.ID, "Назначать время может только организатор", true)
		return
	}
	card := b.State.Card(c.Poll)
	if card == nil {
		_ = b.TG.Answer(ctx, q.ID, "Карточка встречи не найдена", true)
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
		{{Text: "Выбрать время заново", Data: Callback{c.Poll, OpRestart, ""}.Encode()}},
		{{Text: "Отменить встречу", Data: Callback{c.Poll, OpCancel, ""}.Encode()}, {Text: "К вариантам", Data: Callback{c.Poll, OpSummary, ""}.Encode()}},
	}
	b.sendOrEdit(ctx, q, fmt.Sprintf("Выбрано время: %s (%s).\n\nСоздайте событие в Luma на это время и пришлите ссылку (https://luma.com/…) в группу ответом на карточку встречи. После этого я зафиксирую время и опубликую итог.\n\nЕсли события не будет, отмените встречу или запустите выбор времени заново.", fmtRange(start, dur, loc), v.TZ), kb)
}

func (b *Feature) cancelMeeting(ctx context.Context, q *telegram.CallbackQuery, c Callback) {
	if _, err := b.TFM.Cancel(ctx, q.From.ID, c.Poll); err != nil {
		_ = b.TG.Answer(ctx, q.ID, tfmMessage(err), true)
		return
	}
	if card := b.State.Card(c.Poll); card != nil {
		card.Awaiting = false
		b.State.PutCard(card)
	}
	b.touchCard(c.Poll)
	b.sendOrEdit(ctx, q, "Встреча отменена.", nil)
}

// restartMeeting closes the old poll and opens the wizard again for the same meeting
func (b *Feature) restartMeeting(ctx context.Context, q *telegram.CallbackQuery, c Callback) {
	v, err := b.TFM.GetPoll(ctx, q.From.ID, c.Poll)
	if err != nil || v.Role != "organizer" {
		_ = b.TG.Answer(ctx, q.ID, "Перезапустить может только организатор", true)
		return
	}
	card := b.State.Card(c.Poll)
	if card == nil {
		_ = b.TG.Answer(ctx, q.ID, "Карточка встречи не найдена", true)
		return
	}
	if _, err := b.TFM.Cancel(ctx, q.From.ID, c.Poll); err != nil {
		_ = b.TG.Answer(ctx, q.ID, tfmMessage(err), true)
		return
	}
	card.Awaiting, card.Superseded = false, true
	b.State.PutCard(card)
	b.refreshCard(ctx, c.Poll)
	w := &wizard{ID: randID(4), Organizer: q.From.ID, Name: q.From.DisplayName(), ChatID: card.ChatID, ThreadID: card.ThreadID,
		Title: card.Title, Dur: v.Dmin * 15, Preset: "f", Days: map[int]bool{}, TZ: v.TZ}
	b.mu.Lock()
	b.wizards[w.ID] = w
	b.mu.Unlock()
	loc, _ := time.LoadLocation(w.TZ)
	if loc == nil {
		loc = time.UTC
	}
	s, err := b.TG.Send(ctx, telegram.SendParams{ChatID: w.ChatID, ThreadID: w.ThreadID, Text: w.text(loc, b.Now()), Keyboard: w.keyboard(loc, b.Now()),
		Ephemeral: &telegram.Ephemeral{ReceiverUserID: q.From.ID, CallbackQueryID: q.ID}})
	if err != nil {
		slog.Error("restart wizard", "err", err)
		_ = b.TG.Answer(ctx, q.ID, "Не получилось открыть настройку, напишите /meet заново", true)
		return
	}
	w.EphID = s.EphemeralMessageID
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
		b.reply(ctx, m, "Не удалось зафиксировать время: "+tfmMessage(err)+".")
		return true
	}
	p := res.Poll
	loc, _ := time.LoadLocation(p.TZ)
	if loc == nil {
		loc = time.UTC
	}
	card.Awaiting = false
	b.State.PutCard(card)
	text := fmt.Sprintf("✅ %s\n\n🕒 %s (%s)", p.Title, fmtRange(p.Final.Start, p.Final.Dur, loc), p.TZ)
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
	if err := b.TG.SendDocument(ctx, card.ChatID, card.ThreadID, "meeting.ics", "Файл для календаря", ics); err != nil {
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
	polls, err := b.TFM.ListOpen(ctx, 1, 0)
	if err != nil {
		slog.Warn("scheduler: list", "err", err)
		return
	}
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
		kb := telegram.Keyboard{{{Text: "Итоги", Data: Callback{p.ID, OpSummary, ""}.Encode()}}}
		if _, err := b.TG.Send(ctx, telegram.SendParams{ChatID: card.ChatID, ThreadID: card.ThreadID, ReplyTo: card.MessageID,
			Text: fmt.Sprintf("⏰ Приём ответов по встрече «%s» закрыт. Организатор может посмотреть итоги и назначить время.", card.Title), Keyboard: kb}); err != nil {
			slog.Warn("scheduler: notify", "err", err)
		}
	}
}

// schedulePatch arms the one-shot timer that sends the accumulated taps. The caller holds the picker lock
func (b *Feature) schedulePatch(poll string, user, chat int64, p *picker) {
	if p.timer != nil {
		return
	}
	p.timer = time.AfterFunc(b.PatchDelay, func() {
		defer b.lock(pkey(poll, user))()
		p.timer = nil
		ctx := context.Background()
		if err := b.flushLocked(ctx, poll, user, p); err != nil {
			slog.Warn("patch", "err", err)
			// the screen showed marks that tfm refused: say so and show the stored state
			if v, e := b.TFM.GetPoll(ctx, user, poll); e == nil {
				p.marks = Marks{}
				if v.MyResponse != nil {
					for _, m := range v.MyResponse.Marks {
						if m.Mark != nil {
							p.marks[m.Start] = *m.Mark
						}
					}
				}
			}
			_ = b.TG.EditEphemeralText(ctx, chat, user, p.ephID, "⚠ "+tfmMessage(err)+".\n\n"+p.text(), nil)
		}
	})
}

// flushLocked sends the pending taps as one PATCH. The caller holds the picker lock
func (b *Feature) flushLocked(ctx context.Context, poll string, user int64, p *picker) error {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if !p.needRow {
		slog.Info("flush: nothing pending", "poll", poll, "user", user)
		return nil
	}
	var set []api.Mark
	for start, m := range p.pending {
		set = append(set, api.Mark{Start: start, Mark: m})
	}
	sort.Slice(set, func(i, j int) bool { return set[i].Start < set[j].Start })
	slog.Info("patch send", "poll", poll, "user", user, "marks", len(set))
	if _, err := b.TFM.Patch(ctx, user, poll, api.PatchInput{Name: p.name, Set: set}); err != nil {
		slog.Warn("patch failed", "poll", poll, "user", user, "err", err)
		p.pending, p.needRow = nil, false
		return err
	}
	slog.Info("patch ok", "poll", poll, "user", user)
	p.pending, p.needRow = nil, false
	b.touchCard(poll)
	return nil
}

// dropPicker forgets the cached picker so the next tap reloads the answer saved elsewhere (the Mini App)
func (b *Feature) dropPicker(poll string, user int64) {
	b.mu.Lock()
	delete(b.pickers, pkey(poll, user))
	b.mu.Unlock()
}
