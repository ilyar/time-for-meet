package agent

import (
	"fmt"
	"strings"
	"time"
)

func icsEscape(s string) string {
	r := strings.NewReplacer("\\", "\\\\", ";", "\\;", ",", "\\,", "\r\n", "\\n", "\n", "\\n", "\r", "")
	return r.Replace(s)
}

// fold wraps a content line at 75 octets as RFC 5545 requires.
func fold(line string) string {
	var b strings.Builder
	n := 0
	for _, r := range line {
		l := len(string(r))
		if n+l > 74 {
			b.WriteString("\r\n ")
			n = 1
		}
		b.WriteRune(r)
		n += l
	}
	return b.String()
}

// ICS builds a one-event calendar. start and dur are minutes (start since the UTC epoch).
func ICS(uid, title, agenda string, start, dur int64, now time.Time) []byte {
	f := "20060102T150405Z"
	s := time.Unix(start*60, 0).UTC()
	e := s.Add(time.Duration(dur) * time.Minute)
	lines := []string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//time-for-meet//EN", "CALSCALE:GREGORIAN", "METHOD:PUBLISH",
		"BEGIN:VEVENT",
		"UID:" + uid + "@time-for-meet",
		"DTSTAMP:" + now.UTC().Format(f),
		"DTSTART:" + s.Format(f),
		"DTEND:" + e.Format(f),
		"SUMMARY:" + icsEscape(title),
	}
	if agenda != "" {
		lines = append(lines, "DESCRIPTION:"+icsEscape(agenda))
	}
	lines = append(lines, "END:VEVENT", "END:VCALENDAR")
	for i, l := range lines {
		lines[i] = fold(l)
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

var _ = fmt.Sprint
