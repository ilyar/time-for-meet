package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// LumaEvent is what the final post needs from a Luma event.
type LumaEvent struct {
	URL      string
	Title    string
	Start    time.Time
	End      time.Time
	TZ       string
	Location string
}

// EventSource looks up a Luma event by the link the organizer sent.
type EventSource interface {
	Lookup(ctx context.Context, link string) (*LumaEvent, error)
}

var lumaLink = regexp.MustCompile(`https?://(?:www\.)?(?:luma\.com|lu\.ma)/([A-Za-z0-9_-]{3,64})`)

// FindLumaLink returns the first Luma event link in a message and its slug.
func FindLumaLink(text string) (link, slug string, ok bool) {
	m := lumaLink.FindStringSubmatch(text)
	if m == nil {
		return "", "", false
	}
	return m[0], m[1], true
}

// ApifyLuma reads events through the Apify actor aitorsm/luma-events. The actor lists events of a
// city, category or organizer calendar and cannot fetch one event by URL, so the event is found in the
// organizer's calendar by its page URL. The response field names below follow the actor's output schema
// (api_id, event_page_url, event, start_at); the keys inside `event` are NOT confirmed against a real
// response yet.
type ApifyLuma struct {
	Token    string
	Calendar string // slug or id of the organizer's Luma calendar
	Base     string // https://api.apify.com
	HTTP     *http.Client
}

func NewApifyLuma(token, calendar string) *ApifyLuma {
	return &ApifyLuma{Token: token, Calendar: calendar, Base: "https://api.apify.com", HTTP: &http.Client{Timeout: 90 * time.Second}}
}

func (a *ApifyLuma) Lookup(ctx context.Context, link string) (*LumaEvent, error) {
	_, slug, ok := FindLumaLink(link)
	if !ok {
		return nil, errors.New("not a Luma event link")
	}
	input, _ := json.Marshal(map[string]any{"searchType": "organizer", "organizer": a.Calendar, "period": "all", "enrichEventDetails": true})
	u := a.Base + "/v2/acts/aitorsm~luma-events/run-sync-get-dataset-items?token=" + url.QueryEscape(a.Token)
	req, err := http.NewRequestWithContext(ctx, "POST", u, bytes.NewReader(input))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("apify: HTTP %d", resp.StatusCode)
	}
	return parseApifyItems(raw, slug)
}

func str(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func parseApifyItems(raw []byte, slug string) (*LumaEvent, error) {
	var items []map[string]any
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("apify: unexpected response: %w", err)
	}
	for _, it := range items {
		page := str(it, "event_page_url")
		if !strings.HasSuffix(strings.TrimRight(page, "/"), "/"+slug) {
			continue
		}
		ev := &LumaEvent{URL: page}
		e, _ := it["event"].(map[string]any)
		if e == nil {
			e = map[string]any{}
		}
		ev.Title = str(e, "name", "title")
		ev.TZ = str(e, "timezone")
		start := str(e, "start_at")
		if start == "" {
			start = str(it, "start_at")
		}
		if t, err := time.Parse(time.RFC3339, start); err == nil {
			ev.Start = t
		}
		if t, err := time.Parse(time.RFC3339, str(e, "end_at")); err == nil {
			ev.End = t
		}
		if g, ok := e["geo_address_info"].(map[string]any); ok {
			ev.Location = str(g, "full_address", "address", "city_state")
		}
		if ev.Location == "" {
			ev.Location = str(e, "location_type")
		}
		return ev, nil
	}
	return nil, errors.New("the event is not in the organizer's calendar")
}
