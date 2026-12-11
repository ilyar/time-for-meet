// Package i18n picks the language of a user and renders texts from locale files
// English is the default and the fallback for a missing language or a missing key
package i18n

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// Lang is a supported language code
type Lang string

const (
	English   Lang = "en"
	Russian   Lang = "ru"
	Ukrainian Lang = "uk"
)

// Langs lists the supported languages, the default first
var Langs = []Lang{English, Russian, Ukrainian}

// Pick maps the language_code of a Telegram user to a supported language, English when there is no localization
func Pick(code string) Lang {
	code = strings.ToLower(code)
	if i := strings.IndexAny(code, "-_"); i >= 0 {
		code = code[:i]
	}
	for _, l := range Langs {
		if string(l) == code {
			return l
		}
	}
	return English
}

// Catalog holds the texts of one component, every component embeds its own locale files
type Catalog struct {
	texts map[Lang]map[string]string
}

// Load reads dir/<lang>.json for every supported language, a file is a flat object from a key to a format string
func Load(fsys fs.FS, dir string) (*Catalog, error) {
	c := &Catalog{texts: map[Lang]map[string]string{}}
	for _, l := range Langs {
		b, err := fs.ReadFile(fsys, dir+"/"+string(l)+".json")
		if err != nil {
			return nil, err
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			return nil, fmt.Errorf("locale %s: %w", l, err)
		}
		c.texts[l] = m
	}
	return c, nil
}

// MustLoad is Load for package level variables
func MustLoad(fsys fs.FS, dir string) *Catalog {
	c, err := Load(fsys, dir)
	if err != nil {
		panic(err)
	}
	return c
}

// T renders the text of a key, the arguments go to fmt.Sprintf
// A key missing in the language falls back to English, a key missing everywhere is returned as is
func (c *Catalog) T(l Lang, key string, args ...any) string {
	s, ok := c.texts[l][key]
	if !ok {
		if s, ok = c.texts[English][key]; !ok {
			return key
		}
	}
	if len(args) == 0 {
		return s
	}
	return fmt.Sprintf(s, args...)
}

// Raw returns the text of a key without rendering
func (c *Catalog) Raw(l Lang, key string) (string, bool) {
	s, ok := c.texts[l][key]
	return s, ok
}

// Keys returns the sorted keys of a language
func (c *Catalog) Keys(l Lang) []string {
	out := make([]string, 0, len(c.texts[l]))
	for k := range c.texts[l] {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Valid reports whether l is a supported language
func (l Lang) Valid() bool {
	for _, x := range Langs {
		if x == l {
			return true
		}
	}
	return false
}
