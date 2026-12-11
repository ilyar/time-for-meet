package telegram

import (
	"encoding/json"
	"strings"
)

// Button and Keyboard mirror the Telegram inline keyboard
type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}

// URLPrefix marks a button whose Data is a link instead of callback data
const URLPrefix = "url:"

// MarshalJSON emits a url button when Data starts with URLPrefix
func (b Button) MarshalJSON() ([]byte, error) {
	if strings.HasPrefix(b.Data, URLPrefix) {
		return json.Marshal(struct {
			Text string `json:"text"`
			URL  string `json:"url"`
		}{b.Text, strings.TrimPrefix(b.Data, URLPrefix)})
	}
	return json.Marshal(struct {
		Text string `json:"text"`
		Data string `json:"callback_data"`
	}{b.Text, b.Data})
}

type Keyboard [][]Button

// Count returns the number of buttons
func (k Keyboard) Count() int {
	n := 0
	for _, r := range k {
		n += len(r)
	}
	return n
}
