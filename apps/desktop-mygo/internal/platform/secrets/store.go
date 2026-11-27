package secrets

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
)

// Timing and sizing constants.
const (
	// DefaultTimeout is how long a Store call waits for the OS store once the item has been used successfully
	// (Rust `Duration::from_secs(20)`).
	DefaultTimeout = 20 * time.Second
	// DefaultFirstUseTimeout bounds a call on an item this Store has not yet read (found) or written successfully:
	// on macOS the first access of an item created by another binary shows a system dialog asking for the login
	// password, and the user needs time to answer it.
	DefaultFirstUseTimeout = 120 * time.Second
	// DefaultSlowCallThreshold is how long a call may run before Options.OnSlowCall is invoked.
	DefaultSlowCallThreshold = 3 * time.Second
	// MaxQueued is the number of requests that may wait behind the one being served. Rust's queue is unbounded; here
	// a request above this bound is refused at once with a "busy" error (see IsBusy).
	MaxQueued = 64
	// CloseWait is the longest Close waits for a backend call that is in flight. Close never blocks longer; the
	// worker then exits by itself as soon as the backend returns.
	CloseWait = 2 * time.Second
)

// Backend is one OS credential store addressed the way the old toolkit addressed it: an item URL (`<app_id>.sip/<uuid>`)
// and a user name (the uuid). Implementations must be safe for concurrent use and must never put value bytes in an
// error. Like the old toolkit, real backends look items up by URL alone (username is written, not matched); the
// username is what a rewritten item carries.
type Backend interface {
	// Get returns the stored bytes, found == false when no item exists.
	Get(url, username string) (value []byte, found bool, err error)
	// Set creates the item or replaces its value (and username).
	Set(url, username string, value []byte) error
	// Delete removes the item. A missing item is NOT an error.
	Delete(url, username string) error
}

// Kind classifies a backend failure.
type Kind int

// Failure kinds.
const (
	KindFailed      Kind = iota // any other failure
	KindUnavailable             // no store on this system (no framework, no service, no desktop session)
	KindCanceled                // the user dismissed the OS prompt
	KindDenied                  // access refused: wrong password, ACL denied, or the store is locked and cannot prompt
	KindTooLarge                // the value exceeds what the store accepts
)

// BackendError is the error type of backends. Message never contains a secret.
type BackendError struct {
	Kind    Kind
	Code    int64 // OSStatus / Win32 error, when HasCode
	HasCode bool
	Message string
}

// Error is the message.
func (e *BackendError) Error() string { return e.Message }

func newBackendError(kind Kind, message string) *BackendError {
	return &BackendError{Kind: kind, Message: message}
}

func newCodedError(kind Kind, code int64, message string) *BackendError {
	return &BackendError{Kind: kind, Code: code, HasCode: true, Message: message}
}

// ErrProductionIdentity is returned by System for a production identity in a build that is not a release build.
var ErrProductionIdentity = errors.New("secrets: the production identity may only use the OS credential store in a release build")

// Options tunes a Store. The zero value is the production behaviour.
type Options struct {
	// Timeout bounds every call on an item that has already been used successfully (default DefaultTimeout),
	// measured from the moment the request is queued, like the Rust bridge.
	Timeout time.Duration
	// FirstUseTimeout bounds a call on an item that this Store has not yet read (found) or written successfully
	// (default DefaultFirstUseTimeout, never less than Timeout). The Keychain asks the user for the login password
	// the first time an item created by another binary is accessed, and Keychain ACLs are per item, so the
	// allowance is per item (URL), not per Store. A delete or a lookup that finds nothing does not end it: they do
	// not prove the item was authorised.
	FirstUseTimeout time.Duration
	// SlowCallThreshold is how long a call may run before OnSlowCall is invoked (default DefaultSlowCallThreshold).
	SlowCallThreshold time.Duration
	// OnSlowCall, when set, is invoked at most once per call, from its own goroutine, when the call is still
	// unanswered after SlowCallThreshold, with the time elapsed since the request was queued. The shell uses it to
	// tell the user that a system dialog may be waiting. It must not block for long and must not retain the Store's
	// lock (it holds none); a panic in it is contained.
	OnSlowCall func(elapsed time.Duration)
	// OnSlowCallEnd, when set, is invoked once for every call whose OnSlowCall ran, when that call returns (answer,
	// timeout, cancel or shutdown), after OnSlowCall has returned: the pair lets the app show "a system dialog may be
	// waiting" for exactly as long as it is true. It carries no argument and no secret; it must not block for long, and
	// a panic in it is contained.
	OnSlowCallEnd func()
	// OnUIGoroutine, when set and returning true, makes every call fail at once (Rust refuses calls from the UI
	// thread because they would deadlock). Go cannot identify the UI goroutine itself, so the shell injects this;
	// MainThreadPredicate is a ready-made one for a UI loop that runs on the locked main thread.
	OnUIGoroutine func() bool
}

