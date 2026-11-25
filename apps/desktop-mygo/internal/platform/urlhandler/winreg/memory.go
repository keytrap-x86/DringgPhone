package winreg

import (
	"errors"
	"strings"
	"sync"
)

// Memory is an in-memory Registry for tests and for the wiring of previews. Keys and value names are case-insensitive, as
// in the registry. Every successful write and delete is recorded in Log.
type Memory struct {
	mu   sync.Mutex
	vals map[string][]byte
	// FailWrites makes WriteString fail with this error.
	FailWrites error
	// Log holds "write <key>\<name>" / "delete <key>\<name>" lines.
	Log []string
}

func memKey(key, name string) string { return strings.ToLower(key) + "\x00" + strings.ToLower(name) }

func (m *Memory) ReadString(key, name string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.vals[memKey(key, name)]
	return string(v), ok
}

func (m *Memory) ReadBinary(key, name string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.vals[memKey(key, name)]
	return append([]byte(nil), v...), ok
}

func (m *Memory) WriteString(key, name, data string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailWrites != nil {
		return m.FailWrites
	}
	if m.vals == nil {
		m.vals = map[string][]byte{}
	}
	m.vals[memKey(key, name)] = []byte(data)
	m.Log = append(m.Log, "write "+key+`\`+name)
	return nil
}

// SetBinary stores raw bytes (Task Manager's StartupApproved data).
func (m *Memory) SetBinary(key, name string, data []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.vals == nil {
		m.vals = map[string][]byte{}
	}
	m.vals[memKey(key, name)] = append([]byte(nil), data...)
}

func (m *Memory) DeleteValue(key, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.vals[memKey(key, name)]; ok {
		delete(m.vals, memKey(key, name))
		m.Log = append(m.Log, "delete "+key+`\`+name)
	}
	return nil
}

// Keys returns the lower-case "key\x00name" of every stored value.
func (m *Memory) Keys() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for k := range m.vals {
		out = append(out, k)
	}
	return out
}

// ErrUnsupported is returned by the registry of an OS without one.
var ErrUnsupported = errors.New("the Windows registry is not available on this operating system")

// KeyExists is true when a value is stored in the key or below it (Memory models keys only through their values).
func (m *Memory) KeyExists(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := strings.ToLower(key)
	for mk := range m.vals {
		kk, _, _ := strings.Cut(mk, "\x00")
		if kk == k || strings.HasPrefix(kk, k+`\`) {
			return true
		}
	}
	return false
}
