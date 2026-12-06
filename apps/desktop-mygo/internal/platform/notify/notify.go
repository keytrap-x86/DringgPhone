// Package notify implements core/platform.Notifier over the MyGo desktop notification API (ported from Rust
// `dringg-app-platform::notify`).
//
// MyGo v0.10.0 notifications carry title, body, replace-by-ID, a silent flag and ONE click callback; they have no
// action buttons, no urgency, no category and no authorisation query (checked in mygo modules.go). Consequences,
// all recorded as parity gaps in the package report:
//   - Answer / Decline cannot be notification buttons (Rust: freedesktop actions, Windows toast buttons). A click on
//     the notification maps to ActionOpen only; Buttons still returns the ids the Rust table defines, for a future
//     native layer.
//   - Authorisation (state machine below). MyGo has no "ask only" call; the OS prompts at the first Show where it
//     has a permission model (macOS). Prime shows ONE benign notification (caller-supplied localised text) at a
//     moment the app chooses, so the prompt never first appears on an incoming call.
//
// Authorisation state machine (per OS name, Options.OS; only "darwin" has a permission prompt):
//
//	state    reported to the core   how it is left
//	unknown  NotDetermined          darwin only, the initial state. Show ok -> granted; Show ErrDenied -> denied;
//	                                RequestAuthorization/Prime run the primer (see below); a primer cancelled or
//	                                timed out leaves it unknown.
//	granted  Authorized             initial state on windows/linux ("no permission model"); Show ErrDenied -> denied.
//	denied   Denied                 Recheck -> retry. NOT sticky for the process lifetime.
//	retry    Authorized             "attempt again": the next Show decides: ok -> granted, ErrDenied -> denied.
//
// RequestAuthorization on darwin in state unknown: with Options.PrimeTitle/PrimeBody set it runs the primer and
// returns the REAL outcome; without them it cannot prompt, so it degrades to the old behaviour (state retry, reports
// Authorized, the OS prompt then appears at the first real post). The wiring should call Prime itself (e.g. when the
// user enables notifications or at the first registration) and call Recheck when the app becomes active.
// Unavailable (Surface.Supported false) wins over every state. On Linux Supported only means "a session bus
// exists" (mygo.NotificationsSupported): a missing notification daemon shows up as Show errors, which reach OnError
// or the DroppedErrors counter, never silently.
//
// Goroutines: Post and Remove only enqueue and return at once; one worker goroutine runs the MyGo calls in order (a
// removal can never overtake the post it belongs to). The click callback arrives on the MyGo main thread and
// hands the action to the sink on a fresh goroutine, so the sink never blocks the UI thread.
//
// Shutdown (M3): MyGo calls from the worker are marshalled to the MyGo main thread, so Close/Flush/Stop called FROM
// the main thread would wait for a worker that waits for that thread. Every wait is therefore bounded by
// CloseTimeout and returns an error/false instead; do not call them from the MyGo main thread (if you must, they
// return after the bound and the worker is abandoned; it ends by itself when its pending MyGo call returns).
package notify

