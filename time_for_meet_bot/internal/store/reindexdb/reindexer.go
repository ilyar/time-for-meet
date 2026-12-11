//go:build reindexer

package reindexdb

import (
	"fmt"
	"github.com/ever-guild/time_for_meet_bot/api"
	"github.com/ever-guild/time_for_meet_bot/internal/service"

	"github.com/restream/reindexer/v5"
	_ "github.com/restream/reindexer/v5/bindings/builtin"
)

// Storage records carry every field explicitly (the API structs hide some fields from JSON)
type pollRec struct {
	ID            string  `json:"id" reindex:"id,,pk"`
	OrganizerID   int64   `json:"organizer_id" reindex:"organizer_id"`
	OrganizerName string  `json:"organizer_name"`
	Ref           string  `json:"ref" reindex:"ref"`
	Title         string  `json:"title"`
	Agenda        string  `json:"agenda"`
	TZ            string  `json:"tz"`
	Dmin          int     `json:"dmin"`
	Dmax          int     `json:"dmax"`
	SlotStep      int     `json:"slot_step"`
	Align         int     `json:"align"`
	Slots         []int64 `json:"slots"`
	State         string  `json:"state" reindex:"state"`
	Deadline      int64   `json:"deadline" reindex:"deadline"`
	Reveal        string  `json:"reveal"`
	Ranking       string  `json:"ranking"`
	HasFinal      bool    `json:"has_final"`
	FinalStart    int64   `json:"final_start"`
	FinalDur      int64   `json:"final_dur"`
	Meta          string  `json:"meta"`
	Rev           int64   `json:"rev"`
	CreatedAt     int64   `json:"created_at"`
	UpdatedAt     int64   `json:"updated_at"`
}

type prefRec struct {
	UserID int64  `json:"user_id" reindex:"user_id,,pk"`
	Value  string `json:"value"`
}

type respRec struct {
	Key       string  `json:"key" reindex:"key,,pk"`
	PollID    string  `json:"poll_id" reindex:"poll_id"`
	UserID    int64   `json:"user_id" reindex:"user_id"`
	Name      string  `json:"name"`
	Yes       []int64 `json:"yes"`
	Maybe     []int64 `json:"maybe"`
	CreatedAt int64   `json:"created_at"`
	UpdatedAt int64   `json:"updated_at"`
}

type idemRec struct {
	Key         string `json:"key" reindex:"key,,pk"`
	RequestHash string `json:"request_hash"`
	Status      int    `json:"status"`
	Body        string `json:"body"`
	ExpiresAt   int64  `json:"expires_at" reindex:"expires_at"`
}

const (
	nsPolls     = "polls"
	nsResponses = "responses"
	nsIdem      = "idempotency"
	nsSettings  = "settings"
)

// Store keeps data in an embedded (builtin) Reindexer database
type Store struct{ db *reindexer.Reindexer }

