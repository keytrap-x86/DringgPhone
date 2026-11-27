package i18n

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/prefs"
)

// testCatalog is the tiny catalogue of these tests only. The real strings live
// in internal/core/i18n; the mechanism never sees them.
// testKey is the key of the tests; the app builds its own from its identity.
const testKey = "test.pref.language"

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
	c := NewController(&prefs.Memory{}, testKey, nil, nil, nil)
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
	c = NewController(&prefs.Memory{}, testKey, func() []string { calls++; return []string{"fr"} }, func(tag string) {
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
	c := NewController(prefs.NewStore(path), testKey, func() []string { return system }, func(tag string) { locales = append(locales, tag) }, testTranslate)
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
	if again := NewController(prefs.NewStore(path), testKey, nil, nil, nil); again.State().Preference != English {
		t.Errorf("reloaded %+v", again.State())
	}
	bad := &prefs.Memory{}
	bad.Set(testKey, "klingon")
	if NewController(bad, testKey, nil, nil, nil).State().Preference != System {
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

// The language is written under the key it is given and read back; with no stored value
// it follows the system language.
func TestLanguagePersistence(t *testing.T) {
	store := &prefs.Memory{}
	c := NewController(store, testKey, func() []string { return []string{"fr-FR"} }, nil, testTranslate)
	if c.Language() != FR {
		t.Fatalf("no stored value must follow the system (fr), got %v", c.Language())
	}
	if err := c.Set(English); err != nil {
		t.Fatal(err)
	}
	if v, ok := store.Get(testKey); !ok || v != "en" {
		t.Errorf("stored %q %v", v, ok)
	}
	again := NewController(store, testKey, func() []string { return []string{"fr-FR"} }, nil, testTranslate)
	if again.Language() != EN || again.State().Preference != English {
		t.Errorf("reload: %+v", again.State())
	}
	sys := NewController(&prefs.Memory{}, testKey, func() []string { return []string{"de", "en-GB"} }, nil, testTranslate)
	if sys.Language() != EN {
		t.Errorf("system en: %v", sys.Language())
	}
}

// A view rebuilt after Set shows the other language, no restart.
func TestLiveLanguageSwitchRepaintsAView(t *testing.T) {
	c := NewController(&prefs.Memory{}, testKey, func() []string { return []string{"fr"} }, nil, testTranslate)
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

// The system callback runs outside the lock: it may call back into the
// controller without deadlocking.
func TestSystemCallbackRunsWithoutTheLock(t *testing.T) {
	var c *Controller
	c = NewController(&prefs.Memory{}, testKey, func() []string {
		c.Subscribe(func(State) {}) // takes the lock
		return []string{"fr"}
	}, nil, testTranslate)
	done := make(chan Language, 1)
	go func() { done <- c.Language() }()
	select {
	case l := <-done:
		if l != FR {
			t.Errorf("language %q", l)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("deadlock: the system callback runs with the lock held")
	}
}

// Subscribe(nil) registers nothing and does not panic later.
func TestSubscribeNil(t *testing.T) {
	c := NewController(&prefs.Memory{}, testKey, nil, nil, testTranslate)
	off := c.Subscribe(nil)
	off()
	off()
	if err := c.Set(English); err != nil {
		t.Fatal(err)
	}
	c.Refresh()
}

// A subscriber may change the language: the nested change is delivered after the
// current one, never inside it and never lost.
func TestReentrantSetFromSubscriber(t *testing.T) {
	c := NewController(&prefs.Memory{}, testKey, nil, nil, testTranslate)
	var seen []Preference
	c.Subscribe(func(s State) {
		seen = append(seen, s.Preference)
		if s.Preference == English {
			c.Set(Francais)
		}
	})
	c.Set(English)
	if len(seen) != 2 || seen[0] != English || seen[1] != Francais || c.State().Preference != Francais {
		t.Errorf("seen %v, state %+v", seen, c.State())
	}
}

// Under concurrent Sets the subscribers get the states in commit order and the
// last one delivered is the final state: a stale state is never delivered last.
func TestConcurrentSetDeliversInOrder(t *testing.T) {
	store := &prefs.Memory{}
	var tags []string
	var tagMu sync.Mutex
	c := NewController(store, testKey, func() []string { return []string{"fr"} }, func(tag string) {
		tagMu.Lock()
		tags = append(tags, tag)
		tagMu.Unlock()
	}, testTranslate)
	var mu sync.Mutex
	var seen []State
	c.Subscribe(func(s State) { mu.Lock(); seen = append(seen, s); mu.Unlock() })
	prefs := []Preference{System, English, Francais}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				c.Set(prefs[(g+i)%3])
				if i%50 == 0 {
					c.Refresh()
				}
			}
		}(g)
	}
	wg.Wait()
	c.Set(English) // a last, sequential change: whoever drains, it ends the sequence
	mu.Lock()
	defer mu.Unlock()
	final := c.State()
	if len(seen) == 0 || seen[len(seen)-1] != final {
		t.Fatalf("last delivered %+v, final state %+v", seen[len(seen)-1], final)
	}
	if v, _ := store.Get(testKey); v != string(final.Preference) {
		t.Errorf("store %q, memory %q", v, final.Preference)
	}
	// setLocale saw no repeated tag and ended on the final one.
	tagMu.Lock()
	defer tagMu.Unlock()
	for i := 1; i < len(tags); i++ {
		if tags[i] == tags[i-1] {
			t.Fatalf("setLocale called twice with %q in a row: %q", tags[i], tags)
		}
	}
	if last := tags[len(tags)-1]; last != "en" {
		t.Errorf("last tag %q", last)
	}
}

// Without a key nothing is stored.
func TestEmptyKeyDoesNotPersist(t *testing.T) {
	store := &prefs.Memory{}
	c := NewController(store, "", nil, nil, testTranslate)
	c.Set(English)
	if c.State().Preference != English {
		t.Error("memory keeps the choice")
	}
	if _, ok := store.Get(""); ok {
		t.Error("empty key written")
	}
}

// Set must not run the system callback under a lock either: the first Set(System)
// reads the system languages, and the callback may wait for another goroutine
// that sets the language (a main-thread round trip is exactly that).
func TestSetDoesNotHoldALockWhileAskingTheSystem(t *testing.T) {
	var c *Controller
	c = NewController(&prefs.Memory{}, testKey, func() []string {
		done := make(chan struct{})
		go func() { c.Set(English); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("deadlock: Set waits for a lock held while the system callback runs")
		}
		return []string{"fr"}
	}, nil, testTranslate)
	if err := c.Set(English); err != nil { // explicit: no system read yet
		t.Fatal(err)
	}
	fin := make(chan error, 1)
	go func() { fin <- c.Set(System) }() // cold cache: asks the system, whose callback Sets again
	select {
	case <-fin:
	case <-time.After(8 * time.Second):
		t.Fatal("Set(System) did not return")
	}
}
