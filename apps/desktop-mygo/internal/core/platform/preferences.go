package platform

import (
	"errors"
	"sync"

	"dringgphone/desktop/internal/core/domain"
)

// ErrDurablePreferencesUnavailable is the error of the default TrySetString ("Durable preferences unavailable").
var ErrDurablePreferencesUnavailable = errors.New("Durable preferences unavailable")

// Preferences is typed key-value storage (registry / config file in production). Keys are already namespaced by
// AppIdentity.PrefKey. Reads never fail: a missing or unreadable value is absent. Implementations must be safe for
// concurrent use.
//
// Rust provides get_bool, set_bool and the default try_set_string as trait default methods. Go: use the package
// functions GetBool and SetBool, and return DefaultTrySetString() from a TrySetString that has no durable backing.
type Preferences interface {
	GetString(key string) domain.Option[string]
	SetString(key, value string)
	Remove(key string)
	// TrySetString stores durably or fails; the default implementation (DefaultTrySetString) always fails.
	TrySetString(key, value string) error
}

// DefaultTrySetString is the Rust default of `try_set_string`: always `Err("Durable preferences unavailable")`.
func DefaultTrySetString() error { return ErrDurablePreferencesUnavailable }

// GetBool reads a bool: exactly "true" and "false" are accepted, anything else (or a missing key) is absent.
func GetBool(p Preferences, key string) domain.Option[bool] {
	s, ok := p.GetString(key).Get()
	if !ok {
		return domain.None[bool]()
	}
	switch s {
	case "true":
		return domain.Some(true)
	case "false":
		return domain.Some(false)
	}
	return domain.None[bool]()
}

// SetBool writes "true" or "false" as a string.
func SetBool(p Preferences, key string, value bool) {
	if value {
		p.SetString(key, "true")
	} else {
		p.SetString(key, "false")
	}
}

// InMemoryPreferences is a plain map; reads never fail. Safe for concurrent use (one mutex); the zero value is ready.
type InMemoryPreferences struct {
	mu sync.Mutex
	m  map[string]string
}

// NewInMemoryPreferences returns an empty store.
func NewInMemoryPreferences() *InMemoryPreferences { return &InMemoryPreferences{} }

// Len is the number of stored keys.
func (p *InMemoryPreferences) Len() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.m)
}

// IsEmpty reports whether nothing is stored.
func (p *InMemoryPreferences) IsEmpty() bool { return p.Len() == 0 }

// GetString returns the value of key, if any.
func (p *InMemoryPreferences) GetString(key string) domain.Option[string] {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v, ok := p.m[key]; ok {
		return domain.Some(v)
	}
	return domain.None[string]()
}

// SetString stores value under key.
func (p *InMemoryPreferences) SetString(key, value string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.m == nil {
		p.m = map[string]string{}
	}
	p.m[key] = value
}

// Remove deletes key.
func (p *InMemoryPreferences) Remove(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.m, key)
}

// TrySetString is the trait default: it fails with "Durable preferences unavailable" and stores nothing.
func (p *InMemoryPreferences) TrySetString(key, value string) error { return DefaultTrySetString() }
