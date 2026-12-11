//go:build !reindexer

package main

import (
	"log/slog"

	"github.com/EverUniver/Agent/internal/features/meet"
	"github.com/EverUniver/Agent/internal/features/meet/storage/jsonfile"
)

// openState without the reindexer tag keeps a JSON file (STATE_FILE), for development only
func openState() (*meet.State, error) {
	path := env("STATE_FILE", "/data/agent.json")
	db, err := jsonfile.Open(path)
	if err != nil {
		return nil, err
	}
	slog.Warn("built without the reindexer tag: the state is a JSON file", "path", path)
	return meet.OpenState(db)
}
