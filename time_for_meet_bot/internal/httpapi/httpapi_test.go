package httpapi

import (
	"bytes"
	"encoding/json"
	"github.com/ever-guild/time_for_meet_bot/internal/service"
	"github.com/ever-guild/time_for_meet_bot/internal/store/memory"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

const base = int64(420000000) // minutes, multiple of 15 and 60

// storeFactory is replaced under the reindexer build tag, so the same contract tests run on both stores
var storeFactory = func(t *testing.T) service.Store { return memory.New() }

type env struct {
	t     *testing.T
	srv   *Server
	svc   *service.Service
	store service.Store
	now   time.Time
}

func newEnv(t *testing.T) *env {
	e := &env{t: t, now: time.Unix(1_800_000_000, 0)}
	e.store = storeFactory(t)
	e.svc = service.NewService(e.store)
	e.svc.Now = func() time.Time { return e.now }
	e.srv = NewServer(e.svc, "s3cret", 0)
	return e
}

type res struct {
	Status int
	Body   map[string]any
	Raw    []byte
}

func (e *env) do(method, path string, user int64, body any, hdr ...string) res {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Authorization", "Bearer s3cret")
	if user != 0 {
		req.Header.Set("X-Acting-User", itoa(user))
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	e.srv.ServeHTTP(w, req)
	out := res{Status: w.Code, Raw: w.Body.Bytes()}
	_ = json.Unmarshal(w.Body.Bytes(), &out.Body)
	return out
}

func (e *env) expect(r res, status int, code string) {
	e.t.Helper()
	if r.Status != status || (code != "" && r.Body["code"] != code) {
		e.t.Fatalf("got %d %s, want %d %s", r.Status, r.Raw, status, code)
	}
}

func slots(n int) []int64 {
	var s []int64
	for i := 0; i < n; i++ {
		s = append(s, base+int64(i)*60)
	}
	return s
}

func createBody() map[string]any {
	return map[string]any{"title": "Sync", "tz": "Europe/Berlin", "dmin": 4, "dmax": 8, "slots": slots(4), "organizer_name": "Alice"}
}

var keyN int

func key() string { keyN++; return "key-" + itoa(int64(keyN)) + "-xxxxxx" }

// open creates and publishes a poll organised by user 1
func (e *env) open(mod func(map[string]any)) string {
	b := createBody()
	if mod != nil {
		mod(b)
	}
	r := e.do("POST", "/v1/polls", 1, b, "Idempotency-Key", key())
	e.expect(r, 201, "")
	id := r.Body["id"].(string)
	e.expect(e.do("POST", "/v1/polls/"+id+"/publish", 1, map[string]any{"ref": "chat:1/msg:2"}), 200, "")
	return id
}

func (e *env) mark(id string, user int64, name string, set ...any) res {
	return e.do("PATCH", "/v1/polls/"+id+"/responses/me", user, map[string]any{"name": name, "set": set})
}

func m(start int64, mark any) map[string]any { return map[string]any{"start": start, "mark": mark} }

func TestAuth(t *testing.T) {
	e := newEnv(t)
	req := httptest.NewRequest("GET", "/v1/polls/x", nil)
	w := httptest.NewRecorder()
	e.srv.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatalf("no token: %d", w.Code)
	}
	e.expect(e.do("GET", "/v1/polls/abcdefghijkl", 0, nil), 400, "bad_request")
	e.expect(e.do("GET", "/v1/polls/abcdefghijkl", 5, nil), 404, "not_found")
	if r := e.do("GET", "/healthz", 0, nil); r.Status != 200 {
		t.Fatalf("healthz %d", r.Status)
	}
}

func TestCreateValidation(t *testing.T) {
	e := newEnv(t)
	cases := []struct {
		name   string
		mod    func(map[string]any)
		status int
		code   string
	}{
		{"bad tz", func(b map[string]any) { b["tz"] = "Mars/Base" }, 422, "bad_tz"},
		{"bad step", func(b map[string]any) { b["slot_step"] = 45 }, 422, "bad_step"},
		{"bad align", func(b map[string]any) { b["align"] = 20 }, 422, "bad_step"},
		{"slot not multiple of 15", func(b map[string]any) { b["slots"] = []int64{base + 7} }, 422, "bad_step"},
		{"dmin > dmax", func(b map[string]any) { b["dmin"] = 9 }, 422, "bad_duration"},
		{"over 8 hours", func(b map[string]any) { b["dmax"] = 33 }, 422, "bad_duration"},
		{"169 slots", func(b map[string]any) { b["slots"] = slots(169) }, 422, "limit_exceeded"},
		{"empty title", func(b map[string]any) { b["title"] = " " }, 400, "bad_request"},
		{"unknown field", func(b map[string]any) { b["bogus"] = 1 }, 400, "bad_request"},
		{"bad reveal", func(b map[string]any) { b["reveal"] = "x" }, 400, "bad_request"},
		{"168 slots ok", func(b map[string]any) { b["slots"] = slots(168) }, 201, ""},
	}
	for _, c := range cases {
		b := createBody()
		c.mod(b)
		e.expect(e.do("POST", "/v1/polls", 1, b, "Idempotency-Key", key()), c.status, c.code)
	}
	e.expect(e.do("POST", "/v1/polls", 1, createBody()), 400, "bad_request") // no Idempotency-Key
}

func TestIdempotentCreateAndFinalize(t *testing.T) {
	e := newEnv(t)
	k := key()
	a := e.do("POST", "/v1/polls", 1, createBody(), "Idempotency-Key", k)
	b := e.do("POST", "/v1/polls", 1, createBody(), "Idempotency-Key", k)
	e.expect(a, 201, "")
	if a.Body["id"] != b.Body["id"] {
		t.Fatalf("a retry created another poll")
	}
	other := createBody()
	other["title"] = "Other"
	e.expect(e.do("POST", "/v1/polls", 1, other, "Idempotency-Key", k), 422, "bad_request")
	if len(mustList(e.store)) != 1 {
		t.Fatal("expected exactly one poll")
	}
}

func mustList(s service.Store) []*service.Poll { p, _ := s.ListPolls(); return p }

func TestDraftHiddenAndPublish(t *testing.T) {
	e := newEnv(t)
	r := e.do("POST", "/v1/polls", 1, createBody(), "Idempotency-Key", key())
	id := r.Body["id"].(string)
	e.expect(e.do("GET", "/v1/polls/"+id, 2, nil), 404, "not_found")
	e.expect(e.mark(id, 1, "Alice"), 409, "state_conflict")
	e.expect(e.do("POST", "/v1/polls/"+id+"/publish", 2, map[string]any{"ref": "x"}), 404, "")
	e.expect(e.do("POST", "/v1/polls/"+id+"/publish", 1, map[string]any{"ref": "r1"}), 200, "")
	e.expect(e.do("POST", "/v1/polls/"+id+"/publish", 1, map[string]any{"ref": "r1"}), 200, "")
	e.expect(e.do("POST", "/v1/polls/"+id+"/publish", 1, map[string]any{"ref": "r2"}), 409, "state_conflict")
	e.expect(e.do("GET", "/v1/polls/"+id, 2, nil), 200, "")
}

func TestResponsesAndCandidates(t *testing.T) {
	e := newEnv(t)
	id := e.open(nil)
	// Alice: yes 0,1 ; Bob: yes 1,2 ; Carol: can't attend (empty set)
	e.expect(e.mark(id, 1, "Alice", m(base, "yes"), m(base+60, "yes")), 200, "")
	e.expect(e.mark(id, 2, "Bob", m(base+60, "yes"), m(base+120, "maybe")), 200, "")
	r := e.mark(id, 3, "Carol")
	e.expect(r, 200, "")
	if r.Body["responded_n"] != float64(3) {
		t.Fatalf("responded_n %v", r.Body["responded_n"])
	}
	e.expect(e.mark(id, 2, "Bob", m(base+30, "yes")), 422, "slot_not_offered")
	e.expect(e.mark(id, 2, "Bob", m(base, "bogus")), 400, "bad_request")

	c := e.do("GET", "/v1/polls/"+id+"/candidates?limit=3", 1, nil)
	e.expect(c, 200, "")
	cs := c.Body["candidates"].([]any)
	if len(cs) == 0 {
		t.Fatal("no candidates")
	}
	top := cs[0].(map[string]any)
	if top["yes_n"] != float64(2) || top["start"] != float64(base+60) {
		t.Fatalf("top candidate %v", top)
	}
	if cant := top["cant"].([]any); len(cant) != 1 || cant[0] != "Carol" {
		t.Fatalf("cant %v", top["cant"])
	}
	// reveal=organizer: participants may not see candidates
	e.expect(e.do("GET", "/v1/polls/"+id+"/candidates", 2, nil), 403, "forbidden")
	s := e.do("GET", "/v1/polls/"+id+"/summary", 2, nil)
	if s.Body["names"] != nil || s.Body["responded_n"] != float64(3) {
		t.Fatalf("participant summary %v", s.Body)
	}
	if o := e.do("GET", "/v1/polls/"+id+"/summary", 1, nil); len(o.Body["names"].([]any)) != 3 {
		t.Fatalf("organizer summary %v", o.Body)
	}
	// own response is readable
	v := e.do("GET", "/v1/polls/"+id, 2, nil)
	mr := v.Body["my_response"].(map[string]any)
	if len(mr["marks"].([]any)) != 2 || v.Body["role"] != "participant" {
		t.Fatalf("view %v", v.Body)
	}
	// null removes a mark
	e.expect(e.mark(id, 2, "Bob", m(base+120, nil)), 200, "")
	v = e.do("GET", "/v1/polls/"+id, 2, nil)
	if len(v.Body["my_response"].(map[string]any)["marks"].([]any)) != 1 {
		t.Fatalf("mark was not removed: %v", v.Body)
	}
	// delete response
	e.expect(e.do("DELETE", "/v1/polls/"+id+"/responses/me", 2, nil), 204, "")
	e.expect(e.do("DELETE", "/v1/polls/"+id+"/responses/me", 2, nil), 404, "not_found")
}

func TestRevealModes(t *testing.T) {
	e := newEnv(t)
	id := e.open(func(b map[string]any) { b["reveal"] = "after_vote" })
	e.expect(e.do("GET", "/v1/polls/"+id+"/candidates", 2, nil), 403, "forbidden")
	e.expect(e.mark(id, 2, "Bob", m(base, "yes")), 200, "")
	c := e.do("GET", "/v1/polls/"+id+"/candidates", 2, nil)
	e.expect(c, 200, "")
	if top := c.Body["candidates"].([]any)[0].(map[string]any); top["yes"] != nil {
		t.Fatalf("names leaked: %v", top)
	}
	id = e.open(func(b map[string]any) { b["reveal"] = "open" })
	e.expect(e.mark(id, 2, "Bob", m(base, "yes")), 200, "")
	c = e.do("GET", "/v1/polls/"+id+"/candidates", 3, nil)
	e.expect(c, 200, "")
	if top := c.Body["candidates"].([]any)[0].(map[string]any); top["yes"] == nil {
		t.Fatalf("names missing in open mode: %v", top)
	}
}

func TestFinalize(t *testing.T) {
	e := newEnv(t)
	id := e.open(nil)
	e.expect(e.mark(id, 2, "Bob", m(base, "yes"), m(base+60, "yes")), 200, "")
	poll := e.do("GET", "/v1/polls/"+id, 1, nil)
	rev := poll.Body["rev"]
	fin := func(user int64, start, dur int64, rev any) res {
		return e.do("POST", "/v1/polls/"+id+"/finalize", user, map[string]any{"start": start, "dur": dur, "expect_rev": rev}, "Idempotency-Key", key())
	}
	e.expect(fin(2, base, 120, rev), 403, "not_organizer")
	e.expect(fin(1, base, 120, float64(1)), 409, "rev_conflict")
	e.expect(fin(1, base+7, 120, rev), 422, "bad_step")
	e.expect(fin(1, base, 600, rev), 422, "bad_duration")
	e.expect(fin(1, base+300, 60, rev), 422, "slot_not_offered")
	e.expect(fin(1, base+210, 60, rev), 422, "slot_not_offered") // runs past the last slot
	k := key()
	body := map[string]any{"start": base + 30, "dur": 60, "expect_rev": rev}
	a := e.do("POST", "/v1/polls/"+id+"/finalize", 1, body, "Idempotency-Key", k)
	e.expect(a, 200, "")
	if a.Body["in_candidates"] != false {
		t.Fatalf("a shifted time is not a candidate: %v", a.Body)
	}
	e.expect(e.do("POST", "/v1/polls/"+id+"/finalize", 1, body, "Idempotency-Key", k), 200, "") // retry
	e.expect(fin(1, base, 120, rev), 410, "poll_closed")
	e.expect(e.mark(id, 3, "Cy"), 410, "poll_closed")
	e.expect(e.do("POST", "/v1/polls/"+id+"/cancel", 1, nil), 409, "state_conflict")
}

func TestDeadline(t *testing.T) {
	e := newEnv(t)
	id := e.open(func(b map[string]any) { b["deadline"] = e.now.Add(time.Hour).Unix() })
	e.expect(e.mark(id, 2, "Bob", m(base, "yes")), 200, "")
	e.now = e.now.Add(2 * time.Hour)
	r := e.mark(id, 2, "Bob", m(base, "maybe"))
	e.expect(r, 410, "poll_closed")
	if r.Body["details"].(map[string]any)["reason"] != "deadline_passed" {
		t.Fatalf("details %v", r.Body)
	}
	rev := e.do("GET", "/v1/polls/"+id, 1, nil).Body["rev"]
	e.expect(e.do("POST", "/v1/polls/"+id+"/finalize", 1, map[string]any{"start": base, "dur": 60, "expect_rev": rev}, "Idempotency-Key", key()), 200, "")
}

func TestCancelAndListAndDeleteUser(t *testing.T) {
	e := newEnv(t)
	a, b := e.open(nil), e.open(nil)
	e.expect(e.do("POST", "/v1/polls/"+a+"/cancel", 2, nil), 403, "not_organizer")
	e.expect(e.do("POST", "/v1/polls/"+a+"/cancel", 1, nil), 200, "")
	e.expect(e.do("POST", "/v1/polls/"+a+"/cancel", 1, nil), 200, "")
	l := e.do("GET", "/v1/polls?state=open&organizer_id=1", 1, nil)
	var list []map[string]any
	_ = json.Unmarshal(l.Raw, &list)
	if len(list) != 1 || list[0]["id"] != b {
		t.Fatalf("list %s", l.Raw)
	}
	e.expect(e.mark(b, 2, "Bob", m(base, "yes")), 200, "")
	e.expect(e.do("DELETE", "/v1/users/me", 2, nil), 204, "")
	if n := e.do("GET", "/v1/polls/"+b, 1, nil).Body["responded_n"]; n != float64(0) {
		t.Fatalf("responses survive user deletion: %v", n)
	}
	e.expect(e.do("DELETE", "/v1/users/me", 1, nil), 204, "")
	e.expect(e.do("GET", "/v1/polls/"+b, 1, nil), 404, "not_found")
}

func TestParticipantLimit(t *testing.T) {
	e := newEnv(t)
	id := e.open(nil)
	for u := int64(10); u < 10+64; u++ {
		e.expect(e.mark(id, u, "u"), 200, "")
	}
	e.expect(e.mark(id, 99, "late"), 422, "limit_exceeded")
	e.expect(e.mark(id, 10, "u", m(base, "yes")), 200, "") // existing participant may still change
}

func TestPurge(t *testing.T) {
	e := newEnv(t)
	draft := e.do("POST", "/v1/polls", 1, createBody(), "Idempotency-Key", key()).Body["id"].(string)
	open := e.open(nil)
	done := e.open(nil)
	e.expect(e.do("POST", "/v1/polls/"+done+"/cancel", 1, nil), 200, "")
	e.now = e.now.Add(2 * time.Hour)
	if err := e.svc.Purge(); err != nil {
		t.Fatal(err)
	}
	if p, _ := e.store.GetPoll(draft); p != nil {
		t.Fatal("stale draft survived")
	}
	e.now = e.now.Add(31 * 24 * time.Hour)
	_ = e.svc.Purge()
	if p, _ := e.store.GetPoll(done); p != nil {
		t.Fatal("old cancelled poll survived")
	}
	if p, _ := e.store.GetPoll(open); p == nil {
		t.Fatal("an open poll must not be purged")
	}
}

func TestConcurrentPatchesSameUser(t *testing.T) {
	e := newEnv(t)
	id := e.open(nil)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			e.mark(id, 2, "Bob", m(base+int64(i%4)*60, "yes"))
		}(i)
	}
	wg.Wait()
	v := e.do("GET", "/v1/polls/"+id, 2, nil)
	if n := len(v.Body["my_response"].(map[string]any)["marks"].([]any)); n != 4 {
		t.Fatalf("lost updates: %d marks", n)
	}
}

func TestRateLimit(t *testing.T) {
	e := newEnv(t)
	e.srv = NewServer(e.svc, "s3cret", 2) // burst 4
	got429 := false
	for i := 0; i < 10; i++ {
		if e.do("GET", "/v1/polls/abcdefghijkl", 5, nil).Status == http.StatusTooManyRequests {
			got429 = true
		}
	}
	if !got429 {
		t.Fatal("expected 429")
	}
}
