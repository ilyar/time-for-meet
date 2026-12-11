package jsonfile

import (
	"path/filepath"
	"testing"

	"github.com/EverUniver/Agent/internal/features/meet"
)

func TestStateSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := meet.OpenState(db)
	if err != nil {
		t.Fatal(err)
	}
	st.PutCard(&meet.Card{PollID: "abcdefghijk2", ChatID: -100, MessageID: 5, Title: "Sync", Notified: true})
	st.SetTZ(1, "Europe/Berlin")
	st.SetTZ(2, "Asia/Almaty")
	st.DeleteUser(2)
	st.MigrateChat(-100, -200)

	db2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st2, err := meet.OpenState(db2)
	if err != nil {
		t.Fatal(err)
	}
	if c := st2.Card("abcdefghijk2"); c == nil || c.ChatID != -200 || !c.Notified {
		t.Fatalf("card lost: %+v", c)
	}
	if st2.TZ(1) != "Europe/Berlin" || st2.TZ(2) != "" {
		t.Fatalf("users: %q %q", st2.TZ(1), st2.TZ(2))
	}
}
