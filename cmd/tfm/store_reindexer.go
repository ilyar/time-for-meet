//go:build reindexer

package main

import "github.com/ilyar/time-for-meet/internal/tfm"

func openStore(dsn string) (tfm.Store, error) { return tfm.OpenReindex(dsn) }
