// Package app is the shell of the bot: it takes the Telegram updates and hands them to the features
// A feature is one capability of the bot, such as /meet, and a new feature is added with one entry in Features
package app

import (
	"context"
	"embed"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/EverUniver/Agent/internal/i18n"
	"github.com/EverUniver/Agent/internal/telegram"
)

//go:embed locales/*.json
var localeFS embed.FS

var tr = i18n.MustLoad(localeFS, "locales")

// Feature is one capability of the bot
type Feature interface {
	// Name identifies the feature in logs
	Name() string
	// Help is one line for the /help answer in the language of the user
	Help(lang i18n.Lang) string
	// Handle processes an update and reports whether the update belonged to the feature
	Handle(ctx context.Context, u telegram.Update) bool
	// Mount registers the HTTP routes of the feature, if any
	Mount(mux *http.ServeMux)
	// Run does the background work until ctx ends and returns when it ends
	Run(ctx context.Context)
}

// Source delivers the updates, *telegram.Client implements it
type Source interface {
	GetUpdates(ctx context.Context, offset, timeout int) ([]telegram.Update, error)
}

// App routes the updates to the features in the order they are listed
type App struct {
	TG       telegram.API
	Features []Feature
	// Before sees every update first and returns true to consume it, the bot-to-bot link uses it
	Before func(u telegram.Update) bool
}

// Handle gives the update to the features, the first one that claims it wins
func (a *App) Handle(ctx context.Context, u telegram.Update) {
	if a.Before != nil && a.Before(u) {
		return
	}
	if m := u.Message; m != nil && m.From != nil && !m.From.IsBot && m.Chat.Type == "private" && isHelp(m.Text) {
		a.help(ctx, m)
		return
	}
	for _, f := range a.Features {
		if f.Handle(ctx, u) {
			return
		}
	}
	if q := u.CallbackQuery; q != nil { // a button of a message that no feature owns any more
		_ = a.TG.Answer(ctx, q.ID, tr.T(i18n.Pick(q.From.LanguageCode), "err.stale"), true)
	}
}

func isHelp(text string) bool {
	head, _, _ := strings.Cut(text, " ")
	head, _, _ = strings.Cut(head, "@")
	return head == "/start" || head == "/help"
}

func (a *App) help(ctx context.Context, m *telegram.Message) {
	lang := i18n.Pick(m.From.LanguageCode)
	var sb strings.Builder
	sb.WriteString(tr.T(lang, "help.title") + "\n")
	for _, f := range a.Features {
		sb.WriteString("\n" + f.Help(lang))
	}
	if _, err := a.TG.Send(ctx, telegram.SendParams{ChatID: m.Chat.ID, ThreadID: m.ThreadID, Text: sb.String()}); err != nil {
		slog.Error("help", "err", err)
	}
}

// Mux returns the HTTP routes: the health check and the routes of the features
func (a *App) Mux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"status":"ok"}`)) })
	for _, f := range a.Features {
		f.Mount(mux)
	}
	return mux
}

// Run starts the background work of the features and polls the updates until ctx ends
func (a *App) Run(ctx context.Context, src Source) {
	var wg sync.WaitGroup
	for _, f := range a.Features {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f.Run(ctx)
		}()
	}
	offset := 0
	for ctx.Err() == nil {
		us, err := src.GetUpdates(ctx, offset, 30)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			slog.Warn("getUpdates", "err", err)
			time.Sleep(2 * time.Second)
			continue
		}
		for _, u := range us {
			offset = u.UpdateID + 1
			go a.Handle(ctx, u)
		}
	}
	wg.Wait()
}
