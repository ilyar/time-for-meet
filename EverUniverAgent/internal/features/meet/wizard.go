package meet

import (
	"github.com/EverUniver/Agent/internal/telegram"
	"github.com/ever-guild/time_for_meet_bot/api"

	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"
)

type wizard struct {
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

// City zones offered once; the choice is remembered per user
var cities = []struct{ Label, Zone string }{
	{"Москва", "Europe/Moscow"}, {"Киев", "Europe/Kyiv"}, {"Минск", "Europe/Minsk"}, {"Берлин", "Europe/Berlin"},
	{"Лондон", "Europe/London"}, {"Алматы", "Asia/Almaty"}, {"Дубай", "Asia/Dubai"}, {"Нью-Йорк", "America/New_York"},
}

type window struct {
	Label    string
	From, To int
}

var presets = map[string]window{
	"m": {"Утро 9–12", 9, 12}, "d": {"День 12–18", 12, 18}, "e": {"Вечер 18–21", 18, 21}, "f": {"9–21", 9, 21},
}

var durations = []struct {
	Label string
	Min   int
}{{"30 мин", 30}, {"1 час", 60}, {"2 часа", 120}}

func dayLabel(t time.Time) string {
	months := [...]string{"янв", "фев", "мар", "апр", "мая", "июн", "июл", "авг", "сен", "окт", "ноя", "дек"}
	return fmt.Sprintf("%s %d %s", weekdays[t.Weekday()], t.Day(), months[t.Month()-1])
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
		days = append(days, dayLabel(now.In(loc).AddDate(0, 0, o)))
	}
	ds := "не выбраны"
	if len(days) > 0 {
		ds = strings.Join(days, ", ")
	}
	dl := "без дедлайна"
	if w.Deadline > 0 {
		dl = fmt.Sprintf("через %d ч", w.Deadline)
	}
	return fmt.Sprintf("📅 %s\n\nДлительность: %s\nДни: %s\nЧасы: %s\nПояс: %s\nПриём ответов: %s\n\nВыберите дни и нажмите «Опубликовать».",
		w.Title, durLabel(w.Dur), ds, presets[w.Preset].Label, loc, dl)
}

func durLabel(m int) string {
	for _, d := range durations {
		if d.Min == m {
			return d.Label
		}
	}
	return fmt.Sprintf("%d мин", m)
}

func (w *wizard) keyboard(loc *time.Location, now time.Time) telegram.Keyboard {
	var kb telegram.Keyboard
	var row []telegram.Button
	for _, d := range durations {
		l := d.Label
		if d.Min == w.Dur {
			l = "• " + l
		}
		row = append(row, telegram.Button{Text: l, Data: wcb("u", w.ID, itoa(d.Min))})
	}
	kb = append(kb, row)
	row = nil
	for o := 0; o < 7; o++ {
		l := dayLabel(now.In(loc).AddDate(0, 0, o))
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
		l := presets[k].Label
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
	}{{"Без дедлайна", 0}, {"24 ч", 24}, {"3 дня", 72}} {
		l := d.L
		if d.H == w.Deadline {
			l = "• " + l
		}
		row = append(row, telegram.Button{Text: l, Data: wcb("l", w.ID, itoa(d.H))})
	}
	kb = append(kb, row)
	kb = append(kb, []telegram.Button{{Text: "Сменить пояс", Data: wcb("t", w.ID, "")}, {Text: "Опубликовать", Data: wcb("g", w.ID, "")}})
	return kb
}