type op int

const (
	opRead op = iota
	opWrite
	opDelete
)

func (o op) name() string { return [...]string{"read", "write", "delete"}[o] }

// request is one queued call. It holds the password bytes of a write behind a pointer and redacts under every
// rendering (promoted from redacted).
type request struct {
	redacted
	op       op
	url      string
	username string
	value    *secretBytes // a write's password; wiped by whoever finishes the request
	reply    chan reply   // buffered 1: the worker never blocks on a caller that left
	// abandoned is set by a caller that no longer waits (timeout, Close, cancellation). A read whose caller left is
	// not executed, and the value of a read that completes after the caller left is wiped by the worker.
	abandoned atomic.Bool
}

// reply is the answer to a request; for a read it holds the password bytes and redacts under every rendering.
type reply struct {
	redacted
	value *secretBytes
	found bool
	err   error
}

// finish delivers the answer. It runs exactly once per request, either by the worker or by Close (which drains the
// queue). If the caller has already left, the answer is taken back and wiped here, so a read value is never parked
// in the channel.
func (r *request) finish(rep reply) {
	r.value.wipe() // the request's own buffer (a write's password) is never needed again
	r.reply <- rep
	if r.abandoned.Load() {
		r.discardReply()
	}
}

// discardReply takes an undelivered answer out of the channel and wipes it. Safe to call from the caller and the
// worker at the same time: only one of them gets the value.
func (r *request) discardReply() {
	select {
	case rep := <-r.reply:
		rep.value.wipe()
	default:
	}
}

// abandon is called by a caller that stops waiting.
func (r *request) abandon() {
	r.abandoned.Store(true)
	r.discardReply()
}

// failureClass tells the failures a caller may want to react to apart.
type failureClass int

const (
	classOther failureClass = iota
	classTimeout
	classBusy
	classShutdown
	classCanceled
)

// storeFailure is a platform.SecretStoreError (errors.As / platform.AsSecretStoreError find it) that also carries
// its class. Never contains a secret.
type storeFailure struct {
	platform.SecretStoreError
	class failureClass
}

func classOf(err error) failureClass {
	var f storeFailure
	if errors.As(err, &f) {
		return f.class
	}
	return classOther
}

// IsTimeout reports whether err is the "the credential store did not answer in time" failure of a Store call. It is
// RETRYABLE: the OS request was not cancelled and may still complete (a write still takes effect, a read's value is
// discarded), so a retry queues behind it; typically a system dialog is waiting for the user (see Options.OnSlowCall).
func IsTimeout(err error) bool { return classOf(err) == classTimeout }

// IsBusy reports whether err is the immediate refusal of a call because MaxQueued requests were already waiting.
// Nothing was queued and nothing was executed; retry later. Not a timeout.
func IsBusy(err error) bool { return classOf(err) == classBusy }

// IsShuttingDown reports whether err is the failure of a call made on, or pending at, a closed Store.
func IsShuttingDown(err error) bool { return classOf(err) == classShutdown }

