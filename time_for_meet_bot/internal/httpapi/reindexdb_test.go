//go:build reindexer

package httpapi

import (
	"path/filepath"
	"testing"

	"github.com/ever-guild/time_for_meet_bot/internal/service"
	"github.com/ever-guild/time_for_meet_bot/internal/store/reindexdb"
)

// The contract tests run on the embedded Reindexer database as well
func init() {
	storeFactory = func(t *testing.T) service.Store {
		s, err := reindexdb.Open("builtin://" + filepath.Join(t.TempDir(), "db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
}
