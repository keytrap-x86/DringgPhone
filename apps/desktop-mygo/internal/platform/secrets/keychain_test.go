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
	changes := []secAttr{{"kSecAttrAccount", user}, {"kSecValueData", newSecData([]byte("pw"))}}

	// write of a missing item: SecItemUpdate then SecItemAdd.
	if err := b.Set(server, user, []byte("pw")); err != nil {
		t.Fatal(err)
	}
	want := []kcCall{
		{Op: "update", Query: query, Changes: changes},
		{Op: "add", Query: []secAttr{
			{"kSecClass", secConst("kSecClassInternetPassword")}, {"kSecAttrServer", server},
			{"kSecAttrAccount", user}, {"kSecValueData", newSecData([]byte("pw"))}}},
	}
	if got := kc.callsCopy(); !reflect.DeepEqual(plainCalls(got), plainCalls(want)) {
		t.Fatalf("write of a missing item:\n got %+v\nwant %+v", got, want)
	}

	// write of an existing item: SecItemUpdate only.
	kc.reset()
	if err := b.Set(server, user, []byte("pw2")); err != nil {
		t.Fatal(err)
	}
	want = []kcCall{{Op: "update", Query: query, Changes: []secAttr{{"kSecAttrAccount", user}, {"kSecValueData", newSecData([]byte("pw2"))}}}}
	if got := kc.callsCopy(); !reflect.DeepEqual(plainCalls(got), plainCalls(want)) {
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
	if got := kc.callsCopy(); !reflect.DeepEqual(plainCalls(got), plainCalls(want)) {
		t.Fatalf("read:\n got %+v\nwant %+v", got, want)
	}

	// delete.
	kc.reset()
	if err := b.Delete(server, user); err != nil {
		t.Fatal(err)
	}
	want = []kcCall{{Op: "delete", Query: query}}
	if got := kc.callsCopy(); !reflect.DeepEqual(plainCalls(got), plainCalls(want)) {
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
	kc.plant("s", "u", []byte("old"))                               // another process added it meanwhile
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

// ---- multiple items of one server (the fake keys items by server+account, like the real Keychain) -------------------

const mServer = "org.dringg.phone.desktop.dev.sip/00000000-0000-0000-0000-000000000abc"

func opsOf(kc *fakeKeychain) []string {
	var ops []string
	for _, c := range kc.callsCopy() {
		ops = append(ops, c.Op)
	}
	return ops
}

func TestFakeKeychainModelsServerPlusAccountUniqueness(t *testing.T) {
	kc := newFakeKeychain()
	add := func(server, acct, data string) int32 {
		return kc.Add([]secAttr{{keyClass, secConst(classInternetPass)}, {keyServer, server}, {keyAccount, acct}, {keyValueData, newSecData([]byte(data))}})
	}
	if add("s", "a", "1") != errSecSuccess || add("s", "b", "2") != errSecSuccess {
		t.Fatal("two accounts under one server are two items")
	}
	if add("s", "a", "3") != errSecDuplicateItem {
		t.Fatal("same server and account is a duplicate")
	}
	if kc.count() != 2 {
		t.Fatalf("%d items", kc.count())
	}
	q := []secAttr{{keyClass, secConst(classInternetPass)}, {keyServer, "s"}, {keyReturnData, true}, {keyMatchLimit, secConst(matchLimitOne)}}
	if d, st := kc.CopyData(q); st != errSecSuccess || string(d) != "1" {
		t.Fatalf("lookup by server returns the first match: %q %d", d, st)
	}
	sq := serverQuery("s")
	if kc.Update(sq, []secAttr{{keyValueData, newSecData([]byte("new"))}}) != errSecSuccess {
		t.Fatal("update of the data only touches every match")
	}
	for _, it := range kc.items {
		if string(it.data.bytes()) != "new" {
			t.Fatalf("an item was not updated: %q", it.data.bytes())
		}
	}
	if kc.Update(sq, []secAttr{{keyAccount, "c"}, {keyValueData, newSecData([]byte("x"))}}) != errSecDuplicateItem {
		t.Fatal("setting one account on two matches is a duplicate")
	}
	if kc.Delete(sq) != errSecSuccess || kc.count() != 0 {
		t.Fatal("delete by server removes every match")
	}
	if kc.Delete(sq) != errSecItemNotFound {
		t.Fatal("missing")
	}
}

// The old app (gpui-pre 0.3.12 keychain.rs) updates by class+server and only adds when the update says not found; so
// does this backend. These pin what both do when the server already has items.
func TestKeychainWriteOverAnItemOfAnotherAccountRewritesItInPlace(t *testing.T) {
	kc := newFakeKeychain()
	kc.plant(mServer, "legacy-user", []byte("old"))
	b := newKeychainBackend(kc)
	if err := b.Set(mServer, "00000000-0000-0000-0000-000000000abc", []byte("new")); err != nil {
		t.Fatal(err)
	}
	if got := opsOf(kc); len(got) != 1 || got[0] != "update" {
		t.Fatalf("ops %v: no add may follow a successful update", got)
	}
	if kc.count() != 1 || kc.items[0].account != "00000000-0000-0000-0000-000000000abc" {
		t.Fatalf("the existing item must be rewritten, not duplicated: %+v", kc.items)
	}
	if v, ok, _ := b.Get(mServer, ""); !ok || string(v) != "new" {
		t.Fatalf("%q", v)
	}
}

func TestKeychainWithTwoItemsOfOneServer(t *testing.T) {
	kc := newFakeKeychain()
	kc.plant(mServer, "first", []byte("one"))
	kc.plant(mServer, "second", []byte("two"))
	b := newKeychainBackend(kc)

	// read: the first match (the old app reads with the default limit of one too).
	if v, ok, err := b.Get(mServer, ""); err != nil || !ok || string(v) != "one" {
		t.Fatalf("%q %v %v", v, ok, err)
	}
	// write: the old app's SecItemUpdate reports errSecDuplicateItem and gives up (no retry on an update); so does
	// this backend, with the same text plus the symbolic name, and nothing is written.
	err := b.Set(mServer, "third", []byte("x"))
	be, ok := err.(*BackendError)
	if !ok || be.Message != "keychain Update failed with OSStatus -25299 (errSecDuplicateItem)" || be.Code != -25299 || be.Kind != KindFailed {
		t.Fatalf("%v", err)
	}
	if got := opsOf(kc); got[len(got)-1] != "update" || kc.count() != 2 {
		t.Fatalf("ops %v items %d", got, kc.count())
	}
	if v, _, _ := b.Get(mServer, ""); string(v) != "one" {
		t.Fatal("a failed write changed the item")
	}
	// delete: SecItemDelete by class+server removes every match, like the old app.
	if err := b.Delete(mServer, ""); err != nil {
		t.Fatal(err)
	}
	if kc.count() != 0 {
		t.Fatalf("%d items left", kc.count())
	}
	if _, ok, _ := b.Get(mServer, ""); ok {
		t.Fatal("still found")
	}
	// A write after the delete creates the item again (update not found, then add).
	kc.reset()
	if err := b.Set(mServer, "again", []byte("y")); err != nil {
		t.Fatal(err)
	}
	if got := opsOf(kc); len(got) != 2 || got[0] != "update" || got[1] != "add" {
		t.Fatalf("ops %v", got)
	}
}

func TestKeychainAddRaceWithAnotherAccountIsAnUpdateOnTheNextTry(t *testing.T) {
	// Another process adds the item for this server between our update (not found) and our add: the add succeeds
	// as a SECOND item only if the account differs; with the same account it is a duplicate and is retried as an
	// update (the old app would report "Create failed ... -25299").
	kc := newFakeKeychain()
	kc.force["update"], kc.forceN["update"] = errSecItemNotFound, 1
	kc.plant(mServer, "u", []byte("theirs"))
	b := newKeychainBackend(kc)
	if err := b.Set(mServer, "u", []byte("ours")); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := b.Get(mServer, ""); string(v) != "ours" || kc.count() != 1 {
		t.Fatalf("%q %d", v, kc.count())
	}
	kc2 := newFakeKeychain()
	kc2.force["update"], kc2.forceN["update"] = errSecItemNotFound, 1
	kc2.plant(mServer, "theirs", []byte("t"))
	b2 := newKeychainBackend(kc2)
	if err := b2.Set(mServer, "ours", []byte("o")); err != nil {
		t.Fatal(err)
	}
	if kc2.count() != 2 {
		t.Fatalf("a different account is a second item (the lookup by server returns the first one): %d", kc2.count())
	}
	if v, _, _ := b2.Get(mServer, ""); string(v) != "t" {
		t.Fatalf("the first match is still the other process's item: %q", v)
	}
}

func TestKeychainErrorDetailIsAppendedForAFrameworkLoadFailure(t *testing.T) {
	d := detailedFake{newFakeKeychain(), "cannot load the Security framework: boom"}
	d.force["copy"] = statusFrameworkUnavailable
	_, _, err := newKeychainBackend(d).Get("s", "u")
	be, ok := err.(*BackendError)
	if !ok || be.Kind != KindUnavailable || be.Message != "the macOS Keychain (Security.framework) could not be loaded: cannot load the Security framework: boom" {
		t.Fatalf("%v", err)
	}
	// Without a detail the message is the short one.
	f := newFakeKeychain()
	f.force["copy"] = statusFrameworkUnavailable
	if _, _, err := newKeychainBackend(f).Get("s", "u"); err == nil || err.Error() != "the macOS Keychain (Security.framework) could not be loaded" {
		t.Fatalf("%v", err)
	}
}

type detailedFake struct {
	*fakeKeychain
	text string
}

func (d detailedFake) statusDetail(int32) string { return d.text }

// The same cases through the Store (what the app sees).
func TestStoreOverAServerWithTwoKeychainItems(t *testing.T) {
	kc := newFakeKeychain()
	s := newTestStore(newKeychainBackend(kc), Options{})
	defer s.Close()
	url := s.URL(acct1)
	kc.plant(url, "first", []byte("one"))
	kc.plant(url, "second", []byte("two"))

	p, err := s.Password(acct1)
	if v, ok := p.Get(); err != nil || !ok || v.Reveal() != "one" {
		t.Fatalf("Password must return the first match: %v %v", p, err)
	}
	err = s.SetPassword(domain.NewSecret("x"), acct1)
	se, ok := platform.AsSecretStoreError(err)
	if !ok || se.Operation != "write" || se.Status != domain.Some(int64(-25299)) ||
		se.Message != "keychain Update failed with OSStatus -25299 (errSecDuplicateItem)" {
		t.Fatalf("SetPassword: %#v", err)
	}
	if err := s.DeletePassword(acct1); err != nil {
		t.Fatal(err)
	}
	if kc.count() != 0 {
		t.Fatalf("DeletePassword must remove both items, %d left", kc.count())
	}
	if p, err := s.Password(acct1); err != nil || p.IsSome() {
		t.Fatalf("after delete: %v %v", p, err)
	}
}
