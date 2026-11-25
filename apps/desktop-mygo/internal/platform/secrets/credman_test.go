package secrets

import (
	"strings"
	"syscall"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func TestCredManItemShape(t *testing.T) {
	api := newFakeCred()
	b := newCredManBackend(api)
	if err := b.Set(oldURL, oldUser, []byte("pw")); err != nil {
		t.Fatal(err)
	}
	if len(api.writes) != 1 {
		t.Fatalf("writes %d", len(api.writes))
	}
	w := api.writes[0]
	// gpui-pre-windows 0.3.12: CRED_TYPE_GENERIC, target "zed:url=<url>", user name, blob, CRED_PERSIST_LOCAL_MACHINE, flags 0.
	if w.Target != oldTarget || w.User != oldUser || string(w.Blob) != "pw" || w.Type != 1 || w.Persist != 2 || w.Flags != 0 {
		t.Fatalf("write %+v", w)
	}
	if v, ok, err := b.Get(oldURL, oldUser); err != nil || !ok || string(v) != "pw" {
		t.Fatalf("get %q %v %v", v, ok, err)
	}
	// An item written by the old app (same target) is read by this backend.
	api.items["zed:url=other"] = credWrite{Target: "zed:url=other", User: "u", Blob: []byte("legacy"), Type: 1, Persist: 2}
	if v, ok, _ := b.Get("other", "u"); !ok || string(v) != "legacy" {
		t.Fatalf("legacy item %q %v", v, ok)
	}
}

func TestCredManBlobLimit(t *testing.T) {
	b := newCredManBackend(newFakeCred())
	if err := b.Set("u", "n", make([]byte, 2560)); err != nil {
		t.Fatal(err)
	}
	err := b.Set("u", "n", make([]byte, 2561))
	be, ok := err.(*BackendError)
	if !ok || be.Kind != KindTooLarge ||
		be.Message != "credential for u is 2561 bytes, which exceeds the Windows Credential Manager limit of 2560 bytes" {
		t.Fatalf("%v", err)
	}
}

func TestCredManErrorMapping(t *testing.T) {
	id := platform.DevAppIdentity()
	acct := domain.UUIDFromUint64(2)
	cases := []struct {
		errno   syscall.Errno
		kindOp  string // expected SecretStoreError.Operation for a write
		wantMsg string
	}{
		{win32AccessDenied, "write", "Failed to write credentials to Windows Credential Manager: "},
		{win32NoSuchLogonSession, "open", "Failed to write credentials to Windows Credential Manager: "},
		{win32InvalidParameter, "write", "Failed to write credentials to Windows Credential Manager: "},
	}
	for _, c := range cases {
		api := newFakeCred()
		api.fail["write"] = c.errno
		s := NewStore(id, newCredManBackend(api), Options{})
		err := s.SetPassword(domain.NewSecret("x"), acct)
		s.Close()
		se, ok := platform.AsSecretStoreError(err)
		if !ok || se.Operation != c.kindOp || !strings.HasPrefix(se.Message, c.wantMsg) {
			t.Errorf("errno %d: %v", c.errno, err)
		}
		if st, ok := se.Status.Get(); !ok || st != int64(c.errno) {
			t.Errorf("errno %d: status %v", c.errno, se.Status)
		}
	}
	// read/delete failures other than ERROR_NOT_FOUND are errors.
	api := newFakeCred()
	api.fail["read"] = syscall.Errno(win32AccessDenied)
	api.fail["delete"] = syscall.Errno(win32AccessDenied)
	s := NewStore(id, newCredManBackend(api), Options{})
	defer s.Close()
	if _, err := s.Password(acct); err == nil {
		t.Error("read must fail")
	}
	if err := s.DeletePassword(acct); err == nil {
		t.Error("delete must fail")
	}
	// ERROR_NOT_FOUND wrapped in another error still counts.
	api2 := newFakeCred()
	api2.fail["delete"] = syscall.Errno(win32NotFound)
	if err := newCredManBackend(api2).Delete("x", "y"); err != nil {
		t.Errorf("delete of a missing target: %v", err)
	}
}
