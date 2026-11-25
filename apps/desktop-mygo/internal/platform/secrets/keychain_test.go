package secrets

import (
	"reflect"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

// Expected dictionaries are literals taken from gpui-pre-apple-0.3.12/src/keychain.rs, not built from the constants
// of the implementation under test.
func TestKeychainDictionaries(t *testing.T) {
	kc := newFakeKeychain()
	b := newKeychainBackend(kc)
	const (
		server = "org.dringg.phone.desktop.dev.sip/00000000-0000-0000-0000-000000000abc"
		user   = "00000000-0000-0000-0000-000000000abc"
	)
	query := []secAttr{{"kSecClass", secConst("kSecClassInternetPassword")}, {"kSecAttrServer", server}}
	changes := []secAttr{{"kSecAttrAccount", user}, {"kSecValueData", secData("pw")}}

	// write of a missing item: SecItemUpdate then SecItemAdd.
	if err := b.Set(server, user, []byte("pw")); err != nil {
		t.Fatal(err)
	}
	want := []kcCall{
		{Op: "update", Query: query, Changes: changes},
		{Op: "add", Query: []secAttr{
			{"kSecClass", secConst("kSecClassInternetPassword")}, {"kSecAttrServer", server},
			{"kSecAttrAccount", user}, {"kSecValueData", secData("pw")}}},
	}
	if got := kc.callsCopy(); !reflect.DeepEqual(got, want) {
		t.Fatalf("write of a missing item:\n got %+v\nwant %+v", got, want)
	}

	// write of an existing item: SecItemUpdate only.
	kc.reset()
	if err := b.Set(server, user, []byte("pw2")); err != nil {
		t.Fatal(err)
	}
	want = []kcCall{{Op: "update", Query: query, Changes: []secAttr{{"kSecAttrAccount", user}, {"kSecValueData", secData("pw2")}}}}
	if got := kc.callsCopy(); !reflect.DeepEqual(got, want) {
		t.Fatalf("write of an existing item:\n got %+v\nwant %+v", got, want)
	}

	// read.
	kc.reset()
	v, ok, err := b.Get(server, user)
	if err != nil || !ok || string(v) != "pw2" {
		t.Fatalf("read %q %v %v", v, ok, err)
	}
	want = []kcCall{{Op: "copy", Query: []secAttr{
		{"kSecClass", secConst("kSecClassInternetPassword")}, {"kSecAttrServer", server},
		{"kSecReturnData", true}, {"kSecMatchLimit", secConst("kSecMatchLimitOne")}}}}
	if got := kc.callsCopy(); !reflect.DeepEqual(got, want) {
		t.Fatalf("read:\n got %+v\nwant %+v", got, want)
	}

	// delete.
	kc.reset()
	if err := b.Delete(server, user); err != nil {
		t.Fatal(err)
	}
	want = []kcCall{{Op: "delete", Query: query}}
	if got := kc.callsCopy(); !reflect.DeepEqual(got, want) {
		t.Fatalf("delete:\n got %+v\nwant %+v", got, want)
	}
	// delete of a missing item is success (errSecItemNotFound).
	if err := b.Delete(server, user); err != nil {
		t.Fatal(err)
	}
}

func TestKeychainDuplicateAddIsRetriedAsUpdate(t *testing.T) {
	kc := newFakeKeychain()
	b := newKeychainBackend(kc)
	kc.force["update"], kc.forceN["update"] = errSecItemNotFound, 1 // first update: not found
	kc.mu.Lock()
	kc.items["s"] = kcItem{account: "u", data: []byte("old")} // another process added it meanwhile
	kc.mu.Unlock()
	if err := b.Set("s", "u", []byte("new")); err != nil {
		t.Fatal(err)
	}
	ops := []string{}
	for _, c := range kc.callsCopy() {
		ops = append(ops, c.Op)
	}
	if !reflect.DeepEqual(ops, []string{"update", "add", "update"}) {
		t.Fatalf("ops %v", ops)
	}
	if v, _, _ := b.Get("s", "u"); string(v) != "new" {
		t.Fatalf("value %q", v)
	}
}

func TestKeychainStatusMapping(t *testing.T) {
	cases := []struct {
		status int32
		kind   Kind
		msg    string
	}{
		{errSecUserCanceled, KindCanceled, "Keychain access was cancelled."},
		{errSecAuthFailed, KindDenied, "keychain %s failed with OSStatus -25293 (errSecAuthFailed)"},
		{errSecInteractionNotAllowed, KindDenied, "keychain %s failed with OSStatus -25308 (errSecInteractionNotAllowed)"},
		{errSecMissingEntitlement, KindDenied, "keychain %s failed with OSStatus -34018 (errSecMissingEntitlement)"},
		{errSecNotAvailable, KindUnavailable, "keychain %s failed with OSStatus -25291 (errSecNotAvailable)"},
		{errSecNoDefaultKeychain, KindUnavailable, "keychain %s failed with OSStatus -25307 (errSecNoDefaultKeychain)"},
		{errSecParam, KindFailed, "keychain %s failed with OSStatus -50 (errSecParam)"},
		{-99999, KindFailed, "keychain %s failed with OSStatus -99999"},
		{statusFrameworkUnavailable, KindUnavailable, "the macOS Keychain (Security.framework) could not be loaded"},
	}
	id := platform.DevAppIdentity()
	acct := domain.UUIDFromUint64(1)
	type opCase struct {
		name, kcOp, keychainOp, storeOp string
		run                             func(*Store) error
	}
	ops := []opCase{
		{"read", "copy", "Read", "read", func(s *Store) error { _, err := s.Password(acct); return err }},
		{"write", "update", "Update", "write", func(s *Store) error { return s.SetPassword(domain.NewSecret("x"), acct) }},
		{"delete", "delete", "Delete", "delete", func(s *Store) error { return s.DeletePassword(acct) }},
	}
	for _, c := range cases {
		for _, o := range ops {
			kc := newFakeKeychain()
			kc.force[o.kcOp] = c.status
			s := NewStore(id, newKeychainBackend(kc), Options{})
			err := o.run(s)
			s.Close()
			se, ok := platform.AsSecretStoreError(err)
			if !ok {
				t.Fatalf("%d/%s: not a SecretStoreError: %v", c.status, o.name, err)
			}
			wantOp := o.storeOp
			if c.kind == KindUnavailable {
				wantOp = "open"
			}
			wantMsg := c.msg
			if strings.Contains(wantMsg, "%s") {
				wantMsg = strings.Replace(wantMsg, "%s", o.keychainOp, 1)
			}
			if se.Operation != wantOp || se.Message != wantMsg {
				t.Errorf("%d/%s: got op=%q msg=%q, want op=%q msg=%q", c.status, o.name, se.Operation, se.Message, wantOp, wantMsg)
			}
			if c.status != statusFrameworkUnavailable {
				if st, ok := se.Status.Get(); !ok || st != int64(c.status) {
					t.Errorf("%d/%s: status %v", c.status, o.name, se.Status)
				}
			} else if se.Status.IsSome() {
				t.Errorf("framework-unavailable has no OSStatus")
			}
		}
	}
	// A create failure reports the "Create" operation of the old error text.
	kc := newFakeKeychain()
	kc.force["add"] = errSecAuthFailed
	err := newKeychainBackend(kc).Set("s", "u", []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "keychain Create failed with OSStatus -25293") {
		t.Fatalf("create: %v", err)
	}
	// A read of a missing item is none, not an error.
	if _, ok, err := newKeychainBackend(newFakeKeychain()).Get("s", "u"); ok || err != nil {
		t.Fatalf("missing: %v %v", ok, err)
	}
}
