package client

import (
	"context"
	"github.com/ever-guild/time_for_meet_bot/internal/httpapi"
	"github.com/ever-guild/time_for_meet_bot/internal/service"
	"github.com/ever-guild/time_for_meet_bot/internal/store/memory"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ever-guild/time_for_meet_bot/api"
)

// The client talks to the real handler (in-memory store): the contract is exercised end to end
func TestClientAgainstRealService(t *testing.T) {
	srv := httptest.NewServer(httpapi.NewServer(service.NewService(memory.New()), "sec", 0))
	defer srv.Close()
	c := NewHTTP(srv.URL, "sec")
	ctx := context.Background()
	base := int64(420000000)

	p, err := c.CreatePoll(ctx, 1, api.CreateInput{Title: "T", TZ: "UTC", Dmin: 4, Dmax: 4, Slots: []int64{base, base + 60}, OrganizerName: "Ann"})
	if err != nil || p.State != "draft" {
		t.Fatalf("%v %+v", err, p)
	}
	if _, err := c.Publish(ctx, 1, p.ID, "chat:1/msg:5"); err != nil {
		t.Fatal(err)
	}
	yes := "yes"
	if _, err := c.Patch(ctx, 2, p.ID, api.PatchInput{Name: "Bob", Set: []api.Mark{{Start: base, Mark: &yes}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Patch(ctx, 2, p.ID, api.PatchInput{Name: "Bob", Set: []api.Mark{{Start: base + 5, Mark: &yes}}}); !IsCode(err, "slot_not_offered") {
		t.Fatalf("want slot_not_offered, got %v", err)
	}
	cands, err := c.Candidates(ctx, 1, p.ID, 5)
	if err != nil || len(cands.Candidates) == 0 {
		t.Fatalf("%v %+v", err, cands)
	}
	if _, err := c.Finalize(ctx, 1, p.ID, api.FinalizeInput{Start: base, Dur: 60, ExpectRev: cands.Rev + 100}); !IsCode(err, "rev_conflict") {
		t.Fatalf("want rev_conflict, got %v", err)
	}
	fin, err := c.Finalize(ctx, 1, p.ID, api.FinalizeInput{Start: cands.Candidates[0].Start, Dur: cands.Candidates[0].Dur, ExpectRev: cands.Rev})
	if err != nil || !fin.InCandidates || fin.Poll.State != "finalized" {
		t.Fatalf("%v %+v", err, fin)
	}
	if ps, err := c.ListOpen(ctx, 1, 0); err != nil || len(ps) != 0 {
		t.Fatalf("%v %v", err, ps)
	}
	if err := c.DeleteMe(ctx, 2); err != nil {
		t.Fatal(err)
	}
}

func TestClientRetriesOnlyTransientAndSafe(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(503)
			return
		}
		w.Write([]byte(`{"responded_n":1,"rev":4}`))
	}))
	defer srv.Close()
	c := NewHTTP(srv.URL, "s")
	c.Pause = time.Millisecond
	r, err := c.Patch(context.Background(), 1, "abcdefghijk2", api.PatchInput{Name: "x"})
	if err != nil || r.Rev != 4 || calls.Load() != 3 {
		t.Fatalf("%v %+v calls=%d", err, r, calls.Load())
	}
	// 4xx is final: no retry
	calls.Store(0)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(404)
		w.Write([]byte(`{"code":"not_found","message":"x"}`))
	}))
	defer srv2.Close()
	c2 := NewHTTP(srv2.URL, "s")
	_, err = c2.GetPoll(context.Background(), 1, "abcdefghijk2")
	if !IsCode(err, "not_found") || calls.Load() != 1 {
		t.Fatalf("%v calls=%d", err, calls.Load())
	}
}

// Meta and settings are opaque to the service: stored as is, organizer only, no revision change
func TestClientMetaAndSettings(t *testing.T) {
	srv := httptest.NewServer(httpapi.NewServer(service.NewService(memory.New()), "sec", 0))
	defer srv.Close()
	c := NewHTTP(srv.URL, "sec")
	ctx := context.Background()
	base := int64(420000000)
	p, err := c.CreatePoll(ctx, 1, api.CreateInput{Title: "T", TZ: "UTC", Dmin: 4, Dmax: 4, Slots: []int64{base, base + 60}, OrganizerName: "Ann"})
	if err != nil {
		t.Fatal(err)
	}
	p, err = c.Publish(ctx, 1, p.ID, "chat:1/msg:5")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetMeta(ctx, 2, p.ID, "x"); !IsCode(err, "not_organizer") {
		t.Fatalf("want not_organizer, got %v", err)
	}
	if _, err := c.SetMeta(ctx, 1, p.ID, string(make([]byte, api.MaxMeta+1))); !IsCode(err, "bad_request") {
		t.Fatalf("want bad_request, got %v", err)
	}
	q, err := c.SetMeta(ctx, 1, p.ID, `{"k":1}`)
	if err != nil || q.Meta != `{"k":1}` || q.Rev != p.Rev {
		t.Fatalf("%v %+v", err, q)
	}
	ps, err := c.ListOpen(ctx, 1, 0)
	if err != nil || len(ps) != 1 || ps[0].Meta != `{"k":1}` {
		t.Fatalf("%v %+v", err, ps)
	}
	if v, err := c.Settings(ctx, 1); err != nil || v != "" {
		t.Fatalf("%v %q", err, v)
	}
	if err := c.PutSettings(ctx, 1, "tz=Europe/Kyiv"); err != nil {
		t.Fatal(err)
	}
	if v, _ := c.Settings(ctx, 1); v != "tz=Europe/Kyiv" {
		t.Fatalf("%q", v)
	}
	if v, _ := c.Settings(ctx, 2); v != "" {
		t.Fatalf("settings leak between users: %q", v)
	}
	if err := c.DeleteMe(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := c.Settings(ctx, 1); v != "" {
		t.Fatalf("settings survive user deletion: %q", v)
	}
}
