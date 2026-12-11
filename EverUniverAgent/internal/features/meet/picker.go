package meet

import (
	"github.com/EverUniver/Agent/internal/i18n"

	"github.com/EverUniver/Agent/internal/telegram"

	"fmt"
	"sort"
	"strconv"
	"time"
)

// PickerPoll is the part of a poll the picker needs
type PickerPoll struct {
	Lang     i18n.Lang
	ID       string
	Slots    []int64 // minutes since the UTC epoch, ascending
	SlotStep int
}

// Marks maps a slot start to "yes" or "maybe"; an absent slot is unmarked
type Marks map[int64]string

// maxButtons is the verified budget: the spike showed Telegram renders and edits 40 buttons
const maxButtons = 40

const (
	maxDays = 7
	perRow  = 4
)

func local(minutes int64, loc *time.Location) time.Time {
	return time.Unix(minutes*60, 0).In(loc)
}

// Day groups the slots of one local date
type Day struct {
	Label string
	Slots []int // indices into PickerPoll.Slots
}

// Days groups slots by local date in loc (at most 7 days are shown)
func Days(p PickerPoll, loc *time.Location) []Day {
	var days []Day
	last := ""
	for i, s := range p.Slots {
		t := local(s, loc)
		key := t.Format("2006-01-02")
		if key != last {
			days = append(days, Day{Label: fmt.Sprintf("%s %d", tt(p.Lang, "weekday."+strconv.Itoa(int(t.Weekday()))), t.Day())})
			last = key
		}
		d := &days[len(days)-1]
		d.Slots = append(d.Slots, i)
	}
	if len(days) > maxDays {
		days = days[:maxDays]
	}
	return days
}

// CycleMark is the tap order: none, then yes, then maybe, then none
func CycleMark(cur string) string {
	switch cur {
	case "":
		return "yes"
	case "yes":
		return "maybe"
	}
	return ""
}

func markIcon(m string) string {
	switch m {
	case "yes":
		return "✅"
	case "maybe":
		return "❓"
	}
	return "✕"
}

// Picker builds the participant keyboard for the selected day. It never has more than 36 buttons
// for polls up to 7 days with 24 slots per day
func Picker(p PickerPoll, marks Marks, loc *time.Location, day int) telegram.Keyboard {
	days := Days(p, loc)
	if len(days) == 0 {
		return nil
	}
	if day < 0 || day >= len(days) {
		day = 0
	}
	var kb telegram.Keyboard
	var row []telegram.Button
	for i, d := range days {
		label := d.Label
		if i == day {
			label = "• " + label
		}
		row = append(row, telegram.Button{Text: label, Data: Callback{p.ID, OpDay, strconv.Itoa(i)}.Encode()})
	}
	kb = append(kb, row)
	row = nil
	idx := append([]int(nil), days[day].Slots...)
	sort.Ints(idx)
	for _, i := range idx {
		t := local(p.Slots[i], loc)
		row = append(row, telegram.Button{Text: markIcon(marks[p.Slots[i]]) + " " + t.Format("15:04"), Data: Callback{p.ID, OpToggle, strconv.Itoa(i)}.Encode()})
		if len(row) == perRow {
			kb = append(kb, row)
			row = nil
		}
	}
	if len(row) > 0 {
		kb = append(kb, row)
	}
	d := strconv.Itoa(day)
	kb = append(kb,
		[]telegram.Button{{Text: tt(p.Lang, "picker.allday"), Data: Callback{p.ID, OpAllDay, d}.Encode()}, {Text: tt(p.Lang, "picker.reset"), Data: Callback{p.ID, OpReset, d}.Encode()}},
		[]telegram.Button{{Text: tt(p.Lang, "picker.cant"), Data: Callback{p.ID, OpCant, ""}.Encode()}},
		[]telegram.Button{{Text: tt(p.Lang, "picker.done"), Data: Callback{p.ID, OpDone, ""}.Encode()}},
	)
	return kb
}

// DayOf returns the day index (in loc) of the slot with the given index
func DayOf(p PickerPoll, loc *time.Location, slot int) int {
	for i, d := range Days(p, loc) {
		for _, s := range d.Slots {
			if s == slot {
				return i
			}
		}
	}
	return 0
}
