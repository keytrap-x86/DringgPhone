package spike

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/coretest"
	"dringgphone/desktop/internal/dgcore"
)

// queue is an Updater that runs functions when the test drains it, like a UI thread.
type queue struct {
	mu  sync.Mutex
	fns []func()
}

func (q *queue) Update(fn func()) { q.mu.Lock(); q.fns = append(q.fns, fn); q.mu.Unlock() }
func (q *queue) drain() int {
	q.mu.Lock()
	fns := q.fns
	q.fns = nil
	q.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
	return len(fns)
}

func TestSyntheticEventUpdatesView(t *testing.T) {
	m := &Model{}
	q := &queue{}
	h := m.Attach(q)
	tt := ui.NewTester(m.View, 400, 100)
	tt.Frame()
	if !tt.HasText("No registration yet") {
		t.Fatalf("texts %q", tt.Texts())
	}
	go h(dgcore.Event{Type: dgcore.EventRegState, RegState: dgcore.RegRegistered}) // another goroutine
	for q.drain() == 0 {
		time.Sleep(time.Millisecond)
	}
	tt.Frame()
	if !tt.HasText("registration registered") || !tt.HasText("Core events: 1") {
		t.Fatalf("texts %q", tt.Texts())
	}
	m.Detach()
	h(dgcore.Event{Type: dgcore.EventRegState, RegState: dgcore.RegFailed})
	q.drain()
	tt.Frame()
	if !tt.HasText("registration registered") {
		t.Fatalf("event after Detach changed the view: %q", tt.Texts())
	}
}

// The real thing: an event emitted by the core thread (registration against a refused loopback
// port), through dgcore's delivery goroutine and the Updater, into the view.
func TestRealCoreEventUpdatesView(t *testing.T) {
	coretest.Require(t, dgcore.DefaultPath, dgcore.Load)
	m := &Model{}
	q := &queue{}
	e, err := dgcore.Create(dgcore.Config{NullAudio: true, DBPath: filepath.Join(t.TempDir(), "s.db"), OnEvent: m.Attach(q)})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Destroy()
	tt := ui.NewTester(m.View, 400, 100)
	tt.Frame()
	if _, err := e.AccountAdd(dgcore.AccountConfig{Username: "bob", Domain: "127.0.0.1:1", Transport: dgcore.TransportTCP, RegisterOnAdd: true}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for m.LastReg != dgcore.RegFailed {
		if time.Now().After(deadline) {
			t.Fatalf("no FAILED event; model %+v", m)
		}
		q.drain() // the "UI thread" is this goroutine
		time.Sleep(5 * time.Millisecond)
	}
	tt.Frame()
	var found bool
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "registration failed (") {
			found = true
		}
	}
	if !found || !tt.HasText("Core events: 2") {
		t.Fatalf("view texts %q", tt.Texts())
	}
	t.Logf("view shows: %q", tt.Texts())
}
