package secrets

import (
	"reflect"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	corestore "dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/realtime"
)

// The literal strings the old Rust app uses for the account 0xabc of the development identity
// (secret_store.rs test `bridge_round_trips_and_keys_by_identity`).
const (
	oldURL    = "org.dringg.phone.desktop.dev.sip/00000000-0000-0000-0000-000000000abc"
	oldUser   = "00000000-0000-0000-0000-000000000abc"
	oldTarget = "zed:url=org.dringg.phone.desktop.dev.sip/00000000-0000-0000-0000-000000000abc"
)

func TestNamingMatchesTheOldApp(t *testing.T) {
	id := platform.DevAppIdentity()
	acct := domain.UUIDFromUint64(0xabc)
	s := NewStore(id, NewMemoryBackend(), Options{})
	defer s.Close()
	if got := s.URL(acct); got != oldURL {
		t.Fatalf("URL %q", got)
	}
	if got := s.Username(acct); got != oldUser {
		t.Fatalf("username %q", got)
	}
	if got := corestore.CredentialURL(id, acct); got != oldURL {
		t.Fatalf("core CredentialURL %q", got)
	}
	if got := corestore.CredentialUsername(acct); got != oldUser {
		t.Fatalf("core CredentialUsername %q", got)
	}
	if got := credTarget(oldURL); got != oldTarget {
		t.Fatalf("target %q", got)
	}
	if got := platform.ProductionIdentity().CredentialService(); got != "org.dringg.phone.desktop.sip" {
		t.Fatalf("production service %q", got)
	}
	// The MyGo development identity shares nothing with the old app's items.
	if platform.MyGoDevIdentity().CredentialService() == id.CredentialService() {
		t.Fatal("MyGo dev identity must not alias the Rust dev identity")
	}
}

func TestSessionDocumentKey(t *testing.T) {
	// lib.rs SESSION_KEY d1607cf9-231c-4ed3-91b7-3f9de292ce11: the realtime session document is a second item.
	const want = "d1607cf9-231c-4ed3-91b7-3f9de292ce11"
	if got := realtime.SessionKey().String(); got != want {
		t.Fatalf("session key %q", got)
	}
	s := NewStore(platform.DevAppIdentity(), NewMemoryBackend(), Options{})
	defer s.Close()
	if got := s.URL(realtime.SessionKey()); got != "org.dringg.phone.desktop.dev.sip/"+want {
		t.Fatalf("session item URL %q", got)
	}
}

func TestLinuxItemLiterals(t *testing.T) {
	// The Linux backend is not implemented; its literals are pinned for the follow-up.
	if secretServiceLabel != "zed-github-account" || secretServiceURLAttr != "url" || secretServiceUsernameAttr != "username" ||
		secretServiceContentType != "application/octet-stream" || secretServiceDefaultAlias != "default" {
		t.Fatal("literals changed")
	}
}

func TestStoreDefaults(t *testing.T) {
	s := NewStore(platform.DevAppIdentity(), NewMemoryBackend(), Options{})
	defer s.Close()
	if s.timeout.Seconds() != 20 || DefaultTimeout.Seconds() != 20 {
		t.Fatalf("timeout %v", s.timeout)
	}
	_ = reflect.TypeOf(s)
}
