package secrets

import (
	"fmt"
	"io"
	"log/slog"
	"sync"

	"dringgphone/desktop/internal/core/domain"
)

// Format redacts: an item holds the password bytes.
func (memoryItem) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, domain.RedactedText) }

// MemoryBackend is the in-memory fake Backend. Like the real stores it keys items by URL alone and records the user
// name. It holds secrets, so formatting it prints a placeholder. The zero value is ready. Safe for concurrent use.
type MemoryBackend struct {
	mu    sync.Mutex
	items map[string]memoryItem
	// Failure, when set, is returned by every call (before touching the items).
	failure error
	// Block, when set, is called at the start of every operation without the lock held (tests make it block).
	block func(op string)
	// Limit, when positive, makes Set fail with KindTooLarge above this many bytes (the Windows store has one).
	limit int
}

type memoryItem struct {
	username string
	value    []byte
}

// NewMemoryBackend returns an empty fake.
func NewMemoryBackend() *MemoryBackend { return &MemoryBackend{} }

// SetFailure makes every call fail with err until cleared with nil.
func (m *MemoryBackend) SetFailure(err error) { m.mu.Lock(); m.failure = err; m.mu.Unlock() }

// SetBlock installs a hook called at the start of every operation ("get", "set", "delete").
func (m *MemoryBackend) SetBlock(f func(op string)) { m.mu.Lock(); m.block = f; m.mu.Unlock() }

// SetLimit sets the largest value Set accepts (0 = unlimited).
func (m *MemoryBackend) SetLimit(n int) { m.mu.Lock(); m.limit = n; m.mu.Unlock() }

// Count is the number of items.
func (m *MemoryBackend) Count() int { m.mu.Lock(); defer m.mu.Unlock(); return len(m.items) }

// Username returns the user name stored with url.
func (m *MemoryBackend) Username(url string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[url]
	return it.username, ok
}

// Put stores raw bytes under url (tests use it to plant a non-UTF-8 value).
func (m *MemoryBackend) Put(url, username string, value []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.items == nil {
		m.items = map[string]memoryItem{}
	}
	m.items[url] = memoryItem{username: username, value: append([]byte(nil), value...)}
}

// URLs lists the item URLs.
func (m *MemoryBackend) URLs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.items))
	for u := range m.items {
		out = append(out, u)
	}
	return out
}

func (m *MemoryBackend) enter(op string) error {
	m.mu.Lock()
	b, f := m.block, m.failure
	m.mu.Unlock()
	if b != nil {
		b(op)
	}
	return f
}

// Get implements Backend.
func (m *MemoryBackend) Get(url, _ string) ([]byte, bool, error) {
	if err := m.enter("get"); err != nil {
		return nil, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[url]
	if !ok {
		return nil, false, nil
	}
	return append([]byte{}, it.value...), true, nil
}

// Set implements Backend.
func (m *MemoryBackend) Set(url, username string, value []byte) error {
	if err := m.enter("set"); err != nil {
		return err
	}
	m.mu.Lock()
	limit := m.limit
	m.mu.Unlock()
	if limit > 0 && len(value) > limit {
		return newBackendError(KindTooLarge, fmt.Sprintf("credential for %s is %d bytes, which exceeds the limit of %d bytes", url, len(value), limit))
	}
	m.Put(url, username, value)
	return nil
}

// Delete implements Backend.
func (m *MemoryBackend) Delete(url, _ string) error {
	if err := m.enter("delete"); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.items, url)
	m.mu.Unlock()
	return nil
}

// Format redacts: the backend never prints its items.
func (m *MemoryBackend) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "MemoryBackend{<redacted>}")
}

// LogValue redacts (log/slog).
func (m *MemoryBackend) LogValue() slog.Value { return slog.StringValue(domain.RedactedText) }

// MarshalText redacts.
func (m *MemoryBackend) MarshalText() ([]byte, error) { return []byte(domain.RedactedText), nil }
