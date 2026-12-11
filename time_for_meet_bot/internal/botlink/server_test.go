package botlink

import (
	"context"
	"encoding/json"
	"github.com/ever-guild/time_for_meet_bot/api"
	"github.com/ever-guild/time_for_meet_bot/internal/httpapi"
	"github.com/ever-guild/time_for_meet_bot/internal/service"
	"github.com/ever-guild/time_for_meet_bot/internal/store/memory"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ever-guild/time_for_meet_bot/wire"
)

type link struct {
	mu   sync.Mutex
	sent []string
}

func (l *link) send(_ context.Context, _ int64, text string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sent = append(l.sent, text)
	return nil
}

func (l *link) n() int { l.mu.Lock(); defer l.mu.Unlock(); return len(l.sent) }

func botReq(id string, r wire.Request) []string {
	r.ID = id
	b, _ := json.Marshal(r)
	return wire.Encode(wire.PrefixReq, id, b)
}

func TestBotServerTrustDedupAndChunks(t *testing.T) {
	st := memory.New()
	svc := service.NewService(st)
	h := httpapi.NewServer(svc, "int", 0)
	l := &link{}
	bs := NewBotServer(h, "int", 42, l.send)
	bs.throttle.Gap = 0
	ctx := context.Background()

	create := wire.Request{Method: "POST", Path: "/v1/polls", User: 7, Idem: "idem-key-0001",
		Body: json.RawMessage(`{"title":"T","tz":"UTC","dmin":2,"dmax":2,"slots":[420000000],"organizer_name":"A"}`)}
	// a stranger is ignored: no reply, nothing created
	for _, m := range botReq("aaaaaaaa1", create) {
		bs.OnMessage(ctx, 99, 5, m)
	}
	if l.n() != 0 {
		t.Fatal("answered a foreign sender")
	}
	if ps, _ := st.ListPolls(); len(ps) != 0 {
		t.Fatal("a foreign sender created a poll")
	}
	// the peer is served; a repeat of the same request id is answered from the cache
	for _, m := range botReq("bbbbbbbb2", create) {
		bs.OnMessage(ctx, 42, 5, m)
	}
	first := l.n()
	if first == 0 {
		t.Fatal("no reply")
	}
	for _, m := range botReq("bbbbbbbb2", create) {
		bs.OnMessage(ctx, 42, 5, m)
	}
	if l.n() != 2*first {
		t.Fatalf("repeat was not re-answered: %d vs %d", l.n(), first)
	}
	if ps, _ := st.ListPolls(); len(ps) != 1 {
		t.Fatalf("a repeated request executed again: %d polls", len(ps))
	}
	// chatter and malformed messages are ignored
	before := l.n()
	bs.OnMessage(ctx, 42, 5, "hello")
	bs.OnMessage(ctx, 42, 5, wire.PrefixReq+" short 1/1 {}")
	bs.OnMessage(ctx, 42, 5, wire.PrefixReq+" cccccccc3 1/1 not json")
	if l.n() != before {
		t.Fatal("answered chatter")
	}
	// a big answer is split into parts and reassembles to valid JSON
	var slots []int64
	for i := 0; i < 168; i++ {
		slots = append(slots, 420000000+int64(i)*60)
	}
	for i := 0; i < 4; i++ {
		p, err := svc.CreatePoll(7, api.CreateInput{Title: strings.Repeat("я", 120), Agenda: strings.Repeat("ж", 600), TZ: "UTC", Dmin: 2, Dmax: 2, Slots: slots, OrganizerName: "A"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Publish(7, p.ID, "ref"); err != nil {
			t.Fatal(err)
		}
	}
	big := wire.Request{Method: "GET", Path: "/v1/polls?state=open", User: 7}
	l2 := &link{}
	bs2 := NewBotServer(h, "int", 42, l2.send)
	bs2.throttle.Gap = 0
	for _, m := range botReq("dddddddd4", big) {
		bs2.OnMessage(ctx, 42, 5, m)
	}
	if l2.n() < 2 {
		t.Fatalf("expected a multi-part reply, got %d", l2.n())
	}
	asm := wire.NewAssembler()
	var payload []byte
	for _, m := range l2.sent {
		p, ok := wire.ParsePart(m)
		if !ok {
			t.Fatal("bad part")
		}
		if b, done := asm.Add(p); done {
			payload = b
		}
	}
	var resp wire.Response
	if err := json.Unmarshal(payload, &resp); err != nil || resp.Status != 200 {
		t.Fatalf("%v %s", err, payload)
	}
	_ = time.Second
}
