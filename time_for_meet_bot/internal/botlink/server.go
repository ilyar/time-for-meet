package botlink

import (
	"container/list"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/ever-guild/time_for_meet_bot/wire"
)

// BotServer serves the API over the bot-to-bot link: Telegram messages from the one trusted peer bot
// carry requests, replies go back to the chat they came from. Trust rests on the sender's Telegram id
type BotServer struct {
	Handler http.Handler // the HTTP API of the service
	Secret  string       // the internal bearer token of Handler
	PeerID  int64        // the only Telegram id whose requests are served
	Send    func(ctx context.Context, chatID int64, text string) error
	// MinGap is the pause between outgoing messages (Telegram allows about one per second per chat)
	MinGap time.Duration

	asm      *wire.Assembler
	throttle *wire.Throttle
	mu       sync.Mutex
	cache    map[string][]string // request id -> reply messages, so a repeated request is answered, not executed
	order    *list.List
	rate     map[int64][]time.Time
	Now      func() time.Time
}

func NewBotServer(h http.Handler, secret string, peer int64, send func(ctx context.Context, chatID int64, text string) error) *BotServer {
	return &BotServer{Handler: h, Secret: secret, PeerID: peer, Send: send, MinGap: 300 * time.Millisecond,
		asm: wire.NewAssembler(), throttle: &wire.Throttle{Gap: 300 * time.Millisecond}, cache: map[string][]string{},
		order: list.New(), rate: map[int64][]time.Time{}, Now: time.Now}
}

const (
	cacheSize    = 512
	maxPerMinute = 240 // requests accepted from the peer per minute: a guard against a runaway loop
)

// OnMessage handles one incoming Telegram text message
func (s *BotServer) OnMessage(ctx context.Context, from, chat int64, text string) {
	if from != s.PeerID || !strings.HasPrefix(text, wire.PrefixReq+" ") {
		return // foreign senders and chatter are ignored silently: no reply, so no loops
	}
	part, ok := wire.ParsePart(text)
	if !ok || part.Prefix != wire.PrefixReq {
		return
	}
	payload, done := s.asm.Add(part)
	if !done {
		return
	}
	var req wire.Request
	if err := json.Unmarshal(payload, &req); err != nil || req.ID != part.ID || req.Path == "" {
		slog.Warn("bad request payload", "id", part.ID)
		return
	}
	if !s.admit() {
		slog.Warn("peer exceeds the request rate limit", "id", req.ID)
		s.reply(ctx, chat, req.ID, &wire.Response{ID: req.ID, Status: 429, Body: mustJSON(apiErr(429, "rate_limited", "slow down"))})
		return
	}
	s.mu.Lock()
	msgs, seen := s.cache[req.ID]
	s.mu.Unlock()
	if !seen {
		msgs = wire.Encode(wire.PrefixResp, req.ID, mustJSON(s.execute(req)))
		s.mu.Lock()
		s.cache[req.ID] = msgs
		s.order.PushBack(req.ID)
		for s.order.Len() > cacheSize {
			old := s.order.Remove(s.order.Front()).(string)
			delete(s.cache, old)
		}
		s.mu.Unlock()
	}
	s.sendAll(ctx, chat, msgs)
}

func (s *BotServer) admit() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	w := s.rate[s.PeerID][:0]
	for _, t := range s.rate[s.PeerID] {
		if now.Sub(t) < time.Minute {
			w = append(w, t)
		}
	}
	if len(w) >= maxPerMinute {
		s.rate[s.PeerID] = w
		return false
	}
	s.rate[s.PeerID] = append(w, now)
	return true
}

func (s *BotServer) execute(req wire.Request) *wire.Response {
	r := httptest.NewRequest(req.Method, req.Path, strings.NewReader(string(req.Body)))
	r.Header.Set("Authorization", "Bearer "+s.Secret)
	r.Header.Set("X-Acting-User", itoa(req.User))
	if req.Idem != "" {
		r.Header.Set("Idempotency-Key", req.Idem)
	}
	w := httptest.NewRecorder()
	s.Handler.ServeHTTP(w, r)
	slog.Info("bot request", "method", req.Method, "path", req.Path, "user", req.User, "status", w.Code)
	return &wire.Response{ID: req.ID, Status: w.Code, Body: json.RawMessage(w.Body.Bytes())}
}

func (s *BotServer) reply(ctx context.Context, chat int64, id string, r *wire.Response) {
	s.sendAll(ctx, chat, wire.Encode(wire.PrefixResp, id, mustJSON(r)))
}

func (s *BotServer) sendAll(ctx context.Context, chat int64, msgs []string) {
	for _, m := range msgs {
		m := m
		if err := s.throttle.Do(ctx, func() error { return s.Send(ctx, chat, m) }); err != nil {
			slog.Warn("send reply", "err", err)
			return
		}
	}
}
