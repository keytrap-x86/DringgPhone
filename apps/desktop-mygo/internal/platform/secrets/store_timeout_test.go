package secrets

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
)

// delayBackend delays every call by d (a user answering a system dialog), then delegates.
type delayBackend struct {
	Backend
	d atomic.Int64
}

func (b *delayBackend) wait() { time.Sleep(time.Duration(b.d.Load())) }
func (b *delayBackend) Get(u, n string) ([]byte, bool, error) {
	b.wait()
	return b.Backend.Get(u, n)
}
func (b *delayBackend) Set(u, n string, v []byte) error { b.wait(); return b.Backend.Set(u, n, v) }
func (b *delayBackend) Delete(u, n string) error        { b.wait(); return b.Backend.Delete(u, n) }

func TestFirstUseTimeoutIsPerItemAndEndsOnlyWithATouchingSuccess(t *testing.T) {
	db := &delayBackend{Backend: NewMemoryBackend()}
	s := NewStore(platform.DevAppIdentity(), db, Options{Timeout: 40 * time.Millisecond, FirstUseTimeout: 2 * time.Second})
	defer s.Close()
	slow := func() { db.d.Store(int64(120 * time.Millisecond)) }
	fast := func() { db.d.Store(0) }
	pw := domain.NewSecret("x")

	// A lookup of a missing item and a delete are successes that do NOT prove the item was authorised: the first
	// real access of the item still gets the long allowance.
	fast()
	if _, err := s.Password(acct1); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePassword(acct1); err != nil {
		t.Fatal(err)
	}
	slow()
	if err := s.SetPassword(pw, acct1); err != nil { // 120 ms > Timeout, < FirstUseTimeout: the "dialog" is answered
		t.Fatalf("first write must get the first-use allowance: %v", err)
	}
	// The item has now been used successfully: the normal timeout applies and is typed and retryable.
	err := s.SetPassword(pw, acct1)
	if !IsTimeout(err) {
		t.Fatalf("second write: want a timeout, got %v", err)
	}
	se, ok := platform.AsSecretStoreError(err)
	if !ok || se.Operation != "write" || se.Message != (i18n.Localizer{}).Tr(i18n.CredTimeout) || se.Status.IsSome() {
		t.Fatalf("a typed timeout is still the Rust-compatible SecretStoreError: %#v", err)
	}
	if IsBusy(err) || IsShuttingDown(err) {
		t.Fatal("misclassified")
	}
	// Another item has its own first use.
	acct2 := domain.UUIDFromUint64(0xdef)
	time.Sleep(200 * time.Millisecond) // the abandoned write of acct1 is still being served: let it finish
	slow()
	if err := s.SetPassword(pw, acct2); err != nil {
		t.Fatalf("a different item gets its own first-use allowance: %v", err)
	}
	// A read that FINDS the item also ends the first use of an item that was written by someone else.
	acct3 := domain.UUIDFromUint64(0x333)
	fast()
	mem := db.Backend.(*MemoryBackend)
	mem.Put(s.URL(acct3), acct3.String(), []byte("planted"))
	slow()
	if _, err := s.Password(acct3); err != nil {
		t.Fatalf("first read of an existing item: %v", err)
	}
	if _, err := s.Password(acct3); !IsTimeout(err) {
		t.Fatalf("second read must use the normal timeout: %v", err)
	}
}

func TestFirstUseTimeoutNeverBelowTimeoutAndDefaults(t *testing.T) {
	s := NewStore(platform.DevAppIdentity(), NewMemoryBackend(), Options{Timeout: 5 * time.Minute})
	defer s.Close()
	if s.timeout != 5*time.Minute || s.firstUse != 5*time.Minute {
		t.Fatalf("%v %v", s.timeout, s.firstUse)
	}
	d := NewStore(platform.DevAppIdentity(), NewMemoryBackend(), Options{})
	defer d.Close()
	if d.timeout != DefaultTimeout || d.firstUse != DefaultFirstUseTimeout || d.slowAfter != DefaultSlowCallThreshold ||
		DefaultFirstUseTimeout != 120*time.Second || DefaultSlowCallThreshold != 3*time.Second {
		t.Fatalf("defaults %v %v %v", d.timeout, d.firstUse, d.slowAfter)
	}
}

func TestIsTimeoutIsNotForOtherFailures(t *testing.T) {
	mem := NewMemoryBackend()
	mem.SetFailure(newBackendError(KindDenied, "no"))
	s := NewStore(platform.DevAppIdentity(), mem, Options{})
	defer s.Close()
	_, err := s.Password(acct1)
	if err == nil || IsTimeout(err) || IsBusy(err) || IsShuttingDown(err) {
		t.Fatalf("%v", err)
	}
	if IsTimeout(nil) || IsTimeout(errors.New("x")) {
		t.Fatal("foreign errors are not timeouts")
	}
	// Still a timeout when wrapped by the caller.
	if !IsTimeout(errors.Join(errors.New("ctx"), classified(opRead, classTimeout, "m"))) {
		t.Fatal("wrapped timeout")
	}
}

func TestOnSlowCallFiresOncePerSlowCall(t *testing.T) {
	db := &delayBackend{Backend: NewMemoryBackend()}
	var mu sync.Mutex
	var got []time.Duration
	s := NewStore(platform.DevAppIdentity(), db, Options{
		Timeout: time.Second, SlowCallThreshold: 30 * time.Millisecond,
		OnSlowCall: func(d time.Duration) { mu.Lock(); got = append(got, d); mu.Unlock() },
	})
	defer s.Close()
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(got) }

	if _, err := s.Password(acct1); err != nil { // fast: no hook
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	if count() != 0 {
		t.Fatalf("hook fired for a fast call: %v", got)
	}
	db.d.Store(int64(150 * time.Millisecond))
	if _, err := s.Password(acct1); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0] < 30*time.Millisecond {
		t.Fatalf("hook calls: %v (want exactly one, after the threshold, before the answer)", got)
	}
}

