package meet

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/EverUniver/Agent/internal/i18n"
	"github.com/EverUniver/Agent/internal/telegram"
)

var verbs = regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z]`)

// every language has every key of English, with the same format verbs in the same order
func TestLocalesAreComplete(t *testing.T) {
	for _, key := range tr.Keys(i18n.English) {
		en, _ := tr.Raw(i18n.English, key)
		for _, l := range i18n.Langs {
			s, ok := tr.Raw(l, key)
			if !ok || strings.TrimSpace(s) == "" {
				t.Errorf("%s: key %q is missing", l, key)
				continue
			}
			if strings.Join(verbs.FindAllString(s, -1), ",") != strings.Join(verbs.FindAllString(en, -1), ",") {
				t.Errorf("%s: key %q has other format verbs than English: %q", l, key, s)
			}
		}
	}
	for _, l := range i18n.Langs {
		if len(tr.Keys(l)) != len(tr.Keys(i18n.English)) {
			t.Errorf("%s has %d keys, English has %d", l, len(tr.Keys(l)), len(tr.Keys(i18n.English)))
		}
	}
}

func TestPickLanguage(t *testing.T) {
	for code, want := range map[string]i18n.Lang{"": i18n.English, "en": i18n.English, "ru": i18n.Russian, "uk": i18n.Ukrainian, "uk-UA": i18n.Ukrainian, "RU": i18n.Russian, "de": i18n.English, "pt-br": i18n.English} {
		if got := i18n.Pick(code); got != want {
			t.Errorf("%q: %q, want %q", code, got, want)
		}
	}
}

// the prompt follows the language of the author, a user without a localization gets English
func TestCommandAnswersInTheLanguageOfTheUser(t *testing.T) {
	for code, want := range map[string]string{"uk": "створює зустріч", "ru": "создаёт встречу", "fr": "is creating a meeting"} {
		s := newScene(t)
		s.b.AppLink = testAppLink
		u := telegram.User{ID: 9, FirstName: "Zed", LanguageCode: code}
		s.text(u, "/meet Sync")
		if len(s.tg.sent) == 0 || !strings.Contains(s.tg.sent[0].Text, want) {
			t.Fatalf("%s: %+v", code, s.tg.sent)
		}
	}
}

// the group card speaks the language of the organizer, a participant's private screens speak their own
func TestCardUsesOrganizerLanguageAndPickerTheUserOne(t *testing.T) {
	s := newScene(t)
	poll := s.publishPoll() // Ann writes Russian
	card := s.b.State.Card(poll)
	if card.Lang != i18n.Russian || !strings.Contains(s.tg.msg(card.MessageID).Text, "Ответили") {
		t.Fatalf("card: %q lang %q", s.tg.msg(card.MessageID).Text, card.Lang)
	}
	eve := telegram.User{ID: 7, FirstName: "Eve", LanguageCode: "uk"}
	s.tap(eve, Callback{poll, OpOpen, ""}.Encode(), 0)
	e := s.tg.e(s.lastEphID())
	if !strings.Contains(e.Text, "Натискайте на час") || findBtn(e.KB, "Готово") == "" {
		t.Fatalf("picker: %q", e.Text)
	}
	if !strings.Contains(e.Text, "Показано пояс організатора") {
		t.Fatalf("the organizer zone must be labeled while the own zone is unknown: %q", e.Text)
	}
	s.b.State.SetTZ(context.Background(), eve.ID, "Asia/Tokyo") // the Mini App read the device zone
	s.tap(eve, Callback{poll, OpOpen, ""}.Encode(), 0)
	if e2 := s.tg.e(s.lastEphID()); !strings.Contains(e2.Text, "Asia/Tokyo") || strings.Contains(e2.Text, "Показано пояс організатора") {
		t.Fatalf("own zone not used: %q", e2.Text)
	}
}
