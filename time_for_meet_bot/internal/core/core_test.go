package core

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

type fixtureCase struct {
	Name   string `json:"name"`
	Dmin   int    `json:"dmin"`
	Dmax   int    `json:"dmax"`
	People []struct {
		Name  string `json:"name"`
		Slots []struct {
			Start int64  `json:"start"`
			Dur   int64  `json:"dur"`
			Mark  string `json:"mark"`
		} `json:"slots"`
	} `json:"people"`
	Expect []struct {
		Start int64    `json:"start"`
		Dur   int64    `json:"dur"`
		Yes   []string `json:"yes"`
		Maybe []string `json:"maybe"`
	} `json:"expect"`
}

func TestFixturesFromV1(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/fixtures/candidates.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []fixtureCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 100 {
		t.Fatalf("too few fixtures: %d", len(cases))
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			var people []Person
			for _, p := range c.People {
				pe := Person{Name: p.Name}
				for _, s := range p.Slots {
					m := Maybe
					if s.Mark == "yes" {
						m = Yes
					}
					pe.Slots = append(pe.Slots, Slot{s.Start, s.Dur, m})
				}
				people = append(people, pe)
			}
			got := FindCandidates(people, Params{Dmin: c.Dmin, Dmax: c.Dmax, Align: 1})
			if len(got) != len(c.Expect) {
				t.Fatalf("got %d candidates, want %d", len(got), len(c.Expect))
			}
			for i, e := range c.Expect {
				g := got[i]
				if g.Start != e.Start || g.Dur != e.Dur ||
					!reflect.DeepEqual(nz(g.YesNames(people)), nz(e.Yes)) ||
					!reflect.DeepEqual(nz(g.MaybeNames(people)), nz(e.Maybe)) {
					t.Fatalf("#%d: got %+v, want %+v", i, g, e)
				}
			}
		})
	}
}

func nz(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func TestAlign(t *testing.T) {
	people := []Person{{Name: "a", Slots: []Slot{{Start: 600 + 15, Dur: 90, Mark: Yes}}}}
	got := FindCandidates(people, Params{Dmin: 2, Dmax: 2, Align: 2}) // starts only on the half hour
	for _, c := range got {
		if c.Start%30 != 0 {
			t.Fatalf("start %d is not aligned", c.Start)
		}
	}
	if len(got) == 0 {
		t.Fatal("expected aligned candidates")
	}
}

func TestMaskLimit(t *testing.T) {
	var people []Person
	for i := 0; i < 70; i++ {
		people = append(people, Person{Name: "p", Slots: []Slot{{Start: 0, Dur: 60, Mark: Yes}}})
	}
	got := FindCandidates(people, Params{Dmin: 4, Dmax: 4, Align: 1})
	if len(got) != 1 || got[0].Yes != MaxParticipants {
		t.Fatalf("got %+v", got)
	}
}

func TestKey(t *testing.T) {
	if k := Key(420000000, 60); k != "6y222o.1o" {
		t.Fatalf("key %q", k)
	}
}
