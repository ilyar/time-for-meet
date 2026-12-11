package meet

import (
	"encoding/json"
	"github.com/EverUniver/Agent/internal/telegram"
	"github.com/ever-guild/time_for_meet_bot/client"
	"github.com/ever-guild/time_for_meet_bot/testkit"
	"net/http"
	"regexp"

	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type eph struct {
	Text string
	KB   telegram.Keyboard
}

type fakeTG struct {
	mu      sync.Mutex
	nextMsg int
	nextEph int64
	msgs    map[int]*eph   // public messages
	ephs    map[int64]*eph // ephemeral messages
	docs    []string
	answers []string
	sent    []telegram.SendParams
}

func newFake() *fakeTG {
	return &fakeTG{nextMsg: 100, nextEph: 5000, msgs: map[int]*eph{}, ephs: map[int64]*eph{}}
}

func (f *fakeTG) Send(_ context.Context, p telegram.SendParams) (*telegram.Sent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, p)
	e := &eph{p.Text, p.Keyboard}
	if p.Ephemeral != nil {
		if p.Ephemeral.CallbackQueryID == "" {
			return nil, &telegram.APIError{Code: 400, Description: "Bad Request: BOT_NOT_ADMIN"}
		}
		f.nextEph++
		f.ephs[f.nextEph] = e
		return &telegram.Sent{EphemeralMessageID: f.nextEph}, nil
	}
	f.nextMsg++
	f.msgs[f.nextMsg] = e
	return &telegram.Sent{MessageID: f.nextMsg}, nil
}

func (f *fakeTG) EditText(_ context.Context, _ int64, id int, text string, k telegram.Keyboard) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs[id] = &eph{text, k}
	return nil
}

func (f *fakeTG) EditEphemeralText(_ context.Context, _, _, id int64, text string, k telegram.Keyboard) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.ephs[id]; !ok {
		return &telegram.APIError{Code: 400, Description: "ephemeral message not found"}
	}
	f.ephs[id] = &eph{text, k}
	return nil
}

func (f *fakeTG) EditEphemeralMarkup(_ context.Context, _, _, id int64, k telegram.Keyboard) error {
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

type scene struct {
	t   *testing.T
	b   *Feature
	tg  *fakeTG
	now time.Time
	cq  int
}

func newScene(t *testing.T) *scene { return newSceneOver(t, false) }

const (
	agentID = int64(9107630308)
	tfmID   = int64(9239221102)
)

// newSceneOver builds the scene; with viaBot the agent reaches tfm through the bot-to-bot link
// (messages carried in-process), otherwise over HTTP
func newSceneOver(t *testing.T, viaBot bool) *scene {
	inst := testkit.New()
	srv := httptest.NewServer(inst.Handler)
	t.Cleanup(srv.Close)
	s := &scene{t: t, tg: newFake(), now: time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)}
	st := NewState()
	svc := client.NewHTTP(srv.URL, testkit.Secret)
	if viaBot {
		var bt *client.BotTransport
		serve := inst.BotLink(agentID, func(ctx context.Context, chat int64, text string) error {
			go bt.OnMessage(tfmID, text)
			return nil
		})
		bt = client.NewBotTransport(tfmID, func(ctx context.Context, text string) error {
			go serve(ctx, agentID, 777, text)
			return nil
		})
		bt.SetGap(0)
		svc = client.New(bt)
	}
	s.b = New(s.tg, svc, st)
	s.b.Now = func() time.Time { return s.now }
	s.b.CardDelay = 0
	s.b.PatchDelay = 20 * time.Millisecond
	return s
}

func (s *scene) reply(from telegram.User, to int, text string) {
	s.b.Handle(context.Background(), telegram.Update{Message: &telegram.Message{MessageID: 2, From: &from, Chat: telegram.Chat{ID: chat, Type: "supergroup"}, Text: text, ReplyToMessage: &telegram.Message{MessageID: to}}})
}

func (s *scene) text(from telegram.User, text string) {
	s.b.Handle(context.Background(), telegram.Update{Message: &telegram.Message{MessageID: 1, From: &from, Chat: telegram.Chat{ID: chat, Type: "supergroup"}, Text: text}})
}

// tap presses the button with the given data; ephID is the ephemeral message it sits in (0 for public ones)
func (s *scene) tap(from telegram.User, data string, ephID int64) {
	s.cq++
	s.b.Handle(context.Background(), telegram.Update{CallbackQuery: &telegram.CallbackQuery{ID: fmt.Sprint("cq", s.cq), From: from, Data: data,
		Message: &telegram.Message{Chat: telegram.Chat{ID: chat, Type: "supergroup"}, EphemeralMessageID: ephID}}})
}

func findBtn(k telegram.Keyboard, contains string) string {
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
	ann = telegram.User{ID: 1, FirstName: "Ann", LanguageCode: "ru"}
	bob = telegram.User{ID: 2, FirstName: "Bob", LanguageCode: "ru"}
	cy  = telegram.User{ID: 3, FirstName: "Cy", LanguageCode: "ru"}
)

const testAppLink = "https://t.me/EverUniverAgent/meet"

