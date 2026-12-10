// Package agent holds the EverUniverAgent logic: tfm client, callback data, picker keyboards.
package agent

import (
	"fmt"
	"strings"
)

// Operations encoded in callback_data: "<poll12>|<op>|<arg>".
const (
	OpOpen    = "o" // open the picker (card button)
	OpDay     = "d" // select a day, arg = day index
	OpToggle  = "t" // cycle a slot, arg = slot index in poll.slots
	OpAllDay  = "a" // mark the day, arg = day index
	OpReset   = "r" // clear the day, arg = day index
	OpCant    = "x" // "can't attend": response with no marks
	OpDone    = "k"
	OpSummary = "s" // organizer results
	OpPick    = "p" // choose a candidate, arg = "<start base36>.<dur>"
	OpConfirm = "f" // confirm finalize, arg = same as OpPick
	OpRemind  = "n"
	OpTZ      = "z"
	OpCancel  = "c" // cancel the meeting
	OpRestart = "v" // start the time picking over for the same meeting
)

const maxCallbackData = 40 // Telegram allows 64 bytes; we keep a margin

var validOps = map[string]bool{OpOpen: true, OpDay: true, OpToggle: true, OpAllDay: true, OpReset: true, OpCant: true,
	OpDone: true, OpSummary: true, OpPick: true, OpConfirm: true, OpRemind: true, OpTZ: true, OpCancel: true, OpRestart: true}

// Callback is the decoded callback_data.
type Callback struct {
	Poll string
	Op   string
	Arg  string
}

func (c Callback) Encode() string {
	s := c.Poll + "|" + c.Op
	if c.Arg != "" {
		s += "|" + c.Arg
	}
	return s
}

// ParseCallback validates untrusted callback_data.
func ParseCallback(data string) (Callback, error) {
	if len(data) > 64 {
		return Callback{}, fmt.Errorf("callback data too long")
	}
	parts := strings.Split(data, "|")
	if len(parts) < 2 || len(parts) > 3 || len(parts[0]) != 12 || !validOps[parts[1]] {
		return Callback{}, fmt.Errorf("bad callback data")
	}
	for _, r := range parts[0] {
		if !(r >= 'a' && r <= 'z' || r >= '2' && r <= '7') {
			return Callback{}, fmt.Errorf("bad poll id")
		}
	}
	c := Callback{Poll: parts[0], Op: parts[1]}
	if len(parts) == 3 {
		c.Arg = parts[2]
	}
	return c, nil
}
