//go:build reindexer

package main

import (
	"github.com/ever-guild/time_for_meet_bot/internal/service"
	"github.com/ever-guild/time_for_meet_bot/internal/store/reindexdb"
)

func openStore(dsn string) (service.Store, error) { return reindexdb.Open(dsn) }
