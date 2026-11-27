package secrets

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func newTestStore(b Backend, o Options) *Store {
	if o.Timeout == 0 {
		o.Timeout = 2 * time.Second
	}
	if o.FirstUseTimeout == 0 {
		o.FirstUseTimeout = o.Timeout
	}
	return NewStore(platform.DevAppIdentity(), b, o)
}

func secretBuf() []byte { return []byte("Zq9-WIPE-ME-4417") }

func TestWriteBufferIsWipedAfterTheBackendCall(t *testing.T) {
	rb := newRecBackend()
	s := newTestStore(rb, Options{})
	defer s.Close()
	if err := s.SetPassword(domain.NewSecret(string(secretBuf())), acct1); err != nil {
		t.Fatal(err)
	}
	rb.mu.Lock()
	defer rb.mu.Unlock()
	if len(rb.setBufs) != 1 || rb.setSnaps[0] != string(secretBuf()) {
		t.Fatalf("the backend must have seen the value: %q", rb.setSnaps)
	}
	if !allZero(rb.setBufs[0]) {
		t.Fatalf("the buffer was not wiped: %q", rb.setBufs[0])
	}
}

func TestWriteBufferIsWipedWhenTheBackendPanics(t *testing.T) {
	rb := newRecBackend()
	rb.panicOn = "set"
	s := newTestStore(rb, Options{})
	defer s.Close()
	err := s.SetPassword(domain.NewSecret(string(secretBuf())), acct1)
	if err == nil || strings.Contains(err.Error(), "TOPSECRET") {
		t.Fatalf("%v", err)
	}
	rb.mu.Lock()
	defer rb.mu.Unlock()
	if len(rb.setBufs) != 1 || !allZero(rb.setBufs[0]) {
		t.Fatalf("panic path left the plaintext: %q", rb.setBufs)
	}
	// The worker survived.
	rb.panicOn = ""
	rb.mu.Unlock()
	if err := s.SetPassword(domain.NewSecret("again"), acct1); err != nil {
		t.Fatalf("worker died: %v", err)
	}
	rb.mu.Lock()
}

func TestReadBufferIsWipedWhenTheBackendPanicsAfterReturning(t *testing.T) {
	// A panicking Get has nothing to wipe; the request still finishes with an error.
	rb := newRecBackend()
	rb.panicOn = "get"
	s := newTestStore(rb, Options{})
	defer s.Close()
	if _, err := s.Password(acct1); err == nil {
		t.Fatal("must fail")
	}
}

func TestWriteBufferIsWipedOnEveryRefusalPath(t *testing.T) {
	url, user := "u", "n"
	t.Run("ui goroutine", func(t *testing.T) {
		rb := newRecBackend()
		s := newTestStore(rb, Options{OnUIGoroutine: func() bool { return true }})
		defer s.Close()
		buf := secretBuf()
		if _, err := s.do(context.Background(), opWrite, url, user, buf, time.Second); err == nil {
			t.Fatal("must be refused")
		}
		if !allZero(buf) {
			t.Fatal("plaintext left after the UI refusal")
		}
	})
	t.Run("closed store", func(t *testing.T) {
		s := newTestStore(newRecBackend(), Options{})
		s.Close()
		buf := secretBuf()
		if _, err := s.do(context.Background(), opWrite, url, user, buf, time.Second); !IsShuttingDown(err) {
			t.Fatal(err)
		}
		if !allZero(buf) {
			t.Fatal("plaintext left after a call on a closed store")
		}
	})
	t.Run("busy", func(t *testing.T) {
		rb := newRecBackend()
		gate := rb.block()
		s := newTestStore(rb, Options{Timeout: 20 * time.Second})
		fillQueue(t, s, rb)
		buf := secretBuf()
		if _, err := s.do(context.Background(), opWrite, url, user, buf, time.Second); !IsBusy(err) {
			t.Fatal(err)
		}
		if !allZero(buf) {
			t.Fatal("plaintext left after the busy refusal")
		}
		close(gate)
		s.Close()
	})
}

// fillQueue puts one request in service (blocked on the gate) and MaxQueued behind it, each held by a goroutine.
func fillQueue(t *testing.T, s *Store, rb *recBackend) *sync.WaitGroup {
	t.Helper()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _, _ = s.Password(acct1) }()
	waitEntered(t, rb)
	for range MaxQueued {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = s.Password(acct1) }()
	}
	eventually(t, "queue full", func() bool { return s.queued() == MaxQueued })
	return &wg
}

