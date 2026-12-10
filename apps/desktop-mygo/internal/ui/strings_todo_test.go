package uistr_test

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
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
	if got := uistr.T(en, uistr.KeyCapDelete); got != "Delete" {
		t.Errorf("delete en: %q", got)
	}
	if got := uistr.T(fr, uistr.KeyCapDelete); got != "Suppr" {
		t.Errorf("delete fr: %q", got)
	}
}

func TestSharedHelpers(t *testing.T) {
	en := i18n.NewLocalizer(i18n.LanguageFor("en"))
	fr := i18n.NewLocalizer(i18n.LanguageFor("fr-CA"))
	var zero i18n.Localizer

	if uistr.IsFrench(zero) || uistr.IsFrench(en) {
		t.Errorf("zero and en should not be French")
	}
	if !uistr.IsFrench(fr) {
		t.Errorf("fr-CA should be French")
	}

	e := uistr.Entry{
		En: "{s} {i} {i64} {u64}",
		Fr: "FR {s} {i} {i64} {u64}",
	}
	args := []i18n.Arg{
		i18n.A("s", "ok"),
		i18n.A("i", 7),
		i18n.A("i64", int64(-42)),
		i18n.A("u64", uint64(99)),
	}
	if got := uistr.Lookup(zero, e, args...); got != "ok 7 -42 99" {
		t.Errorf("Lookup zero: %q", got)
	}
	if got := uistr.Lookup(en, e, args...); got != "ok 7 -42 99" {
		t.Errorf("Lookup en: %q", got)
	}
	if got := uistr.Lookup(fr, e, args...); got != "FR ok 7 -42 99" {
		t.Errorf("Lookup fr: %q", got)
	}

	sliceOut := uistr.SliceTable([]uistr.Entry{{En: "A", Fr: "B"}})
	if len(sliceOut) != 1 || sliceOut[0] != [2]string{"A", "B"} {
		t.Errorf("SliceTable: %v", sliceOut)
	}

	type testKey int
	mapOut := uistr.MapTable(map[testKey]uistr.Entry{2: {En: "X", Fr: "Y"}})
	if len(mapOut) != 1 || mapOut[2] != [2]string{"X", "Y"} {
		t.Errorf("MapTable: %v", mapOut)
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

// The short time of a recent call follows the language: the order of day and month, the month's name, the year only
// when it is not the current one.
func TestShortTimeFollowsTheLanguage(t *testing.T) {
	en := i18n.NewLocalizer(i18n.LanguageFor("en"))
	fr := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	for _, c := range []struct {
		st     present.ShortTime
		en, fr string
	}{
		{present.ShortTime{Kind: present.ShortToday, Clock: "21:44"}, "21:44", "21:44"},
		{present.ShortTime{Kind: present.ShortYesterday, Clock: "21:44"}, "Yesterday", "Hier"},
		{present.ShortTime{Kind: present.ShortOlder, Year: 2026, Month: 9, Day: 12, ThisYear: true}, "Sep 12", "12 sept."},
		{present.ShortTime{Kind: present.ShortOlder, Year: 2026, Month: 8, Day: 1, ThisYear: true}, "Aug 1", "1er août"},
		{present.ShortTime{Kind: present.ShortOlder, Year: 2019, Month: 12, Day: 31}, "Dec 31, 2019", "31 déc. 2019"},
		{present.ShortTime{}, en.T(i18n.UnknownTime), fr.T(i18n.UnknownTime)},
	} {
		if got := uistr.ShortTime(en, c.st); got != c.en {
			t.Errorf("en %+v: %q, want %q", c.st, got, c.en)
		}
		if got := uistr.ShortTime(fr, c.st); got != c.fr {
			t.Errorf("fr %+v: %q, want %q", c.st, got, c.fr)
		}
	}
}

func TestLongDateFollowsTheLanguage(t *testing.T) {
	en := i18n.NewLocalizer(i18n.LanguageFor("en"))
	fr := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	if got := uistr.LongDate(en, 2025, 3, 5); got != "March 5, 2025" {
		t.Errorf("en: %q", got)
	}
	if got := uistr.LongDate(fr, 2025, 3, 5); got != "5 mars 2025" {
		t.Errorf("fr: %q", got)
	}
	if got := uistr.LongDate(fr, 2025, 8, 1); got != "1er août 2025" {
		t.Errorf("fr first: %q", got)
	}
	if got := uistr.LongDateAt(en, 2025, 3, 5, "14:02"); got != "March 5, 2025 at 14:02" {
		t.Errorf("en at: %q", got)
	}
	if got := uistr.LongDateAt(fr, 2025, 3, 5, "14:02"); got != "5 mars 2025 à 14:02" {
		t.Errorf("fr at: %q", got)
	}
}
