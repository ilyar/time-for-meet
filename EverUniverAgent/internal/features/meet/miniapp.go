package meet

import (
	"github.com/EverUniver/Agent/internal/i18n"
	"github.com/ever-guild/time_for_meet_bot/api"

	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed web/index.html
var webFS embed.FS

// InitData is the validated payload Telegram hands to a Mini App
type InitData struct {
	UserID    int64
	Name      string
	StartParm string
	Lang      i18n.Lang
	AuthDate  time.Time
}

var errInitData = errors.New("bad init data")

// ValidateInitData checks the HMAC of the raw initData string (see core.telegram.org/bots/webapps#validating-data-received-via-the-mini-app)
func ValidateInitData(raw, botToken string, maxAge time.Duration, now time.Time) (*InitData, error) {
	vals, err := url.ParseQuery(raw)
	if err != nil {
		return nil, errInitData
	}
	got := vals.Get("hash")
	if got == "" {
		return nil, errInitData
	}
	vals.Del("hash")
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for i, k := range keys {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(k + "=" + vals.Get(k))
	}
	mac := hmac.New(sha256.New, []byte("WebAppData"))
	mac.Write([]byte(botToken))
	h := hmac.New(sha256.New, mac.Sum(nil))
	h.Write([]byte(sb.String()))
	want := hex.EncodeToString(h.Sum(nil))
	if !hmac.Equal([]byte(want), []byte(got)) {
		return nil, errInitData
	}
	ts, err := strconv.ParseInt(vals.Get("auth_date"), 10, 64)
	if err != nil {
		return nil, errInitData
	}
	d := &InitData{AuthDate: time.Unix(ts, 0), StartParm: vals.Get("start_param")}
	if now.Sub(d.AuthDate) > maxAge || d.AuthDate.Sub(now) > 5*time.Minute {
		return nil, errInitData
	}
	var u struct {
		ID       int64  `json:"id"`
		First    string `json:"first_name"`
		Last     string `json:"last_name"`
		Username string `json:"username"`
		IsBot    bool   `json:"is_bot"`
		Language string `json:"language_code"`
	}
	if json.Unmarshal([]byte(vals.Get("user")), &u) != nil || u.ID == 0 || u.IsBot {
		return nil, errInitData
	}
	d.UserID = u.ID
	d.Lang = i18n.Pick(u.Language)
	d.Name = strings.TrimSpace(u.First + " " + u.Last)
	if d.Name == "" {
		d.Name = u.Username
	}
	if d.Name == "" {
		d.Name = tt(d.Lang, "app.participant")
	}
	return d, nil
}

// MiniApp serves the calendar page and its small JSON API on top of the same tfm client as the chat UI
type MiniApp struct {
	Meet   *Feature
	Token  string
	MaxAge time.Duration
	// AllowOrigin is the origin of a separately hosted page (GitHub Pages) allowed to call the API; empty means same-origin only
	AllowOrigin string
}

// Mount registers the routes
func (m *MiniApp) Mount(mux *http.ServeMux) {
	mux.HandleFunc("GET /app/{$}", m.page)
	mux.HandleFunc("GET /app/config.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = w.Write([]byte(`window.MEET_API="";`))
	})
	mux.HandleFunc("OPTIONS /app/api/{op}", func(w http.ResponseWriter, r *http.Request) { m.cors(w, r); w.WriteHeader(204) })
	mux.HandleFunc("POST /app/api/poll", m.api(m.getPoll))
	mux.HandleFunc("POST /app/api/save", m.api(m.save))
	mux.HandleFunc("POST /app/api/wizard", m.api(m.openWizard))
	mux.HandleFunc("POST /app/api/create", m.api(m.createMeeting))
}

func (m *MiniApp) cors(w http.ResponseWriter, r *http.Request) {
	if m.AllowOrigin != "" && r.Header.Get("Origin") == m.AllowOrigin {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", m.AllowOrigin)
		h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		h.Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		h.Set("Access-Control-Max-Age", "600")
		h.Add("Vary", "Origin")
	}
}

