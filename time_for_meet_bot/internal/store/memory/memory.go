package memory

import (
	"sync"

	"github.com/ever-guild/time_for_meet_bot/internal/service"
)

// Store is an in-memory Store for tests and local runs
type Store struct {
	mu    sync.Mutex
	polls map[string]*service.Poll
	resp  map[string]*service.Response
	idem  map[string]*service.Idem
	prefs map[int64]string
}

func New() *Store {
	return &Store{polls: map[string]*service.Poll{}, resp: map[string]*service.Response{}, idem: map[string]*service.Idem{}, prefs: map[int64]string{}}
}

func cp[T any](v *T) *T {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func (m *Store) GetPoll(id string) (*service.Poll, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := cp(m.polls[id])
	if p != nil {
		p.Slots = append([]int64(nil), p.Slots...)
		p.Final = cp(p.Final)
	}
	return p, nil
}

func (m *Store) PutPoll(p *service.Poll) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := cp(p)
	c.Slots = append([]int64(nil), p.Slots...)
	c.Final = cp(p.Final)
	m.polls[p.ID] = c
	return nil
}

func (m *Store) DeletePoll(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.polls, id)
	return nil
}

func (m *Store) ListPolls() ([]*service.Poll, error) {
	m.mu.Lock()
	ids := make([]string, 0, len(m.polls))
	for id := range m.polls {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	out := make([]*service.Poll, 0, len(ids))
	for _, id := range ids {
		if p, _ := m.GetPoll(id); p != nil {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *Store) GetResponse(pollID string, userID int64) (*service.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return copyResp(m.resp[service.RespKey(pollID, userID)]), nil
}

func copyResp(r *service.Response) *service.Response {
	c := cp(r)
	if c != nil {
		c.Yes = append([]int64(nil), r.Yes...)
		c.Maybe = append([]int64(nil), r.Maybe...)
	}
	return c
}

func (m *Store) PutResponse(r *service.Response) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resp[r.Key] = copyResp(r)
	return nil
}

func (m *Store) DeleteResponse(pollID string, userID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.resp, service.RespKey(pollID, userID))
	return nil
}

func (m *Store) ListResponses(pollID string) ([]*service.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*service.Response
	for _, r := range m.resp {
		if r.PollID == pollID {
			out = append(out, copyResp(r))
		}
	}
	return out, nil
}

func (m *Store) ListUserResponses(userID int64) ([]*service.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*service.Response
	for _, r := range m.resp {
		if r.UserID == userID {
			out = append(out, copyResp(r))
		}
	}
	return out, nil
}

func (m *Store) GetIdem(key string) (*service.Idem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cp(m.idem[key]), nil
}

func (m *Store) PutIdem(i *service.Idem) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.idem[i.Key] = cp(i)
	return nil
}

func (m *Store) DeleteExpiredIdem(now int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, i := range m.idem {
		if i.ExpiresAt <= now {
			delete(m.idem, k)
		}
	}
	return nil
}

func (m *Store) Close() error { return nil }

func (m *Store) GetSettings(userID int64) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.prefs[userID], nil
}

func (m *Store) PutSettings(userID int64, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prefs[userID] = value
	return nil
}

func (m *Store) DeleteSettings(userID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.prefs, userID)
	return nil
}
