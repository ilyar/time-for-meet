// Command tfm is time_for_meet_bot: the scheduling core service (HTTP API + storage).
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

	"github.com/ilyar/time-for-meet/internal/tfm"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		addr := env("TFM_ADDR", ":8080")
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
	botToken := os.Getenv("TFM_BOT_TOKEN")
	secret := os.Getenv("TFM_SECRET")
	if secret == "" && botToken == "" {
		slog.Error("TFM_SECRET (HTTP API) or TFM_BOT_TOKEN (bot-to-bot link) is required")
		os.Exit(1)
	}
	if secret == "" { // bot-only mode: the HTTP handler stays reachable only through the bot link
		b := make([]byte, 24)
		_, _ = rand.Read(b)
		secret = hex.EncodeToString(b)
	}
	store, err := openStore(env("TFM_DB", "builtin:///data/tfm"))
	if err != nil {
		slog.Error("open store", "err", err)
		os.Exit(1)
	}
	defer store.Close()
	svc := tfm.NewService(store)
	go func() {
		for range time.Tick(10 * time.Minute) {
			if err := svc.Purge(); err != nil {
				slog.Error("purge", "err", err)
			}
		}
	}()
	handler := tfm.NewServer(svc, secret, 20)
	srv := &http.Server{Addr: env("TFM_ADDR", ":8080"), Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if botToken != "" {
		peer, err := strconv.ParseInt(os.Getenv("TFM_PEER_ID"), 10, 64)
		if err != nil || peer == 0 {
			slog.Error("TFM_PEER_ID (Telegram id of @EverUniverAgent) is required with TFM_BOT_TOKEN")
			os.Exit(1)
		}
		go runBot(ctx, tfm.NewTGClient(botToken), tfm.NewBotServer(handler, secret, peer, nil), peer)
	}
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sh)
	}()
	slog.Info("tfm listening", "addr", srv.Addr)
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

// runBot reads Telegram messages and gives the ones from the peer bot to the BotServer.
func runBot(ctx context.Context, tg *tfm.TGClient, bs *tfm.BotServer, peer int64) {
	bs.Send = tg.SendText
	id, name, err := tg.Me(ctx)
	if err != nil {
		slog.Error("bot token check failed", "err", err)
		os.Exit(1)
	}
	slog.Info("tfm bot started", "bot", "@"+name, "id", id, "peer", peer)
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