// Store is the platform.SecretStore of the OS credential store.
//
// Requests are served one at a time in FIFO order by one worker goroutine (the Rust bridge serialises them through one
// UI-thread task). Semantics, in full:
//
//   - Timeout: a call that is not answered in time returns a timeout error (IsTimeout, retryable). The OS request is NOT
//     cancelled, exactly like Rust. A write that timed out is still executed, in order, so a newer value is never
//     overwritten by an older one (its plaintext stays in memory until it is executed or the Store is closed); a read that
//     timed out before the worker took it is skipped (no side effects, and no needless prompt; Rust would run it), and
//     one that completes late is discarded and its buffer wiped. A backend that never returns makes every later call
//     time out, until MaxQueued requests are waiting: then calls fail at once with a busy error.
//   - Queue: at most MaxQueued requests wait behind the one in service; the next call fails at once with a busy error
//     (IsBusy), counted by BusyRejections. DEVIATION from Rust, whose queue is unbounded.
//   - Close: calls waiting in the queue or for the in-flight backend call fail at once with the "shutting down"
//     message; queued requests are NOT executed after Close (a deviation from "eventually processed": nobody is
//     waiting and the app is exiting); the in-flight backend call completes by itself and its result is wiped.
//
// Safe for concurrent use. Must not be copied after first use.
type Store struct {
	noCopy noCopy
	redacted

	identity  platform.AppIdentity
	service   string
	backend   Backend
	timeout   time.Duration
	firstUse  time.Duration
	slowAfter time.Duration
	onSlow    func(time.Duration)
	onSlowEnd func()
	onUI      func() bool

	mu      sync.Mutex
	queue   []*request
	started bool
	closed  bool
	touched map[string]struct{} // item URLs read (found) or written successfully
	wake    chan struct{}       // capacity 1: the queue gained a request

	stop       chan struct{} // closed by Close
	workerDone chan struct{} // closed when the worker has exited
	closeOnce  sync.Once

	busy atomic.Uint64
}

var _ platform.SecretStore = (*Store)(nil)

// NewStore returns a Store of identity over backend. The worker starts with the first call; Close stops it.
func NewStore(identity platform.AppIdentity, backend Backend, opts Options) *Store {
	t := opts.Timeout
	if t <= 0 {
		t = DefaultTimeout
	}
	f := opts.FirstUseTimeout
	if f <= 0 {
		f = DefaultFirstUseTimeout
	}
	f = max(f, t)
	sl := opts.SlowCallThreshold
	if sl <= 0 {
		sl = DefaultSlowCallThreshold
	}
	return &Store{
		identity:   identity,
		service:    identity.CredentialService(),
		backend:    backend,
		timeout:    t,
		firstUse:   f,
		slowAfter:  sl,
		onSlow:     opts.OnSlowCall,
		onSlowEnd:  opts.OnSlowCallEnd,
		onUI:       opts.OnUIGoroutine,
		touched:    map[string]struct{}{},
		wake:       make(chan struct{}, 1),
		stop:       make(chan struct{}),
		workerDone: make(chan struct{}),
	}
}

// URL is the item URL of an account: `<app_id>.sip/<lowercase-hyphenated uuid>` (Rust `CredentialSecretStore::url`).
func (s *Store) URL(account domain.UUID) string { return s.service + "/" + account.String() }

// Username is the user name of an item: the account UUID string.
func (s *Store) Username(account domain.UUID) string { return account.String() }

// BusyRejections is the number of calls refused with a busy error since the Store was created.
func (s *Store) BusyRejections() uint64 { return s.busy.Load() }

// Close fails every waiting call with the "shutting down" message, refuses later calls, and stops the worker. It
// waits for an in-flight backend call at most CloseWait; the worker exits by itself when that call returns, so
// nothing leaks. Idempotent and safe from several goroutines.
func (s *Store) Close() {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		pending := s.queue
		s.queue = nil
		s.mu.Unlock()
		close(s.stop)
		for _, r := range pending {
			r.finish(reply{err: errShuttingDown})
		}
	})
	s.mu.Lock()
	started := s.started
	s.mu.Unlock()
	if !started {
		return
	}
	timer := time.NewTimer(closeWait)
	defer timer.Stop()
	select {
	case <-s.workerDone:
	case <-timer.C:
	}
}

// closeWait is CloseWait; a variable only so that a test can shorten it.
var closeWait = CloseWait

var (
	errShuttingDown = newBackendError(KindFailed, "shutting down")
	errAbandoned    = newBackendError(KindFailed, "abandoned")
)

// enqueue appends r unless the Store is closed or full. The worker starts under the same lock that checks closed, so
// a worker is never started on a closed Store.
func (s *Store) enqueue(r *request) failureClass {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return classShutdown
	}
	if len(s.queue) >= MaxQueued {
		s.busy.Add(1)
		return classBusy
	}
	s.queue = append(s.queue, r)
	if !s.started {
		s.started = true
		go s.work()
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return classOther
}

func (s *Store) work() {
	defer close(s.workerDone)
	for {
		r := s.next()
		if r == nil {
			return
		}
		s.execute(r)
	}
}

