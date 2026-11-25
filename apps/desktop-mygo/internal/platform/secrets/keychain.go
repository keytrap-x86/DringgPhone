package secrets

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"

	"dringgphone/desktop/internal/core/domain"
)

// macOS Keychain backend, logic only (the framework binding is keychain_darwin.go; this file builds everywhere so it
// is tested through a fake Security.framework).
//
// Item layout, identical to gpui-pre-apple 0.3.12 keychain.rs (the old app):
//
//	class  kSecClassInternetPassword
//	server kSecAttrServer  = "<app_id>.sip/<uuid>"            (the lookup key)
//	acct   kSecAttrAccount = "<uuid>"
//	data   kSecValueData   = the raw UTF-8 password bytes
//
// Operations, as the old code does them:
//
//	write  SecItemUpdate(query{class,server}, changes{account,data}); on errSecItemNotFound
//	       SecItemAdd({class,server,account,data}). (Added here: an errSecDuplicateItem from a concurrent add is
//	       answered by one more update; the old code would fail.)
//	read   SecItemCopyMatching({class,server,returnData,limit one}) -> CFData. (The old code also set
//	       kSecReturnAttributes and read kSecValueData out of the result dictionary; asking for the data alone returns
//	       the same bytes and needs no dictionary parsing. kSecMatchLimitOne is the default, made explicit.)
//	delete SecItemDelete({class,server}); errSecItemNotFound is success (the old code reported it as an error; the
//	       app contract says deleting a missing item is success).

// OSStatus codes (Security/SecBase.h).
const (
	errSecSuccess               = 0
	errSecUserCanceled          = -128
	errSecParam                 = -50
	errSecNotAvailable          = -25291
	errSecNoSuchKeychain        = -25294
	errSecNoDefaultKeychain     = -25307
	errSecAuthFailed            = -25293
	errSecDuplicateItem         = -25299
	errSecItemNotFound          = -25300
	errSecInteractionNotAllowed = -25308
	errSecMissingEntitlement    = -34018
	errSecDecode                = -26275
	statusFrameworkUnavailable  = -2147483648 // not an OSStatus: Security.framework could not be loaded
	statusRealStoreDisabled     = -2147483647 // not an OSStatus: the real binding refused to run under go test
)

// Names of the framework constants used as keys or values.
const (
	keyClass          = "kSecClass"
	keyServer         = "kSecAttrServer"
	keyAccount        = "kSecAttrAccount"
	keyValueData      = "kSecValueData"
	keyReturnData     = "kSecReturnData"
	keyMatchLimit     = "kSecMatchLimit"
	classInternetPass = "kSecClassInternetPassword"
	matchLimitOne     = "kSecMatchLimitOne"
)

// secConst is the name of a framework constant used as a dictionary VALUE (the real binding resolves it).
type secConst string

// secData is a binary value (CFData). It holds its bytes behind a pointer and redacts under every verb (promoted from
// redacted): dictionaries are recorded by tests and may be printed.
type secData struct {
	redacted
	h *secretBytes
}

// newSecData wraps b WITHOUT copying: the caller keeps ownership of the bytes (and wipes them).
func newSecData(b []byte) secData { return secData{h: newSecretBytes(b)} }

func (d secData) bytes() []byte { return d.h.bytes() }

// secAttr is one dictionary entry: Key is the NAME of a framework constant (kSecClass, ...); Val is a secConst, a
// string (CFString), a secData (CFData) or a bool (kCFBooleanTrue/False). When Val is a secData every rendering of
// the entry is redacted.
type secAttr struct {
	Key string
	Val any
}

func (a secAttr) carriesData() bool { _, ok := a.Val.(secData); return ok }

func (a secAttr) text() string {
	if a.carriesData() {
		return "secAttr{" + a.Key + ": " + domain.RedactedText + "}"
	}
	return fmt.Sprintf("secAttr{%s: %v}", a.Key, a.Val)
}

// Format redacts the value of a data entry.
func (a secAttr) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, a.text()) }

// String redacts the value of a data entry.
func (a secAttr) String() string { return a.text() }

// GoString redacts the value of a data entry.
func (a secAttr) GoString() string { return a.text() }

// LogValue redacts the value of a data entry.
func (a secAttr) LogValue() slog.Value { return slog.StringValue(a.text()) }

// MarshalText redacts the value of a data entry.
func (a secAttr) MarshalText() ([]byte, error) { return []byte(a.text()), nil }

// MarshalJSON redacts the value of a data entry.
func (a secAttr) MarshalJSON() ([]byte, error) { return json.Marshal(a.text()) }

// secItems is the part of Security.framework the backend uses. Statuses are OSStatus values.
type secItems interface {
	Add(attrs []secAttr) int32
	Update(query, changes []secAttr) int32
	CopyData(query []secAttr) (data []byte, status int32)
	Delete(query []secAttr) int32
}

