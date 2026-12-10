//go:build reindexer

package agent

import (
	"github.com/restream/reindexer/v5"
	_ "github.com/restream/reindexer/v5/bindings/builtin"
)

type cardRec struct {
	PollID      string `json:"poll_id" reindex:"poll_id,,pk"`
	ChatID      int64  `json:"chat_id" reindex:"chat_id"`
	ThreadID    int    `json:"thread_id"`
	MessageID   int    `json:"message_id"`
	OrganizerID int64  `json:"organizer_id" reindex:"organizer_id"`
	Title       string `json:"title"`
	Notified    bool   `json:"notified"`
	Awaiting    bool   `json:"awaiting"`
	Superseded  bool   `json:"superseded"`
	PropStart   int64  `json:"prop_start"`
	PropDur     int64  `json:"prop_dur"`
}

type userRec struct {
	ID int64  `json:"id" reindex:"id,,pk"`
	TZ string `json:"tz"`
}

// ReindexState keeps the agent's cards and user preferences in an embedded Reindexer database.
type ReindexState struct{ db *reindexer.Reindexer }

func OpenReindexState(dsn string) (*ReindexState, error) {
	db, err := reindexer.NewReindex(dsn)
	if err != nil {
		return nil, err
	}
	for ns, t := range map[string]any{"cards": cardRec{}, "users": userRec{}} {
		if err := db.OpenNamespace(ns, reindexer.DefaultNamespaceOptions(), t); err != nil {
			db.Close()
			return nil, err
		}
	}
	return &ReindexState{db: db}, nil
}

func (r *ReindexState) Close() error { r.db.Close(); return nil }

func (r *ReindexState) Load() (map[string]*Card, map[int64]UserPrefs, error) {
	cards, users := map[string]*Card{}, map[int64]UserPrefs{}
	it := r.db.Query("cards").Exec()
	for it.Next() {
		c := it.Object().(*cardRec)
		cards[c.PollID] = &Card{PollID: c.PollID, ChatID: c.ChatID, ThreadID: c.ThreadID, MessageID: c.MessageID, OrganizerID: c.OrganizerID, Title: c.Title, Notified: c.Notified, Awaiting: c.Awaiting, Superseded: c.Superseded, PropStart: c.PropStart, PropDur: c.PropDur}
	}
	if err := it.Error(); err != nil {
		it.Close()
		return nil, nil, err
	}
	it.Close()
	it = r.db.Query("users").Exec()
	defer it.Close()
	for it.Next() {
		u := it.Object().(*userRec)
		users[u.ID] = UserPrefs{TZ: u.TZ}
	}
	return cards, users, it.Error()
}

func (r *ReindexState) PutCard(c *Card) error {
	return r.db.Upsert("cards", &cardRec{PollID: c.PollID, ChatID: c.ChatID, ThreadID: c.ThreadID, MessageID: c.MessageID, OrganizerID: c.OrganizerID, Title: c.Title, Notified: c.Notified, Awaiting: c.Awaiting, Superseded: c.Superseded, PropStart: c.PropStart, PropDur: c.PropDur})
}

func (r *ReindexState) PutUser(id int64, p UserPrefs) error {
	return r.db.Upsert("users", &userRec{ID: id, TZ: p.TZ})
}

func (r *ReindexState) DeleteUser(id int64) error {
	_, err := r.db.Query("users").WhereInt64("id", reindexer.EQ, id).Delete()
	return err
}
