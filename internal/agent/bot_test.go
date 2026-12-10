package agent

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ilyar/time-for-meet/internal/tfm"
)

type eph struct {
	Text string
	KB   Keyboard
}

type fakeTG struct {
	mu      sync.Mutex
	nextMsg int
	nextEph int64
	msgs    map[int]*eph   // public messages
	ephs    map[int64]*eph // ephemeral messages
	docs    []string
	answers []string
	sent    []SendParams
}

func newFake() *fakeTG {
	return &fakeTG{nextMsg: 100, nextEph: 5000, msgs: map[int]*eph{}, ephs: map[int64]*eph{}}
}

func (f *fakeTG) Send(_ context.Context, p SendParams) (*Sent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, p)
	e := &eph{p.Text, p.Keyboard}
	if p.Ephemeral != nil {
		if p.Ephemeral.CallbackQueryID == "" {
			return nil, &APIError{Code: 400, Description: "Bad Request: BOT_NOT_ADMIN"}
		}
		f.nextEph++
		f.ephs[f.nextEph] = e
		return &Sent{EphemeralMessageID: f.nextEph}, nil
	}
	f.nextMsg++
	f.msgs[f.nextMsg] = e
	return &Sent{MessageID: f.nextMsg}, nil
}

func (f *fakeTG) EditText(_ context.Context, _ int64, id int, text string, k Keyboard) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs[id] = &eph{text, k}
	return nil
}

func (f *fakeTG) EditEphemeralText(_ context.Context, _, _, id int64, text string, k Keyboard) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.ephs[id]; !ok {
		return &APIError{Code: 400, Description: "ephemeral message not found"}
	}
	f.ephs[id] = &eph{text, k}
	return nil
}

func (f *fakeTG) EditEphemeralMarkup(_ context.Context, _, _, id int64, k Keyboard) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ephs[id].KB = k
	return nil
}

func (f *fakeTG) Answer(_ context.Context, _, text string, alert bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if text != "" {
		f.answers = append(f.answers, text)
	}
	return nil
}

func (f *fakeTG) SendDocument(_ context.Context, _ int64, _ int, name, caption string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.docs = append(f.docs, name+"|"+caption+"|"+string(data))
	return nil
}

func (f *fakeTG) msg(id int) *eph { f.mu.Lock(); defer f.mu.Unlock(); return f.msgs[id] }
func (f *fakeTG) e(id int64) *eph { f.mu.Lock(); defer f.mu.Unlock(); return f.ephs[id] }
func (f *fakeTG) lastAnswer() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.answers) == 0 {
		return ""
	}
	return f.answers[len(f.answers)-1]
}

const chat = int64(-1001)

type fakeLuma struct {
	ev  *LumaEvent
	err error
}

func (f *fakeLuma) Lookup(_ context.Context, link string) (*LumaEvent, error) { return f.ev, f.err }

type scene struct {
	luma *fakeLuma
	t    *testing.T
	b    *Bot
	tg   *fakeTG
	now  time.Time
	cq   int
}

func newScene(t *testing.T) *scene { return newSceneOver(t, false) }

const (
	agentID = int64(9107630308)
	tfmID   = int64(9239221102)
)

// newSceneOver builds the scene; with viaBot the agent reaches tfm through the bot-to-bot link
// (messages carried in-process), otherwise over HTTP.
func newSceneOver(t *testing.T, viaBot bool) *scene {
	httpSrv := tfm.NewServer(tfm.NewService(tfm.NewMemStore()), "sec", 0)
	srv := httptest.NewServer(httpSrv)
	t.Cleanup(srv.Close)
	s := &scene{t: t, tg: newFake(), now: time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)}
	st, _ := LoadState("")
	client := NewTFM(srv.URL, "sec")
	if viaBot {
		var bt *BotTransport
		bs := tfm.NewBotServer(httpSrv, "sec", agentID, func(ctx context.Context, chat int64, text string) error {
			go bt.OnMessage(tfmID, text)
			return nil
		})
		bs.MinGap = 0
		bt = NewBotTransport(tfmID, func(ctx context.Context, text string) error {
			go bs.OnMessage(ctx, agentID, 777, text)
			return nil
		})
		bt.throttle.Gap = 0
		client = NewTFMOver(bt)
	}
	s.luma = &fakeLuma{}
	s.b = NewBot(s.tg, client, st)
	s.b.Luma = s.luma
	s.b.Now = func() time.Time { return s.now }
	s.b.CardDelay = 0
	s.b.PatchDelay = 20 * time.Millisecond
	return s
}

