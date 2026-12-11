package meet

import (
	"github.com/EverUniver/Agent/internal/i18n"
	"strings"
	"testing"
	"time"
)

func TestCallbackRoundTripAndLimits(t *testing.T) {
	c := Callback{Poll: "abcdefghijk2", Op: OpPick, Arg: "6y222o.1o"}
	got, err := ParseCallback(c.Encode())
	if err != nil || got != c {
		t.Fatalf("%v %+v", err, got)
	}
	if len(Callback{"abcdefghijk2", OpToggle, "167"}.Encode()) > maxCallbackData || len(c.Encode()) > maxCallbackData {
		t.Fatal("callback data exceeds the budget")
	}
	for _, bad := range []string{"", "x", "abcdefghijk2|zz", "ABCDEFGHIJK2|t|1", "abcdefghijk1|t|1", "abcdefghijk2|t|1|2", strings.Repeat("a", 65)} {
		if _, err := ParseCallback(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func poll(days, perDay, step int, loc *time.Location) PickerPoll {
	p := PickerPoll{Lang: i18n.Russian, ID: "abcdefghijk2", SlotStep: step}
	d0 := time.Date(2026, 12, 14, 0, 0, 0, 0, loc)
	for d := 0; d < days; d++ {
		for h := 0; h < perDay; h++ {
			ts := d0.AddDate(0, 0, d).Add(time.Duration(h*step) * time.Minute)
			p.Slots = append(p.Slots, ts.Unix()/60)
		}
	}
	return p
}

func TestPickerWorstCaseWithinBudget(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Berlin")
	p := poll(7, 24, 30, loc) // 168 slots, the maximum
	kb := Picker(p, Marks{}, loc, 3)
	if n := kb.Count(); n > maxButtons {
		t.Fatalf("%d buttons, budget is %d", n, maxButtons)
	}
	for _, r := range kb {
		for _, b := range r {
			if len(b.Data) > maxCallbackData {
				t.Fatalf("callback %q too long", b.Data)
			}
			if _, err := ParseCallback(b.Data); err != nil {
				t.Fatalf("%q: %v", b.Data, err)
			}
		}
	}
	if len(kb[0]) != 7 || len(kb[1]) != perRow {
		t.Fatalf("layout: %d days, %d per row", len(kb[0]), len(kb[1]))
	}
}

func TestPickerShowsMarksInViewTZ(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	p := poll(1, 3, 60, berlin) // 00:00, 01:00, 02:00 Berlin
	kb := Picker(p, Marks{p.Slots[1]: "maybe", p.Slots[2]: "yes"}, berlin, 0)
	if kb[1][0].Text != "✕ 00:00" || kb[1][1].Text != "❓ 01:00" || kb[1][2].Text != "✅ 02:00" {
		t.Fatalf("%+v", kb[1])
	}
	if got := Picker(p, nil, tokyo, 0)[1][0].Text; got != "✕ 08:00" { // UTC+9 vs UTC+1 in December
		t.Fatalf("tokyo label %q", got)
	}
}

func TestCycle(t *testing.T) {
	m := ""
	var seen []string
	for i := 0; i < 4; i++ {
		m = CycleMark(m)
		seen = append(seen, m)
	}
	if strings.Join(seen, ",") != "yes,maybe,,yes" {
		t.Fatalf("%v", seen)
	}
}

func TestDaysSplitByLocalDate(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Tokyo")
	p := PickerPoll{Lang: i18n.Russian, ID: "abcdefghijk2", Slots: []int64{time.Date(2026, 12, 14, 23, 0, 0, 0, loc).Unix() / 60, time.Date(2026, 12, 15, 0, 0, 0, 0, loc).Unix() / 60}}
	d := Days(p, loc)
	if len(d) != 2 || d[0].Label != "Пн 14" || d[1].Label != "Вт 15" {
		t.Fatalf("%+v", d)
	}
	if DayOf(p, loc, 1) != 1 {
		t.Fatal("DayOf")
	}
}