func (m *MiniApp) page(w http.ResponseWriter, _ *http.Request) {
	b, _ := webFS.ReadFile("web/index.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline' https://telegram.org; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:")
	_, _ = w.Write(b)
}

type apiFn func(r *http.Request, d *InitData, body []byte) (any, int, string)

func (m *MiniApp) api(fn apiFn) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		m.cors(w, r)
		reply := func(status int, v any) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(v)
		}
		raw := strings.TrimPrefix(r.Header.Get("Authorization"), "tma ")
		d, err := ValidateInitData(raw, m.Token, m.MaxAge, m.Meet.Now())
		if err != nil {
			reply(401, map[string]string{"error": "unauthorized", "message": tt(i18n.English, "app.err.reopen")})
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		v, status, msg := fn(r, d, body)
		if msg != "" {
			reply(status, map[string]string{"error": "failed", "message": msg})
			return
		}
		reply(200, v)
	}
}

// wizardParam is the start parameter of a link that opens the wizard of a meeting, w_<wizard id>
func wizardParam(sp string) (string, bool) {
	id, ok := strings.CutPrefix(sp, "w_")
	return id, ok && id != ""
}

// openWizard returns what the page needs to show the wizard, only the organizer who typed /meet may open it
func (m *MiniApp) openWizard(_ *http.Request, d *InitData, _ []byte) (any, int, string) {
	w, msg := m.wizardFor(d)
	if msg != "" {
		return nil, 404, msg
	}
	return map[string]any{"title": w.Title}, 200, ""
}

func (m *MiniApp) wizardFor(d *InitData) (*wizard, string) {
	id, ok := wizardParam(d.StartParm)
	if !ok {
		return nil, tt(d.Lang, "app.err.nopoll")
	}
	w := m.Meet.wiz(id)
	if w == nil || w.Published {
		return nil, tt(d.Lang, "wiz.stale")
	}
	if w.Organizer != d.UserID {
		return nil, tt(d.Lang, "wiz.configuring", w.Name)
	}
	return w, ""
}

// createMeeting takes the choices of the organizer and the zone of the device, creates the poll and posts the card
func (m *MiniApp) createMeeting(r *http.Request, d *InitData, body []byte) (any, int, string) {
	var in struct {
		Title     string   `json:"title"`
		Dur       int      `json:"dur"`
		Days      []string `json:"days"` // local dates of the device, 2026-12-14
		Preset    string   `json:"preset"`
		Deadline  int      `json:"deadline"` // hours
		TZ        string   `json:"tz"`
		OffsetMin *int     `json:"offset_min"`
	}
	if json.Unmarshal(body, &in) != nil {
		return nil, 400, tt(d.Lang, "app.err.bad")
	}
	w, msg := m.wizardFor(d)
	if msg != "" {
		return nil, 404, msg
	}
	defer m.Meet.lock("wiz:" + w.ID)()
	if w.Published {
		return nil, 409, tt(d.Lang, "wiz.stale")
	}
	tz := deviceZone(in.TZ, in.OffsetMin)
	loc, err := time.LoadLocation(tz)
	if tz == "" || err != nil {
		return nil, 400, tt(d.Lang, "wiz.needtz")
	}
	if _, ok := presets[in.Preset]; !ok || !validDuration(in.Dur) || (in.Deadline != 0 && in.Deadline != 24 && in.Deadline != 72) {
		return nil, 400, tt(d.Lang, "app.err.bad")
	}
	days := map[int]bool{}
	today := m.Meet.Now().In(loc)
	t0 := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	for _, s := range in.Days {
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			return nil, 400, tt(d.Lang, "app.err.bad")
		}
		if o := int(t.Sub(t0).Hours() / 24); o >= 0 && o < 7 {
			days[o] = true
		}
	}
	if title := strings.TrimSpace(in.Title); title != "" {
		if runes(title) > 120 {
			title = string([]rune(title)[:120])
		}
		w.Title = title
	}
	w.Dur, w.Preset, w.Deadline, w.Days, w.TZ = in.Dur, in.Preset, in.Deadline, days, tz
	w.Name = d.Name
	m.Meet.State.SetTZ(r.Context(), d.UserID, tz)
	if msg, ok := m.Meet.createFromWizard(r.Context(), w, loc); !ok {
		return nil, 422, msg
	}
	slog.Info("miniapp created a meeting", "wizard", w.ID, "user", d.UserID)
	return map[string]string{"status": "published"}, 200, ""
}

