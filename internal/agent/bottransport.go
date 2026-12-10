package agent

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/ilyar/time-for-meet/internal/rpc"
)

// BotTransport talks to tfm through Telegram messages (bot-to-bot).
type BotTransport struct {
	// Send posts a text message to the tfm bot.
	Send    func(ctx context.Context, text string) error
	PeerID  int64 // Telegram id of the tfm bot: the only sender whose replies are accepted
	Timeout time.Duration

	asm      *rpc.Assembler
	throttle *rpc.Throttle
	mu       sync.Mutex
	waiting  map[string]chan rpc.Response
}

func NewBotTransport(peer int64, send func(ctx context.Context, text string) error) *BotTransport {
	return &BotTransport{Send: send, PeerID: peer, Timeout: 20 * time.Second, asm: rpc.NewAssembler(),
		throttle: &rpc.Throttle{Gap: 300 * time.Millisecond}, waiting: map[string]chan rpc.Response{}}
}

// OnMessage feeds a Telegram message; messages from anyone but the tfm bot are ignored.
func (b *BotTransport) OnMessage(from int64, text string) {
	if from != b.PeerID {
		return
	}
	part, ok := rpc.ParsePart(text)
	if !ok || part.Prefix != rpc.PrefixResp {
		return
	}
	payload, done := b.asm.Add(part)
	if !done {
		return
	}
	var r rpc.Response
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
	req := rpc.Request{ID: id, Method: method, Path: path, User: user, Idem: idem, Body: body}
	payload, _ := json.Marshal(req)
	msgs := rpc.Encode(rpc.PrefixReq, id, payload)
	if len(msgs) > 4 {
		return 0, nil, errors.New("request too large for the bot link")
	}
	ch := make(chan rpc.Response, 1)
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
		return 0, nil, errors.New("tfm did not answer in time")
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	}
}
