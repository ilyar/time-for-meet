package agent

import "regexp"

var lumaLink = regexp.MustCompile(`https?://(?:www\.)?(?:luma\.com|lu\.ma)/([A-Za-z0-9_-]{3,64})`)

// FindLumaLink returns the first Luma event link in a message and its slug. The link is only published, never read.
func FindLumaLink(text string) (link, slug string, ok bool) {
	m := lumaLink.FindStringSubmatch(text)
	if m == nil {
		return "", "", false
	}
	return m[0], m[1], true
}
