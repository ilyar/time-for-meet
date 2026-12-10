// Package core is the scheduling engine: it turns participants' marks into ranked candidates.
// Port of src/candidates.ts and src/cells.ts from v1, extended with the align rule.
package core

import (
	"sort"
	"strings"
)

// Step is the grid cell size in minutes.
const Step = 15

// MaxParticipants is the limit imposed by the uint64 composition mask.
const MaxParticipants = 64

// Mark is a participant's availability for a slot.
type Mark uint8

const (
	Maybe Mark = iota + 1
	Yes
)

// Slot is a marked segment: Start and Dur are minutes, Start is minutes since the UTC epoch.
type Slot struct {
	Start int64
	Dur   int64
	Mark  Mark
}

// Person is one participant; the order in the input fixes the bit number in masks.
type Person struct {
	Name  string
	Slots []Slot
}

// Candidate is a meeting time with its composition.
type Candidate struct {
	Start int64
	Dur   int64
	Yes   int
	Maybe int
	// YesMask and MaybeMask hold bit i for people[i].
	YesMask   uint64
	MaybeMask uint64
}

func (c Candidate) YesNames(people []Person) []string   { return names(people, c.YesMask) }
func (c Candidate) MaybeNames(people []Person) []string { return names(people, c.MaybeMask) }

func names(people []Person, mask uint64) []string {
	var out []string
	for i := range people {
		if mask&(1<<uint(i)) != 0 {
			out = append(out, people[i].Name)
		}
	}
	return out
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

// cells expands slots into 15-minute cells; "yes" wins over "maybe" where slots overlap.
func cells(slots []Slot) map[int64]Mark {
	out := make(map[int64]Mark)
	for _, s := range slots {
		for c := s.Start / Step; c < (s.Start+s.Dur)/Step; c++ {
			if out[c] != Yes {
				out[c] = s.Mark
			}
		}
	}
	return out
}

// Params control candidate search. Dmin and Dmax are in 15-minute steps, Align is in
// 15-minute steps too (2 = starts on the half hour); values below 1 mean 1.
type Params struct {
	Dmin, Dmax, Align int
}

// FindCandidates returns candidates ordered by Yes desc, Maybe desc, duration desc, start asc.
// A participant is "yes" if every cell is "yes", "maybe" if every cell is marked and at least
// one is "maybe". Among overlapping candidates with the same composition only the longest stays,
// the earliest on a tie. At most MaxParticipants people are considered.
func FindCandidates(people []Person, p Params) []Candidate {
	if len(people) > MaxParticipants {
		people = people[:MaxParticipants]
	}
	align := int64(max(p.Align, 1))
	grids := make([]map[int64]Mark, len(people))
	all := make(map[int64]struct{})
	for i, pe := range people {
		grids[i] = cells(pe.Slots)
		for c := range grids[i] {
			all[c] = struct{}{}
		}
	}
	firsts := make([]int64, 0, len(all))
	for c := range all {
		if c%align == 0 {
			firsts = append(firsts, c)
		}
	}
	sort.Slice(firsts, func(i, j int) bool { return firsts[i] < firsts[j] })

	var found []Candidate
	for _, first := range firsts {
		for l := int64(max(1, p.Dmin)); l <= int64(p.Dmax); l++ {
			var c Candidate
			for i, g := range grids {
				yes, anyMark := true, true
				for k := first; k < first+l; k++ {
					m, ok := g[k]
					if !ok {
						anyMark = false
						break
					}
					if m != Yes {
						yes = false
					}
				}
				if !anyMark {
					continue
				}
				if yes {
					c.YesMask |= 1 << uint(i)
					c.Yes++
				} else {
					c.MaybeMask |= 1 << uint(i)
					c.Maybe++
				}
			}
			if c.Yes+c.Maybe == 0 {
				break
			}
			c.Start, c.Dur = first*Step, l*Step
			found = append(found, c)
		}
	}

	same := func(a, b Candidate) bool { return a.YesMask == b.YesMask && a.MaybeMask == b.MaybeMask }
	overlaps := func(a, b Candidate) bool { return a.Start < b.Start+b.Dur && b.Start < a.Start+a.Dur }
	kept := make([]Candidate, 0, len(found))
	for i, a := range found {
		dominated := false
		for j, b := range found {
			if i != j && same(a, b) && overlaps(a, b) && (b.Dur > a.Dur || (b.Dur == a.Dur && b.Start < a.Start)) {
				dominated = true
				break
			}
		}
		if !dominated {
			kept = append(kept, a)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool {
		a, b := kept[i], kept[j]
		switch {
		case a.Yes != b.Yes:
			return a.Yes > b.Yes
		case a.Maybe != b.Maybe:
			return a.Maybe > b.Maybe
		case a.Dur != b.Dur:
			return a.Dur > b.Dur
		}
		return a.Start < b.Start
	})
	return kept
}

// Key is a stable text id of a candidate, "<start>.<dur>" in base 36 (used in callback data).
func Key(start, dur int64) string {
	return strings.ToLower(formatBase36(start)) + "." + formatBase36(dur)
}

func formatBase36(n int64) string {
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{digits[n%36]}, b...)
		n /= 36
	}
	return string(b)
}
