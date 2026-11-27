package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
)

// SecretStoreError is a failure of the OS credential store. Never contains a secret. Comparable value type
// implementing error. Return values, not pointers (see As).
type SecretStoreError struct {
	// Operation is "read", "write", "delete" or another operation name.
	Operation string
	// Status is the OS status code, when there is one.
	Status  domain.Option[int64]
	Message string
}

// Localize renders the error in the language of loc (Rust Display uses the process language).
func (e SecretStoreError) Localize(loc i18n.Localizer) string {
	switch e.Operation {
	case "read":
		return loc.Tr(i18n.CredentialReadFailed, i18n.A("message", e.Message))
	case "write":
		return loc.Tr(i18n.CredentialWriteFailed, i18n.A("message", e.Message))
	case "delete":
		return loc.Tr(i18n.CredentialDeleteFailed, i18n.A("message", e.Message))
	}
	return loc.Tr(i18n.CredentialStoreFailed, i18n.A("operation", e.Operation), i18n.A("message", e.Message))
}

// As lets errors.As find a SecretStoreError whether the chain holds the value or a *SecretStoreError (value receivers
// make both implement error); plain errors.As misses a pointer when the target is a value. Supports targets of type
// *SecretStoreError and **SecretStoreError. Implementations SHOULD return values, not pointers. See AsSecretStoreError.
func (e SecretStoreError) As(target any) bool {
	switch t := target.(type) {
	case *SecretStoreError:
		*t = e
		return true
	case **SecretStoreError:
		c := e
		*t = &c
		return true
	}
	return false
}

// AsSecretStoreError extracts the first SecretStoreError (value or pointer) of err's chain.
func AsSecretStoreError(err error) (SecretStoreError, bool) {
	var e SecretStoreError
	if err != nil && errors.As(err, &e) {
		return e, true
	}
	return SecretStoreError{}, false
}

// Error is Localize in English (the default language).
func (e SecretStoreError) Error() string { return e.Localize(i18n.Localizer{}) }

// SecretStore keeps passwords by account UUID (Windows Credential Locker, libsecret, ...). The core has no "has
// password" field, so this store is the only truth about whether a password exists. Implementations must be safe for
// concurrent use. Errors are SecretStoreError values (use errors.As).
type SecretStore interface {
	// Password returns an absent Option when no item exists.
	Password(account domain.UUID) (domain.Option[domain.Secret], error)
	// SetPassword stores (overwrites) the password; the text is read only by the OS-store adapter.
	SetPassword(password domain.Secret, account domain.UUID) error
	// DeletePassword: deleting a missing item is not an error.
	DeletePassword(account domain.UUID) error
}

type failingOp struct {
	op  string
	err SecretStoreError
}

// InMemorySecretStore is the in-memory fake with failure injection. Safe for concurrent use (one mutex); the zero
// value is ready. It holds passwords, so formatting it (%v, %+v, %#v, %s) prints a redacted placeholder only.
type InMemorySecretStore struct {
	mu        sync.Mutex
	items     map[domain.UUID]domain.Secret
	failure   domain.Option[SecretStoreError]
	failingOp domain.Option[failingOp]
}

// NewInMemorySecretStore returns an empty store.
func NewInMemorySecretStore() *InMemorySecretStore { return &InMemorySecretStore{} }

// Format redacts: the store never prints its items.
func (s *InMemorySecretStore) Format(f fmt.State, verb rune) {
	_, _ = io.WriteString(f, "InMemorySecretStore{<redacted>}")
}

// MarshalJSON redacts: encoding the store never reveals the items.
func (s *InMemorySecretStore) MarshalJSON() ([]byte, error) { return json.Marshal(domain.RedactedText) }

// MarshalText redacts.
func (s *InMemorySecretStore) MarshalText() ([]byte, error) { return []byte(domain.RedactedText), nil }

// LogValue redacts (log/slog).
func (s *InMemorySecretStore) LogValue() slog.Value { return slog.StringValue(domain.RedactedText) }

// String redacts.
func (s *InMemorySecretStore) String() string { return "InMemorySecretStore{<redacted>}" }

// SetFailure makes every operation fail with e until cleared with None.
func (s *InMemorySecretStore) SetFailure(e domain.Option[SecretStoreError]) {
	s.mu.Lock()
	s.failure = e
	s.mu.Unlock()
}

// SetFailingOp makes only the given operation ("read", "write", "delete") fail, with status -1.
func (s *InMemorySecretStore) SetFailingOp(op, message string) {
	e := SecretStoreError{Operation: op, Status: domain.Some(int64(-1)), Message: message}
	s.mu.Lock()
	s.failingOp = domain.Some(failingOp{op: op, err: e})
	s.mu.Unlock()
}

// ClearFailingOp removes the per-operation failure.
func (s *InMemorySecretStore) ClearFailingOp() {
	s.mu.Lock()
	s.failingOp = domain.None[failingOp]()
	s.mu.Unlock()
}

// Contains reports whether an item exists for account.
func (s *InMemorySecretStore) Contains(account domain.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.items[account]
	return ok
}

// Count is the number of items.
func (s *InMemorySecretStore) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items)
}

// check must be called with the lock held. Returns nil or a SecretStoreError.
func (s *InMemorySecretStore) check(op string) error {
	if e, ok := s.failure.Get(); ok {
		return e
	}
	if f, ok := s.failingOp.Get(); ok && f.op == op {
		return f.err
	}
	return nil
}

// Password returns the stored password, absent when no item exists.
func (s *InMemorySecretStore) Password(account domain.UUID) (domain.Option[domain.Secret], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.check("read"); err != nil {
		return domain.NoSecret(), err
	}
	if v, ok := s.items[account]; ok {
		return domain.Some(v), nil
	}
	return domain.NoSecret(), nil
}

// SetPassword stores (overwrites) the password of account.
func (s *InMemorySecretStore) SetPassword(password domain.Secret, account domain.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.check("write"); err != nil {
		return err
	}
	if s.items == nil {
		s.items = map[domain.UUID]domain.Secret{}
	}
	s.items[account] = password
	return nil
}

// DeletePassword removes the item; a missing item is not an error.
func (s *InMemorySecretStore) DeletePassword(account domain.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.check("delete"); err != nil {
		return err
	}
	delete(s.items, account)
	return nil
}
