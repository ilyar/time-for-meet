//go:build reindexer

package main

import (
	"log/slog"

	"github.com/EverUniver/Agent/internal/features/meet"
	"github.com/EverUniver/Agent/internal/features/meet/storage/reindexdb"
)

// openState keeps the state in the embedded Reindexer database (DB, default builtin:///data/agent)
func openState() (*meet.State, error) {
	db, err := reindexdb.Open(env("DB", "builtin:///data/agent"))
	if err != nil {
		return nil, err
	}
	slog.Info("state in Reindexer")
	return meet.OpenState(db)
}
