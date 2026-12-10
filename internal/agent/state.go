package agent

import (
	"encoding/json"
	"log/slog"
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
	// Awaiting is set after the organizer picked a time: the Luma event link is expected next.
	Awaiting   bool  `json:"awaiting"`
	Superseded bool  `json:"superseded"` // the time picking was restarted with a new card
	PropStart  int64 `json:"prop_start"`
	PropDur    int64 `json:"prop_dur"`
}

// UserPrefs is what the agent remembers about a Telegram user.
type UserPrefs struct {
	TZ string `json:"tz"` // IANA zone, also the default for polls they organise
}

// Persistence stores cards and user preferences durably (Reindexer in production, nil for the JSON file).
type Persistence interface {
	Load() (map[string]*Card, map[int64]UserPrefs, error)
	PutCard(c *Card) error
	PutUser(id int64, p UserPrefs) error
	DeleteUser(id int64) error
}

// State is small and kept in a JSON file; the plan moves it to Reindexer when agent gets its own database.
type State struct {
	mu    sync.Mutex
	path  string
	db    Persistence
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

// OpenState builds a State on a database.
func OpenState(db Persistence) (*State, error) {
	cards, users, err := db.Load()
	if err != nil {
		return nil, err
	}
	return &State{db: db, Cards: cards, Users: users}, nil
}

func (s *State) persistCard(c *Card) {
	if s.db != nil {
		if err := s.db.PutCard(c); err != nil {
			slog.Error("persist card", "err", err)
		}
	}
}

func (s *State) saveLocked() {
	if s.db != nil || s.path == "" {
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
	s.persistCard(&cp)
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
	if s.db != nil {
		_ = s.db.PutUser(user, s.Users[user])
	}
	s.saveLocked()
}

func (s *State) DeleteUser(user int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.Users, user)
	if s.db != nil {
		_ = s.db.DeleteUser(user)
	}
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
			s.persistCard(c)
			n++
		}
	}
	if n > 0 {
		s.saveLocked()
	}
	return n
}

// AwaitingFor returns the card in chat that waits for a Luma link from the organizer.
func (s *State) AwaitingFor(chat, organizer int64, replyTo int) *Card {
	s.mu.Lock()
	defer s.mu.Unlock()
	var found *Card
	for _, c := range s.Cards {
		if c.Awaiting && c.ChatID == chat && c.OrganizerID == organizer {
			if replyTo != 0 && c.MessageID == replyTo {
				cp := *c
				return &cp
			}
			cp := *c
			found = &cp
		}
	}
	return found
}
