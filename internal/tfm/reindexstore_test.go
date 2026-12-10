//go:build reindexer

package tfm

import (
	"path/filepath"
	"testing"
	"time"
)

func openTmp(t *testing.T, dir string) *ReindexStore {
	s, err := OpenReindex("builtin://" + dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func init() {
	storeFactory = func(t *testing.T) Store {
		s := openTmp(t, filepath.Join(t.TempDir(), "db"))
		t.Cleanup(func() { s.Close() })
		return s
	}
}

// The service scenario survives a process restart (close and reopen of the database).
func TestReindexRestartKeepsData(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "db")
	now := time.Unix(1_800_000_000, 0)
	s := openTmp(t, dir)
	svc := NewService(s)
	svc.Now = func() time.Time { return now }
	p, err := svc.CreatePoll(1, CreateInput{Title: "Sync", TZ: "Europe/Berlin", Dmin: 4, Dmax: 8, Slots: slots(3), OrganizerName: "Alice", Deadline: now.Unix() + 3600})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Publish(1, p.ID, "ref"); err != nil {
		t.Fatal(err)
	}
	yes := "yes"
	if _, err := svc.PatchResponse(2, p.ID, PatchInput{Name: "Bob", Set: []Mark{{base, &yes}, {base + 60, &yes}}}); err != nil {
		t.Fatal(err)
	}
	v, _ := svc.GetPoll(1, p.ID)
	rev := v.Rev
	if _, err := svc.Finalize(1, p.ID, FinalizeInput{Start: base, Dur: 120, ExpectRev: rev}); err != nil {
		t.Fatal(err)
	}
	_ = svc.store.PutIdem(&Idem{Key: "k", RequestHash: "h", Status: 201, Body: []byte(`{"a":1}`), ExpiresAt: now.Unix() + 100})
	s.Close()

	s2 := openTmp(t, dir)
	defer s2.Close()
	svc2 := NewService(s2)
	svc2.Now = func() time.Time { return now }
	v2, err := svc2.GetPoll(2, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v2.State != StateFinalized || v2.Final == nil || v2.Final.Dur != 120 || v2.Rev != rev+1 || v2.Ref != "ref" ||
		v2.Deadline != now.Unix()+3600 || v2.RespondedN != 1 || len(v2.MyResponse.Marks) != 2 || len(v2.Slots) != 3 {
		t.Fatalf("data lost after restart: %+v my=%+v", v2.Poll, v2.MyResponse)
	}
	if i, _ := s2.GetIdem("k"); i == nil || string(i.Body) != `{"a":1}` {
		t.Fatalf("idempotency record lost: %+v", i)
	}
	list, _ := svc2.ListPolls(StateFinalized, 1)
	if len(list) != 1 {
		t.Fatalf("list %d", len(list))
	}
	_ = s2.DeleteExpiredIdem(now.Unix() + 1000)
	if i, _ := s2.GetIdem("k"); i != nil {
		t.Fatal("expired idempotency record was not deleted")
	}
	if err := svc2.DeleteUser(1); err != nil {
		t.Fatal(err)
	}
	if p2, _ := s2.GetPoll(p.ID); p2 != nil {
		t.Fatal("poll survived DeleteUser")
	}
	if rs, _ := s2.ListUserResponses(2); len(rs) != 0 {
		t.Fatal("responses survived poll deletion")
	}
}
