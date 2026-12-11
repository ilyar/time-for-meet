package meet

import (
	"embed"

	"github.com/EverUniver/Agent/internal/i18n"
	"github.com/EverUniver/Agent/internal/telegram"
)

//go:embed locales/*.json
var localeFS embed.FS

// tr holds the texts of the feature, English is the default and the fallback
var tr = i18n.MustLoad(localeFS, "locales")

// tt renders a text in a language
func tt(l i18n.Lang, key string, args ...any) string { return tr.T(l, key, args...) }

func langOf(u telegram.User) i18n.Lang { return i18n.Pick(u.LanguageCode) }

// tq renders a text in the language of the user who pressed a button
func tq(q *telegram.CallbackQuery, key string, args ...any) string {
	return tt(langOf(q.From), key, args...)
}

// tm renders a text in the language of the author of a message
func tm(m *telegram.Message, key string, args ...any) string {
	return tt(msgLang(m), key, args...)
}

// msgLang is the language of the author of a message
func msgLang(m *telegram.Message) i18n.Lang {
	if m.From == nil {
		return i18n.English
	}
	return langOf(*m.From)
}

// cardLang is the language of the group messages of a poll, the language of its organizer
func cardLang(c *Card) i18n.Lang {
	if c != nil && c.Lang.Valid() {
		return c.Lang
	}
	return i18n.English
}
