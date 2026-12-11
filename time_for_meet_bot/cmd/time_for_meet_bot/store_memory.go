//go:build !reindexer

package main

import (
	"log/slog"

	"github.com/ever-guild/time_for_meet_bot/internal/service"
	"github.com/ever-guild/time_for_meet_bot/internal/store/memory"
)

// openStore without the reindexer tag keeps data in memory, for development only
func openStore(string) (service.Store, error) {
	slog.Warn("built without the reindexer tag: data is kept in memory and lost on exit")
	return memory.New(), nil
}
