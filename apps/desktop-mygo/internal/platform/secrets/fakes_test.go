package secrets

import (
	"fmt"
	"io"
	"sync"
	"syscall"

	"dringgphone/desktop/internal/core/domain"
)

// ---- fake Security.framework -------------------------------------------------------------------------------------

type kcCall struct {
	Op      string
	Query   []secAttr
	Changes []secAttr
}

// kcItem is one keychain item. The real Keychain's uniqueness for an internet password is class + server + account
// (+ port, path, protocol, ... which this backend never sets), so the fake keys items by (server, account) and keeps
// them in insertion order. MODELLED, NOT VERIFIED against a real Keychain: lookup and delete by server see every
// item of that server, "first match" is the oldest, and an update that would make two items equal fails whole with
// errSecDuplicateItem without applying anything.
type kcItem struct {
	server  string
	account string
	data    *secretBytes
}

// fakeKeychain implements the Security.framework semantics the backend relies on, including OSStatus codes, and
// validates the shape of every dictionary (a malformed one is errSecParam, as the framework answers).
type fakeKeychain struct {
	mu     sync.Mutex
	items  []kcItem // insertion order
	calls  []kcCall
	force  map[string]int32 // op -> status returned instead of running it
	forceN map[string]int   // op -> how many times to apply force (0 = always)
	// beforeCall, when set, runs at the start of every call without the lock held (tests use it to block).
	beforeCall func(op string)
}

func newFakeKeychain() *fakeKeychain {
	return &fakeKeychain{force: map[string]int32{}, forceN: map[string]int{}}
}

func (f *fakeKeychain) Format(s fmt.State, _ rune) {
	_, _ = io.WriteString(s, "fakeKeychain{<redacted>}")
}

// plant stores an item exactly as another process would have: replacing (server, account) or appending.
func (f *fakeKeychain) plant(server, account string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.items {
		if f.items[i].server == server && f.items[i].account == account {
			f.items[i].data = newSecretBytes(append([]byte{}, data...))
			return
		}
	}
	f.items = append(f.items, kcItem{server: server, account: account, data: newSecretBytes(append([]byte{}, data...))})
}

// matches returns the indexes of the items of server.
func (f *fakeKeychain) matches(server string) []int {
	var out []int
	for i := range f.items {
		if f.items[i].server == server {
			out = append(out, i)
		}
	}
	return out
}

func (f *fakeKeychain) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.items) }

func (f *fakeKeychain) forced(op string) (int32, bool) {
	st, ok := f.force[op]
	if !ok {
		return 0, false
	}
	if n := f.forceN[op]; n > 0 {
		f.forceN[op] = n - 1
		if n == 1 {
			delete(f.force, op)
		}
	}
	return st, true
}

func attrMap(attrs []secAttr) (map[string]any, bool) {
	m := map[string]any{}
	for _, a := range attrs {
		if _, dup := m[a.Key]; dup {
			return nil, false
		}
		m[a.Key] = a.Val
	}
	return m, true
}

// cloneAttrs copies the entries and the bytes of data values: the Store wipes its buffers after a call, a recorded
// call must keep what it saw.
func cloneAttrs(attrs []secAttr) []secAttr {
	out := append([]secAttr(nil), attrs...)
	for i, a := range out {
		if d, ok := a.Val.(secData); ok {
			out[i].Val = newSecData(append([]byte{}, d.bytes()...))
		}
	}
	return out
}

func (f *fakeKeychain) record(op string, q, c []secAttr) {
	f.calls = append(f.calls, kcCall{Op: op, Query: cloneAttrs(q), Changes: cloneAttrs(c)})
}

func (f *fakeKeychain) enter(op string) {
	f.mu.Lock()
	b := f.beforeCall
	f.mu.Unlock()
	if b != nil {
		b(op)
	}
}

func isInternetClass(m map[string]any) bool { return m[keyClass] == secConst(classInternetPass) }

func (f *fakeKeychain) Add(attrs []secAttr) int32 {
	f.enter("add")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("add", attrs, nil)
	if st, ok := f.forced("add"); ok {
		return st
	}
	m, ok := attrMap(attrs)
	server, sok := m[keyServer].(string)
	acct, aok := m[keyAccount].(string)
	data, dok := m[keyValueData].(secData)
	if !ok || !isInternetClass(m) || !sok || !aok || !dok || len(m) != 4 {
		return errSecParam
	}
	for _, i := range f.matches(server) {
		if f.items[i].account == acct {
			return errSecDuplicateItem
		}
	}
	f.items = append(f.items, kcItem{server: server, account: acct, data: newSecretBytes(append([]byte{}, data.bytes()...))})
	return errSecSuccess
}

func (f *fakeKeychain) Update(query, changes []secAttr) int32 {
	f.enter("update")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("update", query, changes)
	if st, ok := f.forced("update"); ok {
		return st
	}
	q, ok1 := attrMap(query)
	c, ok2 := attrMap(changes)
	server, sok := q[keyServer].(string)
	if !ok1 || !ok2 || !isInternetClass(q) || !sok || len(q) != 2 {
		return errSecParam
	}
	for k := range c {
		if k != keyAccount && k != keyValueData {
			return errSecParam
		}
	}
	idx := f.matches(server)
	if len(idx) == 0 {
		return errSecItemNotFound
	}
	// The update applies to EVERY match. Setting the account of several matches makes them equal on (server,
	// account): a duplicate, and nothing is applied (modelled).
	if _, setsAccount := c[keyAccount].(string); setsAccount && len(idx) > 1 {
		return errSecDuplicateItem
	}
	for _, i := range idx {
		if a, ok := c[keyAccount].(string); ok {
			f.items[i].account = a
		}
		if d, ok := c[keyValueData].(secData); ok {
			f.items[i].data = newSecretBytes(append([]byte{}, d.bytes()...))
		}
	}
	return errSecSuccess
}

