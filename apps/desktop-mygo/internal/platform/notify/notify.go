// Package notify implements core/platform.Notifier over the MyGo desktop notification API (ported from Rust
// `dringg-app-platform::notify`).
//
// MyGo v0.10.0 notifications carry title, body, replace-by-ID, a silent flag and ONE click callback; they have no
// action buttons, no urgency, no category and no authorisation query (checked in mygo modules.go). Consequences,
// all recorded as parity gaps in the package report:
//   - Answer / Decline cannot be notification buttons (Rust: freedesktop actions, Windows toast buttons). A click on
//     the notification maps to ActionOpen only; Buttons still returns the ids the Rust table defines, for a future
//     native layer.
//   - Authorisation: MyGo has no "ask only" call. Where the OS prompts on the first notification (macOS) the
//     notifier is NotDetermined until RequestAuthorization, which answers Authorized optimistically (the core only
//     posts when Authorized); a later ErrNotificationsDenied from Show turns the status into Denied.
//
// Goroutines: Post and Remove only enqueue and return at once; one worker goroutine runs the MyGo calls in order (a
// removal can never overtake the post it belongs to). The click callback arrives on the MyGo main thread and
// hands the action to the sink on a fresh goroutine, so the sink never blocks the UI thread.
package notify

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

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
	// PromptsOnFirstShow: the OS asks for permission at the first Show (macOS). Authorization is then NotDetermined
	// until RequestAuthorization.
	PromptsOnFirstShow bool
	// ShowTimeout bounds one Show (a permission prompt left open); default 60 s.
	ShowTimeout time.Duration
	// OnError receives non-denial Show errors (never contains notification text). Optional.
	OnError func(error)
}

type op struct {
	post   *platform.NotificationContent
	remove []string
	sync   chan struct{}
}

// Notifier implements platform.Notifier.
type Notifier struct {
	opts Options

	mu         sync.Mutex
	requested  bool
	denied     bool
	closed     bool
	queue      []op
	wake       chan struct{}
	workerDone chan struct{}
}

var _ platform.Notifier = (*Notifier)(nil)

// New starts the notifier's worker goroutine; call Close to end it.
func New(o Options) *Notifier {
	if o.ShowTimeout <= 0 {
		o.ShowTimeout = 60 * time.Second
	}
	n := &Notifier{opts: o, wake: make(chan struct{}, 1), workerDone: make(chan struct{})}
	go n.run()
	return n
}

// Close stops the worker after the queued operations ran.
func (n *Notifier) Close() {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		return
	}
	n.closed = true
	n.mu.Unlock()
	select {
	case n.wake <- struct{}{}:
	default:
	}
	<-n.workerDone
}

// Authorization: Unavailable when the OS cannot show notifications; Denied after a refusal; NotDetermined on a
// prompting OS before RequestAuthorization; otherwise Authorized (freedesktop and Windows have no permission).
func (n *Notifier) Authorization() platform.NotificationAuthorization {
	if !n.opts.Surface.Supported() {
		return platform.AuthUnavailable
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	switch {
	case n.denied:
		return platform.AuthDenied
	case n.opts.PromptsOnFirstShow && !n.requested:
		return platform.AuthNotDetermined
	}
	return platform.AuthAuthorized
}

// RequestAuthorization cannot show a prompt by itself in MyGo: it marks the request done (the first Show prompts).
func (n *Notifier) RequestAuthorization() platform.NotificationAuthorization {
	n.mu.Lock()
	n.requested = true
	n.mu.Unlock()
	return n.Authorization()
}

// Post enqueues the notification; never blocks.
func (n *Notifier) Post(c platform.NotificationContent) { n.enqueue(op{post: &c}) }

// Remove enqueues the removals; never blocks.
func (n *Notifier) Remove(ids []string) {
	n.enqueue(op{remove: append([]string(nil), ids...)})
}

// Flush blocks until everything enqueued before it ran (tests, shutdown).
func (n *Notifier) Flush() {
	ch := make(chan struct{})
	n.enqueue(op{sync: ch})
	<-ch
}

func (n *Notifier) enqueue(o op) {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		if o.sync != nil {
			close(o.sync)
		}
		return
	}
	n.queue = append(n.queue, o)
	n.mu.Unlock()
	select {
	case n.wake <- struct{}{}:
	default:
	}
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
	case o.post != nil:
		n.show(*o.post)
	default:
		for _, id := range o.remove {
			n.opts.Surface.Close(id)
		}
	}
}

