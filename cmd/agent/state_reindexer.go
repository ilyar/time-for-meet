//go:build reindexer

package main

import (
	"log/slog"
	"os"

	"github.com/ilyar/time-for-meet/internal/agent"
)

// loadState uses the embedded Reindexer database (AGENT_DB, default builtin:///data/agent).
func loadState(jsonPath string) (*agent.State, error) {
	db, err := agent.OpenReindexState(env("AGENT_DB", "builtin:///data/agent"))
	if err != nil {
		return nil, err
	}
	slog.Info("agent state in Reindexer")
	_ = os.Getenv
	return agent.OpenState(db)
}