// miniCall calls the Mini App API as a user who opened the app with the given start parameter
func (s *scene) miniCall(startParam, path string, user telegram.User, body string) (int, map[string]any) {
	mux := http.NewServeMux()
	(&MiniApp{Meet: s.b, Token: "tok", MaxAge: time.Hour}).Mount(mux)
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Authorization", "tma "+initFor("tok", s.now, user.ID, user.FirstName, startParam))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

var setupLink = regexp.MustCompile(`"url":"` + regexp.QuoteMeta(testAppLink) + `\?startapp=(w_[0-9a-f]+)"`)

// createMeeting runs /meet and the wizard of the Mini App for Ann, whose device is in Berlin, and returns the poll id
func (s *scene) createMeeting(title string, days ...string) string {
	s.b.AppLink = testAppLink
	known := map[string]bool{}
	for id := range s.b.State.Cards {
		known[id] = true
	}
	s.tg.sent = nil
	s.text(ann, "/meet "+title)
	if len(s.tg.sent) == 0 {
		s.t.Fatal("no setup prompt")
	}
	kb, _ := json.Marshal(s.tg.sent[0].Keyboard)
	m := setupLink.FindStringSubmatch(string(kb))
	if m == nil {
		s.t.Fatalf("no Mini App link: %s", kb)
	}
	dj, _ := json.Marshal(days)
	body := fmt.Sprintf(`{"title":%q,"dur":60,"days":%s,"preset":"f","deadline":24,"tz":"Europe/Berlin"}`, title, dj)
	if code, out := s.miniCall(m[1], "/app/api/create", ann, body); code != 200 {
		s.t.Fatalf("create: %d %v", code, out)
	}
	for id := range s.b.State.Cards {
		if !known[id] {
			return id
		}
	}
	s.t.Fatal("the poll was not published")
	return ""
}

func (s *scene) publishPollAgain() string { return s.createMeeting("Второй", "2026-12-15") }

// publishPoll creates the standard meeting of the tests and returns the poll id
func (s *scene) publishPoll(extra ...string) string {
	return s.createMeeting("Синк команды", "2026-12-15", "2026-12-16")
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
	s.reply(ann, card.MessageID, "вот событие https://luma.com/k3nk5232")
	waitFor(t, "final card", func() bool { return strings.Contains(s.tg.msg(card.MessageID).Text, "luma.com/k3nk5232") })
	final := s.tg.msg(card.MessageID).Text
	if !strings.Contains(final, "Синк команды") || s.tg.msg(card.MessageID).KB != nil {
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
	// buttons of the removed button wizard are not claimed, the shell answers that they are outdated
	for _, data := range []string{"w|y|nosuch|1", "garbage"} {
		if s.b.Handle(context.Background(), telegram.Update{CallbackQuery: &telegram.CallbackQuery{ID: "x", From: bob, Data: data}}) {
			t.Fatalf("%q was claimed", data)
		}
	}
}

func TestMeetInPrivateAndICS(t *testing.T) {
	s := newScene(t)
	s.b.Handle(context.Background(), telegram.Update{Message: &telegram.Message{From: &ann, Chat: telegram.Chat{ID: 1, Type: "private"}, Text: "/meet x"}})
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
	client.Transport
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
	s.b.Handle(context.Background(), telegram.Update{Message: &telegram.Message{Chat: telegram.Chat{ID: chat, Type: "group"}, MigrateToChatID: -1009999}})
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

	// a message without a link does not finish the meeting
	s.reply(ann, card.MessageID, "сейчас создам событие")
	if !s.b.State.Card(poll).Awaiting {
		t.Fatal("the meeting stopped waiting for the link")
	}
	// restart: the old poll closes, a new setup link opens the wizard for the same title
	s.tap(ann, findBtn(s.tg.e(sm).KB, "заново"), sm)
	waitFor(t, "old card marked", func() bool { return strings.Contains(s.tg.msg(card.MessageID).Text, "заново") })
	w := s.lastEphID()
	kb, _ := json.Marshal(s.tg.e(w).KB)
	link := setupLink.FindStringSubmatch(string(kb))
	if !strings.Contains(s.tg.e(w).Text, "Синк команды") || link == nil {
		t.Fatalf("new wizard: %q %s", s.tg.e(w).Text, kb)
	}
	if code, out := s.miniCall(link[1], "/app/api/wizard", ann, ""); code != 200 || out["title"] != "Синк команды" {
		t.Fatalf("the wizard does not open for the same title: %d %v", code, out)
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

func TestFindLumaLink(t *testing.T) {
	if l, slug, ok := FindLumaLink("смотри https://luma.com/k3nk5232?x=1 тут"); !ok || slug != "k3nk5232" || !strings.HasPrefix(l, "https://luma.com/") {
		t.Fatalf("%q %q %v", l, slug, ok)
	}
	if _, _, ok := FindLumaLink("https://example.com/k3nk5232"); ok {
		t.Fatal("foreign link accepted")
	}
}

func TestScrubTokenFromErrors(t *testing.T) {
	tg := telegram.New("123:SECRET-TOKEN")
	tg.Base = "http://127.0.0.1:1" // nothing listens: the transport error contains the URL
	_, err := tg.GetMe(context.Background())
	if err == nil || strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("error leaks the token: %v", err)
	}
}
