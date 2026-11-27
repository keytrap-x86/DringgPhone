//go:build darwin && !ios

package secrets

import (
	"bytes"
	"strings"
	"testing"
	"unsafe"
)

// These tests load Security.framework / CoreFoundation / libobjc (dlopen has no side effect) and build dictionaries
// with CoreFoundation only. NOTHING here calls SecItemAdd/Update/CopyMatching/Delete: no Keychain item is read,
// listed, added or deleted.

func runtimeForTest(t *testing.T) *cfRuntime {
	t.Helper()
	rt, err := loadCFRuntime()
	if err != nil {
		t.Fatalf("loading the frameworks: %v", err)
	}
	return rt
}

func TestSymbolsResolve(t *testing.T) {
	rt := runtimeForTest(t)
	for _, name := range []string{
		"kSecClass", "kSecClassInternetPassword", "kSecAttrServer", "kSecAttrAccount", "kSecValueData",
		"kSecReturnData", "kSecMatchLimit", "kSecMatchLimitOne", "kCFBooleanTrue", "kCFBooleanFalse",
	} {
		v, err := rt.constant(name)
		if err != nil || v == 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	if rt.keyCB == 0 || rt.valueCB == 0 {
		t.Fatal("dictionary callbacks")
	}
	// Distinct constants really are distinct objects (a double or missing dereference would collide or crash).
	a, _ := rt.constant("kSecClassInternetPassword")
	b, _ := rt.constant("kSecAttrServer")
	tr, _ := rt.constant("kCFBooleanTrue")
	fa, _ := rt.constant("kCFBooleanFalse")
	if a == b || tr == fa {
		t.Fatal("constants collide")
	}
	if _, err := rt.constant("kSecDoesNotExist"); err == nil {
		t.Fatal("a missing constant must be an error")
	}
	// The pool pairs on one thread.
	ran := false
	rt.withPool(func() { ran = true })
	if !ran {
		t.Fatal("withPool")
	}
}

func cfBytes(rt *cfRuntime, data uintptr) []byte {
	n := rt.dataLen(data)
	if n == 0 {
		return []byte{}
	}
	return append([]byte{}, unsafe.Slice((*byte)(rt.dataPtr(data)), n)...)
}

func TestBuildDictionariesReadBackThroughCoreFoundation(t *testing.T) {
	rt := runtimeForTest(t)
	const server = "org.dringg.phone.desktop.dev.sip/00000000-0000-0000-0000-000000000abc"
	const user = "00000000-0000-0000-0000-000000000abc"
	pw := []byte("pässwörd-🔑")
	attrs := []secAttr{
		{keyClass, secConst(classInternetPass)},
		{keyServer, server},
		{keyAccount, user},
		{keyValueData, newSecData(pw)},
		{keyReturnData, true},
		{keyMatchLimit, secConst(matchLimitOne)},
	}
	for range 200 { // repeated create/release: a refcount mistake would crash or corrupt here
		o := &owned{rt: rt}
		d, err := rt.buildDict(o, attrs)
		if err != nil {
			t.Fatal(err)
		}
		if n := rt.dictCount(d); n != len(attrs) {
			t.Fatalf("count %d", n)
		}
		get := func(key string) uintptr {
			k, _ := rt.constant(key)
			return rt.dictValue(d, k)
		}
		if want, _ := rt.constant(classInternetPass); get(keyClass) != want {
			t.Fatal("class")
		}
		if want, _ := rt.constant(matchLimitOne); get(keyMatchLimit) != want {
			t.Fatal("limit")
		}
		if want, _ := rt.constant("kCFBooleanTrue"); get(keyReturnData) != want {
			t.Fatal("returnData")
		}
		// Strings: equal (CFEqual) to an independently created CFString, and not the same object.
		po := &owned{rt: rt}
		wantServer, _ := rt.newString(po, server)
		wantUser, _ := rt.newString(po, user)
		if rt.equal(get(keyServer), wantServer) == 0 || rt.equal(get(keyAccount), wantUser) == 0 {
			t.Fatal("string values differ")
		}
		if rt.equal(get(keyServer), wantUser) != 0 {
			t.Fatal("CFEqual is blind")
		}
		// Data: the exact bytes, and CFData type.
		data := get(keyValueData)
		if rt.typeID(data) != rt.dataTypeID() || !bytes.Equal(cfBytes(rt, data), pw) {
			t.Fatal("data value")
		}
		po.releaseAll()
		o.releaseAll()
		if len(o.refs) != 0 {
			t.Fatal("not released")
		}
	}
}

func TestBuildDictionaryEdgeCases(t *testing.T) {
	rt := runtimeForTest(t)
	o := &owned{rt: rt}
	defer o.releaseAll()
	// Empty data and an empty string are valid values.
	d, err := rt.buildDict(o, []secAttr{{keyValueData, newSecData(nil)}, {keyServer, ""}, {keyReturnData, false}})
	if err != nil {
		t.Fatal(err)
	}
	k, _ := rt.constant(keyValueData)
	if data := rt.dictValue(d, k); data == 0 || rt.dataLen(data) != 0 {
		t.Fatal("empty data")
	}
	// A large value.
	big := bytes.Repeat([]byte{0xAB}, 1<<20)
	d2, err := rt.buildDict(o, []secAttr{{keyValueData, newSecData(big)}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(cfBytes(rt, rt.dictValue(d2, k)), big) {
		t.Fatal("large data")
	}
	// An empty dictionary.
	if d3, err := rt.buildDict(o, nil); err != nil || rt.dictCount(d3) != 0 {
		t.Fatalf("empty dict %v", err)
	}
	// Errors: unknown key, unsupported value type.
	if _, err := rt.buildDict(o, []secAttr{{"kSecNope", "x"}}); err == nil || !strings.Contains(err.Error(), "kSecNope") {
		t.Fatal(err)
	}
	if _, err := rt.buildDict(o, []secAttr{{keyServer, 42}}); err == nil {
		t.Fatal("unsupported type")
	}
}