func (n *Notifier) show(c platform.NotificationContent) {
	ctx, cancel := context.WithTimeout(context.Background(), n.opts.ShowTimeout)
	defer cancel()
	id := c.Identifier
	err := n.opts.Surface.Show(ctx, Request{
		ID: id, Title: c.Title, Body: c.Body, Group: c.Category(), Silent: !c.PlaysSound,
		OnClick: func() {
			if a, ok := ActionFor(id, nil); ok && n.opts.Sink != nil {
				go n.opts.Sink(a)
			}
		},
	})
	switch {
	case err == nil:
		n.mu.Lock()
		n.denied = false
		n.mu.Unlock()
	case errors.Is(err, ErrDenied):
		n.mu.Lock()
		n.denied = true
		n.mu.Unlock()
	case n.opts.OnError != nil:
		n.opts.OnError(err)
	}
}

// Gated applies the core's presentation decision (Rust GatedNotifier): an incoming call is not posted while the
// window is focused; missed calls are posted quietly; with a custom ringtone the banner never plays a sound.
type Gated struct {
	Inner platform.Notifier
	// Foreground reports whether the main window is focused; called on the goroutine of Post, must not block.
	Foreground     func() bool
	CustomRingtone bool
}

var _ platform.Notifier = Gated{}

// Authorization forwards.
func (g Gated) Authorization() platform.NotificationAuthorization { return g.Inner.Authorization() }

// RequestAuthorization forwards.
func (g Gated) RequestAuthorization() platform.NotificationAuthorization {
	return g.Inner.RequestAuthorization()
}

// Post applies present.DecidePresentation.
func (g Gated) Post(c platform.NotificationContent) {
	fg := g.Foreground != nil && g.Foreground()
	switch present.DecidePresentation(c.Kind, fg, fg) {
	case present.Suppress:
	case present.ShowBannerAndSound:
		if g.CustomRingtone {
			c.PlaysSound = false
		}
		g.Inner.Post(c)
	case present.ShowQuietly:
		c.PlaysSound = false
		g.Inner.Post(c)
	}
}

// Remove forwards.
func (g Gated) Remove(ids []string) { g.Inner.Remove(ids) }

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
// NotificationWorker). One goroutine owns the CallNotifier (it is not safe for concurrent use).
type Worker struct {
	mu       sync.Mutex
	status   platform.NotificationAuthorization
	jobs     chan func(*present.CallNotifier)
	done     chan struct{}
	loc      i18n.Localizer
	notifier platform.Notifier
}

// StartWorker starts the goroutine and reads the authorisation once. Stop ends it.
func StartWorker(loc i18n.Localizer, notifier platform.Notifier) *Worker {
	w := &Worker{jobs: make(chan func(*present.CallNotifier), 1024), done: make(chan struct{})}
	go func() {
		defer close(w.done)
		n := present.NewCallNotifier()
		n.RefreshAuthorization(notifier)
		w.set(n.Authorization())
		for job := range w.jobs {
			job(n)
			w.set(n.Authorization())
		}
	}()
	w.loc, w.notifier = loc, notifier
	return w
}

func (w *Worker) set(a platform.NotificationAuthorization) {
	w.mu.Lock()
	w.status = a
	w.mu.Unlock()
}

// StateChanged queues a state change (old, new); neither state may be mutated afterwards. Never blocks the caller
// except when 1024 changes are already queued.
func (w *Worker) StateChanged(old, next *state.AppState) {
	w.jobs <- func(n *present.CallNotifier) {
		title := func(c domain.CallInfo) domain.Option[string] { return intents.AccountTitleIn(next, c) }
		n.Process(w.loc, old, next, title, w.notifier)
	}
}

// Refresh re-reads the OS status (e.g. when the settings pane opens).
func (w *Worker) Refresh() {
	w.jobs <- func(n *present.CallNotifier) { n.RefreshAuthorization(w.notifier) }
}

// Authorization is the last known status.
func (w *Worker) Authorization() platform.NotificationAuthorization {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status
}

// Stop ends the goroutine after the queued jobs ran.
func (w *Worker) Stop() { close(w.jobs); <-w.done }