func (s *scene) reply(from User, to int, text string) {
	s.b.Handle(context.Background(), Update{Message: &Message{MessageID: 2, From: &from, Chat: Chat{ID: chat, Type: "supergroup"}, Text: text, ReplyToMessage: &Message{MessageID: to}}})
}

func (s *scene) text(from User, text string) {
	s.b.Handle(context.Background(), Update{Message: &Message{MessageID: 1, From: &from, Chat: Chat{ID: chat, Type: "supergroup"}, Text: text}})
}

// tap presses the button with the given data; ephID is the ephemeral message it sits in (0 for public ones).
func (s *scene) tap(from User, data string, ephID int64) {
	s.cq++
	s.b.Handle(context.Background(), Update{CallbackQuery: &CallbackQuery{ID: fmt.Sprint("cq", s.cq), From: from, Data: data,
		Message: &Message{Chat: Chat{ID: chat, Type: "supergroup"}, EphemeralMessageID: ephID}}})
}

func findBtn(k Keyboard, contains string) string {
	for _, r := range k {
		for _, b := range r {
			if strings.Contains(b.Text, contains) {
				return b.Data
			}
		}
	}
	return ""
}

func (s *scene) lastEphID() int64 {
	s.tg.mu.Lock()
	defer s.tg.mu.Unlock()
	var max int64
	for id := range s.tg.ephs {
		if id > max {
			max = id
		}
	}
	return max
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout: %s", what)
}

var (
	ann = User{ID: 1, FirstName: "Ann"}
	bob = User{ID: 2, FirstName: "Bob"}
	cy  = User{ID: 3, FirstName: "Cy"}
)

// publishPollAgain publishes one more poll for Ann in the same scene and returns its id.
func (s *scene) publishPollAgain() string {
	known := map[string]bool{}
	for id := range s.b.State.Cards {
		known[id] = true
	}
	s.tg.sent = nil
	s.text(ann, "/meet Второй")
	start := findBtn(s.tg.sent[0].Keyboard, "Настроить")
	s.tap(ann, start, 0)
	w := s.lastEphID()
	s.tap(ann, wcb("y", strings.Split(start, "|")[2], "1"), w)
	s.tap(ann, findBtn(s.tg.e(w).KB, "Опубликовать"), w)
	for id := range s.b.State.Cards {
		if !known[id] {
			return id
		}
	}
	s.t.Fatal("second poll was not published")
	return ""
}

// publishPoll runs /meet and the wizard for Ann; returns the poll id.
func (s *scene) publishPoll(extra ...string) string {
	t := s.t
	s.text(ann, "/meet@EverUniverAgent Синк команды")
	if len(s.tg.sent) == 0 {
		t.Fatal("no wizard prompt")
	}
	prompt := s.tg.sent[0]
	start := findBtn(prompt.Keyboard, "Настроить")
	if start == "" {
		t.Fatalf("no start button: %+v", prompt.Keyboard)
	}
	s.tap(bob, start, 0)
	if !strings.Contains(s.tg.lastAnswer(), "Настраивает Ann") {
		t.Fatalf("a stranger opened the wizard: %q", s.tg.lastAnswer())
	}
	s.tap(ann, start, 0)
	w := s.lastEphID()
	if !strings.Contains(s.tg.e(w).Text, "каком городе") {
		t.Fatalf("expected the city question: %q", s.tg.e(w).Text)
	}
	s.tap(ann, findBtn(s.tg.e(w).KB, "Берлин"), w)
	if !strings.Contains(s.tg.e(w).Text, "Europe/Berlin") {
		t.Fatalf("zone not applied: %q", s.tg.e(w).Text)
	}
	s.tap(ann, findBtn(s.tg.e(w).KB, "Опубликовать"), w)
	if !strings.Contains(s.tg.lastAnswer(), "хотя бы один день") {
		t.Fatalf("empty publish must be refused: %q", s.tg.lastAnswer())
	}
	for _, d := range []int{1, 2} {
		s.tap(ann, wcb("y", strings.Split(findBtn(s.tg.e(w).KB, "Опубликовать"), "|")[2], itoa(d)), w)
	}
	s.tap(ann, findBtn(s.tg.e(w).KB, "9–21"), w)
	s.tap(ann, findBtn(s.tg.e(w).KB, "24 ч"), w)
	s.tap(ann, findBtn(s.tg.e(w).KB, "Опубликовать"), w)
	// the card is the last public message
	var id string
	for _, c := range s.b.State.Cards {
		id = c.PollID
	}
	if id == "" {
		t.Fatalf("no card saved; wizard: %q", s.tg.e(w).Text)
	}
	return id
}

