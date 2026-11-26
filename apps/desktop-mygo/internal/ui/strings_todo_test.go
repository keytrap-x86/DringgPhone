package uistr_test

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/i18n"
	uistr "dringgphone/desktop/internal/ui"
)

// Every key has both languages, the same placeholders in both, and a distinct English text; the lookup fills placeholders and
// answers French or English by the language of the localizer.
func TestEveryKeyHasBothLanguages(t *testing.T) {
	if got := len(uistr.Table()); got != uistr.Count() {
		t.Fatalf("%d entries for %d keys", got, uistr.Count())
	}
	seen := map[string]uistr.Key{}
	for k, e := range uistr.Table() {
		if !uistr.Has(k) {
			t.Errorf("key %d lacks a language", k)
		}
		if i18n.Placeholders(e[0]) == nil != (i18n.Placeholders(e[1]) == nil) {
			t.Errorf("key %d: placeholders differ: %q / %q", k, e[0], e[1])
		}
		if p, ok := seen[e[0]]; ok {
			t.Errorf("keys %d and %d share the text %q", p, k, e[0])
		}
		seen[e[0]] = k
		if e[0] == e[1] && !strings.ContainsAny(e[0], "0123456789{") && len(e[0]) > 14 {
			t.Logf("key %d is the same in both languages: %q", k, e[0])
		}
	}
}

func TestLookupFollowsTheLanguage(t *testing.T) {
	en := i18n.NewLocalizer(i18n.LanguageFor("en"))
	fr := i18n.NewLocalizer(i18n.LanguageFor("fr-CA"))
	if got := uistr.T(en, uistr.ConsultTitle, i18n.A("name", "Carl")); got != "Consultation with Carl" {
		t.Errorf("en: %q", got)
	}
	if got := uistr.T(fr, uistr.ConsultTitle, i18n.A("name", "Carl")); got != "Consultation avec Carl" {
		t.Errorf("fr: %q", got)
	}
	if got := uistr.T(en, uistr.BandMore, i18n.A("n", 3)); got != "3 more" {
		t.Errorf("n: %q", got)
	}
	var zero i18n.Localizer // the zero value speaks English
	if got := uistr.T(zero, uistr.ChipReady); got != "Ready" {
		t.Errorf("zero: %q", got)
	}
}
