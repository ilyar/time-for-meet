package tfm

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ilyar/time-for-meet/internal/core"
)

const (
	maxSlots      = 168
	maxMeetingMin = 480
	draftTTL      = time.Hour
	retention     = 30 * 24 * time.Hour
	idemTTL       = 24 * time.Hour
	rankingLexV1  = "lex-v1"
	minuteStep    = core.Step
)

// Service holds the business rules. All calls are serialised by one mutex.
type Service struct {
	mu     sync.Mutex
	idemMu sync.Mutex
	store  Store
	Now    func() time.Time
}

func NewService(s Store) *Service { return &Service{store: s, Now: time.Now} }

// Purge deletes drafts older than 1 hour, finished polls older than 30 days and expired idempotency keys.
func (s *Service) Purge() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now().Unix()
	polls, err := s.store.ListPolls()
	if err != nil {
		return err
	}
	for _, p := range polls {
		old := (p.State == StateDraft && now-p.CreatedAt > int64(draftTTL/time.Second)) ||
			((p.State == StateFinalized || p.State == StateCancelled) && now-p.UpdatedAt > int64(retention/time.Second))
		if old {
			if err := s.deletePollLocked(p.ID); err != nil {
				return err
			}
		}
	}
	return s.store.DeleteExpiredIdem(now)
}

func (s *Service) deletePollLocked(id string) error {
	rs, err := s.store.ListResponses(id)
	if err != nil {
		return err
	}
	for _, r := range rs {
		if err := s.store.DeleteResponse(id, r.UserID); err != nil {
			return err
		}
	}
	return s.store.DeletePoll(id)
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:]))[:12]
}

// CreateInput is the body of POST /v1/polls.
type CreateInput struct {
	Title         string  `json:"title"`
	Agenda        string  `json:"agenda"`
	TZ            string  `json:"tz"`
	Dmin          int     `json:"dmin"`
	Dmax          int     `json:"dmax"`
	SlotStep      int     `json:"slot_step"`
	Align         int     `json:"align"`
	Slots         []int64 `json:"slots"`
	Deadline      int64   `json:"deadline"`
	Reveal        string  `json:"reveal"`
	OrganizerName string  `json:"organizer_name"`
}

func runes(s string) int { return utf8.RuneCountInString(s) }

