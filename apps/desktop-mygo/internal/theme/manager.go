package theme

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/prefs"
)

// Preference is the user's choice. Anything unknown reads as System.
type Preference string

const (
	System Preference = "system"
	Light  Preference = "light"
	Dark   Preference = "dark"
)

// Parse maps a stored value to a Preference: "light" and "dark" are themselves,
// anything else is System.
func Parse(v string) Preference {
	switch Preference(v) {
	case Light, Dark:
		return Preference(v)
	}
	return System
}

// Manager owns the preference of the whole app: every window shares one, so a
// change shows in all of them.
//
// Concurrency: all methods are safe from any goroutine. Subscribers run on the
// goroutine that called Set, outside the lock; they must hand work to windows
// with Window.Update / Invalidate.
type Manager struct {
	store     prefs.KV
	key       string
	setSource func(string)

	mu   sync.Mutex
	pref Preference
	subs map[int]func(Preference)
	next int
}

// NewManager loads the stored preference (System when absent or invalid).
//
// key is the key the preference is read from and written to in store. The
// caller owns it: the app builds it from its identity (platform.AppIdentity.
// PrefKey("appearance"), the key and the three values system, light and dark
// of the existing DringgPhone preferences), so a development build never shares
// a key with another build. An empty key, or a nil store, means nothing is read
// or written: the choice then lives in memory only.
//
// setSource tells MyGo which appearance the app uses, so native chrome (title
// bar buttons, dialogs, window background) follows; pass
//
//	func(s string) { mygo.Theme.SetSource(mygo.ThemeSource(s)) }
//
// in main, and nil in tests. The theme of the frame never needs it: Apply
// resolves the preference itself.
func NewManager(store prefs.KV, key string, setSource func(string)) *Manager {
	m := &Manager{store: store, key: key, setSource: setSource, subs: map[int]func(Preference){}}
	if store != nil && key != "" {
		if v, ok := store.Get(key); ok {
			m.pref = Parse(v)
		}
	}
	if m.pref == "" {
		m.pref = System
	}
	return m
}

// Start gives the saved preference to MyGo. Call it before mygo.App.Run so the
// first window opens in the right appearance (Theme.SetSource may run before Run).
func (m *Manager) Start() { m.push(m.Preference()) }

func (m *Manager) push(p Preference) {
	if m.setSource != nil {
		m.setSource(string(p))
	}
}

// Preference returns the stored choice.
func (m *Manager) Preference() Preference {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pref
}

// Set stores p, applies it and notifies subscribers. The preference is
// applied even when writing the file fails; the error is returned for the UI
// (the store is written first, then the preference is applied).
func (m *Manager) Set(p Preference) error {
	p = Parse(string(p))
	var err error
	if m.store != nil && m.key != "" {
		err = m.store.Set(m.key, string(p))
	}
	m.mu.Lock()
	m.pref = p
	subs := make([]func(Preference), 0, len(m.subs))
	for _, fn := range m.subs {
		subs = append(subs, fn)
	}
	m.mu.Unlock()
	m.push(p)
	for _, fn := range subs {
		fn(p)
	}
	return err
}

// Subscribe calls fn after every Set. The returned function unsubscribes and
// is idempotent. A nil fn is ignored (the returned function does nothing).
func (m *Manager) Subscribe(fn func(Preference)) (off func()) {
	if fn == nil {
		return func() {}
	}
	m.mu.Lock()
	id := m.next
	m.next++
	m.subs[id] = fn
	m.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { m.mu.Lock(); delete(m.subs, id); m.mu.Unlock() }) }
}

// ResolveDark returns whether the app draws dark, given what the system
// reports (system resolves through the system appearance).
func (m *Manager) ResolveDark(systemDark bool) bool {
	switch m.Preference() {
	case Dark:
		return true
	case Light:
		return false
	}
	return systemDark
}

// Apply is called first in the root view of every window, every frame. It
// reads the appearance MyGo reports at the start of the frame, resolves the
// preference, installs the matching ui.Theme and returns the frame's Env.
func (m *Manager) Apply(c *ui.Context) Env {
	return m.ApplyWith(c, false)
}

// ApplyWith is Apply with the compact-mode preference of the current snapshot.
func (m *Manager) ApplyWith(c *ui.Context, compact bool) Env {
	dark := m.ResolveDark(c.Theme().Dark)
	prefs := c.Preferences()
	c.SetTheme(BuildWith(dark, prefs, compact))
	return Of(c)
}
