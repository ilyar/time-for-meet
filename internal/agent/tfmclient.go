package agent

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

	"github.com/ilyar/time-for-meet/internal/tfm"
)

// Transport carries one API call to tfm and returns the HTTP-like status and body.
type Transport interface {
	Do(ctx context.Context, user int64, method, path string, body []byte, idem string) (status int, resp []byte, err error)
}

// TFM is a client of the tfm API over a Transport (the bot-to-bot link in production, HTTP in tests).
type TFM struct {
	T Transport
	// Retries is the number of repeats for calls that are safe to repeat (default 2).
	Retries int
	Pause   time.Duration
}

// NewTFM creates a client over HTTP; used in tests and for local runs.
func NewTFM(base, secret string) *TFM {
	return NewTFMOver(&HTTPTransport{Base: base, Secret: secret, HTTP: &http.Client{Timeout: 5 * time.Second}})
}

func NewTFMOver(t Transport) *TFM { return &TFM{T: t, Retries: 2, Pause: 200 * time.Millisecond} }

// HTTPTransport calls the tfm HTTP API.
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

// do sends a request. Network errors, 5xx and 429 are repeated only when safe is true.
func (c *TFM) do(ctx context.Context, user int64, method, path string, body any, safe bool, idem string, out any) error {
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
		var e tfm.Error
		if json.Unmarshal(raw, &e) != nil || e.Code == "" {
			e = tfm.Error{Code: "internal", Message: string(raw)}
		}
		e.Status = status
		last = &e
		if status < 500 && status != 429 {
			return last
		}
	}
	return last
}

// IsCode reports whether err is an API error with the given code.
func IsCode(err error, code string) bool {
	e, ok := err.(*tfm.Error)
	return ok && e.Code == code
}

// CreatePoll creates a draft; a retry with the same key is safe, so the key is generated once per call.
func (c *TFM) CreatePoll(ctx context.Context, user int64, in tfm.CreateInput) (*tfm.Poll, error) {
	var p tfm.Poll
	return &p, c.do(ctx, user, "POST", "/v1/polls", in, true, idemKey(), &p)
}

func (c *TFM) Publish(ctx context.Context, user int64, id, ref string) (*tfm.Poll, error) {
	var p tfm.Poll
	return &p, c.do(ctx, user, "POST", "/v1/polls/"+id+"/publish", map[string]string{"ref": ref}, true, "", &p)
}

func (c *TFM) GetPoll(ctx context.Context, user int64, id string) (*tfm.PollView, error) {
	var v tfm.PollView
	return &v, c.do(ctx, user, "GET", "/v1/polls/"+id, nil, true, "", &v)
}

// Patch sets marks: PATCH states the final mark of a slot, so a repeat is safe.
func (c *TFM) Patch(ctx context.Context, user int64, id string, in tfm.PatchInput) (*tfm.PatchResult, error) {
	var r tfm.PatchResult
	return &r, c.do(ctx, user, "PATCH", "/v1/polls/"+id+"/responses/me", in, true, "", &r)
}

func (c *TFM) DeleteResponse(ctx context.Context, user int64, id string) error {
	return c.do(ctx, user, "DELETE", "/v1/polls/"+id+"/responses/me", nil, true, "", nil)
}

func (c *TFM) Summary(ctx context.Context, user int64, id string) (*tfm.Summary, error) {
	var s tfm.Summary
	return &s, c.do(ctx, user, "GET", "/v1/polls/"+id+"/summary", nil, true, "", &s)
}

func (c *TFM) Candidates(ctx context.Context, user int64, id string, limit int) (*tfm.CandidatesResult, error) {
	var r tfm.CandidatesResult
	return &r, c.do(ctx, user, "GET", fmt.Sprintf("/v1/polls/%s/candidates?limit=%d", id, limit), nil, true, "", &r)
}

// Finalize uses one Idempotency-Key per call, so repeats after a lost reply return the first result.
func (c *TFM) Finalize(ctx context.Context, user int64, id string, in tfm.FinalizeInput) (*tfm.FinalizeResult, error) {
	var r tfm.FinalizeResult
	return &r, c.do(ctx, user, "POST", "/v1/polls/"+id+"/finalize", in, true, idemKey(), &r)
}

func (c *TFM) Cancel(ctx context.Context, user int64, id string) (*tfm.Poll, error) {
	var p tfm.Poll
	return &p, c.do(ctx, user, "POST", "/v1/polls/"+id+"/cancel", nil, true, "", &p)
}

// ListOpen returns open polls (the scheduler calls it at start). organizer 0 means all.
func (c *TFM) ListOpen(ctx context.Context, user int64, organizer int64) ([]*tfm.Poll, error) {
	q := url.Values{"state": {"open"}}
	if organizer != 0 {
		q.Set("organizer_id", strconv.FormatInt(organizer, 10))
	}
	var ps []*tfm.Poll
	return ps, c.do(ctx, user, "GET", "/v1/polls?"+q.Encode(), nil, true, "", &ps)
}

func (c *TFM) DeleteMe(ctx context.Context, user int64) error {
	return c.do(ctx, user, "DELETE", "/v1/users/me", nil, true, "", nil)
}
