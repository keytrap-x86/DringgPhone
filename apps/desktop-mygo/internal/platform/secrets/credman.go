package secrets

import (
	"errors"
	"fmt"
	"syscall"
)

// Windows Credential Manager backend, logic only (the advapi32 binding is credman_windows.go; this file builds
// everywhere so it is tested through a fake).
//
// Item layout, identical to gpui-pre-windows 0.3.12 (the old app):
//
//	type        CRED_TYPE_GENERIC (1)
//	TargetName  "zed:url=" + "<app_id>.sip/<uuid>"      (the lookup key)
//	UserName    "<uuid>"
//	blob        the raw UTF-8 password bytes (not NUL terminated)
//	persist     CRED_PERSIST_LOCAL_MACHINE (2)
//	flags       0
//
// write -> CredWriteW (creates or overwrites the target), read -> CredReadW (+CredFree), delete -> CredDeleteW.

const (
	credTypeGeneric         = 1    // CRED_TYPE_GENERIC
	credPersistLocalMachine = 2    // CRED_PERSIST_LOCAL_MACHINE
	credMaxBlobSize         = 2560 // CRED_MAX_CREDENTIAL_BLOB_SIZE (5*512)

	win32AccessDenied       = 5
	win32NotFound           = 1168 // ERROR_NOT_FOUND
	win32NoSuchLogonSession = 1312 // ERROR_NO_SUCH_LOGON_SESSION
	win32InvalidParameter   = 87
)

// credWrite is what CredWriteW receives. The blob (the password) is held behind a pointer and every rendering of the
// struct is redacted (promoted from redacted).
type credWrite struct {
	redacted
	Target  string
	User    string
	blob    *secretBytes
	Type    uint32
	Persist uint32
	Flags   uint32
}

// newCredWrite builds a write of blob WITHOUT copying it: the caller keeps ownership of the bytes.
func newCredWrite(target, user string, blob []byte, typ, persist, flags uint32) credWrite {
	return credWrite{Target: target, User: user, blob: newSecretBytes(blob), Type: typ, Persist: persist, Flags: flags}
}

// Blob returns the password bytes (not a copy).
func (c credWrite) Blob() []byte { return c.blob.bytes() }

// credAPI is the part of advapi32 the backend uses. Errors are syscall.Errno values of the Win32 error.
type credAPI interface {
	// Read returns ERROR_NOT_FOUND (syscall.Errno 1168) for a missing target.
	Read(target string) (user string, blob []byte, err error)
	Write(c credWrite) error
	// Delete returns ERROR_NOT_FOUND for a missing target.
	Delete(target string) error
}

// CredManBackend is the Backend of the Windows Credential Manager.
type CredManBackend struct {
	redacted // whatever api holds (a fake in tests) is never reflected
	api      credAPI
}

func newCredManBackend(api credAPI) *CredManBackend { return &CredManBackend{api: api} }

// credTarget is the target name the old app uses for an item URL (`windows_credentials_target_name`).
func credTarget(url string) string { return "zed:url=" + url }

// Get implements Backend.
func (c *CredManBackend) Get(url, _ string) ([]byte, bool, error) {
	_, blob, err := c.api.Read(credTarget(url))
	if err != nil {
		if win32Code(err) == win32NotFound {
			return nil, false, nil
		}
		return nil, false, credError("Failed to read credentials from Windows Credential Manager", err)
	}
	if blob == nil {
		blob = []byte{}
	}
	return blob, true, nil
}

// Set implements Backend. The size check mirrors the old app: CredWriteW would reject a larger blob with the opaque
// RPC error 0x800706F7.
func (c *CredManBackend) Set(url, username string, value []byte) error {
	if len(value) > credMaxBlobSize {
		return newBackendError(KindTooLarge, fmt.Sprintf(
			"credential for %s is %d bytes, which exceeds the Windows Credential Manager limit of %d bytes",
			url, len(value), credMaxBlobSize))
	}
	err := c.api.Write(newCredWrite(credTarget(url), username, value, credTypeGeneric, credPersistLocalMachine, 0))
	if err != nil {
		return credError("Failed to write credentials to Windows Credential Manager", err)
	}
	return nil
}

// Delete implements Backend. ERROR_NOT_FOUND is success (the old app reported it as an error).
func (c *CredManBackend) Delete(url, _ string) error {
	if err := c.api.Delete(credTarget(url)); err != nil {
		if win32Code(err) == win32NotFound {
			return nil
		}
		return credError("Failed to delete credentials from Windows Credential Manager", err)
	}
	return nil
}

func win32Code(err error) int64 {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return int64(errno)
	}
	return -1
}

func credError(prefix string, err error) *BackendError {
	// A refusal made by the binding itself (the test guard) already is a BackendError: keep it as it is.
	var be *BackendError
	if errors.As(err, &be) {
		return be
	}
	code := win32Code(err)
	kind := KindFailed
	switch code {
	case win32AccessDenied:
		kind = KindDenied
	case win32NoSuchLogonSession:
		kind = KindUnavailable
	}
	if code < 0 {
		return newBackendError(kind, prefix)
	}
	// The Errno text on Windows is the system message; elsewhere it is "errno N". Neither contains the secret.
	return newCodedError(kind, code, fmt.Sprintf("%s: %s", prefix, syscall.Errno(code).Error()))
}
