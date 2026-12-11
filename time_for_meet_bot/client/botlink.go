package client

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/ever-guild/time_for_meet_bot/wire"
)

// BotTransport talks to the service bot through Telegram messages (bot-to-bot)
type BotTransport struct {
	// Send posts a text message to the service bot
	Send    func(ctx context.Context, text string) error
	PeerID  int64 // Telegram id of the service bot: the only sender whose replies are accepted
	Timeout time.Duration

	asm      *wire.Assembler
	throttle *wire.Throttle
	mu       sync.Mutex
	waiting  map[string]chan wire.Response
}

func NewBotTransport(peer int64, send func(ctx context.Context, text string) error) *BotTransport {
	return &BotTransport{Send: send, PeerID: peer, Timeout: 20 * time.Second, asm: wire.NewAssembler(),
		throttle: &wire.Throttle{Gap: 300 * time.Millisecond}, waiting: map[string]chan wire.Response{}}
}

// SetGap sets the pause between outgoing messages, the default respects Telegram limits
func (b *BotTransport) SetGap(d time.Duration) { b.throttle.Gap = d }

// OnMessage feeds a Telegram message; messages from anyone but the service bot are ignored
func (b *BotTransport) OnMessage(from int64, text string) {
	if from != b.PeerID {
		return
	}
	part, ok := wire.ParsePart(text)
	if !ok || part.Prefix != wire.PrefixResp {
		return
	}
	payload, done := b.asm.Add(part)
	if !done {
		return
	}
	var r wire.Response
	if json.Unmarshal(payload, &r) != nil || r.ID != part.ID {
		return
	}
	b.mu.Lock()
	ch := b.waiting[r.ID]
	b.mu.Unlock()
	if ch != nil {
		select {
		case ch <- r:
		default:
		}
	}
}

func (b *BotTransport) Do(ctx context.Context, user int64, method, path string, body []byte, idem string) (int, []byte, error) {
	id := randID(8)
	req := wire.Request{ID: id, Method: method, Path: path, User: user, Idem: idem, Body: body}
	payload, _ := json.Marshal(req)
	msgs := wire.Encode(wire.PrefixReq, id, payload)
	if len(msgs) > 4 {
		return 0, nil, errors.New("request too large for the bot link")
	}
	ch := make(chan wire.Response, 1)
	b.mu.Lock()
	b.waiting[id] = ch
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.waiting, id)
		b.mu.Unlock()
	}()
	for _, m := range msgs {
		m := m
		if err := b.throttle.Do(ctx, func() error { return b.Send(ctx, m) }); err != nil {
			return 0, nil, err
		}
	}
	select {
	case r := <-ch:
		return r.Status, r.Body, nil
	case <-time.After(b.Timeout):
		return 0, nil, errors.New("the service bot did not answer in time")
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	}
}

func randID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
