// Package client calls the time_for_meet_bot service from another bot or program
package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/ever-guild/time_for_meet_bot/api"
)

// Transport carries one API call to the service and returns the HTTP-like status and body
type Transport interface {
	Do(ctx context.Context, user int64, method, path string, body []byte, idem string) (status int, resp []byte, err error)
}

// Client calls the time_for_meet_bot API over a Transport (the bot-to-bot link in production, HTTP in tests)
type Client struct {
	T Transport
	// Retries is the number of repeats for calls that are safe to repeat (default 2)
	Retries int
	Pause   time.Duration
}

// NewHTTP creates a client over HTTP, used in tests and for local runs
func NewHTTP(base, secret string) *Client {
	return New(&HTTPTransport{Base: base, Secret: secret, HTTP: &http.Client{Timeout: 5 * time.Second}})
}

func New(t Transport) *Client { return &Client{T: t, Retries: 2, Pause: 200 * time.Millisecond} }

// HTTPTransport calls the HTTP API of the service
type HTTPTransport struct {
	Base, Secret string
	HTTP         *http.Client
}

func (h *HTTPTransport) Do(ctx context.Context, user int64, method, path string, body []byte, idem string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, h.Base+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+h.Secret)
	req.Header.Set("X-Acting-User", strconv.FormatInt(user, 10))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if idem != "" {
		req.Header.Set("Idempotency-Key", idem)
	}
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, raw, nil
}

func idemKey() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// do sends a request. Network errors, 5xx and 429 are repeated only when safe is true
func (c *Client) do(ctx context.Context, user int64, method, path string, body any, safe bool, idem string, out any) error {
	var payload []byte
	if body != nil {
		payload, _ = json.Marshal(body)
	}
	attempts := 1
	if safe {
		attempts += c.Retries
	}
	var last error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			select {
			case <-time.After(c.Pause):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		status, raw, err := c.T.Do(ctx, user, method, path, payload, idem)
		if err != nil {
			last = err
			continue
		}
		if status >= 200 && status < 300 {
			if out != nil && len(raw) > 0 {
				return json.Unmarshal(raw, out)
			}
			return nil
		}
		var e api.Error
		if json.Unmarshal(raw, &e) != nil || e.Code == "" {
			e = api.Error{Code: "internal", Message: string(raw)}
		}
		e.Status = status
		last = &e
		if status < 500 && status != 429 {
			return last
		}
	}
	return last
}

// IsCode reports whether err is an API error with the given code
func IsCode(err error, code string) bool {
	e, ok := err.(*api.Error)
	return ok && e.Code == code
}

// CreatePoll creates a draft; a retry with the same key is safe, so the key is generated once per call
func (c *Client) CreatePoll(ctx context.Context, user int64, in api.CreateInput) (*api.Poll, error) {
	var p api.Poll
	return &p, c.do(ctx, user, "POST", "/v1/polls", in, true, idemKey(), &p)
}

func (c *Client) Publish(ctx context.Context, user int64, id, ref string) (*api.Poll, error) {
	var p api.Poll
	return &p, c.do(ctx, user, "POST", "/v1/polls/"+id+"/publish", map[string]string{"ref": ref}, true, "", &p)
}

func (c *Client) GetPoll(ctx context.Context, user int64, id string) (*api.PollView, error) {
	var v api.PollView
	return &v, c.do(ctx, user, "GET", "/v1/polls/"+id, nil, true, "", &v)
}

// Patch sets marks: PATCH states the final mark of a slot, so a repeat is safe
func (c *Client) Patch(ctx context.Context, user int64, id string, in api.PatchInput) (*api.PatchResult, error) {
	var r api.PatchResult
	return &r, c.do(ctx, user, "PATCH", "/v1/polls/"+id+"/responses/me", in, true, "", &r)
}

func (c *Client) DeleteResponse(ctx context.Context, user int64, id string) error {
	return c.do(ctx, user, "DELETE", "/v1/polls/"+id+"/responses/me", nil, true, "", nil)
}

func (c *Client) Summary(ctx context.Context, user int64, id string) (*api.Summary, error) {
	var s api.Summary
	return &s, c.do(ctx, user, "GET", "/v1/polls/"+id+"/summary", nil, true, "", &s)
}

func (c *Client) Candidates(ctx context.Context, user int64, id string, limit int) (*api.CandidatesResult, error) {
	var r api.CandidatesResult
	return &r, c.do(ctx, user, "GET", fmt.Sprintf("/v1/polls/%s/candidates?limit=%d", id, limit), nil, true, "", &r)
}

// Finalize uses one Idempotency-Key per call, so repeats after a lost reply return the first result
func (c *Client) Finalize(ctx context.Context, user int64, id string, in api.FinalizeInput) (*api.FinalizeResult, error) {
	var r api.FinalizeResult
	return &r, c.do(ctx, user, "POST", "/v1/polls/"+id+"/finalize", in, true, idemKey(), &r)
}

func (c *Client) Cancel(ctx context.Context, user int64, id string) (*api.Poll, error) {
	var p api.Poll
	return &p, c.do(ctx, user, "POST", "/v1/polls/"+id+"/cancel", nil, true, "", &p)
}

// ListOpen returns open polls (the scheduler calls it at start). organizer 0 means all
func (c *Client) ListOpen(ctx context.Context, user int64, organizer int64) ([]*api.Poll, error) {
	q := url.Values{"state": {"open"}}
	if organizer != 0 {
		q.Set("organizer_id", strconv.FormatInt(organizer, 10))
	}
	var ps []*api.Poll
	return ps, c.do(ctx, user, "GET", "/v1/polls?"+q.Encode(), nil, true, "", &ps)
}

func (c *Client) DeleteMe(ctx context.Context, user int64) error {
	return c.do(ctx, user, "DELETE", "/v1/users/me", nil, true, "", nil)
}

// SetMeta stores opaque client text next to a poll, the organizer only. A repeat states the same text, so it is safe
func (c *Client) SetMeta(ctx context.Context, user int64, id, meta string) (*api.Poll, error) {
	var p api.Poll
	return &p, c.do(ctx, user, "PUT", "/v1/polls/"+id+"/meta", api.MetaInput{Meta: meta}, true, "", &p)
}

// Settings returns the opaque client text of a user, empty when none is stored
func (c *Client) Settings(ctx context.Context, user int64) (string, error) {
	var s api.Settings
	err := c.do(ctx, user, "GET", "/v1/users/me/settings", nil, true, "", &s)
	return s.Value, err
}

// PutSettings stores the opaque client text of a user, an empty value removes it
func (c *Client) PutSettings(ctx context.Context, user int64, value string) error {
	return c.do(ctx, user, "PUT", "/v1/users/me/settings", api.Settings{Value: value}, true, "", nil)
}
