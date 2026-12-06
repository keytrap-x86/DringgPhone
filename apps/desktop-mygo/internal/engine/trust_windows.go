//go:build windows

package engine

import (
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"dringgphone/desktop/internal/dgcore"
)

// configureTrust applies the Windows ROOT store to cfg (see trust.go). COMPILE-CHECKED from other systems
// (GOOS=windows), NOT executed: this file has never run against a real certificate store.
func configureTrust(cfg dgcore.Config) dgcore.Config {
	return configureWith(cfg, func() [][]byte { return filterRoots(nativeRootEntries(), time.Now()) })
}

// crypt32 and kernel32 are in package sysdll's list of system DLLs, so package syscall loads them from the
// system directory only (no search-path hijacking). No golang.org/x/sys dependency (go.mod lists it only as
// indirect).
var (
	crypt32                     = syscall.NewLazyDLL("crypt32.dll")
	procCertGetEnhancedKeyUsage = crypt32.NewProc("CertGetEnhancedKeyUsage")
	kernel32                    = syscall.NewLazyDLL("kernel32.dll")
	procSetLastError            = kernel32.NewProc("SetLastError")
)

// ctlUsage is CTL_USAGE / CERT_ENHKEY_USAGE: a count and a pointer to an array of pointers to ASCII OIDs.
type ctlUsage struct {
	Count uint32
	OIDs  **byte
}

// maxUsageBytes bounds the buffer CertGetEnhancedKeyUsage asks for (a real EKU list is a few hundred bytes).
const maxUsageBytes = 64 * 1024

// enhancedKeyUsage is schannel's CertContext::valid_uses over CAPI: CertGetEnhancedKeyUsage(ctx, 0, ...)
// with the two-call size pattern, flags 0 (extension AND store-entry property). The thread is locked and the
// last error cleared before the second call, so that the last error read after it is the call's own and not a
// stale value (schannel notes that sketchiness; here it is removed). COMPILE-CHECKED, NOT executed.
func enhancedKeyUsage(ctx *syscall.CertContext) enhancedUsage {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var size uint32
	r, _, _ := procCertGetEnhancedKeyUsage.Call(uintptr(unsafe.Pointer(ctx)), 0, 0, uintptr(unsafe.Pointer(&size)))
	if r == 0 || size > maxUsageBytes {
		return enhancedUsage{Failed: true}
	}
	if size < uint32(unsafe.Sizeof(ctlUsage{})) {
		size = uint32(unsafe.Sizeof(ctlUsage{})) // a zero-length answer still has its header
	}
	buf := make([]uintptr, (size+7)/8) // pointer-aligned storage for the CTL_USAGE header and strings
	bsize := uint32(len(buf) * 8)
	procSetLastError.Call(0)
	r, _, errno := procCertGetEnhancedKeyUsage.Call(uintptr(unsafe.Pointer(ctx)), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bsize)))
	if r == 0 {
		return enhancedUsage{Failed: true}
	}
	u := (*ctlUsage)(unsafe.Pointer(&buf[0]))
	var oids []string
	if u.Count > 0 && u.OIDs != nil && u.Count <= 1024 {
		for _, p := range unsafe.Slice(u.OIDs, u.Count) {
			oids = append(oids, cString(p))
		}
	}
	runtime.KeepAlive(buf)
	runtime.KeepAlive(&bsize)
	var last uint32
	if e, ok := errno.(syscall.Errno); ok {
		last = uint32(e)
	}
	return classifyUsage(oids, last)
}

// cString reads a NUL-terminated ASCII string (an OID, a few dozen bytes); capped at 256 bytes.
func cString(p *byte) string {
	if p == nil {
		return ""
	}
	var b []byte
	for i := 0; i < 256; i++ {
		c := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
		if c == 0 {
			break
		}
		b = append(b, c)
	}
	return string(b)
}

// nativeRootEntries reads the "ROOT" store of the current user (the merged view of the user and machine
// trusted roots), as rustls-native-certs does: CertOpenSystemStore / CertEnumCertificatesInStore, only X509
// ASN.1 encoded entries, each with its CAPI enhanced key usage ([enhancedKeyUsage]); the time-validity and
// server-auth decision of that crate is filterRoots. Any failure to open the store yields no entries (the
// caller then keeps the system trust). The enumeration stops after maxRootCerts+1 entries (the caller
// refuses more than maxRootCerts); the context held at that moment is freed explicitly.
func nativeRootEntries() []rootEntry {
	name, err := syscall.UTF16PtrFromString("ROOT")
	if err != nil {
		return nil
	}
	store, err := syscall.CertOpenSystemStore(0, name)
	if err != nil {
		return nil
	}
	defer syscall.CertCloseStore(store, 0)
	var out []rootEntry
	var prev *syscall.CertContext
	for {
		ctx, err := syscall.CertEnumCertificatesInStore(store, prev) // frees prev
		if err != nil || ctx == nil {
			break // end of the store (the last call freed prev)
		}
		prev = ctx
		if ctx.EncodingType&syscall.X509_ASN_ENCODING == 0 || ctx.EncodedCert == nil || ctx.Length == 0 {
			continue
		}
		der := make([]byte, ctx.Length)
		copy(der, unsafe.Slice(ctx.EncodedCert, ctx.Length))
		out = append(out, rootEntry{DER: der, Usage: enhancedKeyUsage(ctx)})
		if len(out) > maxRootCerts {
			_ = syscall.CertFreeCertificateContext(prev) // stopping early: the enumeration no longer frees it
			break
		}
	}
	return out
}
