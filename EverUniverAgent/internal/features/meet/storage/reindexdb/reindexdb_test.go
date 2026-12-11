//go:build reindexer

package reindexdb

import (
	"github.com/EverUniver/Agent/internal/features/meet"
	"path/filepath"
	"testing"
)

func TestStoreSurvivesRestart(t *testing.T) {
	dsn := "builtin://" + filepath.Join(t.TempDir(), "db")
	db, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	st, err := meet.OpenState(db)
	if err != nil {
		t.Fatal(err)
	}
	st.PutCard(&meet.Card{PollID: "abcdefghijk2", ChatID: -100, MessageID: 5, OrganizerID: 1, Title: "Синк", Notified: true, Lang: "uk"})
	st.SetTZ(1, "Europe/Berlin")
	st.SetTZ(2, "Asia/Almaty")
	st.DeleteUser(2)
	st.MigrateChat(-100, -200)
	db.Close()

	db2, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	st2, _ := meet.OpenState(db2)
	if c := st2.Card("abcdefghijk2"); c == nil || c.ChatID != -200 || !c.Notified || c.Lang != "uk" || c.Title != "Синк" {
		t.Fatalf("card lost: %+v", c)
	}
	if st2.TZ(1) != "Europe/Berlin" || st2.TZ(2) != "" {
		t.Fatalf("users: %q %q", st2.TZ(1), st2.TZ(2))
	}
}
