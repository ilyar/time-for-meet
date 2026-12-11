// Command agent runs the bot: the app shell with its features, the Mini App API and the link to time_for_meet_bot
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/ever-guild/time_for_meet_bot/client"

	"github.com/EverUniver/Agent/internal/app"
	"github.com/EverUniver/Agent/internal/features/meet"
	"github.com/EverUniver/Agent/internal/telegram"
)

func main() {
	addr := env("ADDR", ":8081")
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		a := addr
		if a[0] == ':' {
			a = "127.0.0.1" + a
		}
		resp, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://" + a + "/healthz")
		if err != nil || resp.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	token := os.Getenv("BOT_TOKEN")
	peerName, peerID := os.Getenv("SERVICE_BOT_USERNAME"), int64(0)
	if v := os.Getenv("SERVICE_BOT_ID"); v != "" {
		peerID, _ = strconv.ParseInt(v, 10, 64)
	}
	serviceURL, secret := env("SERVICE_URL", "http://localhost:8080"), os.Getenv("SERVICE_SECRET")
	viaBot := peerName != "" && peerID != 0
	if token == "" || (!viaBot && secret == "") {
		slog.Error("BOT_TOKEN is required, plus SERVICE_BOT_USERNAME and SERVICE_BOT_ID (bot-to-bot link) or SERVICE_SECRET (HTTP)")
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	tg := telegram.New(token)
	me, err := tg.GetMe(ctx)
	if err != nil {
		slog.Error("Telegram token check failed", "err", err)
		os.Exit(1)
	}
	state, err := openState()
	if err != nil {
		slog.Error("open state", "err", err)
		os.Exit(1)
	}

	// the link to time_for_meet_bot: Telegram messages between the two bots, or plain HTTP for local runs
	svc := client.NewHTTP(serviceURL, secret)
	var link *client.BotTransport
	if viaBot {
		link = client.NewBotTransport(peerID, func(ctx context.Context, text string) error {
			return tg.SendText(ctx, "@"+peerName, text)
		})
		svc = client.New(link)
	}

	m := meet.New(tg, svc, state)
	m.AppLink = os.Getenv("APP_LINK") // https://t.me/<bot>/<app> once the Mini App is created in BotFather
	m.AppOrigin = os.Getenv("APP_ORIGIN")
	m.BotToken = token
	if tz := os.Getenv("DEFAULT_TZ"); tz != "" {
		m.DefaultTZ = tz // for an organizer whose device zone is not known yet, shown with a label
	}
	a := &app.App{TG: tg, Features: []app.Feature{m}}
	if link != nil {
		a.Before = func(u telegram.Update) bool { // replies of time_for_meet_bot are not chat messages
			if u.Message == nil || u.Message.From == nil || u.Message.From.ID != peerID {
				return false
			}
			link.OnMessage(peerID, u.Message.Text)
			return true
		}
	}
	slog.Info("started", "bot", "@"+me.Username, "service", map[bool]string{true: "bot-to-bot @" + peerName, false: serviceURL}[viaBot])

	srv := &http.Server{Addr: addr, Handler: a.Mux(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != http.ErrServerClosed {
			slog.Error("http server", "err", err)
		}
	}()
	a.Run(ctx, tg)
	sh, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(sh)
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
