package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ilyar/time-for-meet/internal/tfm"
)

// TGAPI is what the bot needs from Telegram; *Telegram implements it, tests use a fake.
type TGAPI interface {
	Send(ctx context.Context, p SendParams) (*Sent, error)
	EditText(ctx context.Context, chatID int64, msgID int, text string, k Keyboard) error
	EditEphemeralText(ctx context.Context, chatID, receiver, ephID int64, text string, k Keyboard) error
	EditEphemeralMarkup(ctx context.Context, chatID, receiver, ephID int64, k Keyboard) error
	Answer(ctx context.Context, id, text string, alert bool) error
	SendDocument(ctx context.Context, chatID int64, threadID int, name, caption string, data []byte) error
}

// Bot is EverUniverAgent: the chat scenario on top of tfm.
type Bot struct {
	TG    TGAPI
	TFM   *TFM
	State *State
	Now   func() time.Time
	// CardDelay is the minimum time between edits of one card (default 3 s).
	CardDelay time.Duration
	// AppLink is the direct Mini App link https://t.me/<bot>/<app>; empty hides the calendar button.
	AppLink string
	// PatchDelay is how long taps are collected before one request goes to tfm (default 800 ms).
	PatchDelay time.Duration

	mu      sync.Mutex
	wizards map[string]*wizard
	pickers map[string]*picker // key: poll|user
	locks   map[string]*sync.Mutex
	edits   map[string]*cardEdit
}

func NewBot(tg TGAPI, c *TFM, st *State) *Bot {
	return &Bot{TG: tg, TFM: c, State: st, Now: time.Now, CardDelay: 3 * time.Second, PatchDelay: 800 * time.Millisecond,
		wizards: map[string]*wizard{}, pickers: map[string]*picker{}, locks: map[string]*sync.Mutex{}, edits: map[string]*cardEdit{}}
}

func randID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (b *Bot) lock(key string) func() {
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

// Handle processes one Telegram update. Errors are logged, never returned to Telegram.
func (b *Bot) Handle(ctx context.Context, u Update) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("handler panic", "panic", r)
		}
	}()
	switch {
	case u.Message != nil:
		b.onMessage(ctx, u.Message)
	case u.CallbackQuery != nil:
		b.onCallback(ctx, u.CallbackQuery)
	}
}

const helpText = "Я помогаю группе выбрать время встречи.\n\nВ групповом чате напишите /meet Тема встречи, настройте варианты, а участники отметят удобное время кнопками (их ответы видите только вы)."

func (b *Bot) onMessage(ctx context.Context, m *Message) {
	if m.MigrateToChatID != 0 { // the group became a supergroup: its chat id changed, keep the cards reachable
		n := b.State.MigrateChat(m.Chat.ID, m.MigrateToChatID)
		slog.Info("chat migrated", "from", m.Chat.ID, "to", m.MigrateToChatID, "cards", n)
		return
	}
	if m.From == nil || m.From.IsBot {
		return
	}
	cmd, arg, ok := parseCommand(m.Text)
	if !ok {
		b.onLumaLink(ctx, m)
		return
	}
	switch cmd {
	case "start", "help":
		if m.Chat.Type == "private" {
			b.reply(ctx, m, helpText)
		}
	case "meet":
		if m.Chat.Type != "group" && m.Chat.Type != "supergroup" {
			b.reply(ctx, m, "Команда /meet работает в групповом чате: добавьте меня в группу и напишите там.")
			return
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
		kb := Keyboard{{{"Настроить встречу", "w|s|" + w.ID}}}
		_, err := b.TG.Send(ctx, SendParams{ChatID: m.Chat.ID, ThreadID: m.ThreadID, ReplyTo: m.MessageID,
			Text: fmt.Sprintf("📅 %s\n%s создаёт встречу. Нажмите кнопку, чтобы выбрать дни и время (это увидите только вы).", title, w.Name), Keyboard: kb})
		if err != nil {
			slog.Error("send wizard prompt", "err", err)
		}
	}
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

func (b *Bot) reply(ctx context.Context, m *Message, text string) {
	if _, err := b.TG.Send(ctx, SendParams{ChatID: m.Chat.ID, ThreadID: m.ThreadID, Text: text}); err != nil {
		slog.Error("reply", "err", err)
	}
}

func (b *Bot) onCallback(ctx context.Context, q *CallbackQuery) {
	if strings.HasPrefix(q.Data, "w|") {
		b.onWizard(ctx, q)
		return
	}
	c, err := ParseCallback(q.Data)
	if err != nil {
		_ = b.TG.Answer(ctx, q.ID, "Кнопка устарела, нажмите «Выбрать время» на карточке ещё раз", true)
		return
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
}

func isNotModified(err error) bool {
	e, ok := err.(*APIError)
	return ok && strings.Contains(e.Description, "not modified")
}

func tfmMessage(err error) string {
	switch {
	case IsCode(err, "poll_closed"):
		return "Приём ответов закрыт"
	case IsCode(err, "not_found"):
		return "Опрос не найден или удалён"
	case IsCode(err, "forbidden"), IsCode(err, "not_organizer"):
		return "Это доступно только организатору"
	case IsCode(err, "limit_exceeded"):
		return "Достигнут лимит участников"
	case IsCode(err, "rate_limited"):
		return "Слишком часто, подождите секунду"
	}
	return "Что-то пошло не так, попробуйте ещё раз"
}

func itoa(n int) string { return strconv.Itoa(n) }

var _ = tfm.StateOpen

func runes(s string) int { return len([]rune(s)) }
