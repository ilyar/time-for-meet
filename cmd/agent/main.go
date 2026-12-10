// Command agent is EverUniverAgent: the Telegram UI and post-agreement actions on top of tfm.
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
	peerName, peerID := os.Getenv("TFM_BOT_USERNAME"), int64(0)
	if v := os.Getenv("TFM_BOT_ID"); v != "" {
		peerID, _ = strconv.ParseInt(v, 10, 64)
	}
	viaBot := peerName != "" && peerID != 0
	if token == "" || (!viaBot && secret == "") {
		slog.Error("AGENT_BOT_TOKEN is required, plus TFM_BOT_USERNAME and TFM_BOT_ID (bot-to-bot link to tfm) or TFM_SECRET (HTTP)")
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
	st, err := loadState(env("AGENT_STATE", "/data/agent.json"))
	if err != nil {
		slog.Error("load state", "err", err)
		os.Exit(1)
	}
	client := agent.NewTFM(tfmURL, secret)
	var link *agent.BotTransport
	if viaBot {
		link = agent.NewBotTransport(peerID, func(ctx context.Context, text string) error {
			return tg.SendText(ctx, "@"+peerName, text)
		})
		client = agent.NewTFMOver(link)
	}
	bot := agent.NewBot(tg, client, st)
	if tok, cal := os.Getenv("APIFY_TOKEN"), os.Getenv("LUMA_CALENDAR"); tok != "" && cal != "" {
		bot.Luma = agent.NewApifyLuma(tok, cal)
		slog.Info("Luma lookup enabled", "calendar", cal)
	} else {
		slog.Warn("APIFY_TOKEN and LUMA_CALENDAR are not set: Luma links are accepted without reading the event")
	}
	slog.Info("agent started", "bot", "@"+me.Username, "tfm", map[bool]string{true: "bot-to-bot @" + peerName, false: tfmURL}[viaBot])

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
			if link != nil && u.Message != nil && u.Message.From != nil && u.Message.From.ID == peerID {
				link.OnMessage(peerID, u.Message.Text) // a reply of the tfm bot, not a chat message
				continue
			}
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
