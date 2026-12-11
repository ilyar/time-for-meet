package meet

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/EverUniver/Agent/internal/i18n"
	"github.com/EverUniver/Agent/internal/telegram"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func signInit(token string, kv map[string]string) string {
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, k+"="+kv[k])
	}
	m := hmac.New(sha256.New, []byte("WebAppData"))
	m.Write([]byte(token))
	h := hmac.New(sha256.New, m.Sum(nil))
	h.Write([]byte(strings.Join(parts, "\n")))
	v := url.Values{}
	for k, x := range kv {
		v.Set(k, x)
	}
	v.Set("hash", hex.EncodeToString(h.Sum(nil)))
	return v.Encode()
}

func initFor(token string, now time.Time, id int64, name, poll string) string {
	u, _ := json.Marshal(map[string]any{"id": id, "first_name": name})
	return signInit(token, map[string]string{"auth_date": strconv.FormatInt(now.Unix(), 10), "user": string(u), "start_param": poll})
}

func TestValidateInitData(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	raw := initFor("tok", now, 5, "Eve", "p1")
	d, err := ValidateInitData(raw, "tok", time.Hour, now)
	if err != nil || d.UserID != 5 || d.Name != "Eve" || d.StartParm != "p1" {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := ValidateInitData(raw, "other", time.Hour, now); err == nil {
		t.Fatal("wrong token accepted")
	}
	if _, err := ValidateInitData(strings.Replace(raw, "Eve", "Mal", 1), "tok", time.Hour, now); err == nil {
		t.Fatal("tampered data accepted")
	}
	if _, err := ValidateInitData(raw, "tok", time.Hour, now.Add(2*time.Hour)); err == nil {
		t.Fatal("stale data accepted")
	}
}

func TestMiniAppSaveUpdatesCard(t *testing.T) {
	s := newScene(t)
	poll := s.publishPoll()
	card := s.b.State.Card(poll)
	app := &MiniApp{Meet: s.b, Token: "tok", MaxAge: time.Hour}
	mux := http.NewServeMux()
	app.Mount(mux)
	call := func(path, auth, body string) (int, map[string]any) {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Authorization", "tma "+auth)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	if code, _ := call("/app/api/poll", "garbage", ""); code != 401 {
		t.Fatalf("code %d", code)
	}
	good := initFor("tok", s.now, bob.ID, "Bob", poll)
	code, m := call("/app/api/poll", good, "")
	if code != 200 || m["title"] != "Синк команды" {
		t.Fatalf("%d %v", code, m)
	}
	slot := int64(m["slots"].([]any)[0].(float64))
	body, _ := json.Marshal(map[string]any{"marks": map[string]string{strconv.FormatInt(slot, 10): "yes"}, "tz": "Asia/Tokyo"})
	if code, m := call("/app/api/save", good, string(body)); code != 200 || m["responded"].(float64) != 1 {
		t.Fatalf("%d %v", code, m)
	}
	waitFor(t, "card counter", func() bool { return strings.Contains(s.tg.msg(card.MessageID).Text, "Ответили: 1") })
	if s.b.State.TZ(context.Background(), bob.ID) != "Asia/Tokyo" {
		t.Fatal("device timezone not stored")
	}
	_, m = call("/app/api/poll", good, "")
	if m["marks"].(map[string]any)[strconv.FormatInt(slot, 10)] != "yes" {
		t.Fatalf("mark not returned: %v", m["marks"])
	}
}

func TestCardHasCalendarButton(t *testing.T) {
	s := newScene(t)
	s.b.AppLink = "https://t.me/EverUniverAgent/meet"
	k := s.b.cardKeyboard(i18n.English, "abc")
	b, _ := json.Marshal(k)
	if !strings.Contains(string(b), `"url":"https://t.me/EverUniverAgent/meet?startapp=abc"`) {
		t.Fatalf("%s", b)
	}
}

func TestMiniAppCORS(t *testing.T) {
	s := newScene(t)
	app := &MiniApp{Meet: s.b, Token: "tok", MaxAge: time.Hour, AllowOrigin: "https://ilyar.github.io"}
	mux := http.NewServeMux()
	app.Mount(mux)
	for origin, want := range map[string]string{"https://ilyar.github.io": "https://ilyar.github.io", "https://evil.example": ""} {
		r := httptest.NewRequest("OPTIONS", "/app/api/save", nil)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != want || w.Code != 204 {
			t.Fatalf("%s: %q %d", origin, got, w.Code)
		}
	}
}

// /meet with the Mini App configured sends the organizer into the Mini App, which creates the meeting with the zone of the device
func TestMeetCreatedInTheMiniApp(t *testing.T) {
	s := newScene(t)
	s.b.AppLink = "https://t.me/EverUniverAgent/meet"
	s.text(ann, "/meet Sync")
	b, _ := json.Marshal(s.tg.sent[0].Keyboard)
	m := regexp.MustCompile(`"url":"https://t.me/EverUniverAgent/meet\?startapp=(w_[0-9a-f]+)"`).FindStringSubmatch(string(b))
	if m == nil {
		t.Fatalf("no Mini App link: %s", b)
	}
	mux := http.NewServeMux()
	(&MiniApp{Meet: s.b, Token: "tok", MaxAge: time.Hour}).Mount(mux)
	call := func(path string, user telegram.User, body string) (int, map[string]any) {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Authorization", "tma "+initFor("tok", s.now, user.ID, user.FirstName, m[1]))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if code, _ := call("/app/api/wizard", bob, ""); code != 404 {
		t.Fatalf("a stranger opened the wizard: %d", code)
	}
	if code, out := call("/app/api/wizard", ann, ""); code != 200 || out["title"] != "Sync" {
		t.Fatalf("%d %v", code, out)
	}
	if code, _ := call("/app/api/create", ann, `{"title":"Sync","dur":60,"days":[],"preset":"f","deadline":0,"tz":"Asia/Tokyo"}`); code != 422 {
		t.Fatalf("a meeting without days must be refused: %d", code)
	}
	// 2026-12-14 10:00 UTC is 19:00 in Tokyo, so the zone of the device decides which hours exist today
	body := `{"title":"Sync","dur":60,"days":["2026-12-15","2026-12-16"],"preset":"f","deadline":24,"tz":"Asia/Tokyo"}`
	if code, out := call("/app/api/create", ann, body); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	if s.b.State.TZ(context.Background(), ann.ID) != "Asia/Tokyo" {
		t.Fatal("device zone not stored")
	}
	var card *Card
	for _, c := range s.b.State.cards {
		card = c
	}
	if card == nil || card.OrganizerID != ann.ID {
		t.Fatalf("no card: %+v", card)
	}
	v, err := s.b.TFM.GetPoll(context.Background(), ann.ID, card.PollID)
	if err != nil || v.TZ != "Asia/Tokyo" || v.State != "open" || len(v.Slots) != 24 {
		t.Fatalf("%v %+v", err, v)
	}
	if code, _ := call("/app/api/create", ann, body); code != 404 {
		t.Fatalf("a published wizard must not be reused: %d", code)
	}
}

// when the device gives no usable IANA zone, the offset from UTC is the fallback
func TestDeviceZoneFallsBackToOffset(t *testing.T) {
	n := func(v int) *int { return &v }
	for _, c := range []struct {
		name string
		off  *int
		want string
	}{
		{"Europe/Prague", n(60), "Europe/Prague"}, {"", n(180), "Etc/GMT-3"}, {"Not/AZone", n(-300), "Etc/GMT+5"}, {"", n(0), "UTC"},
		{"", n(330), "Asia/Kolkata"}, {"", n(37), ""}, {"", nil, ""}, {"", n(900), ""},
	} {
		if got := deviceZone(c.name, c.off); got != c.want {
			t.Errorf("%q %v: %q, want %q", c.name, c.off, got, c.want)
		}
		if got := deviceZone(c.name, c.off); got != "" {
			if _, err := time.LoadLocation(got); err != nil {
				t.Errorf("%q is not a zone Go can load", got)
			}
		}
	}
}

// without the Mini App there is no wizard, /meet says so instead of falling back to buttons
func TestMeetWithoutMiniApp(t *testing.T) {
	s := newScene(t)
	s.text(ann, "/meet Sync")
	if len(s.tg.sent) != 1 || len(s.tg.sent[0].Keyboard) != 0 || !strings.Contains(s.tg.sent[0].Text, "недоступно") {
		t.Fatalf("%+v", s.tg.sent)
	}
}

// The agent keeps no database: a new State reads the cards back from the poll meta of the service
func TestCardsSurviveRestartThroughServiceMeta(t *testing.T) {
	s := newScene(t)
	poll := s.publishPoll()
	card := s.b.State.Card(poll)
	card.Awaiting, card.PropStart, card.PropDur, card.Notified = true, 123, 60, true
	s.b.State.PutCard(card)
	s.b.State.SetTZ(context.Background(), ann.ID, "Europe/Berlin")
	s.b.State.Flush()

	fresh := NewRemoteState(s.b.TFM)
	if fresh.Card(poll) != nil {
		t.Fatal("a fresh state must be empty")
	}
	if err := fresh.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := fresh.Card(poll)
	if got == nil || got.ChatID != card.ChatID || got.MessageID != card.MessageID || got.OrganizerID != ann.ID ||
		!got.Awaiting || got.PropStart != 123 || got.PropDur != 60 || !got.Notified || got.Lang != card.Lang || got.Title != card.Title {
		t.Fatalf("card lost: %+v want %+v", got, card)
	}
	if tz := fresh.TZ(context.Background(), ann.ID); tz != "Europe/Berlin" {
		t.Fatalf("zone lost: %q", tz)
	}
	fresh.MigrateChat(card.ChatID, -777)
	fresh.Flush()
	again := NewRemoteState(s.b.TFM)
	_ = again.Load(context.Background())
	if c := again.Card(poll); c == nil || c.ChatID != -777 {
		t.Fatalf("migration not stored: %+v", c)
	}
}
