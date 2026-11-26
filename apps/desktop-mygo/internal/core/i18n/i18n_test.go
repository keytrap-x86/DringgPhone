package i18n

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func fr() *Language { return LanguageFor("fr") }

// Rust: i18n/mod.rs::negotiation_picks_first_supported_primary_subtag
// Parity: CORE-128, CORE-129.
func TestNegotiationPicksFirstSupportedPrimarySubtag(t *testing.T) {
	cases := []struct {
		in   []string
		want string
	}{
		{[]string{"fr-CA", "en"}, "fr"},
		{[]string{"en-GB"}, "en"},
		{[]string{"de-CH", "fr_FR.UTF-8", "en"}, "fr"},
		{[]string{"FR"}, "fr"},
		{[]string{"zh-Hans-CN", "ja"}, "en"},
		{[]string{}, "en"},
		{[]string{"", "C", "POSIX"}, "en"},
		{[]string{"fr@euro"}, "fr"},
		// a prefix of a code is not the code
		{[]string{"fra", "frr"}, "en"},
	}
	for _, c := range cases {
		if got := Negotiate(c.in).Code; got != c.want {
			t.Errorf("Negotiate(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := Negotiate(nil).Code; got != "en" {
		t.Errorf("Negotiate(nil) = %q", got)
	}
}

// Rust: i18n/mod.rs::override_wins_when_supported_and_is_ignored_otherwise
// Parity: CORE-130.
func TestOverrideWinsWhenSupportedAndIsIgnoredOtherwise(t *testing.T) {
	cases := []struct {
		override string
		os       []string
		want     string
	}{
		{"en", []string{"fr-FR"}, "en"},
		{"fr", []string{"en-US"}, "fr"},
		{"xx", []string{"fr-FR"}, "fr"},
		{"", []string{"fr-FR"}, "fr"},
		{"", []string{"en-US"}, "en"}, // Rust: None
	}
	for _, c := range cases {
		if got := ChooseLanguage(c.override, c.os).Code; got != c.want {
			t.Errorf("ChooseLanguage(%q, %q) = %q, want %q", c.override, c.os, got, c.want)
		}
	}
}

// Rust: i18n/mod.rs::plural_rules_differ_per_language
// Parity: CORE-133, CORE-645.
func TestPluralRulesDifferPerLanguage(t *testing.T) {
	en, fr := English(), fr()
	if got := [3]PluralCategory{en.PluralOf(0), en.PluralOf(1), en.PluralOf(2)}; got != [3]PluralCategory{PluralOther, PluralOne, PluralOther} {
		t.Errorf("en: %v", got)
	}
	if got := [3]PluralCategory{fr.PluralOf(0), fr.PluralOf(1), fr.PluralOf(2)}; got != [3]PluralCategory{PluralOne, PluralOne, PluralOther} {
		t.Errorf("fr: %v", got)
	}
}

// Rust: i18n/mod.rs::substitution_handles_names_missing_arguments_and_stray_braces
// Parity: CORE-132.
func TestSubstitutionHandlesNamesMissingArgumentsAndStrayBraces(t *testing.T) {
	if got := substitute("a {x} b {x} {y}", []Arg{A("x", 3)}); got != "a 3 b 3 {y}" {
		t.Errorf("got %q", got)
	}
	if got := substitute("open { brace", nil); got != "open { brace" {
		t.Errorf("got %q", got)
	}
	if got := substitute("no placeholders", nil); got != "no placeholders" {
		t.Errorf("got %q", got)
	}
}

// Rust: i18n/mod.rs::plural_lookup_uses_the_active_language
// The thread-local with_language override is replaced by an explicit Localizer.
// Parity: CORE-135.
func TestPluralLookupUsesTheActiveLanguage(t *testing.T) {
	en := NewLocalizer(nil)
	if got := en.Tn(QuitConfirmation, 0); got != "Quit Dringg Phone? 0 calls will be ended." {
		t.Errorf("got %q", got)
	}
	if got := en.Tn(QuitConfirmation, 1); got != "Quit Dringg Phone? 1 call will be ended." {
		t.Errorf("got %q", got)
	}
	f := NewLocalizer(fr())
	if got := f.Tn(QuitConfirmation, 0); got != "Quitter Dringg Phone ? 0 appel sera terminé." {
		t.Errorf("got %q", got)
	}
	if got := f.Tn(QuitConfirmation, 1); got != "Quitter Dringg Phone ? 1 appel sera terminé." {
		t.Errorf("got %q", got)
	}
	if got := f.Tn(QuitConfirmation, 2); got != "Quitter Dringg Phone ? 2 appels seront terminés." {
		t.Errorf("got %q", got)
	}
	// the default stays English
	if got := (Localizer{}).Language().Code; got != "en" {
		t.Errorf("default language %q", got)
	}
}

// Rust: i18n/mod.rs::presentation_texts_follow_the_active_language
// Only the message-table half is ported here: the Rust test calls presentation::state_view::call_presentation and
// presentation::history_row::time_text (another lot) and formats the clock "22:13" in the presentation code. The
// messages they pick are IncomingCall, TodayAt/YesterdayAt (argument "time") and UnknownTime.
func TestPresentationTextsFollowTheActiveLanguage(t *testing.T) {
	if got := TrIn(English(), IncomingCall); got != "Incoming call" {
		t.Errorf("got %q", got)
	}
	fr := fr()
	if got := TrIn(fr, IncomingCall); got != "Appel entrant" {
		t.Errorf("got %q", got)
	}
	if got := TrIn(fr, TodayAt, A("time", "22:13")); got != "Aujourd\u2019hui \u00e0 22:13" {
		t.Errorf("got %q", got)
	}
	if got := TrIn(fr, YesterdayAt, A("time", "22:13")); got != "Hier \u00e0 22:13" {
		t.Errorf("got %q", got)
	}
	if got := TrIn(fr, UnknownTime); got != "Heure inconnue" {
		t.Errorf("got %q", got)
	}
	if got := TrIn(English(), TodayAt, A("time", "22:13")); got != "Today at 22:13" {
		t.Errorf("got %q", got)
	}
}

// Rust: i18n/mod.rs::english_is_first_and_the_default
// Parity: CORE-127.
func TestEnglishIsFirstAndTheDefault(t *testing.T) {
	if Languages()[0].Code != "en" || English().Code != "en" || (Localizer{}).Language().Code != "en" {
		t.Error("English must be first and the default")
	}
}

// Rust: i18n/mod.rs::named_arguments
// Parity: CORE-138.
func TestNamedArguments(t *testing.T) {
	if got := NewLocalizer(nil).Tr(AnswerCallFrom, A("name", "Alice")); got != "Answer call from Alice" {
		t.Errorf("got %q", got)
	}
	if got := NewLocalizer(fr()).Tr(AnswerCallFrom, A("name", "Alice")); got != "Répondre à l’appel de Alice" {
		t.Errorf("got %q", got)
	}
}

func forms(e Entry) []string {
	if e.IsPlural {
		return []string{e.One, e.Other}
	}
	return []string{e.Text}
}

// Rust: i18n/mod.rs::every_language_has_the_same_placeholders_and_plural_shape_as_english
// Parity: CORE-137.
func TestEveryLanguageHasTheSamePlaceholdersAndPluralShapeAsEnglish(t *testing.T) {
	for _, lang := range Languages()[1:] {
		for _, m := range AllMessages() {
			e, l := English().Lookup(m), lang.Lookup(m)
			if e.IsPlural != l.IsPlural {
				t.Errorf("%v: %s differs from English in being plural or not", m, lang.Code)
				continue
			}
			ef, lf := forms(e), forms(l)
			for i := range ef {
				pa, pb := Placeholders(ef[i]), Placeholders(lf[i])
				// a plural's singular form may spell the number out instead of using {n}
				if e.IsPlural {
					pa, pb = without(pa, "n"), without(pb, "n")
				}
				if !reflect.DeepEqual(pa, pb) {
					t.Errorf("%v: placeholders of %s differ from English: %v vs %v", m, lang.Code, pa, pb)
				}
			}
			for _, s := range lf {
				if strings.TrimSpace(s) == "" {
					t.Errorf("%v: empty text in %s", m, lang.Code)
				}
			}
		}
	}
}

func without(v []string, drop string) []string {
	out := []string{}
	for _, s := range v {
		if s != drop {
			out = append(out, s)
		}
	}
	return out
}

// Rust: i18n/mod.rs::french_typography
// Parity: CORE-137, CORE-646.
func TestFrenchTypography(t *testing.T) {
	for _, m := range AllMessages() {
		for _, s := range forms(fr().Lookup(m)) {
			for _, p := range []string{" :", " ?", " !", " ;"} {
				if strings.Contains(s, p) {
					t.Errorf("%v: use U+00A0 before the punctuation in %q", m, s)
				}
			}
			if strings.Contains(s, "...") {
				t.Errorf("%v: use U+2026 in %q", m, s)
			}
		}
	}
}

// new (no Rust test): the Go tables are complete, names are unique, EN and FR have the same shape and placeholders.
// Parity: CORE-127, CORE-644.
func TestTablesAreCompleteAndConsistent(t *testing.T) {
	const rustMessageCount = 450 // Msg::ALL.len() in messages.rs
	if MsgCount != rustMessageCount || len(AllMessages()) != rustMessageCount {
		t.Fatalf("MsgCount = %d, want %d", MsgCount, rustMessageCount)
	}
	names := map[string]Msg{}
	for _, m := range AllMessages() {
		n := m.String()
		if n == "" || strings.HasPrefix(n, "Msg(") {
			t.Errorf("message %d has no name", int(m))
		}
		if prev, dup := names[n]; dup {
			t.Errorf("duplicate key %q (%d and %d)", n, int(prev), int(m))
		}
		names[n] = m
		for _, lang := range Languages() {
			for _, s := range forms(lang.Lookup(m)) {
				if s == "" {
					t.Errorf("%v: empty %s text", m, lang.Code)
				}
			}
		}
		// plural-ness and placeholders are identical in both languages (including {n} for plurals,
		// except that a singular form may spell the number out).
		e, f := English().Lookup(m), fr().Lookup(m)
		if e.IsPlural != f.IsPlural {
			t.Errorf("%v: plural shape differs", m)
		}
		if !e.IsPlural && !reflect.DeepEqual(Placeholders(e.Text), Placeholders(f.Text)) {
			t.Errorf("%v: placeholders differ: %v vs %v", m, Placeholders(e.Text), Placeholders(f.Text))
		}
		if e.IsPlural && !reflect.DeepEqual(Placeholders(e.Other), Placeholders(f.Other)) {
			t.Errorf("%v: placeholders of the other form differ", m)
		}
	}
	// ids are dense and ordered: the last Rust variant is the last constant
	if ContactsInvalidStorage != Msg(MsgCount-1) || RealtimeAutomatic != 0 {
		t.Error("first/last constants are not at the ends of the table")
	}
	if got := Msg(-1).String(); got != "Msg(-1)" {
		t.Errorf("out of range name: %q", got)
	}
}

// new (no Rust test): plural handling and French "0 is singular" through the public API.
// Parity: CORE-133, CORE-134, CORE-138, CORE-139.
func TestPluralFormsAndPlaceholderEdgeCases(t *testing.T) {
	cases := []struct {
		lang *Language
		n    uint64
		want string
	}{
		{English(), 0, "0 contacts"}, {English(), 1, "1 contact"}, {English(), 2, "2 contacts"},
		{fr(), 0, "0 contact"}, {fr(), 1, "1 contact"}, {fr(), 2, "2 contacts"},
	}
	for _, c := range cases {
		if got := TnIn(c.lang, ContactsCount, c.n); got != c.want {
			t.Errorf("%s %d: %q, want %q", c.lang.Code, c.n, got, c.want)
		}
	}
	// TrIn on a plural uses the singular form and leaves {n} unresolved (Rust tr_in)
	if got := TrIn(English(), ContactsCount); got != "{n} contact" {
		t.Errorf("got %q", got)
	}
	// TnIn on a plain text just substitutes the arguments
	if got := TnIn(English(), AnswerCallFrom, 5, A("name", "Bob")); got != "Answer call from Bob" {
		t.Errorf("got %q", got)
	}
	// an explicit "n" argument loses against the count (first match wins)
	if got := TnIn(English(), ContactsCount, 3, A("n", 99)); got != "3 contacts" {
		t.Errorf("got %q", got)
	}
	if got := substitute("{}{", nil); got != "{}{" {
		t.Errorf("got %q", got)
	}
	if got := Placeholders("{b} {a} {b} {open"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("got %v", got)
	}
}

// new (no Rust test): language tags.
// Parity: CORE-128.
func TestLanguageForTags(t *testing.T) {
	for tag, want := range map[string]string{"fr": "fr", " FR-ca ": "fr", "fr.UTF-8": "fr", "EN_us": "en", "": "", "f": "", "ﬁ": ""} {
		l := LanguageFor(tag)
		got := ""
		if l != nil {
			got = l.Code
		}
		if got != want {
			t.Errorf("LanguageFor(%q) = %q, want %q", tag, got, want)
		}
	}
}

type stringerInt int

func (s stringerInt) String() string { return "stringer" }

type namedInt int
type namedString string
type namedFloat float64

// new: argument formatting follows Rust Display (floats positional, shortest round-trip).
func TestArgumentFormattingFollowsRustDisplay(t *testing.T) {
	var nilErr error
	cases := []struct {
		name string
		v    any
		want string
	}{
		{"1e21", 1e21, "1000000000000000000000"},
		{"1e-7", 1e-7, "0.0000001"},
		{"big", 123456789012345680000.0, "123456789012345680000"},
		{"+Inf", math.Inf(1), "inf"},
		{"-Inf", math.Inf(-1), "-inf"},
		{"NaN", math.NaN(), "NaN"},
		{"1.0", 1.0, "1"},
		{"1.5", 1.5, "1.5"},
		{"0.1", 0.1, "0.1"},
		{"neg zero", math.Copysign(0, -1), "-0"},
		{"f32", float32(0.1), "0.1"},
		{"f32 big", float32(1e10), "10000000000"},
		{"string", "a{b}", "a{b}"},
		{"bool", true, "true"},
		{"int", -42, "-42"},
		{"int8", int8(-8), "-8"},
		{"uint64", uint64(math.MaxUint64), "18446744073709551615"},
		{"uint8", uint8(200), "200"},
		{"rune is a number", 'x', "120"},
		{"duration", 1500 * time.Millisecond, "1.5s"},
		{"stringer", stringerInt(3), "stringer"},
		{"error", errors.New("boom"), "boom"},
		{"named int", namedInt(7), "7"},
		{"named string", namedString("s"), "s"},
		{"named float", namedFloat(1e21), "1000000000000000000000"},
		{"nil", nil, "<nil>"},
		{"nil error", nilErr, "<nil>"},
		{"bytes (fmt.Sprint)", []byte{1, 2}, "[1 2]"},
	}
	for _, c := range cases {
		if got := formatArg(c.v); got != c.want {
			t.Errorf("%s: formatArg(%#v) = %q, want %q", c.name, c.v, got, c.want)
		}
	}
	if got := TrIn(English(), TodayAt, A("time", 1e21)); got != "Today at 1000000000000000000000" {
		t.Errorf("through TrIn: %q", got)
	}
}

// new: hardening — nothing a caller can construct panics, and the shared languages cannot be modified.
func TestHardening(t *testing.T) {
	var zero Language
	if got := TrIn(&zero, IncomingCall); got != "Incoming call" {
		t.Errorf("zero language: %q", got)
	}
	if got := TnIn(&zero, ContactsCount, 0, A("x", 1)); got != "0 contacts" {
		t.Errorf("zero language plural: %q", got)
	}
	if got := TrIn(nil, IncomingCall); got != "Incoming call" {
		t.Errorf("nil language: %q", got)
	}
	custom := Language{Code: "xx"}
	if got := (Localizer{lang: &custom}).T(IncomingCall); got != "Incoming call" {
		t.Errorf("custom language: %q", got)
	}
	for _, m := range []Msg{-1, Msg(MsgCount), Msg(MsgCount + 100)} {
		if got := TrIn(English(), m); got != m.String() {
			t.Errorf("out of range %d: %q", int(m), got)
		}
		_ = TnIn(&zero, m, 3)
		_ = English().Lookup(m)
	}
	// the shared definitions cannot be changed through the returned values
	en := English()
	en.Code = "zz"
	en.NativeName = "x"
	*Languages()[1] = Language{}
	if English().Code != "en" || LanguageFor("fr") == nil || LanguageFor("fr").Code != "fr" {
		t.Error("shared language definitions were modified")
	}
	if got := TrIn(LanguageFor("fr"), IncomingCall); got != frTable[IncomingCall].Text {
		t.Errorf("french after mutation attempts: %q", got)
	}
	// entries are values: modifying a looked-up entry leaves the table alone
	e := English().Lookup(IncomingCall)
	e.Text = "changed"
	if English().Lookup(IncomingCall).Text != "Incoming call" {
		t.Error("table modified through a lookup")
	}
}
