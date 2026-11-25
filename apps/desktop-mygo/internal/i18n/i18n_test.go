package i18n

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/prefs"
)

// testCatalog is the tiny catalogue of these tests only. The real strings live
// in internal/core/i18n; the mechanism never sees them.
var testCatalog = map[Language]map[string]string{
	FR: {"hello": "Bonjour", "greet": "Bonjour {name}"},
	EN: {"hello": "Hello", "greet": "Hello {name}"},
}

func testTranslate(lang Language, key string, params Params) string {
	if v, ok := testCatalog[lang][key]; ok {
		return Interpolate(v, params)
	}
	return Interpolate(key, params)
}

func TestDetect(t *testing.T) {
	cases := []struct {
		in   []string
		want Language
	}{
		{[]string{"fr-FR"}, FR}, {[]string{"fr_CA"}, FR}, {[]string{"EN-us"}, EN},
		{[]string{"de-DE", "fr"}, FR}, {[]string{"de"}, EN}, {nil, EN}, {[]string{"fra"}, EN},
	}
	for _, c := range cases {
		if got := Detect(c.in); got != c.want {
			t.Errorf("Detect(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestInterpolate(t *testing.T) {
	if got := Interpolate("Version {version}", Params{"version": "0.1.57"}); got != "Version 0.1.57" {
		t.Errorf("string param = %q", got)
	}
	if got := Interpolate("Version {version}", Params{"version": 3}); got != "Version 3" {
		t.Errorf("int param = %q", got)
	}
	// Unknown placeholders stay, and $ and \ in values survive.
	if got := Interpolate("{a} {b}", Params{"a": `$1\n`}); got != `$1\n {b}` {
		t.Errorf("literal values: %q", got)
	}
	if got := Interpolate("{a}", nil); got != "{a}" {
		t.Errorf("no params: %q", got)
	}
}

// Without a Translator the controller shows the key, parameters filled.
func TestNoTranslatorShowsKey(t *testing.T) {
	c := NewController(&prefs.Memory{}, nil, nil, nil)
	if got := c.T("greet {name}", Params{"name": "Ana"}); got != "greet Ana" {
		t.Errorf("T = %q", got)
	}
}

// MyGo persists SetLocale and fires OnLocaleChanged, which main wires to
// Refresh: the loop must end.
func TestLocaleWiringDoesNotLoop(t *testing.T) {
	var c *Controller
	var tags []string
	calls := 0
	c = NewController(&prefs.Memory{}, func() []string { calls++; return []string{"fr"} }, func(tag string) {
		tags = append(tags, tag)
		if len(tags) > 10 {
			t.Fatal("setLocale loop")
		}
		c.Refresh() // OnLocaleChanged -> Refresh, synchronously
	}, testTranslate)
	c.ApplyLocale() // system: ""
	c.Set(English)  // "en"
	c.Set(English)  // same tag: skipped
	c.Set(System)   // back to ""
	want := []string{"", "en", ""}
	if len(tags) != len(want) || tags[0] != want[0] || tags[1] != want[1] || tags[2] != want[2] {
		t.Errorf("tags %q, want %q", tags, want)
	}
	// The system language is read once per Refresh, not once per frame.
	before := calls
	for i := 0; i < 50; i++ {
		c.Language()
	}
	if calls != before {
		t.Errorf("system languages asked %d times for 50 frames", calls-before)
	}
}

func TestController(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.json")
	system := []string{"fr-FR"}
	var locales []string
	c := NewController(prefs.NewStore(path), func() []string { return system }, func(tag string) { locales = append(locales, tag) }, testTranslate)
	if s := c.State(); s.Preference != System || s.Resolved != FR {
		t.Fatalf("initial %+v", s)
	}
	if got := c.T("greet", Params{"name": "Ana"}); got != "Bonjour Ana" {
		t.Errorf("fr T = %q", got)
	}
	var seen []State
	off := c.Subscribe(func(s State) { seen = append(seen, s) })
	if err := c.Set(English); err != nil {
		t.Fatal(err)
	}
	if c.Language() != EN || c.T("hello") != "Hello" || len(seen) != 1 || locales[len(locales)-1] != "en" {
		t.Errorf("after Set(en): %v %v %v", c.Language(), seen, locales)
	}
	// System change only matters while the preference is system.
	system = []string{"en"}
	c.Refresh()
	if len(seen) != 1 {
		t.Error("explicit language must ignore system changes")
	}
	c.Set(System)
	if c.Language() != EN {
		t.Errorf("system en: %v", c.Language())
	}
	system = []string{"fr"}
	c.Refresh()
	if c.Language() != FR || seen[len(seen)-1].Resolved != FR {
		t.Errorf("refresh: %v %v", c.Language(), seen)
	}
	off()
	off() // idempotent
	n := len(seen)
	c.Set(English)
	if len(seen) != n {
		t.Error("an unsubscribed callback was called")
	}
	if again := NewController(prefs.NewStore(path), nil, nil, nil); again.State().Preference != English {
		t.Errorf("reloaded %+v", again.State())
	}
	bad := &prefs.Memory{}
	bad.Set(StorageKey, "klingon")
	if NewController(bad, nil, nil, nil).State().Preference != System {
		t.Error("invalid stored value must be system")
	}
}

// The three choices and their stored values; anything else reads as system.
func TestPreferenceValues(t *testing.T) {
	for in, want := range map[string]Preference{"system": System, "en": English, "fr": Francais, "": System, "de": System, "FR": System} {
		if got := ParsePreference(in); got != want {
			t.Errorf("ParsePreference(%q) = %q, want %q", in, got, want)
		}
	}
	if string(System) != "system" || string(English) != "en" || string(Francais) != "fr" {
		t.Errorf("stored values %q %q %q", System, English, Francais)
	}
}

// The language is written under StorageKey and read back; with no stored value
// it follows the system language.
func TestLanguagePersistence(t *testing.T) {
	store := &prefs.Memory{}
	c := NewController(store, func() []string { return []string{"fr-FR"} }, nil, testTranslate)
	if c.Language() != FR {
		t.Fatalf("no stored value must follow the system (fr), got %v", c.Language())
	}
	if err := c.Set(English); err != nil {
		t.Fatal(err)
	}
	if v, ok := store.Get(StorageKey); !ok || v != "en" {
		t.Errorf("stored %q %v", v, ok)
	}
	again := NewController(store, func() []string { return []string{"fr-FR"} }, nil, testTranslate)
	if again.Language() != EN || again.State().Preference != English {
		t.Errorf("reload: %+v", again.State())
	}
	sys := NewController(&prefs.Memory{}, func() []string { return []string{"de", "en-GB"} }, nil, testTranslate)
	if sys.Language() != EN {
		t.Errorf("system en: %v", sys.Language())
	}
}

// A view rebuilt after Set shows the other language, no restart.
func TestLiveLanguageSwitchRepaintsAView(t *testing.T) {
	c := NewController(&prefs.Memory{}, func() []string { return []string{"fr"} }, nil, testTranslate)
	tt := ui.NewTester(func(c2 *ui.Context) { ui.Text(c2, c.T("hello")) }, 120, 40)
	tt.Frame()
	if !tt.HasText("Bonjour") || tt.HasText("Hello") {
		t.Fatalf("french first: %v", tt.Texts())
	}
	redraws := 0
	off := c.Subscribe(func(State) { redraws++ })
	defer off()
	if err := c.Set(English); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if redraws != 1 || !tt.HasText("Hello") || tt.HasText("Bonjour") {
		t.Errorf("after Set(en): redraws %d, texts %v", redraws, tt.Texts())
	}
	c.Set(Francais)
	tt.Frame()
	if !tt.HasText("Bonjour") {
		t.Errorf("back to french: %v", tt.Texts())
	}
}