func (f *fakeKeychain) CopyData(query []secAttr) ([]byte, int32) {
	f.enter("copy")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("copy", query, nil)
	if st, ok := f.forced("copy"); ok {
		return nil, st
	}
	q, ok := attrMap(query)
	server, sok := q[keyServer].(string)
	if !ok || !isInternetClass(q) || !sok || q[keyReturnData] != true || q[keyMatchLimit] != secConst(matchLimitOne) || len(q) != 4 {
		return nil, errSecParam
	}
	idx := f.matches(server)
	if len(idx) == 0 {
		return nil, errSecItemNotFound
	}
	return append([]byte{}, f.items[idx[0]].data.bytes()...), errSecSuccess // the first match
}

func (f *fakeKeychain) Delete(query []secAttr) int32 {
	f.enter("delete")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("delete", query, nil)
	if st, ok := f.forced("delete"); ok {
		return st
	}
	q, ok := attrMap(query)
	server, sok := q[keyServer].(string)
	if !ok || !isInternetClass(q) || !sok || len(q) != 2 {
		return errSecParam
	}
	idx := f.matches(server)
	if len(idx) == 0 {
		return errSecItemNotFound
	}
	kept := f.items[:0]
	for _, it := range f.items {
		if it.server != server {
			kept = append(kept, it)
		}
	}
	f.items = kept
	return errSecSuccess // every match is deleted
}

func (f *fakeKeychain) callsCopy() []kcCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]kcCall(nil), f.calls...)
}

func (f *fakeKeychain) reset() { f.mu.Lock(); f.calls = nil; f.mu.Unlock() }

// ---- fake Credential Manager -------------------------------------------------------------------------------------

type fakeCred struct {
	mu     sync.Mutex
	items  map[string]credWrite // by target
	writes []credWrite
	fail   map[string]error // op -> error
}

func newFakeCred() *fakeCred {
	return &fakeCred{items: map[string]credWrite{}, fail: map[string]error{}}
}

func (f *fakeCred) Format(s fmt.State, _ rune) { _, _ = io.WriteString(s, "fakeCred{<redacted>}") }

func (f *fakeCred) Read(target string) (string, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail["read"]; err != nil {
		return "", nil, err
	}
	c, ok := f.items[target]
	if !ok {
		return "", nil, syscall.Errno(win32NotFound)
	}
	if len(c.Blob()) == 0 {
		return c.User, nil, nil // CredentialBlob may be NULL
	}
	return c.User, append([]byte{}, c.Blob()...), nil
}

func (f *fakeCred) Write(c credWrite) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail["write"]; err != nil {
		return err
	}
	if c.Type != credTypeGeneric || len(c.Blob()) > credMaxBlobSize {
		return syscall.Errno(win32InvalidParameter)
	}
	c.blob = newSecretBytes(append([]byte{}, c.Blob()...))
	f.items[c.Target] = c
	f.writes = append(f.writes, c)
	return nil
}

func (f *fakeCred) Delete(target string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail["delete"]; err != nil {
		return err
	}
	if _, ok := f.items[target]; !ok {
		return syscall.Errno(win32NotFound)
	}
	delete(f.items, target)
	return nil
}

// ---- contract harness --------------------------------------------------------------------------------------------

// harness is one backend under test plus a way to plant raw bytes and a limit.
type harness struct {
	name    string
	backend Backend
	plant   func(url, username string, raw []byte)
	limit   int // largest accepted value, 0 = unlimited (well above the test sizes)
}

func harnesses() []harness {
	mem := NewMemoryBackend()
	kc := newFakeKeychain()
	cr := newFakeCred()
	return []harness{
		{name: "memory", backend: mem, plant: mem.Put},
		{name: "keychain", backend: newKeychainBackend(kc), plant: kc.plant},
		{name: "credman", backend: newCredManBackend(cr), limit: credMaxBlobSize, plant: func(url, user string, raw []byte) {
			cr.mu.Lock()
			cr.items[credTarget(url)] = newCredWrite(credTarget(url), user, append([]byte{}, raw...), credTypeGeneric, 0, 0)
			cr.mu.Unlock()
		}},
	}
}

var _ = domain.RedactedText

// plainCalls replaces every data value by "data:<bytes>" so that recorded calls can be compared with DeepEqual (a
// secData holds its bytes behind a closure, which DeepEqual cannot compare). Test-only: it reveals the bytes.
func plainCalls(cs []kcCall) []kcCall {
	conv := func(in []secAttr) []secAttr {
		out := append([]secAttr(nil), in...)
		for i, a := range out {
			if d, ok := a.Val.(secData); ok {
				out[i].Val = "data:" + string(d.bytes())
			}
		}
		return out
	}
	out := make([]kcCall, len(cs))
	for i, c := range cs {
		out[i] = kcCall{Op: c.Op, Query: conv(c.Query), Changes: conv(c.Changes)}
	}
	return out
}