// statusDetailer is optionally implemented by a secItems that knows WHY it returned statusFrameworkUnavailable or
// statusRealStoreDisabled (which library or symbol could not be loaded). The detail never contains a secret.
type statusDetailer interface {
	statusDetail(status int32) string
}

func (k *KeychainBackend) detail(status int32) string {
	if d, ok := k.api.(statusDetailer); ok {
		return d.statusDetail(status)
	}
	return ""
}

// KeychainBackend is the Backend of the macOS login Keychain. Blocking: the Keychain may show a password or access
// prompt and a call returns only after the user answered; call it off the UI goroutine (Store does).
type KeychainBackend struct {
	redacted // whatever api holds (a fake in tests) is never reflected
	api      secItems
}

// newKeychainBackend wires the backend to api (the real framework or a fake).
func newKeychainBackend(api secItems) *KeychainBackend { return &KeychainBackend{api: api} }

func serverQuery(url string) []secAttr {
	return []secAttr{{keyClass, secConst(classInternetPass)}, {keyServer, url}}
}

// Get implements Backend.
func (k *KeychainBackend) Get(url, _ string) ([]byte, bool, error) {
	data, status := k.api.CopyData([]secAttr{
		{keyClass, secConst(classInternetPass)},
		{keyServer, url},
		{keyReturnData, true},
		{keyMatchLimit, secConst(matchLimitOne)},
	})
	switch status {
	case errSecSuccess:
		if data == nil {
			data = []byte{}
		}
		return data, true, nil
	case errSecItemNotFound:
		return nil, false, nil
	}
	return nil, false, keychainError("Read", status, k.detail(status))
}

// Set implements Backend.
func (k *KeychainBackend) Set(url, username string, value []byte) error {
	changes := []secAttr{{keyAccount, username}, {keyValueData, newSecData(value)}}
	status := k.api.Update(serverQuery(url), changes)
	op := "Update"
	if status == errSecItemNotFound {
		op = "Create"
		add := append(serverQuery(url), changes...)
		status = k.api.Add(add)
		if status == errSecDuplicateItem {
			// Added by another thread or process since the update.
			op = "Update"
			status = k.api.Update(serverQuery(url), changes)
		}
	}
	if status == errSecSuccess {
		return nil
	}
	return keychainError(op, status, k.detail(status))
}

// Delete implements Backend.
func (k *KeychainBackend) Delete(url, _ string) error {
	switch status := k.api.Delete(serverQuery(url)); status {
	case errSecSuccess, errSecItemNotFound:
		return nil
	default:
		return keychainError("Delete", status, k.detail(status))
	}
}

var statusNames = map[int32]string{
	errSecUserCanceled:          "errSecUserCanceled",
	errSecParam:                 "errSecParam",
	errSecNotAvailable:          "errSecNotAvailable",
	errSecNoSuchKeychain:        "errSecNoSuchKeychain",
	errSecNoDefaultKeychain:     "errSecNoDefaultKeychain",
	errSecAuthFailed:            "errSecAuthFailed",
	errSecDuplicateItem:         "errSecDuplicateItem",
	errSecItemNotFound:          "errSecItemNotFound",
	errSecInteractionNotAllowed: "errSecInteractionNotAllowed",
	errSecMissingEntitlement:    "errSecMissingEntitlement",
	errSecDecode:                "errSecDecode",
}

// keychainError maps an OSStatus to a BackendError. The text of the old app is "keychain {operation:?} failed with
// OSStatus {status}" and "Keychain access was cancelled." for a user cancel; the symbolic name is appended.
//
// detail, when not empty, says why the framework could not be loaded (library or symbol name).
func keychainError(operation string, status int32, detail string) *BackendError {
	switch status {
	case statusFrameworkUnavailable:
		msg := "the macOS Keychain (Security.framework) could not be loaded"
		if detail != "" {
			msg += ": " + detail
		}
		return newBackendError(KindUnavailable, msg)
	case statusRealStoreDisabled:
		return newBackendError(KindUnavailable, realStoreDisabledMessage)
	case errSecUserCanceled:
		return newCodedError(KindCanceled, int64(status), "Keychain access was cancelled.")
	}
	kind := KindFailed
	switch status {
	case errSecAuthFailed, errSecInteractionNotAllowed, errSecMissingEntitlement:
		kind = KindDenied
	case errSecNotAvailable, errSecNoSuchKeychain, errSecNoDefaultKeychain:
		kind = KindUnavailable
	}
	msg := fmt.Sprintf("keychain %s failed with OSStatus %d", operation, status)
	if n, ok := statusNames[status]; ok {
		msg += " (" + n + ")"
	}
	return newCodedError(kind, int64(status), msg)
}
