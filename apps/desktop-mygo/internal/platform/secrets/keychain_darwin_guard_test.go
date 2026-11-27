//go:build darwin && !ios

package secrets

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// The real binding, called from a test: the guard must refuse BEFORE any framework call. Every call here passes an
// empty (invalid) dictionary on purpose, so that even a broken guard could not read, list, add or delete an item (the
// framework would answer errSecParam); the assertion is on the guard's own status, which no framework call can return.
func TestRealKeychainBindingRefusesUnderGoTest(t *testing.T) {
	if os.Getenv(RealCredentialTestEnv) == "1" {
		t.Skip("the human switch is set")
	}
	if realStoreGuard() == nil {
		t.Fatal("precondition: the guard must be active")
	}
	d := darwinKeychain{load: func() (*cfRuntime, error) {
		t.Error("a framework load was attempted before the guard refused")
		return nil, errors.New("must not be called")
	}}
	if st := d.Add(nil); st != statusRealStoreDisabled {
		t.Errorf("Add: %d", st)
	}
	if st := d.Update(nil, nil); st != statusRealStoreDisabled {
		t.Errorf("Update: %d", st)
	}
	if st := d.Delete(nil); st != statusRealStoreDisabled {
		t.Errorf("Delete: %d", st)
	}
	if data, st := d.CopyData(nil); st != statusRealStoreDisabled || data != nil {
		t.Errorf("CopyData: %d %v", st, data)
	}
	// Through the backend and the Store: a clear backend error.
	b := newKeychainBackend(darwinKeychain{})
	if _, _, err := b.Get("s", "u"); err == nil || !strings.Contains(err.Error(), "real credential store disabled under go test") {
		t.Fatalf("Get: %v", err)
	}
	if err := b.Set("s", "u", []byte("x")); err == nil || !strings.Contains(err.Error(), "disabled under go test") {
		t.Fatalf("Set: %v", err)
	}
	if err := b.Delete("s", "u"); err == nil || !strings.Contains(err.Error(), "disabled under go test") {
		t.Fatalf("Delete: %v", err)
	}
	be := b.Delete("s", "u").(*BackendError)
	if be.Kind != KindUnavailable {
		t.Fatalf("kind %v", be.Kind)
	}
}

// The reason a framework could not be loaded reaches the backend error (fix 6). dictCall is reached without any
// SecItem call: the load fails first.
func TestFrameworkLoadFailureKeepsItsReason(t *testing.T) {
	d := darwinKeychain{load: func() (*cfRuntime, error) {
		return nil, errors.New("cannot load the Security framework: dlopen failed for /System/Library/Frameworks/Security.framework/Security")
	}}
	if st := d.dictCall([][]secAttr{nil}, func(*cfRuntime, []uintptr) int32 { t.Fatal("ran"); return 0 }); st != statusFrameworkUnavailable {
		t.Fatalf("%d", st)
	}
	be := keychainError("Read", statusFrameworkUnavailable, d.statusDetail(statusFrameworkUnavailable))
	if be.Kind != KindUnavailable || !strings.Contains(be.Message, "could not be loaded: cannot load the Security framework: dlopen failed for") {
		t.Fatalf("%q", be.Message)
	}
	// A missing symbol is named.
	if err := bindSymbolsNamesTheSymbol(); err == nil {
		t.Fatal("expected an error")
	}
}

// bindSymbolsNamesTheSymbol binds against a library that lacks the symbols: the error must name the first one.
func bindSymbolsNamesTheSymbol() error {
	rt, err := loadCFRuntime()
	if err != nil {
		return err
	}
	// objc handle 0 is not a library: RegisterLibFunc fails at the first objc symbol, which must be named.
	other := &cfRuntime{security: rt.security, corefound: rt.corefound, consts: map[string]uintptr{}}
	err = bindSymbols(other, 0)
	if err == nil || !strings.Contains(err.Error(), "objc_autoreleasePoolPush") {
		return errors.New("symbol not named: " + errString(err))
	}
	return err
}

func errString(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}
