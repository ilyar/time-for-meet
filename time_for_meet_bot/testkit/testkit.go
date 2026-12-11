// Package testkit runs an in-memory time_for_meet_bot for the tests of programs that use the service
package testkit

import (
	"context"
	"net/http"

	"github.com/ever-guild/time_for_meet_bot/internal/botlink"
	"github.com/ever-guild/time_for_meet_bot/internal/httpapi"
	"github.com/ever-guild/time_for_meet_bot/internal/service"
	"github.com/ever-guild/time_for_meet_bot/internal/store/memory"
)

// Secret is the bearer token that Instance.Handler expects
const Secret = "testkit"

// Instance is a service with an in-memory store
type Instance struct {
	// Handler is the HTTP API, call it with client.NewHTTP and Secret
	Handler http.Handler
}

// New creates an empty instance
func New() *Instance {
	return &Instance{Handler: httpapi.NewServer(service.NewService(memory.New()), Secret, 0)}
}

// BotLink serves the bot-to-bot protocol for the client bot with the given Telegram id
// Replies are passed to send, the returned function takes every Telegram message that the service bot receives
func (i *Instance) BotLink(clientID int64, send func(ctx context.Context, chat int64, text string) error) func(ctx context.Context, from, chat int64, text string) {
	bs := botlink.NewBotServer(i.Handler, Secret, clientID, send)
	bs.MinGap = 0
	return bs.OnMessage
}
