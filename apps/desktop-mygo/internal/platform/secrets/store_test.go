package secrets

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
)

var acct1 = domain.UUIDFromUint64(0xabc)

func TestTimeoutMirrorsTheRustBridge(t *testing.T) {
	mem := NewMemoryBackend()
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	started := make(chan struct{}, 8)
	mem.SetBlock(func(op string) {
		if op == "get" {
			started <- struct{}{}
			<-release
		}
	})
	s := NewStore(platform.DevAppIdentity(), mem, Options{Timeout: 40 * time.Millisecond, FirstUseTimeout: 40 * time.Millisecond})
	defer s.Close()

	t0 := time.Now()
	_, err := s.Password(acct1)
	se, ok := platform.AsSecretStoreError(err)
	want := i18n.Localizer{}.Tr(i18n.CredTimeout)
	if !ok || se.Operation != "read" || se.Message != want || se.Status.IsSome() {
		t.Fatalf("timeout error: %#v", err)
	}
	if d := time.Since(t0); d < 35*time.Millisecond || d > 2*time.Second {
		t.Fatalf("waited %v", d)
	}
	<-started
	// Requests are serial: a call queued behind the stuck one times out too, under its own operation name, and is
	// never executed while the first is stuck.
	err = s.SetPassword(domain.NewSecret("x"), acct1)
	if se, ok := platform.AsSecretStoreError(err); !ok || se.Operation != "write" || se.Message != want {
		t.Fatalf("queued write: %v", err)
	}
	if err = s.DeletePassword(acct1); err == nil {
		t.Fatal("queued delete must time out")
	}
	// Release the blocker: the stuck read finishes (its late result is dropped), then the queued write and delete
	// that already timed out are still executed (the Rust requests are not cancelled either), and the store works.
	unblock()
	deadline := time.Now().Add(2 * time.Second)
	for {
		s2 := NewStore(platform.DevAppIdentity(), mem, Options{})
		_, err = s2.Password(acct1)
		s2.Close()
		if err == nil || time.Now().After(deadline) {
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	// Same store, a generous timeout after the blocker is gone: works again.
	s.mu.Lock()
	s.timeout, s.firstUse = time.Second, time.Second
	s.mu.Unlock()
	if _, err := s.Password(acct1); err != nil {
		t.Fatalf("after release: %v", err)
	}
}

func TestUIGoroutineRefusal(t *testing.T) {
	mem := NewMemoryBackend()
	onUI := true
	s := NewStore(platform.DevAppIdentity(), mem, Options{OnUIGoroutine: func() bool { return onUI }})
	defer s.Close()
	want := i18n.Localizer{}.Tr(i18n.CredOnUiThread)
	for name, err := range map[string]error{
		"read":   func() error { _, e := s.Password(acct1); return e }(),
		"write":  s.SetPassword(domain.NewSecret("x"), acct1),
		"delete": s.DeletePassword(acct1),
	} {
		se, ok := platform.AsSecretStoreError(err)
		if !ok || se.Operation != name || se.Message != want {
			t.Errorf("%s: %v", name, err)
		}
	}
	if mem.Count() != 0 {
		t.Fatal("the backend was reached")
	}
	onUI = false
	if err := s.SetPassword(domain.NewSecret("x"), acct1); err != nil {
		t.Fatal(err)
	}
}

func TestClosedStore(t *testing.T) {
	s := NewStore(platform.DevAppIdentity(), NewMemoryBackend(), Options{})
	if err := s.SetPassword(domain.NewSecret("x"), acct1); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s.Close() // idempotent
	_, err := s.Password(acct1)
	se, ok := platform.AsSecretStoreError(err)
	if !ok || se.Operation != "read" || se.Message != (i18n.Localizer{}).Tr(i18n.CredShuttingDown) {
		t.Fatalf("%v", err)
	}
}

func TestErrorMappingTable(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		wantOp  func(op string) string
		status  domain.Option[int64]
		message string
	}{
		{"failed", newBackendError(KindFailed, "boom"), same, domain.None[int64](), "boom"},
		{"coded", newCodedError(KindFailed, -7, "coded"), same, domain.Some(int64(-7)), "coded"},
		{"denied", newCodedError(KindDenied, 5, "denied"), same, domain.Some(int64(5)), "denied"},
		{"canceled", newCodedError(KindCanceled, -128, "Keychain access was cancelled."), same, domain.Some(int64(-128)), "Keychain access was cancelled."},
		{"too large", newBackendError(KindTooLarge, "big"), same, domain.None[int64](), "big"},
		{"unavailable", newBackendError(KindUnavailable, "no store"), func(string) string { return "open" }, domain.None[int64](), "no store"},
		{"wrapped", fmt.Errorf("ctx: %w", newBackendError(KindFailed, "inner")), same, domain.None[int64](), "inner"},
		// An error of an unknown type could carry anything: its text is not forwarded.
		{"unknown", errors.New("TOPSECRET-text"), same, domain.None[int64](), "the credential store failed"},
	}
	for _, c := range cases {
		for _, op := range []string{"read", "write", "delete"} {
			mem := NewMemoryBackend()
			mem.SetFailure(c.err)
			s := NewStore(platform.DevAppIdentity(), mem, Options{})
			var err error
			switch op {
			case "read":
				_, err = s.Password(acct1)
			case "write":
				err = s.SetPassword(domain.NewSecret("x"), acct1)
			default:
				err = s.DeletePassword(acct1)
			}
			s.Close()
			se, ok := platform.AsSecretStoreError(err)
			if !ok {
				t.Fatalf("%s/%s: %v", c.name, op, err)
			}
			if se.Operation != c.wantOp(op) || se.Message != c.message || se.Status != c.status {
				t.Errorf("%s/%s: %#v", c.name, op, se)
			}
		}
	}
	// Localised rendering of an unavailable store.
	se := mapError(opRead, newBackendError(KindUnavailable, "no store"))
	if got := se.Error(); got != "credential store open failed: no store" {
		t.Fatalf("%q", got)
	}
	if got := mapError(opWrite, newBackendError(KindFailed, "m")).Error(); got != "credential store write failed: m" {
		t.Fatalf("%q", got)
	}
}

func same(op string) string { return op }

type panicBackend struct{ Backend }

func (panicBackend) Get(string, string) ([]byte, bool, error) { panic("TOPSECRET-panic") }

func TestBackendPanicBecomesAnError(t *testing.T) {
	s := NewStore(platform.DevAppIdentity(), panicBackend{}, Options{})
	defer s.Close()
	_, err := s.Password(acct1)
	if err == nil || strings.Contains(err.Error(), "TOPSECRET") {
		t.Fatalf("%v", err)
	}
	// The worker survived.
	if _, err := s.Password(acct1); err == nil {
		t.Fatal("still panics")
	}
}
