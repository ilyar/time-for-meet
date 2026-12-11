// Package jsonfile keeps the state of the meet feature in one JSON file, for development and small installations
package jsonfile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"github.com/EverUniver/Agent/internal/features/meet"
)

// Store implements meet.Persistence, every change rewrites the whole file
type Store struct {
	mu    sync.Mutex
	path  string
	cards map[string]*meet.Card
	users map[int64]meet.UserPrefs
}

type snapshot struct {
	Cards map[string]*meet.Card    `json:"cards"`
	Users map[int64]meet.UserPrefs `json:"users"`
}

// Open reads the file, a missing file means an empty state
func Open(path string) (*Store, error) {
	s := &Store{path: path, cards: map[string]*meet.Card{}, users: map[int64]meet.UserPrefs{}}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var snap snapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		return nil, err
	}
	if snap.Cards != nil {
		s.cards = snap.Cards
	}
	if snap.Users != nil {
		s.users = snap.Users
	}
	return s, nil
}

// Load returns copies of the stored data
func (s *Store) Load() (map[string]*meet.Card, map[int64]meet.UserPrefs, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cards := make(map[string]*meet.Card, len(s.cards))
	for k, c := range s.cards {
		cp := *c
		cards[k] = &cp
	}
	users := make(map[int64]meet.UserPrefs, len(s.users))
	for k, u := range s.users {
		users[k] = u
	}
	return cards, users, nil
}

func (s *Store) PutCard(c *meet.Card) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *c
	s.cards[c.PollID] = &cp
	return s.save()
}

func (s *Store) PutUser(id int64, p meet.UserPrefs) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users[id] = p
	return s.save()
}

func (s *Store) DeleteUser(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.users, id)
	return s.save()
}

// save writes a temporary file and renames it, so a crash never leaves a half written file
func (s *Store) save() error {
	b, err := json.MarshalIndent(snapshot{Cards: s.cards, Users: s.users}, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
