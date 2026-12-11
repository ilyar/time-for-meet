// Package telegram is a thin Bot API client with the types the bot features need, including ephemeral messages
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// Client is a thin Bot API client with the methods the features need, including the 10.x ephemeral ones
type Client struct {
	Base  string // https://api.telegram.org
	Token string
	HTTP  *http.Client
}

func New(token string) *Client {
	return &Client{Base: "https://api.telegram.org", Token: token, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

// APIError is a failed Bot API call
type APIError struct {
	Code        int
	Description string
	RetryAfter  int
}

func (e *APIError) Error() string { return fmt.Sprintf("telegram %d: %s", e.Code, e.Description) }

func (t *Client) call(ctx context.Context, method string, params any, out any) error {
	body, _ := json.Marshal(params)
	req, err := http.NewRequestWithContext(ctx, "POST", t.Base+"/bot"+t.Token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return t.do(req, out)
}

func (t *Client) do(req *http.Request, out any) error {
	resp, err := t.HTTP.Do(req)
	if err != nil {
		return scrub(err, t.Token)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var env struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("telegram: bad reply (%d)", resp.StatusCode)
	}
	if !env.OK {
		return &APIError{Code: env.ErrorCode, Description: env.Description, RetryAfter: env.Parameters.RetryAfter}
	}
	if out != nil {
		return json.Unmarshal(env.Result, out)
	}
	return nil
}

// Types of updates (only the fields we use)
type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
	// LanguageCode is the IETF tag of the interface language of the user
	LanguageCode string `json:"language_code"`
}

func (u User) DisplayName() string {
	n := u.FirstName
	if u.LastName != "" {
		n += " " + u.LastName
	}
	if n == "" {
		n = u.Username
	}
	return n
}

type Chat struct {
	ID    int64  `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
}

type Message struct {
	MessageID          int      `json:"message_id"`
	EphemeralMessageID int64    `json:"ephemeral_message_id"`
	ThreadID           int      `json:"message_thread_id"`
	MigrateToChatID    int64    `json:"migrate_to_chat_id"`
	ReplyToMessage     *Message `json:"reply_to_message"`
	From               *User    `json:"from"`
	Chat               Chat     `json:"chat"`
	Text               string   `json:"text"`
	Entities           []struct {
		Type   string `json:"type"`
		Offset int    `json:"offset"`
		Length int    `json:"length"`
	} `json:"entities"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

type Update struct {
	UpdateID      int            `json:"update_id"`
	Message       *Message       `json:"message"`
	CallbackQuery *CallbackQuery `json:"callback_query"`
}

func (t *Client) GetMe(ctx context.Context) (*User, error) {
	var u User
	return &u, t.call(ctx, "getMe", map[string]any{}, &u)
}

func (t *Client) GetUpdates(ctx context.Context, offset, timeout int) ([]Update, error) {
	var us []Update
	err := t.call(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": timeout, "allowed_updates": []string{"message", "callback_query"}}, &us)
	return us, err
}

type inlineKeyboard struct {
	Rows Keyboard `json:"inline_keyboard"`
}

func markup(k Keyboard) any {
	if k == nil {
		return nil
	}
	return inlineKeyboard{k}
}

// Ephemeral addresses a message visible to one user, created in reply to a callback query
type Ephemeral struct {
	ReceiverUserID  int64  `json:"receiver_user_id"`
	CallbackQueryID string `json:"callback_query_id,omitempty"`
}

type SendParams struct {
	ChatID    int64
	ThreadID  int
	Text      string
	Keyboard  Keyboard
	Ephemeral *Ephemeral
	ReplyTo   int
}

// Sent is the result of sendMessage; EphemeralMessageID is set for ephemeral messages
type Sent struct {
	MessageID          int   `json:"message_id"`
	EphemeralMessageID int64 `json:"ephemeral_message_id"`
}

func (t *Client) Send(ctx context.Context, p SendParams) (*Sent, error) {
	m := map[string]any{"chat_id": p.ChatID, "text": p.Text, "link_preview_options": map[string]any{"is_disabled": true}}
	if p.ThreadID != 0 {
		m["message_thread_id"] = p.ThreadID
	}
	if p.Keyboard != nil {
		m["reply_markup"] = markup(p.Keyboard)
	}
	if p.Ephemeral != nil {
		m["ephemeral_message_parameters"] = p.Ephemeral
	}
	if p.ReplyTo != 0 {
		m["reply_parameters"] = map[string]any{"message_id": p.ReplyTo, "allow_sending_without_reply": true}
	}
	var s Sent
	return &s, t.call(ctx, "sendMessage", m, &s)
}

func (t *Client) EditText(ctx context.Context, chatID int64, msgID int, text string, k Keyboard) error {
	m := map[string]any{"chat_id": chatID, "message_id": msgID, "text": text, "link_preview_options": map[string]any{"is_disabled": true}}
	if k != nil {
		m["reply_markup"] = markup(k)
	}
	return t.call(ctx, "editMessageText", m, nil)
}

func (t *Client) EditEphemeralText(ctx context.Context, chatID, receiver, ephID int64, text string, k Keyboard) error {
	m := map[string]any{"chat_id": chatID, "receiver_user_id": receiver, "ephemeral_message_id": ephID, "text": text}
	if k != nil {
		m["reply_markup"] = markup(k)
	}
	return t.call(ctx, "editEphemeralMessageText", m, nil)
}

func (t *Client) EditEphemeralMarkup(ctx context.Context, chatID, receiver, ephID int64, k Keyboard) error {
	return t.call(ctx, "editEphemeralMessageReplyMarkup", map[string]any{"chat_id": chatID, "receiver_user_id": receiver, "ephemeral_message_id": ephID, "reply_markup": markup(k)}, nil)
}

func (t *Client) Answer(ctx context.Context, id, text string, alert bool) error {
	return t.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": text, "show_alert": alert}, nil)
}

// SendDocument uploads a small file (the .ics)
func (t *Client) SendDocument(ctx context.Context, chatID int64, threadID int, name, caption string, data []byte) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("chat_id", fmt.Sprint(chatID))
	if threadID != 0 {
		_ = w.WriteField("message_thread_id", fmt.Sprint(threadID))
	}
	_ = w.WriteField("caption", caption)
	fw, _ := w.CreateFormFile("document", name)
	_, _ = fw.Write(data)
	_ = w.Close()
	req, err := http.NewRequestWithContext(ctx, "POST", t.Base+"/bot"+t.Token+"/sendDocument", &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	return t.do(req, nil)
}

// RetryAfterSeconds lets the throttle honour Telegram's flood control
func (e *APIError) RetryAfterSeconds() int { return e.RetryAfter }

// SendText sends a plain text message to a chat given by id or by "@username" (bot-to-bot in private)
func (t *Client) SendText(ctx context.Context, chat any, text string) error {
	return t.call(ctx, "sendMessage", map[string]any{"chat_id": chat, "text": text}, nil)
}

// scrub removes the bot token from a transport error: net/http puts the full URL, token included, into it
func scrub(err error, token string) error {
	if token == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), token, "***"))
}
