// Command tfm is time_for_meet_bot: the scheduling core service (HTTP API + storage).
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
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
	secret := os.Getenv("TFM_SECRET")
	if secret == "" {
		slog.Error("TFM_SECRET is required")
		os.Exit(1)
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
	srv := &http.Server{Addr: env("TFM_ADDR", ":8080"), Handler: tfm.NewServer(svc, secret, 20), ReadHeaderTimeout: 5 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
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
