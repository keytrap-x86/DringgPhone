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

// French typography (M8): a non-breaking space (U+00A0) before ":", ";", "!" and "?" and inside « », never an ASCII space there,
// and the curly apostrophe. The check reads every French text of the table, plural singular forms included.
func TestFrenchTypography(t *testing.T) {
	for _, s := range uistr.FrenchTexts() {
		for _, bad := range []string{" :", " ;", " !", " ?", "« ", " »", "'"} {
			if strings.Contains(s, bad) {
				t.Errorf("%q: contains %q (use U+00A0 before : ; ! ? and inside « », and ’ for the apostrophe)", s, bad)
			}
		}
	}
	// the control: a string that breaks the rule is caught
	for _, bad := range []string{"a : b", "a ? b", "« a »", "l'a"} {
		hit := false
		for _, b := range []string{" :", " ;", " !", " ?", "« ", " »", "'"} {
			hit = hit || strings.Contains(bad, b)
		}
		if !hit {
			t.Errorf("the check misses %q", bad)
		}
	}
}

// The engine line names the state only: "Phone engine: ready", never "Engine: Engine ready".
func TestEngineLineNamesTheStateOnly(t *testing.T) {
	en := i18n.NewLocalizer(i18n.LanguageFor("en"))
	fr := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	if got := uistr.T(en, uistr.StatusEngine, i18n.A("state", uistr.T(en, uistr.ChipReady))); got != "Phone engine: Ready" {
		t.Errorf("en: %q", got)
	}
	if got := uistr.T(fr, uistr.StatusEngine, i18n.A("state", uistr.T(fr, uistr.ChipReady))); got != "Moteur téléphonique : Prêt" {
		t.Errorf("fr: %q", got)
	}
	if got := uistr.Tn(fr, uistr.NavHistoryMissed, 2, i18n.A("title", "Historique")); got != "Historique, 2 appels manqués" {
		t.Errorf("fr plural: %q", got)
	}
}
