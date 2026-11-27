package secrets

import (
	"sync"
	"testing"
	"time"
)

// recBackend wraps a MemoryBackend, can block every call on a gate, can panic, and records exactly what the Store
// handed to the backend (the aliased buffers, to observe wiping) and what the backend handed back.
type recBackend struct {
	inner   *MemoryBackend
	entered chan string

	mu       sync.Mutex
	gate     chan struct{} // when non-nil, every call blocks until it is closed
	panicOn  string        // "get" | "set" | "delete"
	setBufs  [][]byte      // the slices passed to Set (aliases of the Store's buffers)
	setSnaps []string      // the same bytes copied at the time of the call
	getURLs  []string
	retained [][]byte // the slices Get returned (aliases of what the Store receives)
	ops      []string
}

func newRecBackend() *recBackend {
	return &recBackend{inner: NewMemoryBackend(), entered: make(chan string, 256)}
}

func (r *recBackend) block() chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gate = make(chan struct{})
	return r.gate
}

func (r *recBackend) enter(op, url string) {
	r.mu.Lock()
	g, p := r.gate, r.panicOn
	r.ops = append(r.ops, op+" "+url)
	r.mu.Unlock()
	r.entered <- op
	if g != nil {
		<-g
	}
	if p == op {
		panic("TOPSECRET-backend-panic")
	}
}

func (r *recBackend) Get(url, user string) ([]byte, bool, error) {
	r.mu.Lock()
	r.getURLs = append(r.getURLs, url)
	r.mu.Unlock()
	r.enter("get", url)
	v, ok, err := r.inner.Get(url, user)
	r.mu.Lock()
	r.retained = append(r.retained, v)
	r.mu.Unlock()
	return v, ok, err
}

func (r *recBackend) Set(url, user string, value []byte) error {
	r.mu.Lock()
	r.setBufs = append(r.setBufs, value)
	r.setSnaps = append(r.setSnaps, string(value))
	r.mu.Unlock()
	r.enter("set", url)
	return r.inner.Set(url, user, value)
}

func (r *recBackend) Delete(url, user string) error {
	r.enter("delete", url)
	return r.inner.Delete(url, user)
}

func (r *recBackend) count(op string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, o := range r.ops {
		if len(o) >= len(op) && o[:len(op)] == op {
			n++
		}
	}
	return n
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

// eventually polls cond for up to 3 s.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for: %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// queued is the number of requests waiting behind the one in service.
func (s *Store) queued() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}

func waitEntered(t *testing.T, b *recBackend) {
	t.Helper()
	select {
	case <-b.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("the backend was never called")
	}
}

// shortCloseWait shortens the bound Close waits for a stuck backend call, for the duration of the test. Tests that
// use it must not run in parallel.
func shortCloseWait(t *testing.T) {
	t.Helper()
	old := closeWait
	closeWait = 20 * time.Millisecond
	t.Cleanup(func() { closeWait = old })
}
