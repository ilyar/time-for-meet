package meet

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/EverUniver/Agent/internal/i18n"
	"github.com/ever-guild/time_for_meet_bot/api"
)

// Card is the group message of a poll. The agent keeps no database: the card lives in memory and is
// written through to the service as the opaque meta text of the poll, so a restart reads it back
type Card struct {
	PollID      string `json:"-"`
	ChatID      int64  `json:"chat_id"`
	ThreadID    int    `json:"thread_id,omitempty"`
	MessageID   int    `json:"message_id"`
	OrganizerID int64  `json:"-"`
	Title       string `json:"-"`
	Notified    bool   `json:"notified,omitempty"` // the deadline message was posted
	// Lang is the language of the group messages, the language of the organizer
	Lang i18n.Lang `json:"lang"`
	// Awaiting is set after the organizer picked a time: the Luma event link is expected next
	Awaiting   bool  `json:"awaiting,omitempty"`
	Superseded bool  `json:"superseded,omitempty"` // the time picking was restarted with a new card
	PropStart  int64 `json:"prop_start,omitempty"`
	PropDur    int64 `json:"prop_dur,omitempty"`
}

// prefs is what the agent remembers about a Telegram user, kept as the settings text of the service
type prefs struct {
	TZ string `json:"tz"` // IANA zone, also the default for polls they organise
}

// Remote is the part of the service client that the state needs
type Remote interface {
	SetMeta(ctx context.Context, user int64, id, meta string) (*api.Poll, error)
	Settings(ctx context.Context, user int64) (string, error)
	PutSettings(ctx context.Context, user int64, value string) error
	ListOpen(ctx context.Context, user int64, organizer int64) ([]*api.Poll, error)
}

// scanUser acts for calls that list polls of everybody, the service requires some acting user
const scanUser int64 = 1

// State is the working copy of the cards and user preferences, written through to the service
type State struct {
	mu     sync.Mutex
	remote Remote
	cards  map[string]*Card
	users  map[int64]prefs
	queue  chan func()
	idle   sync.WaitGroup
}

// NewState creates a state without a remote: it lives in memory only
func NewState() *State { return NewRemoteState(nil) }

// NewRemoteState creates a state that writes every change to the service, in order, in the background
func NewRemoteState(r Remote) *State {
	s := &State{remote: r, cards: map[string]*Card{}, users: map[int64]prefs{}}
	if r != nil {
		s.queue = make(chan func(), 256)
		go func() {
			for f := range s.queue {
				f()
				s.idle.Done()
			}
		}()
	}
	return s
}

// Flush waits until the queued writes are done, used before shutdown and in tests
func (s *State) Flush() { s.idle.Wait() }

func (s *State) enqueue(f func()) {
	if s.queue == nil {
		return
	}
	s.idle.Add(1)
	s.queue <- f
}

func (s *State) writeCard(c Card) {
	raw, _ := json.Marshal(c)
	s.enqueue(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := s.remote.SetMeta(ctx, c.OrganizerID, c.PollID, string(raw)); err != nil {
			slog.Warn("store card", "poll", c.PollID, "err", err)
		}
	})
}

// Adopt takes the cards of polls that the state does not know yet from the poll meta, used after a restart
func (s *State) Adopt(polls []*api.Poll) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, p := range polls {
		if s.cards[p.ID] != nil {
			continue
		}
		c := &Card{Lang: i18n.English}
		if p.Meta != "" {
			if json.Unmarshal([]byte(p.Meta), c) != nil {
				slog.Warn("poll meta is not a card", "poll", p.ID)
				continue
			}
		} else if !parseRef(p.Ref, c) {
			continue
		}
		c.PollID, c.OrganizerID, c.Title = p.ID, p.OrganizerID, p.Title
		s.cards[p.ID] = c
		n++
	}
	return n
}

// parseRef reads the chat and message from "chat:<id>/msg:<id>", the reference given at publishing
func parseRef(ref string, c *Card) bool {
	var chat int64
	var msg int
	if _, err := fmt.Sscanf(strings.TrimSpace(ref), "chat:%d/msg:%d", &chat, &msg); err != nil {
		return false
	}
	c.ChatID, c.MessageID = chat, msg
	return true
}

// Load reads the cards of all open polls, the first step of the scheduler
func (s *State) Load(ctx context.Context) error {
	if s.remote == nil {
		return nil
	}
	polls, err := s.remote.ListOpen(ctx, scanUser, 0)
	if err != nil {
		return err
	}
	s.Adopt(polls)
	return nil
}

func (s *State) Card(poll string) *Card {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.cards[poll]; c != nil {
		cp := *c
		return &cp
	}
	return nil
}

func (s *State) PutCard(c *Card) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *c
	s.cards[c.PollID] = &cp
	s.writeCard(cp)
}

// TZ returns the zone saved for the user, empty when none
func (s *State) TZ(ctx context.Context, user int64) string {
	s.mu.Lock()
	p, ok := s.users[user]
	s.mu.Unlock()
	if ok || s.remote == nil {
		return p.TZ
	}
	if raw, err := s.remote.Settings(ctx, user); err == nil {
		_ = json.Unmarshal([]byte(raw), &p)
	} else {
		slog.Warn("read settings", "user", user, "err", err)
		return ""
	}
	s.mu.Lock()
	s.users[user] = p
	s.mu.Unlock()
	return p.TZ
}

// SetTZ saves the zone of the user when it differs from the saved one
func (s *State) SetTZ(ctx context.Context, user int64, tz string) {
	if s.TZ(ctx, user) == tz {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users[user] = prefs{TZ: tz}
	raw, _ := json.Marshal(s.users[user])
	s.enqueue(func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.remote.PutSettings(c, user, string(raw)); err != nil {
			slog.Warn("store settings", "user", user, "err", err)
		}
	})
}

// MigrateChat moves the cards of a group that became a supergroup to its new chat id
func (s *State) MigrateChat(oldID, newID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.cards {
		if c.ChatID == oldID {
			c.ChatID = newID
			s.writeCard(*c)
			n++
		}
	}
	return n
}

// AwaitingFor returns the card in chat that waits for a Luma link from the organizer
func (s *State) AwaitingFor(chat, organizer int64, replyTo int) *Card {
	s.mu.Lock()
	defer s.mu.Unlock()
	var found *Card
	for _, c := range s.cards {
		if c.Awaiting && c.ChatID == chat && c.OrganizerID == organizer {
			cp := *c
			if replyTo != 0 && c.MessageID == replyTo {
				return &cp
			}
			found = &cp
		}
	}
	return found
}
