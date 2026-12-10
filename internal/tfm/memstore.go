package tfm

import "sync"

// MemStore is an in-memory Store for tests and local runs.
type MemStore struct {
	mu    sync.Mutex
	polls map[string]*Poll
	resp  map[string]*Response
	idem  map[string]*Idem
}

func NewMemStore() *MemStore {
	return &MemStore{polls: map[string]*Poll{}, resp: map[string]*Response{}, idem: map[string]*Idem{}}
}

func cp[T any](v *T) *T {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func (m *MemStore) GetPoll(id string) (*Poll, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := cp(m.polls[id])
	if p != nil {
		p.Slots = append([]int64(nil), p.Slots...)
		p.Final = cp(p.Final)
	}
	return p, nil
}

func (m *MemStore) PutPoll(p *Poll) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := cp(p)
	c.Slots = append([]int64(nil), p.Slots...)
	c.Final = cp(p.Final)
	m.polls[p.ID] = c
	return nil
}

func (m *MemStore) DeletePoll(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.polls, id)
	return nil
}

func (m *MemStore) ListPolls() ([]*Poll, error) {
	m.mu.Lock()
	ids := make([]string, 0, len(m.polls))
	for id := range m.polls {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	out := make([]*Poll, 0, len(ids))
	for _, id := range ids {
		if p, _ := m.GetPoll(id); p != nil {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *MemStore) GetResponse(pollID string, userID int64) (*Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return copyResp(m.resp[RespKey(pollID, userID)]), nil
}

func copyResp(r *Response) *Response {
	c := cp(r)
	if c != nil {
		c.Yes = append([]int64(nil), r.Yes...)
		c.Maybe = append([]int64(nil), r.Maybe...)
	}
	return c
}

func (m *MemStore) PutResponse(r *Response) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resp[r.Key] = copyResp(r)
	return nil
}

func (m *MemStore) DeleteResponse(pollID string, userID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.resp, RespKey(pollID, userID))
	return nil
}

func (m *MemStore) ListResponses(pollID string) ([]*Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Response
	for _, r := range m.resp {
		if r.PollID == pollID {
			out = append(out, copyResp(r))
		}
	}
	return out, nil
}

func (m *MemStore) ListUserResponses(userID int64) ([]*Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Response
	for _, r := range m.resp {
		if r.UserID == userID {
			out = append(out, copyResp(r))
		}
	}
	return out, nil
}

func (m *MemStore) GetIdem(key string) (*Idem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cp(m.idem[key]), nil
}

func (m *MemStore) PutIdem(i *Idem) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.idem[i.Key] = cp(i)
	return nil
}

func (m *MemStore) DeleteExpiredIdem(now int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, i := range m.idem {
		if i.ExpiresAt <= now {
			delete(m.idem, k)
		}
	}
	return nil
}

func (m *MemStore) Close() error { return nil }
