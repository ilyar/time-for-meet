package service

import "github.com/ever-guild/time_for_meet_bot/api"

func apiErr(status int, code, msg string) *api.Error {
	return &api.Error{Status: status, Code: code, Message: msg}
}

func errBadRequest(m string) *api.Error { return apiErr(400, "bad_request", m) }
func errForbidden() *api.Error          { return apiErr(403, "forbidden", "not allowed") }
func errNotOrganizer() *api.Error {
	return apiErr(403, "not_organizer", "only the organizer can do this")
}
func errNotFound() *api.Error      { return apiErr(404, "not_found", "poll not found") }
func errState(m string) *api.Error { return apiErr(409, "state_conflict", m) }
func errClosed(reason string) *api.Error {
	return apiErr(410, "poll_closed", "poll is closed").With("reason", reason)
}
func errUnprocessable(code, m string) *api.Error { return apiErr(422, code, m) }
