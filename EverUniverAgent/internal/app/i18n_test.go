package app

import (
	"strings"
	"testing"

	"github.com/EverUniver/Agent/internal/i18n"
)

func TestLocalesAreComplete(t *testing.T) {
	for _, key := range tr.Keys(i18n.English) {
		for _, l := range i18n.Langs {
			if s, ok := tr.Raw(l, key); !ok || strings.TrimSpace(s) == "" {
				t.Errorf("%s: key %q is missing", l, key)
			}
		}
	}
}
