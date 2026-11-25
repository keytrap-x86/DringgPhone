package instance

import (
	"sync"
	"time"
)

// Role is what Acquire decided for this process.
type Role int

const (
	// RolePrimary: this process is the first instance; call Server.Serve to receive forwarded launches.
	RolePrimary Role = iota + 1
	// RoleForwarded: another process is the primary and acknowledged the message: exit now.
	RoleForwarded
)

// Result is the outcome of a successful Acquire.
type Result struct {
	Role   Role
	Server Server // non-nil for RolePrimary
}

// Server is the primary's listener.
type Server interface {
	// Serve starts receiving; sink is called from listener goroutines (NOT the UI thread; hand over with Window.Update)
	// for every valid forwarded launch, one at a time. Calling Serve again is ignored.
	Serve(sink func(Forwarded))
	// Close stops listening and (Unix) removes the socket file if it is still ours. Idempotent.
	Close() error
}

// Manager is the small interface the app wiring and tests use.
type Manager interface {
	// Acquire becomes the primary or forwards msg to the running primary. It may block up to about 2 s (Windows: 4 s with
	// retries): call it from main before the UI starts, or from a worker.
	// Errors (errors.Is): ErrSetupFailed -> the app may run anyway; ErrPrimaryUnresponsive -> report and exit.
	Acquire(msg Forwarded) (Result, error)
}

// URLHost is the part of *mygo.Application used to feed Apple Event links (mygo.App satisfies it).
type URLHost interface {
	OnOpenURL(fn func(url string)) (off func())
}

// WatchOpenURLs feeds URLs that macOS delivers as Apple Events (MyGo OnOpenURL: the bundle declares the schemes) into
// sink as one-link launches. It does something on darwin ONLY: on Windows and Linux the same URL arrives as an argument,
// which Acquire forwards, and MyGo would deliver it twice. The URLs are raw and untrusted. Returns the function that stops it.
func WatchOpenURLs(goos string, host URLHost, sink func(Forwarded)) (stop func()) {
	if goos != "darwin" || host == nil || sink == nil {
		return func() {}
	}
	return host.OnOpenURL(func(url string) { sink(Forwarded{Links: []string{url}}) })
}

// forwardWithRetry calls try up to attempts times, sleeping between failures; nil on the first success, else the last error.
func forwardWithRetry(attempts int, pause time.Duration, sleep func(time.Duration), try func() error) error {
	var err error
	for i := 0; i < attempts; i++ {
		if err = try(); err == nil {
			return nil
		}
		if i < attempts-1 {
			sleep(pause)
		}
	}
	return err
}

// FakeManager is a Manager for tests and for wiring without effects.
type FakeManager struct {
	mu   sync.Mutex
	role Role
	err  error
	srv  *FakeServer
	sent []Forwarded
}

// NewFakeManager returns a manager that answers RolePrimary (with a FakeServer) or RoleForwarded, or err.
func NewFakeManager(role Role, err error) *FakeManager {
	m := &FakeManager{role: role, err: err}
	if role == RolePrimary {
		m.srv = &FakeServer{}
	}
	return m
}

func (m *FakeManager) Acquire(msg Forwarded) (Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, msg)
	if m.err != nil {
		return Result{}, m.err
	}
	if m.srv != nil {
		return Result{Role: m.role, Server: m.srv}, nil
	}
	return Result{Role: m.role}, nil
}

// Sent is every message Acquire was called with.
func (m *FakeManager) Sent() []Forwarded {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Forwarded(nil), m.sent...)
}

// Server is the FakeServer of a primary manager.
func (m *FakeManager) Server() *FakeServer { return m.srv }

// FakeServer records Serve and Close and lets a test deliver launches.
type FakeServer struct {
	mu     sync.Mutex
	sink   func(Forwarded)
	closed bool
}

func (s *FakeServer) Serve(sink func(Forwarded)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sink == nil {
		s.sink = sink
	}
}

func (s *FakeServer) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}

// Deliver plays a forwarded launch; false when not serving or closed.
func (s *FakeServer) Deliver(m Forwarded) bool {
	s.mu.Lock()
	sink, closed := s.sink, s.closed
	s.mu.Unlock()
	if sink == nil || closed {
		return false
	}
	sink(m)
	return true
}

// Closed reports whether Close was called.
func (s *FakeServer) Closed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}