func (w *wizard) cityKeyboard() telegram.Keyboard {
	var kb telegram.Keyboard
	var row []telegram.Button
	for i, c := range cities {
		row = append(row, telegram.Button{Text: c.Label, Data: wcb("c", w.ID, itoa(i))})
		if len(row) == 2 {
			kb = append(kb, row)
			row = nil
		}
	}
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
		_ = b.TG.Answer(ctx, q.ID, "Эта настройка уже неактуальна, напишите /meet заново", true)
		return
	}
	if q.From.ID != w.Organizer {
		_ = b.TG.Answer(ctx, q.ID, "Настраивает "+w.Name, true)
		return
	}
	defer b.lock("wiz:" + id)()
	if w.TZ == "" {
		w.TZ = b.State.TZ(w.Organizer)
	}
	if op == "s" { // open the ephemeral wizard
		var text string
		var kb telegram.Keyboard
		if w.TZ == "" {
			text, kb = "В каком городе вы живёте? Пояс запомню, его можно сменить позже.", w.cityKeyboard()
		} else {
			loc, _ := time.LoadLocation(w.TZ)
			text, kb = w.text(loc, b.Now()), w.keyboard(loc, b.Now())
		}
		s, err := b.TG.Send(ctx, telegram.SendParams{ChatID: w.ChatID, ThreadID: w.ThreadID, Text: text, Keyboard: kb,
			Ephemeral: &telegram.Ephemeral{ReceiverUserID: q.From.ID, CallbackQueryID: q.ID}})
		if err != nil {
			slog.Error("open wizard", "err", err)
			_ = b.TG.Answer(ctx, q.ID, "Не получилось открыть настройку", true)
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
	case "c":
		i := atoi(arg)
		if i < 0 || i >= len(cities) {
			return
		}
		w.TZ = cities[i].Zone
		b.State.SetTZ(w.Organizer, w.TZ)
	case "t":
		w.TZ = ""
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

func (b *Feature) renderWizard(ctx context.Context, w *wizard) {
	var text string
	var kb telegram.Keyboard
	if w.TZ == "" {
		text, kb = "В каком городе вы живёте? Пояс запомню, его можно сменить позже.", w.cityKeyboard()
	} else {
		loc, err := time.LoadLocation(w.TZ)
		if err != nil {
			loc = time.UTC
		}
		text, kb = w.text(loc, b.Now()), w.keyboard(loc, b.Now())
	}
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
		_ = b.TG.Answer(ctx, q.ID, "Сначала выберите пояс", true)
		return
	}
	slots := wizardSlots(w, loc, b.Now())
	if len(slots) == 0 {
		_ = b.TG.Answer(ctx, q.ID, "Выберите хотя бы один день (прошедшие часы не предлагаются)", true)
		return
	}
	in := api.CreateInput{Title: w.Title, TZ: w.TZ, Dmin: w.Dur / 15, Dmax: w.Dur / 15, SlotStep: 60, Align: 30,
		Slots: slots, Reveal: api.RevealOrganizer, OrganizerName: w.Name}
	if w.Deadline > 0 {
		in.Deadline = b.Now().Add(time.Duration(w.Deadline) * time.Hour).Unix()
	}
	p, err := b.TFM.CreatePoll(ctx, w.Organizer, in)
	if err != nil {
		slog.Error("create poll", "err", err)
		_ = b.TG.Answer(ctx, q.ID, tfmMessage(err), true)
		return
	}
	card := &Card{PollID: p.ID, ChatID: w.ChatID, ThreadID: w.ThreadID, OrganizerID: w.Organizer, Title: w.Title}
	s, err := b.TG.Send(ctx, telegram.SendParams{ChatID: w.ChatID, ThreadID: w.ThreadID, Text: b.cardText(p, 0), Keyboard: b.cardKeyboard(p.ID)})
	if err != nil {
		slog.Error("send card", "err", err)
		_ = b.TG.Answer(ctx, q.ID, "Не удалось опубликовать карточку в группе", true)
		return
	}
	card.MessageID = s.MessageID
	if _, err := b.TFM.Publish(ctx, w.Organizer, p.ID, fmt.Sprintf("chat:%d/msg:%d", w.ChatID, s.MessageID)); err != nil {
		slog.Error("publish poll", "err", err)
		_ = b.TG.Answer(ctx, q.ID, tfmMessage(err), true)
		return
	}
	b.State.PutCard(card)
	w.Published = true
	_ = b.TG.Answer(ctx, q.ID, "Опубликовано", false)
	if err := b.TG.EditEphemeralText(ctx, w.ChatID, w.Organizer, w.EphID, "✅ Опубликовано в группе. Итоги увидите по кнопке «Итоги» на карточке.", nil); err != nil && !isNotModified(err) {
		slog.Warn("close wizard", "err", err)
	}
}

func (b *Feature) cardKeyboard(poll string) telegram.Keyboard {
	k := telegram.Keyboard{{{Text: "Выбрать время", Data: Callback{poll, OpOpen, ""}.Encode()}, {Text: "Итоги", Data: Callback{poll, OpSummary, ""}.Encode()}}}
	if b.AppLink != "" {
		k = append(k, []telegram.Button{{Text: "📆 Открыть календарь", Data: telegram.URLPrefix + b.AppLink + "?startapp=" + poll}})
	}
	return k
}
