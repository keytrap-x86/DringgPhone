package secrets

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
)

// DefaultTimeout is how long a Store call waits for the OS store (Rust `Duration::from_secs(20)`).
const DefaultTimeout = 20 * time.Second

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
	// Timeout bounds every call (default DefaultTimeout), measured from the moment the request is queued, like the
	// Rust bridge.
	Timeout time.Duration
	// OnUIGoroutine, when set and returning true, makes every call fail at once (Rust refuses calls from the UI
	// thread because they would deadlock). Go cannot identify the UI goroutine itself, so the shell injects this.
	OnUIGoroutine func() bool
}

type op int

const (
	opRead op = iota
	opWrite
	opDelete
)

func (o op) name() string { return [...]string{"read", "write", "delete"}[o] }

type request struct {
	op       op
	url      string
	username string
	value    []byte
	reply    chan reply // buffered 1: the worker never blocks on a caller that timed out
}

type reply struct {
	value []byte
	found bool
	err   error
}

// Format redacts: a reply holds the password bytes.
func (reply) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, domain.RedactedText) }

// Format redacts: a queued request holds the password bytes, so no verb may print them.
func (request) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "secrets.request{<redacted>}")
}

// LogValue redacts (log/slog).
func (request) LogValue() slog.Value { return slog.StringValue(domain.RedactedText) }

// Store is the platform.SecretStore of the OS credential store. Requests are served one at a time in order by one
// worker goroutine (the Rust bridge serialises them through one UI-thread task), and a call that is not answered in
// time returns a timeout error while the OS request keeps running: its late result is dropped and it is NOT
// cancelled, exactly like the Rust bridge. A backend that never returns therefore times out every later call too.
// Safe for concurrent use.
type Store struct {
	identity platform.AppIdentity
	service  string
	backend  Backend
	timeout  time.Duration
	onUI     func() bool

	startOnce sync.Once
	queue     chan *request
	done      chan struct{}
	closeOnce sync.Once
}

var _ platform.SecretStore = (*Store)(nil)

// NewStore returns a Store of identity over backend. The worker starts with the first call; Close stops it.
func NewStore(identity platform.AppIdentity, backend Backend, opts Options) *Store {
	t := opts.Timeout
	if t <= 0 {
		t = DefaultTimeout
	}
	return &Store{
		identity: identity,
		service:  identity.CredentialService(),
		backend:  backend,
		timeout:  t,
		onUI:     opts.OnUIGoroutine,
		queue:    make(chan *request, 64),
		done:     make(chan struct{}),
	}
}

// URL is the item URL of an account: `<app_id>.sip/<lowercase-hyphenated uuid>` (Rust `CredentialSecretStore::url`).
func (s *Store) URL(account domain.UUID) string { return s.service + "/" + account.String() }

// Username is the user name of an item: the account UUID string.
func (s *Store) Username(account domain.UUID) string { return account.String() }

// Format redacts nothing secret (the store holds none) but keeps `%v` short and free of the backend contents.
func (s *Store) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "secrets.Store{"+s.service+"}")
}

// Close stops the worker. Later calls fail with the "app is shutting down" message (Rust: the request channel is
// closed). Pending calls still get their answer or time out.
func (s *Store) Close() { s.closeOnce.Do(func() { close(s.done) }) }

func (s *Store) start() {
	s.startOnce.Do(func() { go s.work() })
}

func (s *Store) work() {
	for {
		select {
		case <-s.done:
			return
		case r := <-s.queue:
			r.reply <- s.run(r)
		}
	}
}

// run calls the backend, turning a panic into an error (the message never includes the panic value, which could echo
// request data).
func (s *Store) run(r *request) (out reply) {
	defer func() {
		if recover() != nil {
			out = reply{err: newBackendError(KindFailed, "the credential backend failed unexpectedly")}
		}
	}()
	switch r.op {
	case opRead:
		v, ok, err := s.backend.Get(r.url, r.username)
		return reply{value: v, found: ok, err: err}
	case opWrite:
		err := s.backend.Set(r.url, r.username, r.value)
		clear(r.value)
		return reply{err: err}
	default:
		return reply{err: s.backend.Delete(r.url, r.username)}
	}
}

func opError(o op, status domain.Option[int64], message string) platform.SecretStoreError {
	return platform.SecretStoreError{Operation: o.name(), Status: status, Message: message}
}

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

func (s *Store) call(account domain.UUID, o op, value []byte) (reply, error) {
	if s.onUI != nil && s.onUI() {
		return reply{}, opError(o, domain.None[int64](), i18n.Localizer{}.Tr(i18n.CredOnUiThread))
	}
	select {
	case <-s.done:
		return reply{}, opError(o, domain.None[int64](), i18n.Localizer{}.Tr(i18n.CredShuttingDown))
	default:
	}
	s.start()
	req := &request{op: o, url: s.URL(account), username: s.Username(account), value: value, reply: make(chan reply, 1)}
	timer := time.NewTimer(s.timeout)
	defer timer.Stop()
	select {
	case s.queue <- req:
	case <-timer.C:
		return reply{}, opError(o, domain.None[int64](), i18n.Localizer{}.Tr(i18n.CredTimeout))
	case <-s.done:
		return reply{}, opError(o, domain.None[int64](), i18n.Localizer{}.Tr(i18n.CredShuttingDown))
	}
	select {
	case r := <-req.reply:
		if r.err != nil {
			return reply{}, mapError(o, r.err)
		}
		return r, nil
	case <-timer.C:
		return reply{}, opError(o, domain.None[int64](), i18n.Localizer{}.Tr(i18n.CredTimeout))
	}
}

// Password returns the stored password, absent when no item exists. A stored value that is not UTF-8 text is an
// error (Rust CredPasswordNotText). Blocks: never call on the UI goroutine.
func (s *Store) Password(account domain.UUID) (domain.Option[domain.Secret], error) {
	r, err := s.call(account, opRead, nil)
	if err != nil {
		return domain.NoSecret(), err
	}
	if !r.found {
		return domain.NoSecret(), nil
	}
	if !utf8.Valid(r.value) {
		clear(r.value)
		return domain.NoSecret(), opError(opRead, domain.None[int64](), i18n.Localizer{}.Tr(i18n.CredPasswordNotText))
	}
	secret := domain.NewSecret(string(r.value))
	clear(r.value)
	return domain.Some(secret), nil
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
