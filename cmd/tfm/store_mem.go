//go:build !reindexer

package main

import (
	"log/slog"

	"github.com/ilyar/time-for-meet/internal/tfm"
)

// openStore without the reindexer tag keeps data in memory (development only).
func openStore(string) (tfm.Store, error) {
	slog.Warn("built without the reindexer tag: data is kept in memory and lost on exit")
	return tfm.NewMemStore(), nil
}
