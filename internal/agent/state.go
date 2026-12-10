package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Card is the group message of a poll.
type Card struct {
	PollID      string `json:"poll_id"`
	ChatID      int64  `json:"chat_id"`
	ThreadID    int    `json:"thread_id"`
	MessageID   int    `json:"message_id"`
	OrganizerID int64  `json:"organizer_id"`
	Title       string `json:"title"`
	Notified    bool   `json:"notified"` // the deadline message was posted
}

// UserPrefs is what the agent remembers about a Telegram user.
type UserPrefs struct {
	TZ string `json:"tz"` // IANA zone, also the default for polls they organise
}

// State is small and kept in a JSON file; the plan moves it to Reindexer when agent gets its own database.
type State struct {
	mu    sync.Mutex
	path  string
	Cards map[string]*Card    `json:"cards"`
	Users map[int64]UserPrefs `json:"users"`
}

func LoadState(path string) (*State, error) {
	s := &State{path: path, Cards: map[string]*Card{}, Users: map[int64]UserPrefs{}}
	if path == "" {
		return s, nil
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, err
	}
	if s.Cards == nil {
		s.Cards = map[string]*Card{}
	}
	if s.Users == nil {
		s.Users = map[int64]UserPrefs{}
	}
	return s, nil
}

func (s *State) saveLocked() {
	if s.path == "" {
		return
	}
	b, _ := json.MarshalIndent(s, "", " ")
	tmp := s.path + ".tmp"
	if os.MkdirAll(filepath.Dir(s.path), 0o755) == nil && os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, s.path)
	}
}

func (s *State) Card(poll string) *Card {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.Cards[poll]; c != nil {
		cp := *c
		return &cp
	}
	return nil
}

func (s *State) PutCard(c *Card) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *c
	s.Cards[c.PollID] = &cp
	s.saveLocked()
}

func (s *State) TZ(user int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Users[user].TZ
}

func (s *State) SetTZ(user int64, tz string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Users[user] = UserPrefs{TZ: tz}
	s.saveLocked()
}

func (s *State) DeleteUser(user int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.Users, user)
	s.saveLocked()
}

// MigrateChat moves the cards of a group that became a supergroup to its new chat id.
func (s *State) MigrateChat(oldID, newID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.Cards {
		if c.ChatID == oldID {
			c.ChatID = newID
			n++
		}
	}
	if n > 0 {
		s.saveLocked()
	}
	return n
}
