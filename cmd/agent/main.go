// Command agent is EverUniverAgent: the Telegram UI and post-agreement actions on top of tfm.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ilyar/time-for-meet/internal/agent"
)

func main() {
	addr := env("AGENT_ADDR", ":8081")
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
	token, tfmURL, secret := os.Getenv("AGENT_BOT_TOKEN"), env("TFM_URL", "http://tfm:8080"), os.Getenv("TFM_SECRET")
	if token == "" || secret == "" {
		slog.Error("AGENT_BOT_TOKEN and TFM_SECRET are required")
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	tg := agent.NewTelegram(token)
	me, err := tg.GetMe(ctx)
	if err != nil {
		slog.Error("Telegram token check failed", "err", err)
		os.Exit(1)
	}
	st, err := agent.LoadState(env("AGENT_STATE", "/data/agent.json"))
	if err != nil {
		slog.Error("load state", "err", err)
		os.Exit(1)
	}
	bot := agent.NewBot(tg, agent.NewTFM(tfmURL, secret), st)
	slog.Info("agent started", "bot", "@"+me.Username, "tfm", tfmURL)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"status":"ok"}`)) })
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != http.ErrServerClosed {
			slog.Error("health server", "err", err)
		}
	}()
	go bot.RunScheduler(ctx, 30*time.Second)

	offset := 0
	for ctx.Err() == nil {
		us, err := tg.GetUpdates(ctx, offset, 30)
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
			go bot.Handle(ctx, u)
		}
	}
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
