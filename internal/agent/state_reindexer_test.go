//go:build reindexer

package agent

import (
	"path/filepath"
	"testing"
)

func TestReindexStateSurvivesRestart(t *testing.T) {
	dsn := "builtin://" + filepath.Join(t.TempDir(), "db")
	db, err := OpenReindexState(dsn)
	if err != nil {
		t.Fatal(err)
	}
	st, err := OpenState(db)
	if err != nil {
		t.Fatal(err)
	}
	st.PutCard(&Card{PollID: "abcdefghijk2", ChatID: -100, MessageID: 5, OrganizerID: 1, Title: "Синк", Notified: true})
	st.SetTZ(1, "Europe/Berlin")
	st.SetTZ(2, "Asia/Almaty")
	st.DeleteUser(2)
	st.MigrateChat(-100, -200)
	db.Close()

	db2, err := OpenReindexState(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	st2, _ := OpenState(db2)
	if c := st2.Card("abcdefghijk2"); c == nil || c.ChatID != -200 || !c.Notified || c.Title != "Синк" {
		t.Fatalf("card lost: %+v", c)
	}
	if st2.TZ(1) != "Europe/Berlin" || st2.TZ(2) != "" {
		t.Fatalf("users: %q %q", st2.TZ(1), st2.TZ(2))
	}
}