import (
	"context"
	"errors"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// CloseTimeout bounds every wait for a worker (Notifier.Close/Flush, Worker.Stop). See the package doc.
const CloseTimeout = 2 * time.Second

// closeTimeout is the value in force (a variable only so that tests can shorten it).
var closeTimeout = CloseTimeout

// ErrCloseTimeout is returned by Close and Stop when the worker did not end within CloseTimeout and was abandoned.
var ErrCloseTimeout = errors.New("notify: worker did not stop in time; abandoned")

// OSDarwin is the OS name that has a notification permission prompt.
const OSDarwin = "darwin"

// Action ids of the Rust table (freedesktop / toast buttons). MyGo cannot show them; kept for ActionFor.
const (
	ActionIDAnswer  = "answer"
	ActionIDDecline = "decline"
	// ActionIDDefault is the notification body.
	ActionIDDefault = "default"
)

// ErrDenied is what a Surface returns from Show when the user has not allowed notifications.
var ErrDenied = errors.New("notify: notifications denied")

// Buttons are the action ids a notification kind would show: incoming call → answer, decline; missed call → none.
// MyGo v0.10.0 cannot show them (parity gap PLAT-085).
func Buttons(kind platform.NotificationKind) []string {
	if kind == platform.NotificationIncomingCall {
		return []string{ActionIDAnswer, ActionIDDecline}
	}
	return nil
}

func callOf(identifier string) (platform.NotificationKind, domain.CallID, bool) {
	kind, rest := platform.NotificationIncomingCall, ""
	if r, ok := strings.CutPrefix(identifier, "incoming."); ok {
		rest = r
	} else if r, ok := strings.CutPrefix(identifier, "missed."); ok {
		kind, rest = platform.NotificationMissedCall, r
	} else {
		return 0, 0, false
	}
	n, err := strconv.ParseInt(rest, 10, 32)
	if err != nil {
		return 0, 0, false
	}
	return kind, domain.CallID(n), true
}

// ActionFor maps what the user did (notification identifier, action id; nil or "default" = body clicked) to a
// NotificationAction. Unknown identifiers/actions and Answer/Decline on a missed call give ok=false.
func ActionFor(identifier string, actionID *string) (platform.NotificationAction, bool) {
	if rest, ok := strings.CutPrefix(identifier, "handoff."); ok && rest != "" {
		if actionID == nil || *actionID == ActionIDDefault {
			return platform.OpenAction(), true
		}
		return platform.NotificationAction{}, false
	}
	kind, call, ok := callOf(identifier)
	if !ok {
		return platform.NotificationAction{}, false
	}
	if actionID == nil || *actionID == ActionIDDefault {
		return platform.OpenAction(), true
	}
	if kind == platform.NotificationIncomingCall {
		switch *actionID {
		case ActionIDAnswer:
			return platform.AnswerAction(call), true
		case ActionIDDecline:
			return platform.DeclineAction(call), true
		}
	}
	return platform.NotificationAction{}, false
}

// Request is one notification handed to a Surface.
type Request struct {
	ID, Title, Body, Group string
	Silent                 bool
	// OnClick is called once per click, on the MyGo main thread; it must not block.
	OnClick func()
}

// Surface is the MyGo-facing seam (real: mygo_surface.go; tests: FakeSurface).
type Surface interface {
	// Supported reports whether notifications can be shown at all (mygo.NotificationsSupported).
	Supported() bool
	// Show blocks until the system has the notification (macOS: after the permission answer). ErrDenied if refused.
	Show(ctx context.Context, r Request) error
	// Close removes the notification with that id.
	Close(id string)
}

// Options configures a Notifier.
type Options struct {
	Surface Surface
	// Sink receives the actions; called on its own goroutine, must be safe for concurrent use.
	Sink func(platform.NotificationAction)
	// OS is the GOOS name deciding the authorisation model ("darwin": the OS asks at the first Show). Empty:
	// runtime.GOOS. Injected so the state machine is testable for every OS.
	OS string
	// ShowTimeout bounds one Show (a permission prompt left open); default 60 s.
	ShowTimeout time.Duration
	// OnError receives non-denial Show errors (never contains notification text). Optional; when nil the errors
	// are counted (DroppedErrors) instead of lost.
	OnError func(error)
	// PrimeTitle and PrimeBody (optional, localised by the caller) are the text of the benign notification that
	// RequestAuthorization shows on darwin to trigger the OS prompt. Prime takes its own text.
	PrimeTitle, PrimeBody string
}

type authState int

const (
	authUnknown authState = iota
	authGranted
	authDenied
	authRetry
)

type primeReq struct {
	title, body string
	res         chan error
}

type op struct {
	post   *platform.NotificationContent
	remove []string
	sync   chan struct{}
	prime  *primeReq
}

// Notifier implements platform.Notifier. Close, Flush and Prime must not be called from the MyGo main thread.
type Notifier struct {
	opts Options
	os   string

	ctx    context.Context
	cancel context.CancelFunc

	mu         sync.Mutex
	st         authState
	onChange   func()
	closed     bool
	queue      []op
	wake       chan struct{}
	workerDone chan struct{}

	dropped atomic.Uint64
	primes  atomic.Uint64
}

var _ platform.Notifier = (*Notifier)(nil)

// New starts the notifier's worker goroutine; call Close to end it.
func New(o Options) *Notifier {
	if o.ShowTimeout <= 0 {
		o.ShowTimeout = 60 * time.Second
	}
	if o.OS == "" {
		o.OS = runtime.GOOS
	}
	n := &Notifier{opts: o, os: o.OS, wake: make(chan struct{}, 1), workerDone: make(chan struct{})}
	n.ctx, n.cancel = context.WithCancel(context.Background())
	if n.os == OSDarwin {
		n.st = authUnknown
	} else {
		n.st = authGranted
	}
	go n.run()
	return n
}

// Close ends the worker. Pending Shows are cancelled (their context), queued posts are dropped, queued removals
// still run. It waits at most CloseTimeout and then returns ErrCloseTimeout, abandoning the worker. A second Close
// returns nil at once. Not for the MyGo main thread (see the package doc).
func (n *Notifier) Close() error {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		return nil
	}
	n.closed = true
	n.mu.Unlock()
	n.cancel()
	n.poke()
	t := time.NewTimer(closeTimeout)
	defer t.Stop()
	select {
	case <-n.workerDone:
		return nil
	case <-t.C:
		return ErrCloseTimeout
	}
}

