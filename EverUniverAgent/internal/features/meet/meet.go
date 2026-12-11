package meet

import (
	"github.com/EverUniver/Agent/internal/telegram"
	"github.com/ever-guild/time_for_meet_bot/api"
	"github.com/ever-guild/time_for_meet_bot/client"
	"net/http"

	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Feature is the /meet scenario: a poll card in the group, private time picking and the final step
type Feature struct {
	TG    telegram.API
	TFM   *client.Client
	State *State
	Now   func() time.Time
	// CardDelay is the minimum time between edits of one card (default 3 s)
	CardDelay time.Duration
	// AppLink is the direct Mini App link https://t.me/<bot>/<app>; empty hides the calendar button
	AppLink string
	// BotToken validates the Mini App init data, empty disables the Mini App API
	BotToken string
	// AppOrigin is the origin of a separately hosted Mini App page allowed to call the API
	AppOrigin string
	// PatchDelay is how long taps are collected before one request goes to the service (default 800 ms)
	PatchDelay time.Duration

	mu      sync.Mutex
	wizards map[string]*wizard
	pickers map[string]*picker // key: poll|user
	locks   map[string]*sync.Mutex
	edits   map[string]*cardEdit
}

func New(tg telegram.API, c *client.Client, st *State) *Feature {
	return &Feature{TG: tg, TFM: c, State: st, Now: time.Now, CardDelay: 3 * time.Second, PatchDelay: 800 * time.Millisecond,
		wizards: map[string]*wizard{}, pickers: map[string]*picker{}, locks: map[string]*sync.Mutex{}, edits: map[string]*cardEdit{}}
}

func randID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (b *Feature) lock(key string) func() {
	b.mu.Lock()
	l := b.locks[key]
	if l == nil {
		l = &sync.Mutex{}
		b.locks[key] = l
	}
	b.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// Mount registers the HTTP routes of the Mini App
func (b *Feature) Mount(mux *http.ServeMux) {
	if b.BotToken != "" {
		(&MiniApp{Meet: b, Token: b.BotToken, MaxAge: 24 * time.Hour, AllowOrigin: b.AppOrigin}).Mount(mux)
	}
}

// Run does the background work until ctx ends: it closes the polls at their deadline
func (b *Feature) Run(ctx context.Context) { b.RunScheduler(ctx, 30*time.Second) }

// Name identifies the feature in logs
func (b *Feature) Name() string { return "meet" }

// Help is the line the bot shows for /help
func (b *Feature) Help() string {
	return "/meet Тема встречи: помогаю группе выбрать время встречи. Участники отмечают удобное время кнопками или в календаре, их ответы видите только вы."
}

// Handle processes one Telegram update and reports whether it belonged to this feature
// Errors are logged, never returned to Telegram
func (b *Feature) Handle(ctx context.Context, u telegram.Update) (own bool) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("handler panic", "panic", r)
		}
	}()
	switch {
	case u.Message != nil:
		return b.onMessage(ctx, u.Message)
	case u.CallbackQuery != nil:
		return b.onCallback(ctx, u.CallbackQuery)
	}
	return false
}

func (b *Feature) onMessage(ctx context.Context, m *telegram.Message) bool {
	if m.MigrateToChatID != 0 { // the group became a supergroup: its chat id changed, keep the cards reachable
		n := b.State.MigrateChat(m.Chat.ID, m.MigrateToChatID)
		slog.Info("chat migrated", "from", m.Chat.ID, "to", m.MigrateToChatID, "cards", n)
		return false // other features may keep chat ids too
	}
	if m.From == nil || m.From.IsBot {
		return false
	}
	cmd, arg, ok := parseCommand(m.Text)
	if !ok {
		return b.onLumaLink(ctx, m)
	}
	switch cmd {
	case "meet":
		if m.Chat.Type != "group" && m.Chat.Type != "supergroup" {
			b.reply(ctx, m, "Команда /meet работает в групповом чате: добавьте меня в группу и напишите там.")
			return true
		}
		title := strings.TrimSpace(arg)
		if title == "" {
			title = "Встреча"
		}
		if runes(title) > 120 {
			title = string([]rune(title)[:120])
		}
		w := &wizard{ID: randID(4), Organizer: m.From.ID, Name: m.From.DisplayName(), ChatID: m.Chat.ID, ThreadID: m.ThreadID,
			Title: title, Dur: 60, Preset: "f", Days: map[int]bool{}}
		b.mu.Lock()
		b.wizards[w.ID] = w
		b.mu.Unlock()
		kb := telegram.Keyboard{{{Text: "Настроить встречу", Data: "w|s|" + w.ID}}}
		_, err := b.TG.Send(ctx, telegram.SendParams{ChatID: m.Chat.ID, ThreadID: m.ThreadID, ReplyTo: m.MessageID,
			Text: fmt.Sprintf("📅 %s\n%s создаёт встречу. Нажмите кнопку, чтобы выбрать дни и время (это увидите только вы).", title, w.Name), Keyboard: kb})
		if err != nil {
			slog.Error("send wizard prompt", "err", err)
		}
		return true
	}
	return false
}

func parseCommand(text string) (cmd, arg string, ok bool) {
	if !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	head, rest, _ := strings.Cut(text, " ")
	head = strings.TrimPrefix(head, "/")
	head, _, _ = strings.Cut(head, "@")
	if head == "" {
		return "", "", false
	}
	return strings.ToLower(head), strings.TrimSpace(rest), true
}

func (b *Feature) reply(ctx context.Context, m *telegram.Message, text string) {
	if _, err := b.TG.Send(ctx, telegram.SendParams{ChatID: m.Chat.ID, ThreadID: m.ThreadID, Text: text}); err != nil {
		slog.Error("reply", "err", err)
	}
}

func (b *Feature) onCallback(ctx context.Context, q *telegram.CallbackQuery) bool {
	if strings.HasPrefix(q.Data, "w|") {
		b.onWizard(ctx, q)
		return true
	}
	c, err := ParseCallback(q.Data)
	if err != nil {
		return false // not a callback of this feature
	}
	switch c.Op {
	case OpOpen:
		b.openPicker(ctx, q, c)
	case OpDay, OpToggle, OpAllDay, OpReset, OpCant, OpDone, OpTZ:
		b.onPicker(ctx, q, c)
	case OpSummary, OpPick, OpConfirm, OpCancel, OpRestart:
		b.onSummary(ctx, q, c)
	default:
		_ = b.TG.Answer(ctx, q.ID, "", false)
	}
	return true
}

func isNotModified(err error) bool {
	e, ok := err.(*telegram.APIError)
	return ok && strings.Contains(e.Description, "not modified")
}

func tfmMessage(err error) string {
	switch {
	case client.IsCode(err, "poll_closed"):
		return "Приём ответов закрыт"
	case client.IsCode(err, "not_found"):
		return "Опрос не найден или удалён"
	case client.IsCode(err, "forbidden"), client.IsCode(err, "not_organizer"):
		return "Это доступно только организатору"
	case client.IsCode(err, "limit_exceeded"):
		return "Достигнут лимит участников"
	case client.IsCode(err, "rate_limited"):
		return "Слишком часто, подождите секунду"
	}
	return "Что-то пошло не так, попробуйте ещё раз"
}

func itoa(n int) string { return strconv.Itoa(n) }

var _ = api.StateOpen

func runes(s string) int { return len([]rune(s)) }
