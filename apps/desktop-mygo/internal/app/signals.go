package app

import (
	"reflect"
	"sync"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// This file holds the small published signals the screens used to poll or time themselves: a slow credential-store call,
// the audio model reloads, the presence revision, the selected Dial account, and the navigation mailbox. Every one is a value
// of Snapshot, so it arrives with the wake-up the screen already has; none of them is read by a blocking call.

// ---- slow credential-store call ----

// SlowCallKind says which blocking call is slow. Only a kind: never an account, a name or a secret.
type SlowCallKind string

// SlowCallCredentialStore: the OS credential store has not answered for a few seconds (secrets.Options.OnSlowCall), typically
// because a system dialog (the Keychain access prompt) is waiting for the user.
const SlowCallCredentialStore SlowCallKind = "credential-store"

// SlowCallStatus is Snapshot.SlowCall. The zero value is "no slow call".
type SlowCallStatus struct {
	Active bool
	Kind   SlowCallKind
	// Since is when the oldest slow call was queued (the wall clock of Deps.Now minus the elapsed time the store reported).
	Since time.Time
}

// slowCallTracker counts the slow calls in flight (the store runs one request at a time, but a queued one can be slow too).
type slowCallTracker struct {
	mu    sync.Mutex
	n     int
	kind  SlowCallKind
	since time.Time
}

func (t *slowCallTracker) begin(k SlowCallKind, since time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.n == 0 || since.Before(t.since) {
		t.since = since
	}
	t.n++
	t.kind = k
}

func (t *slowCallTracker) end() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.n > 0 {
		t.n--
	}
	if t.n == 0 {
		t.kind, t.since = "", time.Time{}
	}
}

func (t *slowCallTracker) status() SlowCallStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.n == 0 {
		return SlowCallStatus{}
	}
	return SlowCallStatus{Active: true, Kind: t.kind, Since: t.since}
}

// ---- audio model reloads ----

// reloadingAudio runs a reload of the audio model (slow lane) and, when it changed what the model shows (a device came or went,
// the default moved, a notice or the error changed), bumps Snapshot.AudioReloads and wakes the screens. A reload that finds
// the same lists (the 3 s hot-plug poll while the Audio pane is open does one each time) changes nothing, so an idle pane gets
// no wake-up. The microphone privacy switch is re-probed at the same moment (cheap, read only).
func (c *Core) reloadingAudio(e *Env, reload func()) {
	before := audioData(e)
	reload()
	if reflect.DeepEqual(before, audioData(e)) {
		return
	}
	c.audioReloads.Add(1)
	c.refreshMicrophone()
	c.signalUI()
}

// ---- presence ----

func (c *Core) presenceApplied() {
	c.presenceRev.Add(1)
	c.signalUI()
}

// ---- Dial account ----

// SetDialAccount tells the core which account the Dial view has selected (None: the view has no choice, the first dialable
// account is used). Cheap and safe from the UI goroutine; it only publishes (Snapshot.DialSelected and DialEffective).
func (c *Core) SetDialAccount(id domain.Option[domain.UUID]) {
	c.dialMu.Lock()
	changed := c.dialSelected != id
	c.dialSelected = id
	c.dialMu.Unlock()
	if changed {
		c.signalUI()
	}
}

// dialAccounts is the selected and the effective Dial account against st: the same rule as DialPadModel.EffectiveProfile.
func (c *Core) dialAccounts(st *state.AppState) (selected, effective domain.Option[domain.UUID]) {
	c.dialMu.Lock()
	selected = c.dialSelected
	c.dialMu.Unlock()
	d := st.DialableProfiles()
	for _, p := range d {
		if selected == domain.Some(p.ID()) {
			return selected, domain.Some(p.ID())
		}
	}
	if len(d) > 0 {
		return selected, domain.Some(d[0].ID())
	}
	return selected, domain.None[domain.UUID]()
}

// ---- navigation requests ----

// NavigationKind is what a [NavigationRequest] asks for. The values of the first two are those of present.NavigationRequestKind
// (a request converts both ways with FromPresent and Present); NavAddAccount is the app's own: it asks for the EMPTY account
// form, which an open-settings-on-Accounts request does not (that one only opens the pane, and the form follows only when no
// account exists yet).
type NavigationKind int

const (
	// NavOpenSettings opens Settings on Pane (none: the remembered pane).
	NavOpenSettings NavigationKind = NavigationKind(present.NavOpenSettings)
	// NavEditAccount opens Settings > Accounts with the editor of Profile.
	NavEditAccount NavigationKind = NavigationKind(present.NavEditAccount)
	// NavAddAccount opens Settings > Accounts with the empty "new account" form, whether or not an account exists.
	NavAddAccount NavigationKind = 100
)

// NavigationRequest is a request to the Settings screen. Comparable.
type NavigationRequest struct {
	Kind    NavigationKind
	Pane    domain.Option[present.SettingsPane] // NavOpenSettings only
	Profile domain.UUID                         // NavEditAccount only
}

// FromPresent converts the request of the pure navigation model.
func FromPresent(r present.NavigationRequest) NavigationRequest {
	return NavigationRequest{Kind: NavigationKind(r.Kind), Pane: r.Pane, Profile: r.Profile}
}

// Present converts back; ok is false for NavAddAccount, which the pure model has no request for.
func (r NavigationRequest) Present() (present.NavigationRequest, bool) {
	if r.Kind == NavAddAccount {
		return present.NavigationRequest{}, false
	}
	return present.NavigationRequest{Kind: present.NavigationRequestKind(r.Kind), Pane: r.Pane, Profile: r.Profile}, true
}

// navMailbox keeps the pending request of the Settings screen: ONE slot, the newest request wins (the user's last click is
// the one that counts). seq grows with every post, so a screen sees a request that arrives while it is already showing.
type navMailbox struct {
	mu      sync.Mutex
	n       uint64
	pending NavigationRequest
	has     bool
}

func (m *navMailbox) post(r NavigationRequest) {
	m.mu.Lock()
	m.pending, m.has = r, true
	m.n++
	m.mu.Unlock()
}

func (m *navMailbox) take() (NavigationRequest, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.pending, m.has
	m.pending, m.has = NavigationRequest{}, false
	return r, ok
}

func (m *navMailbox) seq() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.n
}

// PostNavigation posts a request for the Settings screen. THE CONTRACT: the request is kept in one slot (a newer one replaces an
// older one that was not taken), Snapshot.NavSeq increases and the subscribers are woken, also when Settings is already the
// current screen. The screen takes the request once, with TakeNavigation, in its Observe: a wake-up with a NavSeq it has not
// seen means "take now". EXPIRY, by event and not by time: a request nobody took is dropped when the main window closes or
// hides (WindowClosed / MainWindowHidden) and is replaced by the next post; taking it consumes it. So a request posted while
// the window is closed (the tray's Settings) survives until the window the core then opens takes it, and one posted before a
// close is never applied by surprise to the next window. Safe from any goroutine; never blocks.
func (c *Core) PostNavigation(r NavigationRequest) {
	c.nav.post(r)
	c.signalUI()
}

// TakeNavigation returns the pending request, once (ok false when there is none).
func (c *Core) TakeNavigation() (NavigationRequest, bool) { return c.nav.take() }
