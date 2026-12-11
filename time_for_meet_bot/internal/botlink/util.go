package botlink

import (
	"encoding/json"
	"strconv"

	"github.com/ever-guild/time_for_meet_bot/api"
)

func apiErr(status int, code, msg string) *api.Error {
	return &api.Error{Status: status, Code: code, Message: msg}
}

func errBadRequest(m string) *api.Error { return apiErr(400, "bad_request", m) }

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
