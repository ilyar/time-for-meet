// Command time_for_meet_bot runs the scheduling service: HTTP API, bot-to-bot link and storage
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/ever-guild/time_for_meet_bot/internal/botlink"
	"github.com/ever-guild/time_for_meet_bot/internal/httpapi"
	"github.com/ever-guild/time_for_meet_bot/internal/service"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		addr := env("ADDR", ":8080")
		if addr[0] == ':' {
			addr = "127.0.0.1" + addr
		}
		c := http.Client{Timeout: 3 * time.Second}
		resp, err := c.Get("http://" + addr + "/healthz")
		if err != nil || resp.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	botToken := os.Getenv("BOT_TOKEN")
	secret := os.Getenv("SECRET")
	if secret == "" && botToken == "" {
		slog.Error("SECRET (HTTP API) or BOT_TOKEN (bot-to-bot link) is required")
		os.Exit(1)
	}
	if secret == "" { // bot-only mode: the HTTP handler stays reachable only through the bot link
		b := make([]byte, 24)
		_, _ = rand.Read(b)
		secret = hex.EncodeToString(b)
	}
	store, err := openStore(env("DB", "builtin:///data/time_for_meet_bot"))
	if err != nil {
		slog.Error("open store", "err", err)
		os.Exit(1)
	}
	defer store.Close()
	svc := service.NewService(store)
	go func() {
		for range time.Tick(10 * time.Minute) {
			if err := svc.Purge(); err != nil {
				slog.Error("purge", "err", err)
			}
		}
	}()
	handler := httpapi.NewServer(svc, secret, 20)
	srv := &http.Server{Addr: env("ADDR", ":8080"), Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if botToken != "" {
		peer, err := strconv.ParseInt(os.Getenv("CLIENT_BOT_ID"), 10, 64)
		if err != nil || peer == 0 {
			slog.Error("CLIENT_BOT_ID (Telegram id of the client bot) is required with BOT_TOKEN")
			os.Exit(1)
		}
		go runBot(ctx, botlink.NewTGClient(botToken), botlink.NewBotServer(handler, secret, peer, nil), peer)
	}
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sh)
	}()
	slog.Info("listening", "addr", srv.Addr)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		slog.Error("serve", "err", err)
		os.Exit(1)
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// runBot reads Telegram messages and gives the ones from the peer bot to the BotServer
func runBot(ctx context.Context, tg *botlink.TGClient, bs *botlink.BotServer, peer int64) {
	bs.Send = tg.SendText
	id, name, err := tg.Me(ctx)
	if err != nil {
		slog.Error("bot token check failed", "err", err)
		os.Exit(1)
	}
	slog.Info("bot started", "bot", "@"+name, "id", id, "peer", peer)
	offset := 0
	for ctx.Err() == nil {
		msgs, next, err := tg.Updates(ctx, offset, 30)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("getUpdates", "err", err)
			time.Sleep(2 * time.Second)
			continue
		}
		offset = next
		for _, m := range msgs {
			m := m
			go bs.OnMessage(ctx, m.From, m.Chat, m.Text)
		}
	}
}
