package telegram

import "context"

// API is what the features need from Telegram, *Client implements it and tests use a fake
type API interface {
	Send(ctx context.Context, p SendParams) (*Sent, error)
	EditText(ctx context.Context, chatID int64, msgID int, text string, k Keyboard) error
	EditEphemeralText(ctx context.Context, chatID, receiver, ephID int64, text string, k Keyboard) error
	EditEphemeralMarkup(ctx context.Context, chatID, receiver, ephID int64, k Keyboard) error
	Answer(ctx context.Context, id, text string, alert bool) error
	SendDocument(ctx context.Context, chatID int64, threadID int, name, caption string, data []byte) error
}