func (n *Notifier) poke() {
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

// DroppedErrors counts non-denial Show errors that had no OnError callback to go to.
func (n *Notifier) DroppedErrors() uint64 { return n.dropped.Load() }

// Authorization: Unavailable when the OS cannot show notifications; otherwise the state machine of the package doc.
func (n *Notifier) Authorization() platform.NotificationAuthorization {
	if !n.opts.Surface.Supported() {
		return platform.AuthUnavailable
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	switch n.st {
	case authDenied:
		return platform.AuthDenied
	case authUnknown:
		return platform.AuthNotDetermined
	}
	return platform.AuthAuthorized
}

// RequestAuthorization: see the package doc. It blocks while the OS prompt is open (up to ShowTimeout); the
// core calls it from its notification worker, never from the UI thread.
func (n *Notifier) RequestAuthorization() platform.NotificationAuthorization {
	if !n.opts.Surface.Supported() {
		return platform.AuthUnavailable
	}
	n.mu.Lock()
	unknown := n.st == authUnknown
	n.mu.Unlock()
	if unknown {
		if n.opts.PrimeTitle != "" || n.opts.PrimeBody != "" {
			return n.Prime(context.Background(), n.opts.PrimeTitle, n.opts.PrimeBody)
		}
		n.setState(func(st authState) authState {
			if st == authUnknown {
				return authRetry // degraded: the first real post prompts
			}
			return st
		})
	}
	return n.Authorization()
}

// Prime makes the OS permission prompt appear now, with a benign silent notification of the caller's localised
// text that is closed again at once, and returns the real outcome. Only on an OS with a prompt (darwin) and only
// while the state is unknown or retry; otherwise it shows nothing and returns Authorization(). A prompt that is
// cancelled (ctx, Close, ShowTimeout) leaves the state unchanged. It goes through the worker queue (ordered with
// posts), so a stuck Show delays it; ctx bounds the wait. Not for the MyGo main thread.
func (n *Notifier) Prime(ctx context.Context, title, body string) platform.NotificationAuthorization {
	if !n.opts.Surface.Supported() {
		return platform.AuthUnavailable
	}
	n.mu.Lock()
	need := n.os == OSDarwin && (n.st == authUnknown || n.st == authRetry)
	n.mu.Unlock()
	if !need {
		return n.Authorization()
	}
	req := &primeReq{title: title, body: body, res: make(chan error, 1)}
	if !n.enqueue(op{prime: req}) {
		return n.Authorization()
	}
	select {
	case <-req.res:
	case <-ctx.Done():
	case <-n.workerDone:
	}
	return n.Authorization()
}

// setState applies f to the state and, when the state changed, tells the observer (outside the lock).
func (n *Notifier) setState(f func(authState) authState) {
	n.mu.Lock()
	old := n.st
	n.st = f(old)
	changed := n.st != old
	fn := n.onChange
	n.mu.Unlock()
	if changed && fn != nil {
		fn()
	}
}

// AuthObservable is implemented by notifiers that signal a change of their authorisation state (Notifier, Gated).
type AuthObservable interface {
	// SetOnAuthChange registers fn (nil removes it), called on the notifier's worker goroutine after each state
	// change; it must not block. StartWorker registers a refresh of its cached status here.
	SetOnAuthChange(fn func())
}

// SetOnAuthChange implements AuthObservable.
func (n *Notifier) SetOnAuthChange(fn func()) {
	n.mu.Lock()
	n.onChange = fn
	n.mu.Unlock()
}

// Recheck forgets a denial: the next post is attempted again and decides (use it when the app becomes active; the
// user may have enabled notifications in the system settings). Combine with Worker.Recheck so the core's cached
// status follows. No effect in the other states.
func (n *Notifier) Recheck() {
	n.setState(func(st authState) authState {
		if st == authDenied {
			return authRetry
		}
		return st
	})
}

// Post enqueues the notification; never blocks.
func (n *Notifier) Post(c platform.NotificationContent) { n.enqueue(op{post: &c}) }

// Remove enqueues the removals; never blocks.
func (n *Notifier) Remove(ids []string) {
	n.enqueue(op{remove: append([]string(nil), ids...)})
}

// Flush waits until everything enqueued before it ran (tests, shutdown), at most CloseTimeout. It returns false when
// that did not happen (timeout or the notifier is closed). Not for the MyGo main thread.
func (n *Notifier) Flush() bool {
	ch := make(chan struct{})
	if !n.enqueue(op{sync: ch}) {
		return false
	}
	t := time.NewTimer(closeTimeout)
	defer t.Stop()
	select {
	case <-ch:
		return true
	case <-n.workerDone:
		return false
	case <-t.C:
		return false
	}
}

func (n *Notifier) enqueue(o op) bool {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		return false
	}
	n.queue = append(n.queue, o)
	n.mu.Unlock()
	n.poke()
	return true
}

func (n *Notifier) run() {
	defer close(n.workerDone)
	for {
		n.mu.Lock()
		batch := n.queue
		n.queue = nil
		closed := n.closed
		n.mu.Unlock()
		for _, o := range batch {
			n.exec(o)
		}
		if closed && len(batch) == 0 {
			return
		}
		if len(batch) == 0 {
			<-n.wake
		}
	}
}

func (n *Notifier) exec(o op) {
	switch {
	case o.sync != nil:
		close(o.sync)
	case o.prime != nil:
		n.doPrime(o.prime)
	case o.post != nil:
		if n.ctx.Err() == nil { // a closed notifier drops posts, not removals
			n.show(*o.post)
		}
	default:
		for _, id := range o.remove {
			n.opts.Surface.Close(id)
		}
	}
}

func (n *Notifier) doPrime(p *primeReq) {
	defer close(p.res)
	id := "prime." + strconv.FormatUint(n.primes.Add(1), 10)
	err := n.showRequest(Request{ID: id, Title: p.title, Body: p.body, Silent: true})
	if err == nil {
		n.opts.Surface.Close(id)
	} else if !errors.Is(err, ErrDenied) && n.ctx.Err() == nil {
		// The prompt was ignored (ShowTimeout) or failed: the question is still open, but waiting for another
		// RequestAuthorization would never come (the core asks once). Fall back to "attempt again": the next real
		// post decides (and prompts, if the OS still has to ask).
		n.setState(func(st authState) authState {
			if st == authUnknown {
				return authRetry
			}
			return st
		})
	}
	p.res <- err
}

func (n *Notifier) show(c platform.NotificationContent) {
	id := c.Identifier
	_ = n.showRequest(Request{
		ID: id, Title: c.Title, Body: c.Body, Group: c.Category(), Silent: !c.PlaysSound,
		OnClick: func() {
			if a, ok := ActionFor(id, nil); ok && n.opts.Sink != nil {
				go n.opts.Sink(a)
			}
		},
	})
}

// showRequest runs one Show and applies its outcome to the state machine and the error path.
func (n *Notifier) showRequest(r Request) error {
	ctx, cancel := context.WithTimeout(n.ctx, n.opts.ShowTimeout)
	defer cancel()
	err := n.opts.Surface.Show(ctx, r)
	switch {
	case err == nil:
		n.setState(func(authState) authState { return authGranted })
	case errors.Is(err, ErrDenied):
		n.setState(func(authState) authState { return authDenied })
	case n.ctx.Err() != nil:
		// shutting down: not an error worth reporting
	case n.opts.OnError != nil:
		n.opts.OnError(err)
	default:
		n.dropped.Add(1)
	}
	return err
}

// Gated applies the core's presentation decision (Rust GatedNotifier): an incoming call is not posted while the
// window is focused; missed calls are posted quietly; with a custom ringtone the banner never plays a sound (the
// ringtone controller already rings, so a banner sound would make the call sound twice). Build it with NewGated:
// the ringtone flag has no default on purpose.
type Gated struct {
	inner platform.Notifier
	// foreground reports whether the main window is focused; called on the goroutine of Post, must not block.
	foreground     func() bool
	customRingtone atomic.Bool
}

var _ platform.Notifier = (*Gated)(nil)

// NewGated wraps inner. customRingtone says whether a ringtone of the app is playing for incoming calls; there is
// deliberately no default: forgetting it would make every call sound twice (ringtone plus banner sound). Change it
// later with SetCustomRingtone when the setting changes. foreground may be nil (never focused).
func NewGated(inner platform.Notifier, foreground func() bool, customRingtone bool) *Gated {
	g := &Gated{inner: inner, foreground: foreground}
	g.customRingtone.Store(customRingtone)
	return g
}

// SetCustomRingtone updates the flag of NewGated.
func (g *Gated) SetCustomRingtone(v bool) { g.customRingtone.Store(v) }

// Authorization forwards.
func (g *Gated) Authorization() platform.NotificationAuthorization { return g.inner.Authorization() }

// RequestAuthorization forwards.
func (g *Gated) RequestAuthorization() platform.NotificationAuthorization {
	return g.inner.RequestAuthorization()
}

// Recheck forwards when the inner notifier supports it.
func (g *Gated) Recheck() {
	if r, ok := g.inner.(Rechecker); ok {
		r.Recheck()
	}
}

// SetOnAuthChange forwards when the inner notifier supports it.
func (g *Gated) SetOnAuthChange(fn func()) {
	if o, ok := g.inner.(AuthObservable); ok {
		o.SetOnAuthChange(fn)
	}
}

// Post applies present.DecidePresentation.
func (g *Gated) Post(c platform.NotificationContent) {
	fg := g.foreground != nil && g.foreground()
	switch present.DecidePresentation(c.Kind, fg, fg) {
	case present.Suppress:
	case present.ShowBannerAndSound:
		if g.customRingtone.Load() {
			c.PlaysSound = false
		}
		g.inner.Post(c)
	case present.ShowQuietly:
		c.PlaysSound = false
		g.inner.Post(c)
	}
}

// Remove forwards.
func (g *Gated) Remove(ids []string) { g.inner.Remove(ids) }

// Rechecker is implemented by notifiers whose denial can be forgotten (Notifier, Gated).
type Rechecker interface{ Recheck() }

// StatusKey is the message of the Settings row about notifications; ok=false means no row on this OS.
func StatusKey(a platform.NotificationAuthorization) (i18n.Msg, bool) {
	switch a {
	case platform.AuthAuthorized:
		return i18n.NotificationsOn, true
	case platform.AuthDenied:
		return i18n.NotificationsOff, true
	case platform.AuthNotDetermined:
		return i18n.Checking, true
	}
	return 0, false
}

// Worker runs the core CallNotifier off the UI thread, in the order the state changes were reported (Rust
// NotificationWorker). One goroutine owns the CallNotifier (it is not safe for concurrent use). The queue is
// unbounded (states are small and a stuck OS prompt must not block the caller). After Stop every method is a
// no-op; Stop twice is safe.
type Worker struct {
	mu       sync.Mutex
	status   platform.NotificationAuthorization
	q        []func(*present.CallNotifier)
	stopped  bool
	wake     chan struct{}
	done     chan struct{}
	loc      i18n.Localizer
	notifier platform.Notifier
}

// StartWorker starts the goroutine and reads the authorisation once. Stop ends it.
func StartWorker(loc i18n.Localizer, notifier platform.Notifier) *Worker {
	w := &Worker{wake: make(chan struct{}, 1), done: make(chan struct{}), loc: loc, notifier: notifier}
	if o, ok := notifier.(AuthObservable); ok {
		// A denial that happens on a post (the notifier's goroutine) reaches the cached status without the wiring
		// having to call Refresh. Refresh only enqueues, so the callback never blocks the notifier.
		o.SetOnAuthChange(w.Refresh)
	}
	go w.run()
	return w
}

func (w *Worker) run() {
	defer close(w.done)
	n := present.NewCallNotifier()
	n.RefreshAuthorization(w.notifier)
	w.set(n.Authorization())
	for {
		w.mu.Lock()
		batch, stopped := w.q, w.stopped
		w.q = nil
		w.mu.Unlock()
		for _, job := range batch {
			job(n)
			w.set(n.Authorization())
		}
		if len(batch) == 0 {
			if stopped {
				return
			}
			<-w.wake
		}
	}
}

func (w *Worker) set(a platform.NotificationAuthorization) {
	w.mu.Lock()
	w.status = a
	w.mu.Unlock()
}

func (w *Worker) push(job func(*present.CallNotifier)) {
	w.mu.Lock()
	if w.stopped {
		w.mu.Unlock()
		return
	}
	w.q = append(w.q, job)
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// StateChanged queues a state change (old, new). The worker keeps CLONES (state.AppState.Clone): the caller may go
// on mutating or reusing its states (the store hands out shared snapshots; a mutation after the call must not race
// with the worker goroutine). Nil next is ignored; nil old is an empty state. Never blocks.
func (w *Worker) StateChanged(old, next *state.AppState) {
	if next == nil {
		return
	}
	next = next.Clone()
	if old == nil {
		old = state.NewAppState()
	} else {
		old = old.Clone()
	}
	w.push(func(n *present.CallNotifier) {
		title := func(c domain.CallInfo) domain.Option[string] { return intents.AccountTitleIn(next, c) }
		n.Process(w.loc, old, next, title, w.notifier)
	})
}

// Refresh re-reads the OS status (e.g. when the settings pane opens).
func (w *Worker) Refresh() {
	w.push(func(n *present.CallNotifier) { n.RefreshAuthorization(w.notifier) })
}

// Recheck is what the wiring calls when the app becomes active: it forgets a denial in the notifier (when it
// supports Rechecker) and refreshes the core's cached status, which otherwise keeps a denial for the process
// lifetime (present.CallNotifier never posts while its cached status is Denied).
func (w *Worker) Recheck() {
	w.push(func(n *present.CallNotifier) {
		if r, ok := w.notifier.(Rechecker); ok {
			r.Recheck()
		}
		n.RefreshAuthorization(w.notifier)
	})
}

// Authorization is the last known status.
func (w *Worker) Authorization() platform.NotificationAuthorization {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status
}

// Stop ends the goroutine after the queued jobs ran, waiting at most CloseTimeout (then ErrCloseTimeout, the
// worker is abandoned; a job stuck in an OS call ends by itself). Safe to call twice. Not for the MyGo main thread.
func (w *Worker) Stop() error {
	w.mu.Lock()
	already := w.stopped
	w.stopped = true
	w.mu.Unlock()
	if !already {
		if o, ok := w.notifier.(AuthObservable); ok {
			o.SetOnAuthChange(nil)
		}
		select {
		case w.wake <- struct{}{}:
		default:
		}
	}
	t := time.NewTimer(closeTimeout)
	defer t.Stop()
	select {
	case <-w.done:
		return nil
	case <-t.C:
		return ErrCloseTimeout
	}
}
