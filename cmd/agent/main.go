// Command agent is EverUniverAgent: the Telegram UI and post-agreement actions on top of tfm.
// This is the process skeleton (config, token check, health); the chat scenario is not implemented yet.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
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
	me, err := getMe(token)
	if err != nil {
		slog.Error("Telegram token check failed", "err", err)
		os.Exit(1)
	}
	slog.Info("agent started (skeleton: chat scenario not implemented yet)", "bot", me, "tfm", tfmURL)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"status":"ok"}`)) })
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sh)
	}()
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		slog.Error("serve", "err", err)
		os.Exit(1)
	}
}

func getMe(token string) (string, error) {
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Get("https://api.telegram.org/bot" + token + "/getMe")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var r struct {
		OK     bool `json:"ok"`
		Result struct {
			Username string `json:"username"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil || !r.OK {
		return "", http.ErrNoCookie
	}
	return "@" + r.Result.Username, nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