func (s *Service) CreatePoll(actor int64, in CreateInput) (*Poll, error) {
	if strings.TrimSpace(in.Title) == "" || runes(in.Title) > 120 {
		return nil, errBadRequest("title must be 1..120 characters")
	}
	if runes(in.Agenda) > 600 {
		return nil, errBadRequest("agenda is longer than 600 characters")
	}
	if strings.TrimSpace(in.OrganizerName) == "" || runes(in.OrganizerName) > 64 {
		return nil, errBadRequest("organizer_name must be 1..64 characters")
	}
	if _, err := time.LoadLocation(in.TZ); err != nil || in.TZ == "" || in.TZ == "Local" {
		return nil, errUnprocessable("bad_tz", "unknown IANA time zone")
	}
	if in.SlotStep == 0 {
		in.SlotStep = 60
	}
	if in.SlotStep != 30 && in.SlotStep != 60 {
		return nil, errUnprocessable("bad_step", "slot_step must be 30 or 60")
	}
	if in.Align == 0 {
		in.Align = 30
	}
	if in.Align != 15 && in.Align != 30 && in.Align != 60 {
		return nil, errUnprocessable("bad_step", "align must be 15, 30 or 60")
	}
	if in.Dmin < 1 || in.Dmin > in.Dmax || in.Dmax*minuteStep > maxMeetingMin {
		return nil, errUnprocessable("bad_duration", "need 1 <= dmin <= dmax and a meeting of at most 8 hours")
	}
	if len(in.Slots) == 0 {
		return nil, errBadRequest("slots must not be empty")
	}
	if len(in.Slots) > maxSlots {
		return nil, errUnprocessable("limit_exceeded", "at most 168 slots")
	}
	slots := append([]int64(nil), in.Slots...)
	sort.Slice(slots, func(i, j int) bool { return slots[i] < slots[j] })
	for i, st := range slots {
		if st%minuteStep != 0 {
			return nil, errUnprocessable("bad_step", "slot start must be a multiple of 15")
		}
		if i > 0 && slots[i-1] == st {
			return nil, errBadRequest("duplicate slot")
		}
	}
	switch in.Reveal {
	case "":
		in.Reveal = RevealOrganizer
	case RevealOrganizer, RevealAfterVote, RevealOpen:
	default:
		return nil, errBadRequest("unknown reveal")
	}
	if in.Deadline < 0 {
		return nil, errBadRequest("negative deadline")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now().Unix()
	p := &Poll{
		ID: newID(), OrganizerID: actor, OrganizerName: in.OrganizerName, Title: in.Title, Agenda: in.Agenda,
		TZ: in.TZ, Dmin: in.Dmin, Dmax: in.Dmax, SlotStep: in.SlotStep, Align: in.Align, Slots: slots,
		State: StateDraft, Deadline: in.Deadline, Reveal: in.Reveal, Ranking: rankingLexV1, Rev: 1,
		CreatedAt: now, UpdatedAt: now,
	}
	return p, s.store.PutPoll(p)
}

func (s *Service) load(id string) (*Poll, error) {
	p, err := s.store.GetPoll(id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errNotFound()
	}
	return p, nil
}

func (s *Service) loadVisible(id string, actor int64) (*Poll, error) {
	p, err := s.load(id)
	if err != nil {
		return nil, err
	}
	if p.State == StateDraft && p.OrganizerID != actor {
		return nil, errNotFound()
	}
	return p, nil
}

func (s *Service) touch(p *Poll) error {
	p.Rev++
	p.UpdatedAt = s.Now().Unix()
	return s.store.PutPoll(p)
}

func (s *Service) Publish(actor int64, id, ref string) (*Poll, error) {
	if ref == "" || len(ref) > 128 {
		return nil, errBadRequest("ref must be 1..128 bytes")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.loadVisible(id, actor)
	if err != nil {
		return nil, err
	}
	if p.OrganizerID != actor {
		return nil, errNotOrganizer()
	}
	switch {
	case p.State == StateOpen && p.Ref == ref:
		return p, nil
	case p.State != StateDraft:
		return nil, errState("poll is not a draft")
	}
	p.State, p.Ref = StateOpen, ref
	return p, s.touch(p)
}

// closedReason returns why responses cannot change, or "" when the poll accepts them.
func (s *Service) closedReason(p *Poll) (string, *Error) {
	switch p.State {
	case StateDraft:
		return "", errState("poll is not published yet")
	case StateFinalized:
		return StateFinalized, nil
	case StateCancelled:
		return StateCancelled, nil
	}
	if p.Deadline > 0 && s.Now().Unix() >= p.Deadline {
		return "deadline_passed", nil
	}
	return "", nil
}

// Mark is one change in a response patch; a nil Mark removes the mark.
type Mark struct {
	Start int64   `json:"start"`
	Mark  *string `json:"mark"`
}

type PatchInput struct {
	Name string `json:"name"`
	Set  []Mark `json:"set"`
}

type PatchResult struct {
	RespondedN int   `json:"responded_n"`
	Rev        int64 `json:"rev"`
}

func remove(a []int64, v int64) []int64 {
	out := make([]int64, 0, len(a))
	for _, x := range a {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}

func has(a []int64, v int64) bool {
	for _, x := range a {
		if x == v {
			return true
		}
	}
	return false
}

func (s *Service) PatchResponse(actor int64, id string, in PatchInput) (*PatchResult, error) {
	if strings.TrimSpace(in.Name) == "" || runes(in.Name) > 64 {
		return nil, errBadRequest("name must be 1..64 characters")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.loadVisible(id, actor)
	if err != nil {
		return nil, err
	}
	if reason, e := s.closedReason(p); e != nil {
		return nil, e
	} else if reason != "" {
		return nil, errClosed(reason)
	}
	for _, m := range in.Set {
		if !has(p.Slots, m.Start) {
			return nil, errUnprocessable("slot_not_offered", "start is not an offered slot")
		}
		if m.Mark != nil && *m.Mark != "yes" && *m.Mark != "maybe" {
			return nil, errBadRequest("mark must be yes, maybe or null")
		}
	}
	r, err := s.store.GetResponse(id, actor)
	if err != nil {
		return nil, err
	}
	now := s.Now().Unix()
	changed := false
	if r == nil {
		rs, err := s.store.ListResponses(id)
		if err != nil {
			return nil, err
		}
		if len(rs) >= core.MaxParticipants {
			return nil, errUnprocessable("limit_exceeded", "at most 64 participants")
		}
		r = &Response{Key: RespKey(id, actor), PollID: id, UserID: actor, CreatedAt: now}
		changed = true
	}
	if r.Name != in.Name {
		r.Name, changed = in.Name, true
	}
	for _, m := range in.Set {
		want := ""
		if m.Mark != nil {
			want = *m.Mark
		}
		if (want == "yes") == has(r.Yes, m.Start) && (want == "maybe") == has(r.Maybe, m.Start) {
			continue
		}
		changed = true
		r.Yes, r.Maybe = remove(r.Yes, m.Start), remove(r.Maybe, m.Start)
		switch want {
		case "yes":
			r.Yes = append(r.Yes, m.Start)
		case "maybe":
			r.Maybe = append(r.Maybe, m.Start)
		}
	}
	if changed {
		r.UpdatedAt = now
		if err := s.store.PutResponse(r); err != nil {
			return nil, err
		}
		if err := s.touch(p); err != nil {
			return nil, err
		}
	}
	rs, err := s.store.ListResponses(id)
	if err != nil {
		return nil, err
	}
	return &PatchResult{RespondedN: len(rs), Rev: p.Rev}, nil
}

func (s *Service) DeleteResponse(actor int64, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.loadVisible(id, actor)
	if err != nil {
		return err
	}
	if reason, e := s.closedReason(p); e != nil {
		return e
	} else if reason != "" {
		return errClosed(reason)
	}
	r, err := s.store.GetResponse(id, actor)
	if err != nil {
		return err
	}
	if r == nil {
		return apiErr(404, "not_found", "no response")
	}
	if err := s.store.DeleteResponse(id, actor); err != nil {
		return err
	}
	return s.touch(p)
}

// MyResponse is the caller's own marks.
type MyResponse struct {
	Name  string `json:"name"`
	Marks []Mark `json:"marks"`
}

// PollView is a poll with the caller's role and response.
type PollView struct {
	*Poll
	Role       string      `json:"role"`
	RespondedN int         `json:"responded_n"`
	MyResponse *MyResponse `json:"my_response,omitempty"`
}

func (s *Service) GetPoll(actor int64, id string) (*PollView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.loadVisible(id, actor)
	if err != nil {
		return nil, err
	}
	rs, err := s.store.ListResponses(id)
	if err != nil {
		return nil, err
	}
	v := &PollView{Poll: p, Role: "participant", RespondedN: len(rs)}
	if p.OrganizerID == actor {
		v.Role = "organizer"
	}
	for _, r := range rs {
		if r.UserID != actor {
			continue
		}
		mr := &MyResponse{Name: r.Name, Marks: []Mark{}}
		for _, st := range r.Yes {
			mr.Marks = append(mr.Marks, Mark{st, ptr("yes")})
		}
		for _, st := range r.Maybe {
			mr.Marks = append(mr.Marks, Mark{st, ptr("maybe")})
		}
		sort.Slice(mr.Marks, func(i, j int) bool { return mr.Marks[i].Start < mr.Marks[j].Start })
		v.MyResponse = mr
	}
	return v, nil
}

func ptr(s string) *string { return &s }

func (s *Service) ListPolls(state string, organizer int64) ([]*Poll, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.store.ListPolls()
	if err != nil {
		return nil, err
	}
	out := []*Poll{}
	for _, p := range all {
		if (state == "" || p.State == state) && (organizer == 0 || p.OrganizerID == organizer) && p.State != StateDraft {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt < out[j].CreatedAt || (out[i].CreatedAt == out[j].CreatedAt && out[i].ID < out[j].ID)
	})
	return out, nil
}

// Summary is the response to GET summary.
type Summary struct {
	RespondedN int      `json:"responded_n"`
	Rev        int64    `json:"rev"`
	Names      []string `json:"names,omitempty"`
}

func (s *Service) Summary(actor int64, id string) (*Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.loadVisible(id, actor)
	if err != nil {
		return nil, err
	}
	rs, err := s.sorted(id)
	if err != nil {
		return nil, err
	}
	out := &Summary{RespondedN: len(rs), Rev: p.Rev}
	if p.OrganizerID == actor || p.Reveal == RevealOpen {
		for _, r := range rs {
			out.Names = append(out.Names, r.Name)
		}
	}
	return out, nil
}

// sorted returns responses in stable order (creation time, then user id): the bit order of masks.
func (s *Service) sorted(id string) ([]*Response, error) {
	rs, err := s.store.ListResponses(id)
	if err != nil {
		return nil, err
	}
	sort.Slice(rs, func(i, j int) bool {
		if rs[i].CreatedAt != rs[j].CreatedAt {
			return rs[i].CreatedAt < rs[j].CreatedAt
		}
		return rs[i].UserID < rs[j].UserID
	})
	return rs, nil
}

// Candidate is a ranked meeting time.
type Candidate struct {
	Start  int64    `json:"start"`
	Dur    int64    `json:"dur"`
	YesN   int      `json:"yes_n"`
	MaybeN int      `json:"maybe_n"`
	Yes    []string `json:"yes,omitempty"`
	Maybe  []string `json:"maybe,omitempty"`
	Cant   []string `json:"cant,omitempty"`
}

type CandidatesResult struct {
	Rev        int64       `json:"rev"`
	Candidates []Candidate `json:"candidates"`
}

func allCandidates(p *Poll, rs []*Response) ([]core.Candidate, []core.Person) {
	people := make([]core.Person, len(rs))
	for i, r := range rs {
		people[i].Name = r.Name
		for _, st := range r.Yes {
			people[i].Slots = append(people[i].Slots, core.Slot{Start: st, Dur: int64(p.SlotStep), Mark: core.Yes})
		}
		for _, st := range r.Maybe {
			people[i].Slots = append(people[i].Slots, core.Slot{Start: st, Dur: int64(p.SlotStep), Mark: core.Maybe})
		}
	}
	return core.FindCandidates(people, core.Params{Dmin: p.Dmin, Dmax: p.Dmax, Align: p.Align / minuteStep}), people
}

func (s *Service) Candidates(actor int64, id string, limit int) (*CandidatesResult, error) {
	if limit < 1 || limit > 20 {
		limit = 5
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.loadVisible(id, actor)
	if err != nil {
		return nil, err
	}
	rs, err := s.sorted(id)
	if err != nil {
		return nil, err
	}
	voted := false
	for _, r := range rs {
		voted = voted || r.UserID == actor
	}
	var names bool
	switch {
	case p.OrganizerID == actor, p.Reveal == RevealOpen:
		names = true
	case p.Reveal == RevealAfterVote && voted:
	default:
		return nil, errForbidden()
	}
	cands, people := allCandidates(p, rs)
	if len(cands) > limit {
		cands = cands[:limit]
	}
	out := &CandidatesResult{Rev: p.Rev, Candidates: []Candidate{}}
	for _, c := range cands {
		x := Candidate{Start: c.Start, Dur: c.Dur, YesN: c.Yes, MaybeN: c.Maybe}
		if names {
			x.Yes, x.Maybe = c.YesNames(people), c.MaybeNames(people)
			for i := range people {
				if (c.YesMask|c.MaybeMask)&(1<<uint(i)) == 0 {
					x.Cant = append(x.Cant, people[i].Name)
				}
			}
		}
		out.Candidates = append(out.Candidates, x)
	}
	return out, nil
}

type FinalizeInput struct {
	Start     int64 `json:"start"`
	Dur       int64 `json:"dur"`
	ExpectRev int64 `json:"expect_rev"`
}

type FinalizeResult struct {
	Poll         *Poll `json:"poll"`
	InCandidates bool  `json:"in_candidates"`
}

func (s *Service) Finalize(actor int64, id string, in FinalizeInput) (*FinalizeResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.loadVisible(id, actor)
	if err != nil {
		return nil, err
	}
	if p.OrganizerID != actor {
		return nil, errNotOrganizer()
	}
	switch p.State {
	case StateDraft:
		return nil, errState("poll is not published yet")
	case StateFinalized, StateCancelled:
		return nil, errClosed(p.State)
	}
	if in.Start%minuteStep != 0 || in.Dur%minuteStep != 0 {
		return nil, errUnprocessable("bad_step", "start and dur must be multiples of 15")
	}
	if in.Dur < minuteStep || in.Dur > maxMeetingMin {
		return nil, errUnprocessable("bad_duration", "dur must be 15 minutes to 8 hours")
	}
	if in.ExpectRev != p.Rev {
		return nil, apiErr(409, "rev_conflict", "poll changed").with("rev", p.Rev)
	}
	for c := in.Start; c < in.Start+in.Dur; c += minuteStep {
		covered := false
		for _, st := range p.Slots {
			if c >= st && c < st+int64(p.SlotStep) {
				covered = true
				break
			}
		}
		if !covered {
			return nil, errUnprocessable("slot_not_offered", "the time is outside the offered slots")
		}
	}
	rs, err := s.sorted(id)
	if err != nil {
		return nil, err
	}
	cands, _ := allCandidates(p, rs)
	inC := false
	for _, c := range cands {
		if c.Start == in.Start && c.Dur == in.Dur {
			inC = true
		}
	}
	p.State, p.Final = StateFinalized, &Final{Start: in.Start, Dur: in.Dur}
	if err := s.touch(p); err != nil {
		return nil, err
	}
	return &FinalizeResult{Poll: p, InCandidates: inC}, nil
}

func (s *Service) Cancel(actor int64, id string) (*Poll, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.loadVisible(id, actor)
	if err != nil {
		return nil, err
	}
	if p.OrganizerID != actor {
		return nil, errNotOrganizer()
	}
	switch p.State {
	case StateCancelled:
		return p, nil
	case StateFinalized:
		return nil, errState("poll is already finalized")
	}
	p.State = StateCancelled
	return p, s.touch(p)
}

// DeleteUser removes the user's responses and the polls they organise.
func (s *Service) DeleteUser(actor int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.store.ListPolls()
	if err != nil {
		return err
	}
	for _, p := range all {
		if p.OrganizerID == actor {
			if err := s.deletePollLocked(p.ID); err != nil {
				return err
			}
		}
	}
	rs, err := s.store.ListUserResponses(actor)
	if err != nil {
		return err
	}
	for _, r := range rs {
		p, err := s.store.GetPoll(r.PollID)
		if err != nil {
			return err
		}
		if err := s.store.DeleteResponse(r.PollID, actor); err != nil {
			return err
		}
		if p != nil {
			if err := s.touch(p); err != nil {
				return err
			}
		}
	}
	return nil
}

// Idempotent runs fn once per (scope, key). A repeat with the same request returns the stored reply,
// the same key with another request is rejected with 422. Calls are serialised.
func (s *Service) Idempotent(scope, key, reqHash string, fn func() (int, []byte, error)) (int, []byte, error) {
	s.idemMu.Lock()
	defer s.idemMu.Unlock()
	sum := sha256.Sum256([]byte(scope + "\x00" + key))
	k := hex.EncodeToString(sum[:])
	s.mu.Lock()
	rec, err := s.store.GetIdem(k)
	s.mu.Unlock()
	if err != nil {
		return 0, nil, err
	}
	if rec != nil && rec.ExpiresAt > s.Now().Unix() {
		if rec.RequestHash != reqHash {
			return 0, nil, errUnprocessable("bad_request", "Idempotency-Key was used with another request").with("reason", "idempotency_key_reuse")
		}
		return rec.Status, rec.Body, nil
	}
	status, body, err := fn()
	if err != nil {
		return 0, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return status, body, s.store.PutIdem(&Idem{Key: k, RequestHash: reqHash, Status: status, Body: body, ExpiresAt: s.Now().Add(idemTTL).Unix()})
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