// next blocks for the oldest queued request; nil once the Store is closed.
func (s *Store) next() *request {
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return nil
		}
		if len(s.queue) > 0 {
			r := s.queue[0]
			copy(s.queue, s.queue[1:])
			s.queue[len(s.queue)-1] = nil
			s.queue = s.queue[:len(s.queue)-1]
			s.mu.Unlock()
			return r
		}
		s.mu.Unlock()
		select {
		case <-s.wake:
		case <-s.stop:
		}
	}
}

// execute serves one request and ALWAYS finishes it, also when the backend panics (the deferred finish wipes the
// request's buffer and delivers an error).
func (s *Store) execute(r *request) {
	out := reply{err: newBackendError(KindFailed, "the credential backend failed unexpectedly")}
	defer func() {
		_ = recover() // the panic value could echo request data: never forwarded
		r.finish(out)
	}()
	if r.op == opRead && r.abandoned.Load() {
		out = reply{err: errAbandoned} // nobody is waiting: do not touch the OS store
		return
	}
	out = s.run(r)
	if out.err == nil && (r.op == opWrite || (r.op == opRead && out.found)) {
		s.mu.Lock()
		s.touched[r.url] = struct{}{}
		s.mu.Unlock()
	}
}

func (s *Store) run(r *request) reply {
	switch r.op {
	case opRead:
		v, ok, err := s.backend.Get(r.url, r.username)
		if err != nil {
			clear(v)
			return reply{err: err}
		}
		return reply{value: newSecretBytes(v), found: ok}
	case opWrite:
		return reply{err: s.backend.Set(r.url, r.username, r.value.bytes())}
	default:
		return reply{err: s.backend.Delete(r.url, r.username)}
	}
}

func opError(o op, status domain.Option[int64], message string) platform.SecretStoreError {
	return platform.SecretStoreError{Operation: o.name(), Status: status, Message: message}
}

func classified(o op, class failureClass, message string) error {
	return storeFailure{SecretStoreError: opError(o, domain.None[int64](), message), class: class}
}

const busyMessage = "the credential store is busy: too many requests are waiting"
const canceledMessage = "the credential store call was canceled"

// mapError turns a backend failure into a SecretStoreError of the operation. Like Rust, the operation is the
// operation's name and the message the failure text; the status is the OS code when the backend has one. An
// unavailable store is reported as operation "open" (rendered "credential store open failed: ...").
func mapError(o op, err error) platform.SecretStoreError {
	var be *BackendError
	if errors.As(err, &be) {
		status := domain.None[int64]()
		if be.HasCode {
			status = domain.Some(be.Code)
		}
		if be.Kind == KindUnavailable {
			return platform.SecretStoreError{Operation: "open", Status: status, Message: be.Message}
		}
		return opError(o, status, be.Message)
	}
	// An error of an unknown type: its text could in principle contain anything, so it is not forwarded.
	return opError(o, domain.None[int64](), "the credential store failed")
}

// timeoutFor is FirstUseTimeout until the item has been used successfully, then Timeout.
func (s *Store) timeoutFor(url string) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.touched[url]; ok {
		return s.timeout
	}
	return s.firstUse
}

// watchSlow arms the OnSlowCall hook for one call; the returned function disarms it. When the hook ran, the disarm
// waits for it to return and then runs OnSlowCallEnd, so the two never overlap and the end never comes first.
func (s *Store) watchSlow(start time.Time) func() {
	if s.onSlow == nil {
		return func() {}
	}
	var mu sync.Mutex
	done, fired := false, false
	t := time.AfterFunc(s.slowAfter, func() {
		mu.Lock()
		defer mu.Unlock()
		if done {
			return
		}
		fired = true
		defer func() { _ = recover() }()
		s.onSlow(time.Since(start))
	})
	return func() {
		t.Stop()
		mu.Lock()
		done = true
		was := fired
		mu.Unlock()
		if was && s.onSlowEnd != nil {
			defer func() { _ = recover() }()
			s.onSlowEnd()
		}
	}
}

