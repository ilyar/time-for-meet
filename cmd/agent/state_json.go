//go:build !reindexer

package main

import "github.com/ilyar/time-for-meet/internal/agent"

// loadState without the reindexer tag keeps a JSON file (development and tests only).
func loadState(jsonPath string) (*agent.State, error) { return agent.LoadState(jsonPath) }
