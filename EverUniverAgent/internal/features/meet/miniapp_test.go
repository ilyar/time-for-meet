package meet

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/EverUniver/Agent/internal/i18n"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	if s.b.State.TZ(bob.ID) != "Asia/Tokyo" {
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

// the page sends the zone of the device, the bot never asks for it
func TestMiniAppStoresDeviceZone(t *testing.T) {
	s := newScene(t)
	mux := http.NewServeMux()
	(&MiniApp{Meet: s.b, Token: "tok", MaxAge: time.Hour}).Mount(mux)
	post := func(tz string) int {
		r := httptest.NewRequest("POST", "/app/api/tz", strings.NewReader(`{"tz":"`+tz+`"}`))
		r.Header.Set("Authorization", "tma "+initFor("tok", s.now, bob.ID, "Bob", "tz"))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	if post("Europe/Prague") != 200 || s.b.State.TZ(bob.ID) != "Europe/Prague" {
		t.Fatal("zone not stored")
	}
	if post("Not/AZone") != 400 || s.b.State.TZ(bob.ID) != "Europe/Prague" {
		t.Fatal("a bad zone must be refused")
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
