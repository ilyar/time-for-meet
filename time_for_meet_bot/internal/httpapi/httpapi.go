package httpapi

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/ever-guild/time_for_meet_bot/api"
	"github.com/ever-guild/time_for_meet_bot/internal/service"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxBody = 64 << 10

// Server is the HTTP layer of the service
type Server struct {
	svc    *service.Service
	secret []byte
	mux    *http.ServeMux
	limit  *limiter
}

// NewServer builds the handler. rate is requests per second per acting user (burst 2*rate)
func NewServer(svc *service.Service, secret string, rate float64) *Server {
	s := &Server{svc: svc, secret: []byte(secret), mux: http.NewServeMux(), limit: newLimiter(rate, svc.Now)}
	s.route("GET /healthz", false, func(w http.ResponseWriter, r *http.Request, _ int64) {
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})
	s.route("POST /v1/polls", true, s.createPoll)
	s.route("GET /v1/polls", true, s.listPolls)
	s.route("GET /v1/polls/{id}", true, func(w http.ResponseWriter, r *http.Request, u int64) {
		v, err := s.svc.GetPoll(u, r.PathValue("id"))
		reply(w, 200, v, err)
	})
	s.route("POST /v1/polls/{id}/publish", true, func(w http.ResponseWriter, r *http.Request, u int64) {
		var in struct {
			Ref string `json:"ref"`
		}
		if !decode(w, r, &in) {
			return
		}
		p, err := s.svc.Publish(u, r.PathValue("id"), in.Ref)
		reply(w, 200, p, err)
	})
	s.route("PATCH /v1/polls/{id}/responses/me", true, func(w http.ResponseWriter, r *http.Request, u int64) {
		var in service.PatchInput
		if !decode(w, r, &in) {
			return
		}
		res, err := s.svc.PatchResponse(u, r.PathValue("id"), in)
		reply(w, 200, res, err)
	})
	s.route("DELETE /v1/polls/{id}/responses/me", true, func(w http.ResponseWriter, r *http.Request, u int64) {
		if err := s.svc.DeleteResponse(u, r.PathValue("id")); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(204)
	})
	s.route("GET /v1/polls/{id}/summary", true, func(w http.ResponseWriter, r *http.Request, u int64) {
		v, err := s.svc.Summary(u, r.PathValue("id"))
		reply(w, 200, v, err)
	})
	s.route("GET /v1/polls/{id}/candidates", true, func(w http.ResponseWriter, r *http.Request, u int64) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		v, err := s.svc.Candidates(u, r.PathValue("id"), limit)
		reply(w, 200, v, err)
	})
	s.route("POST /v1/polls/{id}/finalize", true, s.finalize)
	s.route("POST /v1/polls/{id}/cancel", true, func(w http.ResponseWriter, r *http.Request, u int64) {
		p, err := s.svc.Cancel(u, r.PathValue("id"))
		reply(w, 200, p, err)
	})
	s.route("PUT /v1/polls/{id}/meta", true, func(w http.ResponseWriter, r *http.Request, u int64) {
		var in api.MetaInput
		if !decode(w, r, &in) {
			return
		}
		p, err := s.svc.SetMeta(u, r.PathValue("id"), in.Meta)
		reply(w, 200, p, err)
	})
	s.route("GET /v1/users/me/settings", true, func(w http.ResponseWriter, r *http.Request, u int64) {
		v, err := s.svc.GetSettings(u)
		reply(w, 200, v, err)
	})
	s.route("PUT /v1/users/me/settings", true, func(w http.ResponseWriter, r *http.Request, u int64) {
		var in api.Settings
		if !decode(w, r, &in) {
			return
		}
		v, err := s.svc.PutSettings(u, in.Value)
		reply(w, 200, v, err)
	})
	s.route("DELETE /v1/users/me", true, func(w http.ResponseWriter, r *http.Request, u int64) {
		if err := s.svc.DeleteUser(u); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(204)
	})
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

type handler func(w http.ResponseWriter, r *http.Request, user int64)