func validDuration(m int) bool {
	for _, d := range durations {
		if d == m {
			return true
		}
	}
	return false
}

type pollJSON struct {
	ID        string            `json:"id"`
	Title     string            `json:"title"`
	OrgTZ     string            `json:"org_tz"`
	TZ        string            `json:"tz"` // zone saved for this user, may be empty
	Dmin      int               `json:"dmin"`
	Slots     []int64           `json:"slots"`
	Marks     map[string]string `json:"marks"`
	State     string            `json:"state"`
	Responded int               `json:"responded"`
	Role      string            `json:"role"`
	Name      string            `json:"name"`
}

func (m *MiniApp) getPoll(r *http.Request, d *InitData, _ []byte) (any, int, string) {
	if d.StartParm == "" {
		return nil, 400, tt(d.Lang, "app.err.nopoll")
	}
	v, err := m.Meet.TFM.GetPoll(r.Context(), d.UserID, d.StartParm)
	if err != nil {
		return nil, 404, tfmMessage(d.Lang, err)
	}
	out := pollJSON{ID: v.ID, Title: v.Title, OrgTZ: v.TZ, Dmin: v.Dmin * 15, Slots: v.Slots, Marks: map[string]string{},
		State: v.State, Responded: v.RespondedN, Role: v.Role, Name: d.Name}
	if tz := m.Meet.State.TZ(r.Context(), d.UserID); tz != "" {
		out.TZ = tz
	}
	if v.MyResponse != nil {
		for _, mk := range v.MyResponse.Marks {
			if mk.Mark != nil {
				out.Marks[strconv.FormatInt(mk.Start, 10)] = *mk.Mark
			}
		}
	}
	return out, 200, ""
}

func (m *MiniApp) save(r *http.Request, d *InitData, body []byte) (any, int, string) {
	var in struct {
		Marks     map[string]string `json:"marks"` // every offered slot: yes, maybe or ""
		TZ        string            `json:"tz"`
		OffsetMin *int              `json:"offset_min"`
	}
	if json.Unmarshal(body, &in) != nil || d.StartParm == "" {
		return nil, 400, tt(d.Lang, "app.err.bad")
	}
	v, err := m.Meet.TFM.GetPoll(r.Context(), d.UserID, d.StartParm)
	if err != nil {
		return nil, 404, tfmMessage(d.Lang, err)
	}
	var set []api.Mark
	n := 0
	for _, s := range v.Slots {
		var mp *string
		if x := in.Marks[strconv.FormatInt(s, 10)]; x == "yes" || x == "maybe" {
			xx := x
			mp, n = &xx, n+1
		}
		set = append(set, api.Mark{Start: s, Mark: mp})
	}
	if tz := deviceZone(in.TZ, in.OffsetMin); tz != "" {
		m.Meet.State.SetTZ(r.Context(), d.UserID, tz)
	}
	res, err := m.Meet.TFM.Patch(r.Context(), d.UserID, d.StartParm, api.PatchInput{Name: d.Name, Set: set})
	if err != nil {
		slog.Warn("miniapp save", "err", err)
		return nil, 409, tfmMessage(d.Lang, err)
	}
	slog.Info("miniapp saved", "poll", d.StartParm, "user", d.UserID, "marks", n)
	m.Meet.dropPicker(d.StartParm, d.UserID)
	m.Meet.touchCard(d.StartParm)
	return map[string]any{"responded": res.RespondedN, "count": n}, 200, ""
}