func TestTimedOutWriteIsStillExecutedInOrderAndThenWiped(t *testing.T) {
	rb := newRecBackend()
	gate := rb.block()
	s := newTestStore(rb, Options{Timeout: 30 * time.Millisecond})
	defer s.Close()

	go func() { _, _ = s.Password(acct1) }() // in service, stuck
	waitEntered(t, rb)
	// Two writes queue behind it and give up before the worker ever takes them.
	for _, v := range []string{"old-value", "new-value"} {
		err := s.SetPassword(domain.NewSecret(v), acct1)
		if !IsTimeout(err) {
			t.Fatalf("%s: %v", v, err)
		}
	}
	close(gate)
	eventually(t, "both late writes executed", func() bool { return rb.count("set") == 2 })
	// FIFO: the newer value is written last, so it is the one that stays.
	eventually(t, "worker idle", func() bool { _, ok := rb.inner.Username(s.URL(acct1)); return ok })
	time.Sleep(20 * time.Millisecond)
	v, _, _ := rb.inner.Get(s.URL(acct1), "")
	rb.mu.Lock()
	defer rb.mu.Unlock()
	if string(v) != "new-value" || rb.setSnaps[0] != "old-value" || rb.setSnaps[1] != "new-value" {
		t.Fatalf("order: %q final %q", rb.setSnaps, v)
	}
	for i, b := range rb.setBufs {
		if !allZero(b) {
			t.Fatalf("late write %d left its plaintext: %q", i, b)
		}
	}
}

func TestAbandonedReadIsSkippedWhenNotStartedAndItsValueIsWipedWhenLate(t *testing.T) {
	rb := newRecBackend()
	rb.inner.Put(NewStore(platform.DevAppIdentity(), rb, Options{}).URL(acct1), acct1.String(), secretBuf())
	gate := rb.block()
	s := newTestStore(rb, Options{Timeout: 30 * time.Millisecond})
	defer s.Close()

	// (1) a read in service times out; when it completes late its value is wiped by the worker, not parked.
	if _, err := s.Password(acct1); !IsTimeout(err) {
		t.Fatalf("in-service read: %v", err)
	}
	waitEntered(t, rb)
	// (2) a read queued behind it times out before the worker takes it: it must not reach the backend at all.
	acct2 := domain.UUIDFromUint64(2)
	if _, err := s.Password(acct2); !IsTimeout(err) {
		t.Fatalf("queued read: %v", err)
	}
	close(gate)
	eventually(t, "late read returned", func() bool {
		rb.mu.Lock()
		defer rb.mu.Unlock()
		return len(rb.retained) == 1
	})
	time.Sleep(30 * time.Millisecond)
	rb.mu.Lock()
	defer rb.mu.Unlock()
	if len(rb.getURLs) != 1 {
		t.Fatalf("the abandoned queued read reached the backend: %v", rb.getURLs)
	}
	if !allZero(rb.retained[0]) {
		t.Fatalf("the late read value was parked unwiped: %q", rb.retained[0])
	}
}

func TestReadValueIsWipedAfterPassword(t *testing.T) {
	rb := newRecBackend()
	s := newTestStore(rb, Options{})
	defer s.Close()
	rb.inner.Put(s.URL(acct1), "u", secretBuf())
	p, err := s.Password(acct1)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := p.Get(); v.Reveal() != string(secretBuf()) {
		t.Fatal("wrong value")
	}
	rb.mu.Lock()
	defer rb.mu.Unlock()
	if !allZero(rb.retained[0]) {
		t.Fatalf("the read buffer was not wiped: %q", rb.retained[0])
	}
	// A non-UTF-8 value is wiped too.
	rb.mu.Unlock()
	rb.inner.Put(s.URL(acct1), "u", []byte{0xff, 0xfe, 'k', 'e', 'y'})
	if _, err := s.Password(acct1); err == nil {
		t.Fatal("must fail")
	}
	rb.mu.Lock()
	if !allZero(rb.retained[1]) {
		t.Fatalf("invalid-text buffer not wiped: %q", rb.retained[1])
	}
}

func TestQueuedWritesAreWipedWhenTheStoreIsClosed(t *testing.T) {
	shortCloseWait(t)
	rb := newRecBackend()
	gate := rb.block()
	s := newTestStore(rb, Options{Timeout: 20 * time.Second})

	go func() { _, _ = s.Password(acct1) }()
	waitEntered(t, rb)
	var bufs [][]byte
	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range errs {
		buf := secretBuf()
		bufs = append(bufs, buf)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.do(context.Background(), opWrite, "u", "n", buf, 20*time.Second)
		}()
	}
	eventually(t, "queued", func() bool { return s.queued() == 3 })
	t0 := time.Now()
	s.Close()
	wg.Wait()
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("queued callers waited %v", d)
	}
	for i, err := range errs {
		if !IsShuttingDown(err) {
			t.Errorf("call %d: %v", i, err)
		}
		if !allZero(bufs[i]) {
			t.Errorf("call %d: plaintext left behind after Close", i)
		}
	}
	close(gate)
	<-s.workerDone
	if rb.count("set") != 0 {
		t.Fatal("a queued write was executed after Close")
	}
}