// do queues one request and waits for its answer. value, when not nil, is the plaintext of a write: do owns it from
// here on and wipes it on every path (refusal, queue overflow, shutdown, panic, completion).
func (s *Store) do(ctx context.Context, o op, url, username string, value []byte, timeout time.Duration) (rep reply, err error) {
	buf := newSecretBytes(value)
	queued := false
	defer func() {
		if !queued {
			buf.wipe()
		}
	}()
	if s.onUI != nil && s.onUI() {
		return reply{}, opError(o, domain.None[int64](), i18n.Localizer{}.Tr(i18n.CredOnUiThread))
	}
	req := &request{op: o, url: url, username: username, value: buf, reply: make(chan reply, 1)}
	switch s.enqueue(req) {
	case classShutdown:
		return reply{}, classified(o, classShutdown, i18n.Localizer{}.Tr(i18n.CredShuttingDown))
	case classBusy:
		return reply{}, classified(o, classBusy, busyMessage)
	}
	queued = true
	start := time.Now()
	defer s.watchSlow(start)()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	var ctxDone <-chan struct{}
	if ctx != nil {
		ctxDone = ctx.Done()
	}
	select {
	case r := <-req.reply:
		if r.err != nil {
			r.value.wipe()
			if errors.Is(r.err, errShuttingDown) {
				return reply{}, classified(o, classShutdown, i18n.Localizer{}.Tr(i18n.CredShuttingDown))
			}
			return reply{}, mapError(o, r.err)
		}
		return r, nil
	case <-timer.C:
		req.abandon()
		return reply{}, classified(o, classTimeout, i18n.Localizer{}.Tr(i18n.CredTimeout))
	case <-s.stop:
		req.abandon()
		return reply{}, classified(o, classShutdown, i18n.Localizer{}.Tr(i18n.CredShuttingDown))
	case <-ctxDone:
		req.abandon()
		return reply{}, classified(o, classCanceled, canceledMessage)
	}
}

func (s *Store) call(account domain.UUID, o op, value []byte) (reply, error) {
	url := s.URL(account)
	return s.do(nil, o, url, s.Username(account), value, s.timeoutFor(url))
}

// warmItem is the fixed, never-existing item Warm looks up. It is under the identity's service so it cannot collide
// with an account item (those end in a UUID).
const warmItem = "warm-up"

// Warm makes one harmless call at start-up, in the background, so that whatever the OS store needs before it can
// answer (loading the framework, and possibly unlocking a locked login Keychain) may happen early and not under the
// user's first login. It looks up the fixed item `<service>/warm-up`, which never exists: no stored secret is read,
// nothing is written, the answer "not found" is success.
//
// What it can NOT do: macOS Keychain access control is per item, so Warm cannot pre-authorise the items of the
// accounts (the "allow this app to use the login Keychain item" dialog for an item created by another binary, e.g.
// by the old app, still appears on that item's first read or write). It also does not shorten the first-use allowance
// of any item. UNVERIFIED on a real Keychain: whether a not-found lookup shows an unlock dialog for a locked Keychain
// at all (it may fail instead, or show nothing); the claim above is the intent, not an observed behaviour. Use
// Options.OnSlowCall to tell the user that a system dialog may be waiting.
//
// Warm blocks (never call it on the UI goroutine) for at most FirstUseTimeout; ctx cancels the wait only, the OS
// request is not cancelled. A timeout is retryable (IsTimeout).
func (s *Store) Warm(ctx context.Context) error {
	_, err := s.do(ctx, opRead, s.service+"/"+warmItem, warmItem, nil, s.firstUse)
	return err
}

// Password returns the stored password, absent when no item exists. A stored value that is not UTF-8 text is an
// error (Rust CredPasswordNotText). Blocks: never call on the UI goroutine.
func (s *Store) Password(account domain.UUID) (domain.Option[domain.Secret], error) {
	r, err := s.call(account, opRead, nil)
	if err != nil {
		return domain.NoSecret(), err
	}
	defer r.value.wipe()
	if !r.found {
		return domain.NoSecret(), nil
	}
	if !utf8.Valid(r.value.bytes()) {
		return domain.NoSecret(), opError(opRead, domain.None[int64](), i18n.Localizer{}.Tr(i18n.CredPasswordNotText))
	}
	return domain.Some(domain.NewSecret(string(r.value.bytes()))), nil
}

// SetPassword stores (overwrites) the password of account. Blocks: never call on the UI goroutine.
func (s *Store) SetPassword(password domain.Secret, account domain.UUID) error {
	_, err := s.call(account, opWrite, []byte(password.Reveal()))
	return err
}

// DeletePassword removes the item; a missing item is success. Blocks: never call on the UI goroutine.
func (s *Store) DeletePassword(account domain.UUID) error {
	_, err := s.call(account, opDelete, nil)
	return err
}
