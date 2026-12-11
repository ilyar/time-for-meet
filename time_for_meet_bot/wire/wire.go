// Package wire is the format of the bot-to-bot link between a client bot and the service: an HTTP-like request
// and response carried in Telegram text messages, split into parts when they do not fit in one message
package wire

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// PrefixReq and PrefixResp start every message of the link; anything else is ignored
	PrefixReq  = "TFM1Q"
	PrefixResp = "TFM1R"
	// MaxPart is the payload size of one message in runes (Telegram allows 4096)
	MaxPart = 3500
	// MaxParts bounds one request or response
	MaxParts = 40
)

// Request mirrors an HTTP call to the service API
type Request struct {
	ID     string          `json:"i"`
	Method string          `json:"m"`
	Path   string          `json:"p"`
	User   int64           `json:"u"`
	Idem   string          `json:"k,omitempty"`
	Body   json.RawMessage `json:"b,omitempty"`
}

// Response mirrors the HTTP reply
type Response struct {
	ID     string          `json:"i"`
	Status int             `json:"s"`
	Body   json.RawMessage `json:"b,omitempty"`
}

// Encode splits payload into messages "<prefix> <id> <n>/<total> <data>"
func Encode(prefix, id string, payload []byte) []string {
	rs := []rune(string(payload))
	total := (len(rs) + MaxPart - 1) / MaxPart
	if total == 0 {
		total = 1
	}
	out := make([]string, 0, total)
	for n := 1; n <= total; n++ {
		lo, hi := (n-1)*MaxPart, min(n*MaxPart, len(rs))
		out = append(out, fmt.Sprintf("%s %s %d/%d %s", prefix, id, n, total, string(rs[lo:hi])))
	}
	return out
}

// Part is one parsed message
type Part struct {
	Prefix, ID string
	N, Total   int
	Data       string
}

// ParsePart parses a message of the link; ok is false for anything else
func ParsePart(text string) (Part, bool) {
	f := strings.SplitN(text, " ", 4)
	if len(f) < 3 || (f[0] != PrefixReq && f[0] != PrefixResp) || len(f[1]) < 8 || len(f[1]) > 32 {
		return Part{}, false
	}
	a, b, found := strings.Cut(f[2], "/")
	n, e1 := strconv.Atoi(a)
	total, e2 := strconv.Atoi(b)
	if !found || e1 != nil || e2 != nil || n < 1 || total < 1 || total > MaxParts || n > total {
		return Part{}, false
	}
	p := Part{Prefix: f[0], ID: f[1], N: n, Total: total}
	if len(f) == 4 {
		p.Data = f[3]
	}
	return p, true
}

// Assembler collects the parts of messages; parts may arrive in any order and repeat
type Assembler struct {
	mu    sync.Mutex
	parts map[string]*partial
	Now   func() time.Time
	TTL   time.Duration
}

type partial struct {
	total int
	got   map[int]string
	born  time.Time
}

func NewAssembler() *Assembler {
	return &Assembler{parts: map[string]*partial{}, Now: time.Now, TTL: time.Minute}
}

// Add stores a part and returns the whole payload once all parts are in
func (a *Assembler) Add(p Part) ([]byte, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.Now()
	for k, v := range a.parts {
		if now.Sub(v.born) > a.TTL {
			delete(a.parts, k)
		}
	}
	key := p.Prefix + p.ID
	x := a.parts[key]
	if x == nil || x.total != p.Total {
		x = &partial{total: p.Total, got: map[int]string{}, born: now}
		a.parts[key] = x
	}
	x.got[p.N] = p.Data
	if len(x.got) < x.total {
		return nil, false
	}
	delete(a.parts, key)
	var sb strings.Builder
	for i := 1; i <= x.total; i++ {
		sb.WriteString(x.got[i])
	}
	return []byte(sb.String()), true
}

// APIErr is implemented by Telegram errors that carry a retry hint
type APIErr interface{ RetryAfterSeconds() int }

// Throttle serialises sends with a minimum gap and honours Telegram's retry_after
type Throttle struct {
	Gap time.Duration
	mu  sync.Mutex
}

func (t *Throttle) Do(ctx context.Context, fn func() error) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	var err error
	for try := 0; try < 4; try++ {
		if err = fn(); err == nil {
			break
		}
		ra, ok := err.(APIErr)
		if !ok || ra.RetryAfterSeconds() <= 0 {
			break
		}
		if sleep(ctx, time.Duration(ra.RetryAfterSeconds())*time.Second) != nil {
			break
		}
	}
	if t.Gap > 0 {
		_ = sleep(ctx, t.Gap)
	}
	return err
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
