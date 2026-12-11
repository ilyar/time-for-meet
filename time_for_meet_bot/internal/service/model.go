// Package service implements the time_for_meet_bot core: polls, responses, candidates, API
package service

// Response is stored in the "responses" namespace, key PollID+UserID
type Response struct {
	Key       string  `json:"-"`
	PollID    string  `json:"-"`
	UserID    int64   `json:"-"`
	Name      string  `json:"name"`
	Yes       []int64 `json:"-"`
	Maybe     []int64 `json:"-"`
	CreatedAt int64   `json:"-"`
	UpdatedAt int64   `json:"-"`
}

// Idem is a stored idempotent result, key is the hash of client secret and Idempotency-Key
type Idem struct {
	Key         string `reindex:"key,,pk"`
	RequestHash string
	Status      int
	Body        []byte
	ExpiresAt   int64 `reindex:"expires_at"`
}

// Store is the persistence port. The service serialises all calls with one mutex, so an
// implementation needs no transactions beyond making each call durable
type Store interface {
	GetPoll(id string) (*Poll, error) // nil, nil when absent
	PutPoll(p *Poll) error
	DeletePoll(id string) error
	ListPolls() ([]*Poll, error)
	GetResponse(pollID string, userID int64) (*Response, error)
	PutResponse(r *Response) error
	DeleteResponse(pollID string, userID int64) error
	ListResponses(pollID string) ([]*Response, error)
	ListUserResponses(userID int64) ([]*Response, error)
	GetSettings(userID int64) (string, error) // "" when absent
	PutSettings(userID int64, value string) error
	DeleteSettings(userID int64) error
	GetIdem(key string) (*Idem, error)
	PutIdem(i *Idem) error
	DeleteExpiredIdem(now int64) error
	Close() error
}

// RespKey builds the primary key of a response
func RespKey(pollID string, userID int64) string {
	return pollID + ":" + itoa(userID)
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
