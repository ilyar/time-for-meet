package botlink

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// TGClient is the minimal Telegram client the service needs as a bot: read messages and reply
type TGClient struct {
	Base, Token string
	HTTP        *http.Client
}

func NewTGClient(token string) *TGClient {
	return &TGClient{Base: "https://api.telegram.org", Token: token, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

// TGError is a failed Bot API call
type TGError struct {
	Code        int
	Description string
	RetryAfter  int
}

func (e *TGError) Error() string          { return fmt.Sprintf("telegram %d: %s", e.Code, e.Description) }
func (e *TGError) RetryAfterSeconds() int { return e.RetryAfter }

// IncomingMessage is a Telegram text message addressed to the bot
type IncomingMessage struct {
	From, Chat int64
	FromIsBot  bool
	Text       string
}

func (c *TGClient) call(ctx context.Context, method string, params, out any) error {
	body, _ := json.Marshal(params)
	req, err := http.NewRequestWithContext(ctx, "POST", c.Base+"/bot"+c.Token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil { // net/http puts the full URL, token included, into its errors
		return errors.New(strings.ReplaceAll(err.Error(), c.Token, "***"))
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
		return &TGError{env.ErrorCode, env.Description, env.Parameters.RetryAfter}
	}
	if out != nil {
		return json.Unmarshal(env.Result, out)
	}
	return nil
}

// Me returns the bot's own id and username
func (c *TGClient) Me(ctx context.Context) (int64, string, error) {
	var u struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	}
	err := c.call(ctx, "getMe", map[string]any{}, &u)
	return u.ID, u.Username, err
}

// Updates long-polls for messages and returns the next offset
func (c *TGClient) Updates(ctx context.Context, offset, timeout int) ([]IncomingMessage, int, error) {
	var us []struct {
		UpdateID int `json:"update_id"`
		Message  *struct {
			Text string `json:"text"`
			From *struct {
				ID    int64 `json:"id"`
				IsBot bool  `json:"is_bot"`
			} `json:"from"`
			Chat struct {
				ID int64 `json:"id"`
			} `json:"chat"`
		} `json:"message"`
	}
	if err := c.call(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": timeout, "allowed_updates": []string{"message"}}, &us); err != nil {
		return nil, offset, err
	}
	var out []IncomingMessage
	for _, u := range us {
		offset = u.UpdateID + 1
		if u.Message != nil && u.Message.From != nil {
			out = append(out, IncomingMessage{From: u.Message.From.ID, FromIsBot: u.Message.From.IsBot, Chat: u.Message.Chat.ID, Text: u.Message.Text})
		}
	}
	return out, offset, nil
}

func (c *TGClient) SendText(ctx context.Context, chat int64, text string) error {
	return c.call(ctx, "sendMessage", map[string]any{"chat_id": chat, "text": text}, nil)
}
