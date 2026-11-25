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
// The preference is persisted under a key the CALLER gives (NewController): the
// app builds it from its identity, so this package knows no key of its own.
// An empty key or a nil store keeps the choice in memory only.
//
// Concurrency: a Controller is safe from any goroutine. No callback (system,
// setLocale, translate, subscribers) is ever called with the lock held, so a
// callback may call back into the Controller. Changes are delivered in the
// order they were committed: each change is queued under the lock, and
// whichever goroutine finds nothing being delivered drains the queue, so a
// subscriber never sees an older state after a newer one. A Set or Refresh that
// arrives while another goroutine delivers may therefore return before its own
// subscribers ran (they run on the delivering goroutine, in order).
package i18n

import (
	"sort"
	"strings"
	"sync"

	"dringgphone/desktop/internal/prefs"
)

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
	key       string
	system    func() []string
	setLocale func(tag string)
	translate Translator

	// setMu keeps the write to the store and the assignment of one Set together,
	// so concurrent Sets leave the store and the memory on the same value.
	setMu sync.Mutex

	mu    sync.Mutex
	pref  Preference
	subs  map[int]func(State)
	nextI int

	// sysCache holds the OS languages: asking MyGo costs a main-thread round
	// trip, and the frame asks for the language every time. Refresh clears it
	// (and bumps sysGen so a read that started before is not stored).
	sysCache []string
	sysOK    bool
	sysGen   uint64
	// queue holds the changes not yet delivered; delivering is true while one
	// goroutine drains it.
	queue      []change
	delivering bool
	// lastTag is the tag last given to setLocale; applied tells there was one.
	lastTag string
	applied bool
}

// change is one committed state to hand to MyGo and, if notify, to subscribers.
type change struct {
	state  State
	notify bool
}

// NewController loads the stored preference from store under key. A nil store
// or an empty key disables persistence. system returns the OS languages in
// order of preference (mygo.App.PreferredLanguages in main; it is asked once
// and again after Refresh, not every frame, and never with the lock held).
// setLocale, if not nil, is told the language for MyGo's own controls ("" while
// following the system, else "fr" or "en"; mygo.App.SetLocale in main). It is
// called by Set, Refresh and ApplyLocale, never by NewController, because MyGo
// may not be running yet, and never twice in a row with the same tag.
// translate is the source of the strings (see Translator); nil shows the keys.
func NewController(store prefs.KV, key string, system func() []string, setLocale func(tag string), translate Translator) *Controller {
	c := &Controller{store: store, key: key, system: system, setLocale: setLocale, translate: translate, pref: System, subs: map[int]func(State){}}
	if store != nil && key != "" {
		if v, ok := store.Get(key); ok {
			c.pref = ParsePreference(v)
		}
	}
	return c
}

// State returns the current preference and resolved language.
func (c *Controller) State() State {
	return c.commit()
}

// commit makes sure the system languages are known when they are needed and
// returns the current state. The system callback runs with NO lock held (not mu,
// not setMu); a Refresh that happens meanwhile makes the read start again. The
// enqueued changes are queued in the same critical section that computed the
// state, which fixes the delivery order: each queued state is a snapshot taken
// under mu, so the last one delivered is never older than the last preference
// set.
func (c *Controller) commit(enqueue ...change) State {
	for {
		c.mu.Lock()
		if c.pref != System || c.sysOK {
			s := State{Preference: c.pref, Resolved: Language(c.pref)}
			if c.pref == System {
				s.Resolved = Detect(c.sysCache)
			}
			for _, e := range enqueue {
				e.state = s
				c.queue = append(c.queue, e)
			}
			c.mu.Unlock()
			return s
		}
		gen := c.sysGen
		c.mu.Unlock()
		var langs []string
		if c.system != nil {
			langs = c.system()
		}
		c.mu.Lock()
		if c.sysGen == gen {
			c.sysCache, c.sysOK = langs, true
		}
		c.mu.Unlock()
	}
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
	// setMu only keeps the write to the store and the assignment together, so
	// concurrent Sets leave the store and the memory on the same value. Nothing
	// that can call out (the system languages, subscribers, setLocale) runs under it.
	c.setMu.Lock()
	if c.store != nil && c.key != "" {
		err = c.store.Set(c.key, string(p))
	}
	c.mu.Lock()
	c.pref = p
	c.mu.Unlock()
	c.setMu.Unlock()
	c.commit(change{notify: true})
	c.deliver()
	return err
}

// Refresh re-reads the system language and notifies subscribers; call it when
// MyGo reports a locale change (mygo.App.OnLocaleChanged). It only matters
// while the preference is System.
func (c *Controller) Refresh() {
	c.mu.Lock()
	c.sysOK = false
	c.sysGen++
	follows := c.pref == System
	c.mu.Unlock()
	if !follows {
		return
	}
	c.commit(change{notify: true})
	c.deliver()
}

// ApplyLocale gives the language to MyGo once (call it from the ready callback).
func (c *Controller) ApplyLocale() {
	c.commit(change{})
	c.deliver()
}

// deliver drains the queue unless another goroutine already does. Each change
// first reaches MyGo (setLocale), then the subscribers, outside the lock.
func (c *Controller) deliver() {
	c.mu.Lock()
	if c.delivering {
		c.mu.Unlock()
		return
	}
	c.delivering = true
	for len(c.queue) > 0 {
		ch := c.queue[0]
		c.queue = c.queue[1:]
		tag, call := c.localeTag(ch.state)
		var subs []func(State)
		if ch.notify {
			ids := make([]int, 0, len(c.subs))
			for id := range c.subs {
				ids = append(ids, id)
			}
			sort.Ints(ids)
			for _, id := range ids {
				subs = append(subs, c.subs[id])
			}
		}
		c.mu.Unlock()
		if call && c.setLocale != nil {
			c.setLocale(tag)
		}
		for _, fn := range subs {
			fn(ch.state)
		}
		c.mu.Lock()
	}
	c.delivering = false
	c.mu.Unlock()
}

// localeTag tells which tag MyGo's own controls must get for s and whether it
// differs from the last one. Following the system is "" (MyGo keeps following
// the user's languages); an explicit choice is its tag. MyGo persists what
// SetLocale is given and fires OnLocaleChanged, which main wires to Refresh, so
// a tag equal to the last one is skipped: that keeps SetLocale ->
// OnLocaleChanged -> Refresh -> SetLocale from looping. Called with c.mu held.
func (c *Controller) localeTag(s State) (tag string, call bool) {
	if c.setLocale == nil {
		return "", false
	}
	if s.Preference != System {
		tag = string(s.Resolved)
	}
	if c.applied && c.lastTag == tag {
		return tag, false
	}
	c.lastTag, c.applied = tag, true
	return tag, true
}

// Subscribe calls fn after every change, in the order the changes were made.
// The returned function unsubscribes and is idempotent. A nil fn is ignored:
// nothing is registered and the returned function does nothing.
func (c *Controller) Subscribe(fn func(State)) (off func()) {
	if fn == nil {
		return func() {}
	}
	c.mu.Lock()
	id := c.nextI
	c.nextI++
	c.subs[id] = fn
	c.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { c.mu.Lock(); delete(c.subs, id); c.mu.Unlock() }) }
}