func TestOnSlowCallPanicIsContained(t *testing.T) {
	db := &delayBackend{Backend: NewMemoryBackend()}
	db.d.Store(int64(80 * time.Millisecond))
	fired := make(chan struct{}, 1)
	s := NewStore(platform.DevAppIdentity(), db, Options{
		SlowCallThreshold: 10 * time.Millisecond,
		OnSlowCall:        func(time.Duration) { fired <- struct{}{}; panic("hook") },
	})
	defer s.Close()
	if _, err := s.Password(acct1); err != nil {
		t.Fatal(err)
	}
	select {
	case <-fired:
	default:
		t.Fatal("hook not called")
	}
}

func TestWarmIsAHarmlessLookupOfAFixedItem(t *testing.T) {
	rb := newRecBackend()
	rb.inner.Put("keep", "u", []byte("untouched"))
	s := NewStore(platform.DevAppIdentity(), rb, Options{})
	defer s.Close()
	if err := s.Warm(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := platform.DevAppIdentity().CredentialService() + "/warm-up"
	rb.mu.Lock()
	urls := append([]string(nil), rb.getURLs...)
	setN := len(rb.setBufs)
	rb.mu.Unlock()
	if len(urls) != 1 || urls[0] != want || setN != 0 || rb.count("delete") != 0 {
		t.Fatalf("Warm must do exactly one lookup of %q: %v sets=%d", want, urls, setN)
	}
	if rb.inner.Count() != 1 {
		t.Fatal("Warm changed the store")
	}
	if domain.ParseUUID("warm-up").IsSome() {
		t.Fatal("the warm-up item must not look like an account")
	}
	// It does not end any item's first use.
	s.mu.Lock()
	n := len(s.touched)
	s.mu.Unlock()
	if n != 0 {
		t.Fatal("Warm marked an item as used")
	}
}

func TestWarmReportsFailuresTimeoutAndCancellation(t *testing.T) {
	shortCloseWait(t)
	// Failure of the store is reported (the shell may log it).
	mem := NewMemoryBackend()
	mem.SetFailure(newBackendError(KindUnavailable, "no store"))
	s := NewStore(platform.DevAppIdentity(), mem, Options{})
	if se, ok := platform.AsSecretStoreError(s.Warm(context.Background())); !ok || se.Operation != "open" {
		t.Fatal("unavailable store")
	}
	s.Close()
	if !IsShuttingDown(s.Warm(context.Background())) {
		t.Fatal("closed store")
	}

	// Timeout (uses FirstUseTimeout) is typed.
	rb := newRecBackend()
	gate := rb.block()
	defer close(gate)
	w := NewStore(platform.DevAppIdentity(), rb, Options{Timeout: 20 * time.Millisecond, FirstUseTimeout: 40 * time.Millisecond})
	defer w.Close()
	t0 := time.Now()
	if err := w.Warm(context.Background()); !IsTimeout(err) || time.Since(t0) < 35*time.Millisecond {
		t.Fatalf("warm timeout: %v after %v", err, time.Since(t0))
	}
	// Cancellation of the wait is not a timeout and is prompt.
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	err := w.Warm(ctx)
	if err == nil || IsTimeout(err) {
		t.Fatalf("cancel: %v", err)
	}
}

// OnSlowCallEnd comes once per slow call, after OnSlowCall returned and when the call returns; never for a fast call.
func TestOnSlowCallEndPairsWithTheSlowHook(t *testing.T) {
	db := &delayBackend{Backend: NewMemoryBackend()}
	var mu sync.Mutex
	var seq []string
	rec := func(s string) { mu.Lock(); seq = append(seq, s); mu.Unlock() }
	s := NewStore(platform.DevAppIdentity(), db, Options{
		Timeout: time.Second, SlowCallThreshold: 30 * time.Millisecond,
		OnSlowCall: func(time.Duration) { rec("slow"); time.Sleep(5 * time.Millisecond) }, OnSlowCallEnd: func() { rec("end") },
	})
	defer s.Close()
	get := func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(seq, ",") }

	if _, err := s.Password(acct1); err != nil { // fast
		t.Fatal(err)
	}
	if get() != "" {
		t.Fatalf("a fast call fired a hook: %s", get())
	}
	db.d.Store(int64(120 * time.Millisecond))
	if _, err := s.Password(acct1); err != nil {
		t.Fatal(err)
	}
	if get() != "slow,end" {
		t.Fatalf("hooks: %q, want slow,end (the end is run by the call's own return)", get())
	}
}

func TestOnSlowCallEndPanicIsContained(t *testing.T) {
	db := &delayBackend{Backend: NewMemoryBackend()}
	db.d.Store(int64(80 * time.Millisecond))
	ended := make(chan struct{}, 1)
	s := NewStore(platform.DevAppIdentity(), db, Options{
		SlowCallThreshold: 10 * time.Millisecond,
		OnSlowCall:        func(time.Duration) {}, OnSlowCallEnd: func() { ended <- struct{}{}; panic("end hook") },
	})
	defer s.Close()
	if _, err := s.Password(acct1); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	default:
		t.Fatal("end hook not called")
	}
}
