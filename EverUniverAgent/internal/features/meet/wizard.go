package meet

import (
	"github.com/EverUniver/Agent/internal/i18n"
	"github.com/EverUniver/Agent/internal/telegram"
	"github.com/ever-guild/time_for_meet_bot/api"
	"strconv"

	"context"
	"fmt"
	"log/slog"
	"time"
)

type wizard struct {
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

func durLabel(lang i18n.Lang, m int) string {
	for _, d := range durations {
		if d == m {
			return tt(lang, "dur."+strconv.Itoa(m))
		}
	}
	return tt(lang, "dur.other", m)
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
	k := telegram.Keyboard{}
	if b.AppLink != "" { // the calendar of the Mini App is the only way to mark time
		k = append(k, []telegram.Button{{Text: tt(lang, "btn.calendar"), Data: telegram.URLPrefix + b.AppLink + "?startapp=" + poll}})
	}
	return append(k, []telegram.Button{{Text: tt(lang, "btn.summary"), Data: Callback{poll, OpSummary, ""}.Encode()}})
}

// newWizard registers the state that the Mini App picks up through the link of the setup button
func (b *Feature) newWizard(lang i18n.Lang, organizer telegram.User, chatID int64, threadID int, title string) *wizard {
	w := &wizard{Lang: lang, ID: randID(4), Organizer: organizer.ID, Name: organizer.DisplayName(), ChatID: chatID, ThreadID: threadID,
		Title: title, Dur: 60, Preset: "f", Days: map[int]bool{}}
	b.mu.Lock()
	b.wizards[w.ID] = w
	b.mu.Unlock()
	return w
}

// setupKeyboard is the button that opens the wizard of a meeting in the Mini App, the zone of the organizer comes from the device
func (b *Feature) setupKeyboard(w *wizard) telegram.Keyboard {
	return telegram.Keyboard{{{Text: tt(w.Lang, "meet.setupbtn"), Data: telegram.URLPrefix + b.AppLink + "?startapp=w_" + w.ID}}}
}
