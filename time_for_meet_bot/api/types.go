// Package api holds the wire types of the time_for_meet_bot service: what clients send and receive
package api

import "fmt"

// States of a poll
const (
	StateDraft     = "draft"
	StateOpen      = "open"
	StateFinalized = "finalized"
	StateCancelled = "cancelled"
)

// Reveal modes
const (
	RevealOrganizer = "organizer"
	RevealAfterVote = "after_vote"
	RevealOpen      = "open"
)

// CreateInput is the body of POST /v1/polls
type CreateInput struct {
	Title         string  `json:"title"`
	Agenda        string  `json:"agenda"`
	TZ            string  `json:"tz"`
	Dmin          int     `json:"dmin"`
	Dmax          int     `json:"dmax"`
	SlotStep      int     `json:"slot_step"`
	Align         int     `json:"align"`
	Slots         []int64 `json:"slots"`
	Deadline      int64   `json:"deadline"`
	Reveal        string  `json:"reveal"`
	OrganizerName string  `json:"organizer_name"`
}

// Mark is one change in a response patch; a nil Mark removes the mark
type Mark struct {
	Start int64   `json:"start"`
	Mark  *string `json:"mark"`
}

// Limits of the opaque client fields, in bytes
const (
	MaxMeta     = 2048
	MaxSettings = 512
)

// MetaInput is the body of PUT /v1/polls/{id}/meta. The service stores the text and returns it in the poll
// without reading it, so a client can keep its own per-poll state here. Only the organizer writes it, and a
// write does not change the poll revision
type MetaInput struct {
	Meta string `json:"meta"`
}

// Settings is the body of GET and PUT /v1/users/me/settings, opaque text that a client keeps per user
type Settings struct {
	Value string `json:"value"`
}

type PatchInput struct {
	Name string `json:"name"`
	Set  []Mark `json:"set"`
}

type PatchResult struct {
	RespondedN int   `json:"responded_n"`
	Rev        int64 `json:"rev"`
}

// MyResponse is the caller's own marks
type MyResponse struct {
	Name  string `json:"name"`
	Marks []Mark `json:"marks"`
}

// PollView is a poll with the caller's role and response
type PollView struct {
	*Poll
	Role       string      `json:"role"`
	RespondedN int         `json:"responded_n"`
	MyResponse *MyResponse `json:"my_response,omitempty"`
}

// Summary is the response to GET summary
type Summary struct {
	RespondedN int      `json:"responded_n"`
	Rev        int64    `json:"rev"`
	Names      []string `json:"names,omitempty"`
}

// Candidate is a ranked meeting time
type Candidate struct {
	Start  int64    `json:"start"`
	Dur    int64    `json:"dur"`
	YesN   int      `json:"yes_n"`
	MaybeN int      `json:"maybe_n"`
	Yes    []string `json:"yes,omitempty"`
	Maybe  []string `json:"maybe,omitempty"`
	Cant   []string `json:"cant,omitempty"`
}

type CandidatesResult struct {
	Rev        int64       `json:"rev"`
	Candidates []Candidate `json:"candidates"`
}

type FinalizeInput struct {
	Start     int64 `json:"start"`
	Dur       int64 `json:"dur"`
	ExpectRev int64 `json:"expect_rev"`
}

type FinalizeResult struct {
	Poll         *Poll `json:"poll"`
	InCandidates bool  `json:"in_candidates"`
}

// Poll is stored in the "polls" namespace
type Poll struct {
	ID            string  `json:"id"`
	OrganizerID   int64   `json:"organizer_id"`
	OrganizerName string  `json:"organizer_name,omitempty"`
	Ref           string  `json:"ref,omitempty"`
	Title         string  `json:"title"`
	Agenda        string  `json:"agenda,omitempty"`
	TZ            string  `json:"tz"`
	Dmin          int     `json:"dmin"`
	Dmax          int     `json:"dmax"`
	SlotStep      int     `json:"slot_step"`
	Align         int     `json:"align"`
	Slots         []int64 `json:"slots"`
	State         string  `json:"state"`
	Deadline      int64   `json:"deadline,omitempty"`
	Reveal        string  `json:"reveal"`
	Ranking       string  `json:"-"`
	Final         *Final  `json:"final,omitempty"`
	// Meta is opaque text that the client keeps next to the poll, see MetaInput
	Meta      string `json:"meta,omitempty"`
	Rev       int64  `json:"rev"`
	CreatedAt int64  `json:"-"`
	UpdatedAt int64  `json:"-"`
}

// Final is the agreed time
type Final struct {
	Start int64 `json:"start"`
	Dur   int64 `json:"dur"`
}

// Error is an API error with its HTTP status
type Error struct {
	Status  int            `json:"-"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func (e *Error) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message) }

// With returns a copy of the error that carries one detail
func (e *Error) With(k string, v any) *Error {
	c := *e
	c.Details = map[string]any{k: v}
	return &c
}
