//go:build windows

package engine

import (
	"syscall"
	"time"
	"unsafe"

	"dringgphone/desktop/internal/dgcore"
)

// configureTrust applies the Windows ROOT store to cfg (see trust.go). COMPILE-CHECKED from other systems,
// NOT executed.
func configureTrust(cfg dgcore.Config) dgcore.Config {
	return configureWith(cfg, func() [][]byte { return filterRoots(nativeRoots(), time.Now()) })
}

// nativeRoots reads the DER certificates of the current user's "ROOT" store (the merged view of the user and
// machine trusted roots), as rustls-native-certs does: CertOpenSystemStore / CertEnumCertificatesInStore, only
// X509 ASN.1 encoded entries; the time-validity and server-auth filter of that crate is filterRoots. Any failure yields no certificates (the caller then keeps the system trust).
// It uses package syscall (no golang.org/x/sys dependency, which go.mod lists only as indirect).
func nativeRoots() [][]byte {
	name, err := syscall.UTF16PtrFromString("ROOT")
	if err != nil {
		return nil
	}
	store, err := syscall.CertOpenSystemStore(0, name)
	if err != nil {
		return nil
	}
	defer syscall.CertCloseStore(store, 0)
	var out [][]byte
	var prev *syscall.CertContext
	for {
		ctx, err := syscall.CertEnumCertificatesInStore(store, prev)
		if err != nil || ctx == nil {
			break // end of the store (the last call freed prev)
		}
		prev = ctx
		if ctx.EncodingType&syscall.X509_ASN_ENCODING == 0 || ctx.EncodedCert == nil || ctx.Length == 0 {
			continue
		}
		der := make([]byte, ctx.Length)
		copy(der, unsafe.Slice(ctx.EncodedCert, ctx.Length))
		out = append(out, der)
		if len(out) > maxRootCerts {
			break // the caller refuses more than maxRootCerts; the context in prev is freed by CloseStore
		}
	}
	return out
}