func (s *Server) route(pattern string, auth bool, h handler) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		var user int64
		if auth {
			got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if len(s.secret) == 0 || subtle.ConstantTimeCompare([]byte(got), s.secret) != 1 {
				writeErr(w, apiErr(401, "unauthorized", "bad token"))
				return
			}
			u, err := strconv.ParseInt(r.Header.Get("X-Acting-User"), 10, 64)
			if err != nil || u <= 0 {
				writeErr(w, errBadRequest("X-Acting-User must be a positive Telegram id"))
				return
			}
			user = u
			if !s.limit.allow(u) {
				w.Header().Set("Retry-After", "1")
				writeErr(w, apiErr(429, "rate_limited", "slow down"))
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		}
		h(w, r, user)
	})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, errBadRequest("body too large or unreadable"))
		return false
	}
	return decodeBytes(w, body, v)
}

func decodeBytes(w http.ResponseWriter, body []byte, v any) bool {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil || dec.More() {
		writeErr(w, errBadRequest("malformed JSON body"))
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) { writeRaw(w, status, mustJSON(v)) }

func writeRaw(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeErr(w http.ResponseWriter, err error) {
	var e *api.Error
	if !errors.As(err, &e) {
		slog.Error("internal", "err", err)
		e = apiErr(500, "internal", "internal error")
	}
	writeJSON(w, e.Status, e)
}

func reply(w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, status, v)
}

// idempotent wraps a mutation that needs an Idempotency-Key
func (s *Server) idempotent(w http.ResponseWriter, r *http.Request, user int64, body []byte, fn func() (int, any, error)) {
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 64 {
		writeErr(w, errBadRequest("Idempotency-Key header (8..64 characters) is required"))
		return
	}
	h := sha256.Sum256([]byte(r.Method + " " + r.URL.Path + " " + strconv.FormatInt(user, 10) + " " + string(body)))
	secret := sha256.Sum256(s.secret)
	status, out, err := s.svc.Idempotent(hex.EncodeToString(secret[:]), key, hex.EncodeToString(h[:]), func() (int, []byte, error) {
		st, v, err := fn()
		if err != nil {
			return 0, nil, err
		}
		return st, mustJSON(v), nil
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeRaw(w, status, out)
}

func (s *Server) createPoll(w http.ResponseWriter, r *http.Request, u int64) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, errBadRequest("body too large or unreadable"))
		return
	}
	var in service.CreateInput
	if !decodeBytes(w, body, &in) {
		return
	}
	s.idempotent(w, r, u, body, func() (int, any, error) {
		p, err := s.svc.CreatePoll(u, in)
		return 201, p, err
	})
}

func (s *Server) finalize(w http.ResponseWriter, r *http.Request, u int64) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, errBadRequest("body too large or unreadable"))
		return
	}
	var in service.FinalizeInput
	if !decodeBytes(w, body, &in) {
		return
	}
	id := r.PathValue("id")
	s.idempotent(w, r, u, body, func() (int, any, error) {
		res, err := s.svc.Finalize(u, id, in)
		return 200, res, err
	})
}

func (s *Server) listPolls(w http.ResponseWriter, r *http.Request, u int64) {
	org, _ := strconv.ParseInt(r.URL.Query().Get("organizer_id"), 10, 64)
	ps, err := s.svc.ListPolls(r.URL.Query().Get("state"), org)
	reply(w, 200, ps, err)
}

type limiter struct {
	mu    sync.Mutex
	rate  float64
	burst float64
	now   func() time.Time
	b     map[int64]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newLimiter(rate float64, now func() time.Time) *limiter {
	return &limiter{rate: rate, burst: 2 * rate, now: now, b: map[int64]*bucket{}}
}

func (l *limiter) allow(user int64) bool {
	if l.rate <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.now()
	b := l.b[user]
	if b == nil {
		b = &bucket{tokens: l.burst, last: t}
		l.b[user] = b
	}
	b.tokens = min(l.burst, b.tokens+t.Sub(b.last).Seconds()*l.rate)
	b.last = t
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