// Open opens a database by DSN, for example "builtin:///data/time_for_meet_bot"
func Open(dsn string) (*Store, error) {
	db, err := reindexer.NewReindex(dsn)
	if err != nil {
		return nil, err
	}
	for ns, t := range map[string]any{nsPolls: pollRec{}, nsResponses: respRec{}, nsIdem: idemRec{}, nsSettings: prefRec{}} {
		if err := db.OpenNamespace(ns, reindexer.DefaultNamespaceOptions(), t); err != nil {
			db.Close()
			return nil, fmt.Errorf("open namespace %s: %w", ns, err)
		}
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { s.db.Close(); return nil }

func toPoll(r *pollRec) *service.Poll {
	p := &service.Poll{ID: r.ID, OrganizerID: r.OrganizerID, OrganizerName: r.OrganizerName, Ref: r.Ref, Title: r.Title,
		Agenda: r.Agenda, TZ: r.TZ, Dmin: r.Dmin, Dmax: r.Dmax, SlotStep: r.SlotStep, Align: r.Align,
		Slots: r.Slots, State: r.State, Deadline: r.Deadline, Reveal: r.Reveal, Ranking: r.Ranking,
		Meta: r.Meta, Rev: r.Rev, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	if r.HasFinal {
		p.Final = &api.Final{Start: r.FinalStart, Dur: r.FinalDur}
	}
	return p
}

func (s *Store) GetPoll(id string) (*service.Poll, error) {
	it, ok := s.db.Query(nsPolls).WhereString("id", reindexer.EQ, id).Get()
	if !ok {
		return nil, nil
	}
	return toPoll(it.(*pollRec)), nil
}

func (s *Store) PutPoll(p *service.Poll) error {
	r := &pollRec{ID: p.ID, OrganizerID: p.OrganizerID, OrganizerName: p.OrganizerName, Ref: p.Ref, Title: p.Title,
		Agenda: p.Agenda, TZ: p.TZ, Dmin: p.Dmin, Dmax: p.Dmax, SlotStep: p.SlotStep, Align: p.Align,
		Slots: p.Slots, State: p.State, Deadline: p.Deadline, Reveal: p.Reveal, Ranking: p.Ranking,
		Meta: p.Meta, Rev: p.Rev, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
	if p.Final != nil {
		r.HasFinal, r.FinalStart, r.FinalDur = true, p.Final.Start, p.Final.Dur
	}
	return s.db.Upsert(nsPolls, r)
}

func (s *Store) DeletePoll(id string) error {
	_, err := s.db.Query(nsPolls).WhereString("id", reindexer.EQ, id).Delete()
	return err
}

func (s *Store) ListPolls() ([]*service.Poll, error) {
	it := s.db.Query(nsPolls).Exec()
	defer it.Close()
	var out []*service.Poll
	for it.Next() {
		out = append(out, toPoll(it.Object().(*pollRec)))
	}
	return out, it.Error()
}

func toResp(r *respRec) *service.Response {
	return &service.Response{Key: r.Key, PollID: r.PollID, UserID: r.UserID, Name: r.Name, Yes: r.Yes, Maybe: r.Maybe,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (s *Store) GetResponse(pollID string, userID int64) (*service.Response, error) {
	it, ok := s.db.Query(nsResponses).WhereString("key", reindexer.EQ, service.RespKey(pollID, userID)).Get()
	if !ok {
		return nil, nil
	}
	return toResp(it.(*respRec)), nil
}

func (s *Store) PutResponse(r *service.Response) error {
	return s.db.Upsert(nsResponses, &respRec{Key: r.Key, PollID: r.PollID, UserID: r.UserID, Name: r.Name,
		Yes: r.Yes, Maybe: r.Maybe, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt})
}

func (s *Store) DeleteResponse(pollID string, userID int64) error {
	_, err := s.db.Query(nsResponses).WhereString("key", reindexer.EQ, service.RespKey(pollID, userID)).Delete()
	return err
}

func (s *Store) listResp(q *reindexer.Query) ([]*service.Response, error) {
	it := q.Exec()
	defer it.Close()
	var out []*service.Response
	for it.Next() {
		out = append(out, toResp(it.Object().(*respRec)))
	}
	return out, it.Error()
}

func (s *Store) ListResponses(pollID string) ([]*service.Response, error) {
	return s.listResp(s.db.Query(nsResponses).WhereString("poll_id", reindexer.EQ, pollID))
}

func (s *Store) ListUserResponses(userID int64) ([]*service.Response, error) {
	return s.listResp(s.db.Query(nsResponses).WhereInt64("user_id", reindexer.EQ, userID))
}

func (s *Store) GetIdem(key string) (*service.Idem, error) {
	it, ok := s.db.Query(nsIdem).WhereString("key", reindexer.EQ, key).Get()
	if !ok {
		return nil, nil
	}
	r := it.(*idemRec)
	return &service.Idem{Key: r.Key, RequestHash: r.RequestHash, Status: r.Status, Body: []byte(r.Body), ExpiresAt: r.ExpiresAt}, nil
}

func (s *Store) PutIdem(i *service.Idem) error {
	return s.db.Upsert(nsIdem, &idemRec{Key: i.Key, RequestHash: i.RequestHash, Status: i.Status, Body: string(i.Body), ExpiresAt: i.ExpiresAt})
}

func (s *Store) DeleteExpiredIdem(now int64) error {
	_, err := s.db.Query(nsIdem).WhereInt64("expires_at", reindexer.LE, now).Delete()
	return err
}

func (s *Store) GetSettings(userID int64) (string, error) {
	it, ok := s.db.Query(nsSettings).WhereInt64("user_id", reindexer.EQ, userID).Get()
	if !ok {
		return "", nil
	}
	return it.(*prefRec).Value, nil
}

func (s *Store) PutSettings(userID int64, value string) error {
	return s.db.Upsert(nsSettings, &prefRec{UserID: userID, Value: value})
}

func (s *Store) DeleteSettings(userID int64) error {
	_, err := s.db.Query(nsSettings).WhereInt64("user_id", reindexer.EQ, userID).Delete()
	return err
}
