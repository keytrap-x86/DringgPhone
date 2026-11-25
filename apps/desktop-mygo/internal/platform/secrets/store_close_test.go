package secrets

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
)

func TestCloseFailsQueuedAndInFlightCallersPromptly(t *testing.T) {
	shortCloseWait(t)
	rb := newRecBackend()
	gate := rb.block()
	s := newTestStore(rb, Options{Timeout: 30 * time.Second, FirstUseTimeout: 30 * time.Second})

	var wg sync.WaitGroup
	errs := make([]error, 4)
	call := func(i int) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch i % 3 {
			case 0:
				_, errs[i] = s.Password(acct1)
			case 1:
				errs[i] = s.SetPassword(domain.NewSecret("x"), acct1)
			default:
				errs[i] = s.DeletePassword(acct1)
			}
		}()
	}
	call(0) // in flight
	waitEntered(t, rb)
	call(1)
	call(2)
	call(3)
	eventually(t, "three queued", func() bool { return s.queued() == 3 })

	t0 := time.Now()
	s.Close()
	wg.Wait()
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("callers waited %v for a 30 s timeout", d)
	}
	want := (i18n.Localizer{}).Tr(i18n.CredShuttingDown)
	for i, err := range errs {
		se, ok := platform.AsSecretStoreError(err)
		if !IsShuttingDown(err) || !ok || se.Message != want {
			t.Errorf("call %d: %v", i, err)
		}
	}
	// The worker exits by itself once the in-flight backend call returns.
	close(gate)
	select {
	case <-s.workerDone:
	case <-time.After(2 * time.Second):
		t.Fatal("the worker leaked")
	}
	if rb.count("set") != 0 || rb.count("delete") != 0 {
		t.Fatal("queued requests were executed after Close")
	}
}

func TestCloseWaitIsBoundedAndNeverLeaksTheWorker(t *testing.T) {
	old := closeWait
	closeWait = 50 * time.Millisecond
	defer func() { closeWait = old }()
	if CloseWait != 2*time.Second {
		t.Fatalf("documented bound is %v", CloseWait)
	}
	rb := newRecBackend()
	gate := rb.block()
	s := newTestStore(rb, Options{})
	go func() { _, _ = s.Password(acct1) }()
	waitEntered(t, rb)
	t0 := time.Now()
	s.Close()
	if d := time.Since(t0); d < 40*time.Millisecond || d > time.Second {
		t.Fatalf("Close waited %v for a stuck backend (bound 50 ms)", d)
	}
	s.Close() // idempotent, bounded again
	select {
	case <-s.workerDone:
		t.Fatal("the worker cannot have exited: the backend is stuck")
	default:
	}
	close(gate)
	select {
	case <-s.workerDone:
	case <-time.After(2 * time.Second):
		t.Fatal("worker leaked after the backend returned")
	}
	s.Close() // returns at once now
}

func TestCloseWithoutCallsAndCallAfterClose(t *testing.T) {
	s := newTestStore(NewMemoryBackend(), Options{})
	s.Close()
	s.Close()
	if err := s.SetPassword(domain.NewSecret("x"), acct1); !IsShuttingDown(err) {
		t.Fatal(err)
	}
	// The race of the review: a call that arrives after Close must not start a worker that exits at once.
	s.mu.Lock()
	started := s.started
	s.mu.Unlock()
	if started {
		t.Fatal("a worker was started on a closed Store")
	}
	if err := s.Warm(context.Background()); !IsShuttingDown(err) {
		t.Fatal(err)
	}
}

func TestConcurrentCallsAndCloseNeverHangOrLeak(t *testing.T) {
	for range 100 {
		rb := newRecBackend()
		s := newTestStore(rb, Options{Timeout: 5 * time.Second})
		var wg sync.WaitGroup
		var ok, shut, other atomic.Int32
		for i := range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				var err error
				switch i % 3 {
				case 0:
					_, err = s.Password(acct1)
				case 1:
					err = s.SetPassword(domain.NewSecret("v"), acct1)
				default:
					err = s.DeletePassword(acct1)
				}
				switch {
				case err == nil:
					ok.Add(1)
				case IsShuttingDown(err):
					shut.Add(1)
				default:
					other.Add(1)
				}
			}()
		}
		var cw sync.WaitGroup
		for range 3 {
			cw.Add(1)
			go func() { defer cw.Done(); s.Close() }()
		}
		wg.Wait()
		cw.Wait()
		if other.Load() != 0 || ok.Load()+shut.Load() != 8 {
			t.Fatalf("ok=%d shut=%d other=%d", ok.Load(), shut.Load(), other.Load())
		}
		s.mu.Lock()
		started := s.started
		s.mu.Unlock()
		if started {
			select {
			case <-s.workerDone:
			case <-time.After(2 * time.Second):
				t.Fatal("worker leaked")
			}
		}
	}
}

func TestQueueOverflowIsAnExplicitBusyErrorNotATimeout(t *testing.T) {
	if MaxQueued != 64 {
		t.Fatalf("documented bound is 64, got %d", MaxQueued)
	}
	rb := newRecBackend()
	gate := rb.block()
	s := newTestStore(rb, Options{Timeout: 30 * time.Second, FirstUseTimeout: 30 * time.Second})
	wg := fillQueue(t, s, rb)

	for i := 1; i <= 3; i++ {
		t0 := time.Now()
		err := s.SetPassword(domain.NewSecret("x"), acct1)
		if !IsBusy(err) || IsTimeout(err) {
			t.Fatalf("overflow %d: %v", i, err)
		}
		if d := time.Since(t0); d > 500*time.Millisecond {
			t.Fatalf("busy must be immediate, took %v", d)
		}
		if se, ok := platform.AsSecretStoreError(err); !ok || se.Operation != "write" || se.Message != busyMessage {
			t.Fatalf("%#v", err)
		}
		if got := s.BusyRejections(); got != uint64(i) {
			t.Fatalf("counted %d, want %d", got, i)
		}
	}
	if s.queued() != MaxQueued {
		t.Fatalf("queue changed: %d", s.queued())
	}
	close(gate)
	wg.Wait() // every accepted request was served
	if got := rb.count("get"); got != MaxQueued+1 {
		t.Fatalf("served %d reads, want %d", got, MaxQueued+1)
	}
	// The store is usable again.
	if err := s.SetPassword(domain.NewSecret("x"), acct1); err != nil {
		t.Fatal(err)
	}
	s.Close()
}