func TestFullScenario(t *testing.T) { runFullScenario(t, newScene(t)) }

func TestFullScenarioOverBotLink(t *testing.T) { runFullScenario(t, newSceneOver(t, true)) }

func runFullScenario(t *testing.T, s *scene) {
	poll := s.publishPoll()
	card := s.b.State.Card(poll)
	if txt := s.tg.msg(card.MessageID).Text; !strings.Contains(txt, "Синк команды") || !strings.Contains(txt, "Ответили: 0") {
		t.Fatalf("card: %q", txt)
	}

	// Bob picks two hours on day 1; the card counter follows
	s.tap(bob, Callback{poll, OpOpen, ""}.Encode(), 0)
	pb := s.lastEphID()
	kb := s.tg.e(pb).KB
	if kb.Count() > 40 {
		t.Fatalf("%d buttons", kb.Count())
	}
	t10 := findBtn(kb, "✕ 10:00")
	t11 := findBtn(kb, "✕ 11:00")
	s.tap(bob, t10, pb)
	s.tap(bob, t11, pb)
	s.tap(bob, t11, pb) // yes -> maybe
	if findBtn(s.tg.e(pb).KB, "✅ 10:00") == "" || findBtn(s.tg.e(pb).KB, "❓ 11:00") == "" {
		t.Fatalf("marks are not shown: %+v", s.tg.e(pb).KB[1])
	}
	waitFor(t, "card counter", func() bool { return strings.Contains(s.tg.msg(card.MessageID).Text, "Ответили: 1") })

	// Cy: all day, then reset, then "can't attend"
	s.tap(cy, Callback{poll, OpOpen, ""}.Encode(), 0)
	pc := s.lastEphID()
	s.tap(cy, findBtn(s.tg.e(pc).KB, "Весь день"), pc)
	if findBtn(s.tg.e(pc).KB, "✅ 10:00") == "" || findBtn(s.tg.e(pc).KB, "✕") != "" && strings.Count(s.tg.e(pc).KB[1][0].Text, "✕") > 0 {
		t.Fatalf("all day failed: %+v", s.tg.e(pc).KB[1])
	}
	s.tap(cy, findBtn(s.tg.e(pc).KB, "Сбросить"), pc)
	s.tap(cy, findBtn(s.tg.e(pc).KB, "Не смогу"), pc)
	s.tap(cy, findBtn(s.tg.e(pc).KB, "Готово"), pc)
	if !strings.Contains(s.tg.e(pc).Text, "ответ сохранён") {
		t.Fatalf("done text: %q", s.tg.e(pc).Text)
	}
	waitFor(t, "two answers", func() bool { return strings.Contains(s.tg.msg(card.MessageID).Text, "Ответили: 2") })

	// a participant cannot see the results, the organizer can
	s.tap(bob, Callback{poll, OpSummary, ""}.Encode(), 0)
	if !strings.Contains(s.tg.lastAnswer(), "организатор") {
		t.Fatalf("participant got results: %q", s.tg.lastAnswer())
	}
	s.tap(ann, Callback{poll, OpSummary, ""}.Encode(), 0)
	sm := s.lastEphID()
	txt := s.tg.e(sm).Text
	if !strings.Contains(txt, "✅ Bob") || !strings.Contains(txt, "✕ Cy") {
		t.Fatalf("summary: %q", txt)
	}
	// pick the first candidate and confirm
	s.tap(ann, findBtn(s.tg.e(sm).KB, "1"), sm)
	if !strings.Contains(s.tg.e(sm).Text, "Назначить встречу") {
		t.Fatalf("confirm: %q", s.tg.e(sm).Text)
	}
	s.tap(ann, findBtn(s.tg.e(sm).KB, "Назначить"), sm)
	if !strings.Contains(s.tg.e(sm).Text, "Создайте событие в Luma") {
		t.Fatalf("no Luma instructions: %q", s.tg.e(sm).Text)
	}
	waitFor(t, "awaiting card", func() bool {
		return strings.Contains(s.tg.msg(card.MessageID).Text, "создаёт событие в Luma")
	})
	// a stranger's link and an unrelated message change nothing
	s.text(bob, "https://luma.com/k3nk5232")
	s.text(ann, "всем привет")
	if strings.Contains(s.tg.msg(card.MessageID).Text, "назначена") || len(s.tg.docs) != 0 {
		t.Fatal("finalized without the organizer's link")
	}
	// the organizer sends the link as a reply to the card
	s.luma.ev = &LumaEvent{URL: "https://luma.com/k3nk5232", Title: "Синк", Location: "Google Meet"}
	s.reply(ann, card.MessageID, "вот событие https://luma.com/k3nk5232")
	waitFor(t, "final card", func() bool { return strings.Contains(s.tg.msg(card.MessageID).Text, "luma.com/k3nk5232") })
	final := s.tg.msg(card.MessageID).Text
	if !strings.Contains(final, "Google Meet") || strings.Contains(final, "⚠") || s.tg.msg(card.MessageID).KB != nil {
		t.Fatalf("card after finalize: %q", final)
	}
	if len(s.tg.docs) != 1 || !strings.Contains(s.tg.docs[0], "BEGIN:VEVENT") || !strings.Contains(s.tg.docs[0], "luma.com/k3nk5232") {
		t.Fatalf("ics: %v", s.tg.docs)
	}
	// answers after finalization are refused
	s.tap(bob, t10, pb)
	waitFor(t, "closed warning on the picker", func() bool { return strings.Contains(s.tg.e(pb).Text, "закрыт") })
}

