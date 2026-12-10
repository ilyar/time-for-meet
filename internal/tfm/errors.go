package tfm

import "fmt"

// Error is an API error with its HTTP status.
type Error struct {
	Status  int            `json:"-"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func (e *Error) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message) }

func apiErr(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

func (e *Error) with(k string, v any) *Error {
	c := *e
	c.Details = map[string]any{k: v}
	return &c
}

func errBadRequest(m string) *Error { return apiErr(400, "bad_request", m) }
func errForbidden() *Error          { return apiErr(403, "forbidden", "not allowed") }
func errNotOrganizer() *Error       { return apiErr(403, "not_organizer", "only the organizer can do this") }
func errNotFound() *Error           { return apiErr(404, "not_found", "poll not found") }
func errState(m string) *Error      { return apiErr(409, "state_conflict", m) }
func errClosed(reason string) *Error {
	return apiErr(410, "poll_closed", "poll is closed").with("reason", reason)
}
func errUnprocessable(code, m string) *Error { return apiErr(422, code, m) }
