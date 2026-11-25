//go:build windows

package secrets

import (
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// advapi32 binding of credAPI. COMPILE-CHECKED ONLY: never run against a real Credential Manager.

var (
	advapi32       = windows.NewLazySystemDLL("advapi32.dll")
	procCredRead   = advapi32.NewProc("CredReadW")
	procCredWrite  = advapi32.NewProc("CredWriteW")
	procCredDelete = advapi32.NewProc("CredDeleteW")
	procCredFree   = advapi32.NewProc("CredFree")
)

// credential is CREDENTIALW (wincred.h).
type credential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

type winCreds struct{}

func newSystemCredMan() Backend { return newCredManBackend(winCreds{}) }

func (winCreds) Read(target string) (string, []byte, error) {
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return "", nil, syscall.Errno(win32InvalidParameter)
	}
	var cred *credential
	r, _, e := procCredRead.Call(uintptr(unsafe.Pointer(t)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&cred)))
	if r == 0 {
		return "", nil, errnoOr(e)
	}
	if cred == nil {
		return "", nil, syscall.Errno(win32NotFound)
	}
	// cred is valid until CredFree; both fields are optional in Credential Manager.
	defer procCredFree.Call(uintptr(unsafe.Pointer(cred)))
	user := ""
	if cred.UserName != nil {
		user = windows.UTF16PtrToString(cred.UserName)
	}
	var blob []byte
	if cred.CredentialBlob != nil && cred.CredentialBlobSize > 0 {
		blob = append([]byte(nil), unsafe.Slice(cred.CredentialBlob, cred.CredentialBlobSize)...)
	}
	return user, blob, nil
}

func (winCreds) Write(c credWrite) error {
	target, err := windows.UTF16PtrFromString(c.Target)
	if err != nil {
		return syscall.Errno(win32InvalidParameter)
	}
	user, err := windows.UTF16PtrFromString(c.User)
	if err != nil {
		return syscall.Errno(win32InvalidParameter)
	}
	cred := credential{
		Flags: c.Flags, Type: c.Type, TargetName: target, Persist: c.Persist, UserName: user,
		CredentialBlobSize: uint32(len(c.Blob)),
	}
	windows.GetSystemTimeAsFileTime(&cred.LastWritten)
	if len(c.Blob) > 0 {
		cred.CredentialBlob = &c.Blob[0]
	}
	r, _, e := procCredWrite.Call(uintptr(unsafe.Pointer(&cred)), 0)
	if r == 0 {
		return errnoOr(e)
	}
	return nil
}

func (winCreds) Delete(target string) error {
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return syscall.Errno(win32InvalidParameter)
	}
	r, _, e := procCredDelete.Call(uintptr(unsafe.Pointer(t)), credTypeGeneric, 0)
	if r == 0 {
		return errnoOr(e)
	}
	return nil
}

func errnoOr(e error) error {
	var errno syscall.Errno
	if errors.As(e, &errno) && errno != 0 {
		return errno
	}
	return syscall.Errno(win32InvalidParameter)
}