func TestDeadlineMessage(t *testing.T) {
	s := newScene(t)
	poll := s.publishPoll()
	s.now = s.now.Add(25 * time.Hour)
	before := len(s.tg.sent)
	s.b.CheckDeadlines(context.Background())
	if len(s.tg.sent) != before+1 || !strings.Contains(s.tg.sent[before].Text, "закрыт") || findBtn(s.tg.sent[before].Keyboard, "Итоги") == "" {
		t.Fatalf("deadline message missing: %+v", s.tg.sent[before:])
	}
	s.b.CheckDeadlines(context.Background())
	if len(s.tg.sent) != before+1 {
		t.Fatal("deadline message was posted twice")
	}
	s.tap(bob, Callback{poll, OpOpen, ""}.Encode(), 0)
	if !strings.Contains(s.tg.lastAnswer(), "вышло") {
		t.Fatalf("late open: %q", s.tg.lastAnswer())
	}
}

func TestStaleAndForeignCallbacks(t *testing.T) {
	s := newScene(t)
	s.tap(bob, "garbage", 0)
	s.tap(bob, "abcdefghijk2|o", 0) // a poll that does not exist
	if !strings.Contains(s.tg.lastAnswer(), "не найден") {
		t.Fatalf("%q", s.tg.lastAnswer())
	}
	s.tap(bob, "w|y|nosuch|1", 0)
	if !strings.Contains(s.tg.lastAnswer(), "неактуальна") {
		t.Fatalf("%q", s.tg.lastAnswer())
	}
}

