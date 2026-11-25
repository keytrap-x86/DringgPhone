// Package i18n is the runtime mechanism of the UI language: language
// detection, the persisted preference (system, or an explicit language), the
// current resolved language, change subscriptions, the hand-off of the language
// to MyGo's own controls, and {name} parameter substitution.
//
// It does NOT own any string. Where a text comes from (the DringgPhone
// catalogue, internal/core/i18n with its typed message keys) is decided by the
// Translator the Controller is given; the mechanism only asks it for
// (language, key, params). Without a Translator the key itself is shown, with
// its parameters filled, which is what a view test without a catalogue wants.
//
// Concurrency: a Controller is safe from any goroutine. Subscribers run on the
// goroutine that changed the language, outside the lock.
package i18n

import (
	"strings"
	"sync"

	"dringgphone/desktop/internal/prefs"
)

// StorageKey is the key under which the Controller reads and writes its
// preference in the prefs.KV it is given. The format and location of the
// persisted preferences of DringgPhone are defined elsewhere: the app hands the
// Controller a KV that maps this key onto them.
const StorageKey = "dringg.language.v1"

// Language is a resolved UI language.
type Language string

// Preference is the user's choice; System follows the OS.
type Preference string

const (
	EN Language = "en"
	FR Language = "fr"

	System   Preference = "system"
	English  Preference = "en"
	Francais Preference = "fr"
)

// State is the preference and the language it resolves to.
type State struct {
	Preference Preference
	Resolved   Language
}

// ParsePreference maps a stored value to a Preference (anything else: System).
func ParsePreference(v string) Preference {
	switch Preference(v) {
	case English, Francais:
		return Preference(v)
	}
	return System
}

// Detect returns the first of languages whose base subtag is en or fr, else
// EN. "fr_CA" and "FR-ca" are French.
func Detect(languages []string) Language {
	for _, v := range languages {
		v = strings.ToLower(strings.ReplaceAll(v, "_", "-"))
		base, _, _ := strings.Cut(v, "-")
		switch base {
		case "en":
			return EN
		case "fr":
			return FR
		}
	}
	return EN
}

// Translator turns a message key into text for a language. It is supplied by
// whoever owns the strings; params may be nil. It is called on every T, so it
// must be cheap and safe for concurrent use.
type Translator func(lang Language, key string, params Params) string

// Controller holds the language of the whole app.
type Controller struct {
	store     prefs.KV
	system    func() []string
	setLocale func(tag string)
	translate Translator

	mu    sync.Mutex
	pref  Preference
	subs  map[int]func(State)
	nextI int

	// sysCache holds the OS languages: asking MyGo costs a main-thread round
	// trip, and the frame asks for the language every time. Refresh clears it.
	sysCache []string
	sysOK    bool
	// lastTag is the tag last given to setLocale; applied tells there was one.
	lastTag string
	applied bool
}

// NewController loads the stored preference. system returns the OS languages
// in order of preference (mygo.App.PreferredLanguages in main; it is asked once
// and again after Refresh, not every frame). setLocale, if not nil, is told the
// language for MyGo's own controls ("" while following the system, else "fr" or
// "en"; mygo.App.SetLocale in main). It is called by Set, Refresh and
// ApplyLocale, never by NewController, because MyGo may not be running yet, and
// never twice in a row with the same tag. translate is the source of the
// strings (see Translator); nil shows the keys.
func NewController(store prefs.KV, system func() []string, setLocale func(tag string), translate Translator) *Controller {
	c := &Controller{store: store, system: system, setLocale: setLocale, translate: translate, pref: System, subs: map[int]func(State){}}
	if store != nil {
		if v, ok := store.Get(StorageKey); ok {
			c.pref = ParsePreference(v)
		}
	}
	return c
}

// State returns the current preference and resolved language.
func (c *Controller) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stateLocked()
}

func (c *Controller) stateLocked() State {
	s := State{Preference: c.pref, Resolved: Language(c.pref)}
	if c.pref == System {
		if !c.sysOK {
			c.sysCache, c.sysOK = nil, true
			if c.system != nil {
				c.sysCache = c.system()
			}
		}
		s.Resolved = Detect(c.sysCache)
	}
	return s
}

// Language returns the resolved language.
func (c *Controller) Language() Language { return c.State().Resolved }

// T translates key for the current language through the Translator. The root
// view calls it through a per-frame translator: tr := ctl.T; ui.Text(c, tr(key)).
func (c *Controller) T(key string, params ...Params) string {
	var p Params
	if len(params) > 0 {
		p = params[0]
	}
	lang := c.Language()
	if c.translate == nil {
		return Interpolate(key, p)
	}
	return c.translate(lang, key, p)
}

// Set stores the preference, applies it and notifies subscribers. The
// language is applied even when the write fails; the error is returned.
func (c *Controller) Set(p Preference) error {
	p = ParsePreference(string(p))
	var err error
	if c.store != nil {
		err = c.store.Set(StorageKey, string(p))
	}
	c.mu.Lock()
	c.pref = p
	state := c.stateLocked()
	subs := make([]func(State), 0, len(c.subs))
	for _, fn := range c.subs {
		subs = append(subs, fn)
	}
	c.mu.Unlock()
	c.applyLocale(state)
	for _, fn := range subs {
		fn(state)
	}
	return err
}

// Refresh re-reads the system language and notifies subscribers; call it when
// MyGo reports a locale change (mygo.App.OnLocaleChanged). It only matters
// while the preference is System.
func (c *Controller) Refresh() {
	c.mu.Lock()
	c.sysOK = false
	state := c.stateLocked()
	pref := c.pref
	subs := make([]func(State), 0, len(c.subs))
	for _, fn := range c.subs {
		subs = append(subs, fn)
	}
	c.mu.Unlock()
	if pref != System {
		return
	}
	c.applyLocale(state)
	for _, fn := range subs {
		fn(state)
	}
}

// ApplyLocale gives the language to MyGo once (call it from the ready callback).
func (c *Controller) ApplyLocale() { c.applyLocale(c.State()) }

// applyLocale tells MyGo which language its own controls speak. Following the
// system is "" (MyGo keeps following the user's languages); an explicit choice
// is its tag. MyGo persists what SetLocale is given and fires OnLocaleChanged,
// which main wires to Refresh, so a tag equal to the last one is skipped: that
// keeps SetLocale -> OnLocaleChanged -> Refresh -> SetLocale from looping.
func (c *Controller) applyLocale(s State) {
	if c.setLocale == nil {
		return
	}
	tag := ""
	if s.Preference != System {
		tag = string(s.Resolved)
	}
	c.mu.Lock()
	if c.applied && c.lastTag == tag {
		c.mu.Unlock()
		return
	}
	c.lastTag, c.applied = tag, true
	c.mu.Unlock()
	c.setLocale(tag)
}

// Subscribe calls fn after every change. The returned function unsubscribes
// and is idempotent.
func (c *Controller) Subscribe(fn func(State)) (off func()) {
	c.mu.Lock()
	id := c.nextI
	c.nextI++
	c.subs[id] = fn
	c.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { c.mu.Lock(); delete(c.subs, id); c.mu.Unlock() }) }
}
