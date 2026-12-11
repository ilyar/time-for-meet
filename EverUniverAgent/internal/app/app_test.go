package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/EverUniver/Agent/internal/i18n"
	"github.com/EverUniver/Agent/internal/telegram"
)

type fakeTG struct {
	telegram.API
	mu      sync.Mutex
	sent    []string
	answers []string
}

func (f *fakeTG) Send(_ context.Context, p telegram.SendParams) (*telegram.Sent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, p.Text)
	return &telegram.Sent{}, nil
}

func (f *fakeTG) Answer(_ context.Context, _, text string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = append(f.answers, text)
	return nil
}

type feature struct {
	name, help, prefix string
	got                []string
}

func (f *feature) Name() string          { return f.name }
func (f *feature) Help(i18n.Lang) string { return f.help }
func (f *feature) Handle(_ context.Context, u telegram.Update) bool {
	if u.Message != nil && strings.HasPrefix(u.Message.Text, f.prefix) {
		f.got = append(f.got, u.Message.Text)
		return true
	}
	return false
}
func (f *feature) Mount(mux *http.ServeMux) {
	mux.HandleFunc("GET /"+f.name, func(w http.ResponseWriter, _ *http.Request) {})
}
func (f *feature) Run(ctx context.Context) { <-ctx.Done() }

func msg(text, chat string) telegram.Update {
	return telegram.Update{Message: &telegram.Message{Text: text, From: &telegram.User{ID: 1}, Chat: telegram.Chat{ID: 5, Type: chat}}}
}

func TestRoutingHelpAndStaleButtons(t *testing.T) {
	tg := &fakeTG{}
	a := &feature{name: "a", help: "/a does a", prefix: "/a"}
	b := &feature{name: "b", help: "/b does b", prefix: "/b"}
	app := &App{TG: tg, Features: []Feature{a, b}}
	ctx := context.Background()

	app.Handle(ctx, msg("/b hello", "group"))
	app.Handle(ctx, msg("/a hello", "group"))
	if len(a.got) != 1 || len(b.got) != 1 {
		t.Fatalf("routing: %v %v", a.got, b.got)
	}
	app.Handle(ctx, msg("/help@some_bot", "private"))
	if len(tg.sent) != 1 || !strings.Contains(tg.sent[0], "/a does a") || !strings.Contains(tg.sent[0], "/b does b") {
		t.Fatalf("help: %q", tg.sent)
	}
	app.Handle(ctx, msg("/help", "group")) // help is for private chats only
	if len(tg.sent) != 1 {
		t.Fatal("help sent to a group")
	}
	app.Handle(ctx, telegram.Update{CallbackQuery: &telegram.CallbackQuery{ID: "q", Data: "zzz"}})
	if len(tg.answers) != 1 {
		t.Fatalf("stale button not answered: %v", tg.answers)
	}
	if app.Before = func(telegram.Update) bool { return true }; true {
		app.Handle(ctx, msg("/a again", "group"))
		if len(a.got) != 1 {
			t.Fatal("Before did not consume the update")
		}
	}
	rec := httptest.NewRecorder()
	app.Mux().ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	rec2 := httptest.NewRecorder()
	app.Mux().ServeHTTP(rec2, httptest.NewRequest("GET", "/b", nil))
	if rec.Code != 200 || rec2.Code != 200 {
		t.Fatalf("mux: %d %d", rec.Code, rec2.Code)
	}
}