func TestMeetInPrivateAndICS(t *testing.T) {
	s := newScene(t)
	s.b.Handle(context.Background(), Update{Message: &Message{From: &ann, Chat: Chat{ID: 1, Type: "private"}, Text: "/meet x"}})
	if len(s.tg.sent) != 1 || !strings.Contains(s.tg.sent[0].Text, "групповом") {
		t.Fatalf("%+v", s.tg.sent)
	}
	ics := string(ICS("id", "Тема; с, запятой", "строка1\nстрока2 "+strings.Repeat("я", 100), s.now.Unix()/60, 60, s.now))
	for _, want := range []string{"BEGIN:VCALENDAR", "DTSTART:20", "SUMMARY:Тема\\; с\\, запятой", "\\n"} {
		if !strings.Contains(ics, want) {
			t.Errorf("ics lacks %q:\n%s", want, ics)
		}
	}
	for _, l := range strings.Split(ics, "\r\n") {
		if len(l) > 75 {
			t.Errorf("line over 75 octets: %d", len(l))
		}
	}
}

type countingTransport struct {
	Transport
	mu      sync.Mutex
	patches int
}

func (c *countingTransport) Do(ctx context.Context, user int64, method, path string, body []byte, idem string) (int, []byte, error) {
	if method == "PATCH" {
		c.mu.Lock()
		c.patches++
		c.mu.Unlock()
	}
	return c.Transport.Do(ctx, user, method, path, body, idem)
}

func TestRapidTapsBecomeOnePatch(t *testing.T) {
	s := newScene(t)
	ct := &countingTransport{Transport: s.b.TFM.T}
	s.b.TFM.T = ct
	s.b.PatchDelay = 300 * time.Millisecond
	poll := s.publishPoll()
	s.tap(bob, Callback{poll, OpOpen, ""}.Encode(), 0)
	pb := s.lastEphID()
	tap := findBtn(s.tg.e(pb).KB, "✕ 10:00")
	for i := 0; i < 20; i++ { // 20 taps in a row: yes, maybe, none, ...
		s.tap(bob, tap, pb)
	}
	// 20 taps = 6 full cycles + 2: the slot ends as "maybe"; the screen shows it at once
	if findBtn(s.tg.e(pb).KB, "❓ 10:00") == "" {
		t.Fatalf("screen is behind the taps: %+v", s.tg.e(pb).KB[1])
	}
	waitFor(t, "one patch", func() bool { ct.mu.Lock(); defer ct.mu.Unlock(); return ct.patches >= 1 })
	time.Sleep(400 * time.Millisecond)
	ct.mu.Lock()
	defer ct.mu.Unlock()
	if ct.patches != 1 {
		t.Fatalf("%d PATCH requests for 20 taps", ct.patches)
	}
}

func TestChatMigrationKeepsCards(t *testing.T) {
	s := newScene(t)
	poll := s.publishPoll()
	s.b.Handle(context.Background(), Update{Message: &Message{Chat: Chat{ID: chat, Type: "group"}, MigrateToChatID: -1009999}})
	if c := s.b.State.Card(poll); c == nil || c.ChatID != -1009999 {
		t.Fatalf("card was not moved: %+v", c)
	}
}

func TestDSTBoundaryWindows(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Berlin")
	now := time.Date(2026, 3, 27, 8, 0, 0, 0, loc) // Friday; the clocks go forward on Sunday 29 March
	w := &wizard{Preset: "f", Days: map[int]bool{1: true, 2: true, 3: true}}
	slots := wizardSlots(w, loc, now)
	if len(slots) != 36 {
		t.Fatalf("%d slots, want 3 days x 12", len(slots))
	}
	p := PickerPoll{ID: "abcdefghijk2", Slots: slots, SlotStep: 60}
	days := Days(p, loc)
	if len(days) != 3 {
		t.Fatalf("%d days", len(days))
	}
	for _, d := range days {
		first, last := local(slots[d.Slots[0]], loc), local(slots[d.Slots[len(d.Slots)-1]], loc)
		if first.Hour() != 9 || last.Hour() != 20 || len(d.Slots) != 12 {
			t.Fatalf("%s: %s..%s, %d slots", d.Label, first, last, len(d.Slots))
		}
	}
	// Saturday 09:00 is UTC+1, Monday 09:00 is UTC+2: the UTC distance is 2 days minus 1 hour
	if d := slots[24] - slots[0]; d != 2*24*60-60 {
		t.Fatalf("UTC distance %d min", d)
	}
}

