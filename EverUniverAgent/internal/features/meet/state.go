package meet

import (
	"github.com/EverUniver/Agent/internal/i18n"

	"log/slog"
	"sync"
)

// Card is the group message of a poll
type Card struct {
	PollID      string `json:"poll_id"`
	ChatID      int64  `json:"chat_id"`
	ThreadID    int    `json:"thread_id"`
	MessageID   int    `json:"message_id"`
	OrganizerID int64  `json:"organizer_id"`
	Title       string `json:"title"`
	Notified    bool   `json:"notified"` // the deadline message was posted
	// Lang is the language of the group messages, the language of the organizer
	Lang i18n.Lang `json:"lang"`
	// Awaiting is set after the organizer picked a time: the Luma event link is expected next
	Awaiting   bool  `json:"awaiting"`
	Superseded bool  `json:"superseded"` // the time picking was restarted with a new card
	PropStart  int64 `json:"prop_start"`
	PropDur    int64 `json:"prop_dur"`
}

// UserPrefs is what the agent remembers about a Telegram user
type UserPrefs struct {
	TZ string `json:"tz"` // IANA zone, also the default for polls they organise
}

// Persistence keeps cards and user preferences durably, see the storage subpackages
type Persistence interface {
	Load() (map[string]*Card, map[int64]UserPrefs, error)
	PutCard(c *Card) error
	PutUser(id int64, p UserPrefs) error
	DeleteUser(id int64) error
}

// State is the working copy of the cards and user preferences, optionally written through to a Persistence
type State struct {
	mu    sync.Mutex
	db    Persistence
	Cards map[string]*Card
	Users map[int64]UserPrefs
}

// NewState creates a state that lives in memory only
func NewState() *State {
	return &State{Cards: map[string]*Card{}, Users: map[int64]UserPrefs{}}
}

// OpenState loads a state from the database and writes every change back to it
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
}

func (s *State) DeleteUser(user int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.Users, user)
	if s.db != nil {
		_ = s.db.DeleteUser(user)
	}
}

// MigrateChat moves the cards of a group that became a supergroup to its new chat id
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
	}
	return n
}

// AwaitingFor returns the card in chat that waits for a Luma link from the organizer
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