func TestLumaFailureCancelAndRestart(t *testing.T) {
	s := newScene(t)
	poll := s.publishPoll()
	card := s.b.State.Card(poll)
	s.tap(bob, Callback{poll, OpOpen, ""}.Encode(), 0)
	pb := s.lastEphID()
	s.tap(bob, findBtn(s.tg.e(pb).KB, "✕ 10:00"), pb)
	s.tap(bob, findBtn(s.tg.e(pb).KB, "Готово"), pb)
	s.tap(ann, Callback{poll, OpSummary, ""}.Encode(), 0)
	sm := s.lastEphID()
	s.tap(ann, findBtn(s.tg.e(sm).KB, "1"), sm)
	s.tap(ann, findBtn(s.tg.e(sm).KB, "Назначить"), sm)

	// Luma cannot read the link: the organizer is told, the meeting keeps waiting
	s.luma.err = errors.New("no such event")
	before := len(s.tg.sent)
	s.reply(ann, card.MessageID, "https://luma.com/zzzzzz")
	if len(s.tg.sent) != before+1 || !strings.Contains(s.tg.sent[before].Text, "Не получилось") || !s.b.State.Card(poll).Awaiting {
		t.Fatalf("lookup failure handling: %+v", s.tg.sent[before:])
	}
	// restart: the old poll closes, a new wizard opens for the same title
	s.tap(ann, findBtn(s.tg.e(sm).KB, "заново"), sm)
	waitFor(t, "old card marked", func() bool { return strings.Contains(s.tg.msg(card.MessageID).Text, "заново") })
	w := s.lastEphID()
	if !strings.Contains(s.tg.e(w).Text, "Синк команды") || findBtn(s.tg.e(w).KB, "Опубликовать") == "" {
		t.Fatalf("new wizard: %q", s.tg.e(w).Text)
	}
	if _, err := s.b.TFM.GetPoll(context.Background(), 1, poll); err != nil {
		t.Fatal(err)
	}
	// cancel on a second meeting
	poll2 := s.publishPollAgain()
	s.tap(ann, Callback{poll2, OpSummary, ""}.Encode(), 0)
	s.tap(ann, Callback{poll2, OpCancel, ""}.Encode(), 0)
	c2 := s.b.State.Card(poll2)
	waitFor(t, "cancelled card", func() bool { return strings.Contains(s.tg.msg(c2.MessageID).Text, "отменена") })
}

func TestApifyParsing(t *testing.T) {
	raw := []byte(`[{"api_id":"evt-1","event_page_url":"https://luma.com/other","event":{"name":"Другое"}},
	 {"api_id":"evt-2","event_page_url":"https://luma.com/k3nk5232","start_at":"2026-12-15T10:00:00.000Z",
	  "event":{"name":"Что может Harness","start_at":"2026-12-15T10:00:00.000Z","end_at":"2026-12-15T11:00:00.000Z","timezone":"Europe/Berlin","geo_address_info":{"full_address":"Berlin"}}}]`)
	ev, err := parseApifyItems(raw, "k3nk5232")
	if err != nil || ev.Title != "Что может Harness" || ev.Location != "Berlin" || ev.Start.Hour() != 10 || ev.TZ != "Europe/Berlin" {
		t.Fatalf("%v %+v", err, ev)
	}
	if _, err := parseApifyItems(raw, "nope"); err == nil {
		t.Fatal("found a missing event")
	}
	if l, slug, ok := FindLumaLink("смотри https://luma.com/k3nk5232?x=1 тут"); !ok || slug != "k3nk5232" || !strings.HasPrefix(l, "https://luma.com/") {
		t.Fatalf("%q %q %v", l, slug, ok)
	}
}
