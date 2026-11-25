package engine

// The Windows trust bundle (port of windows_trust.rs). The C core accepts PEM anchors but has no Windows
// system trust store (dg_tls_trust SYSTEM is unimplemented there: dg_engine_create with TLS fails), so the
// app reads the Windows ROOT store itself, writes the certificates plus the optional extra CA file as one PEM
// bundle next to the database and switches the engine to FILE_ONLY trust on that bundle.
//
// This file is portable and unit-tested on every OS; only reading the store ([nativeRoots]) is
// Windows-only (trust_windows.go, compile-checked from other systems, NOT executed). On other systems
// configureTrust changes nothing: the core's SYSTEM trust (Keychain, /etc/ssl) is used.

import (
	"bytes"
	"crypto/x509"
	"encoding/base64"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"unicode/utf8"

	"dringgphone/desktop/internal/dgcore"
)

const (
	maxRootCerts     = 4096
	maxRootCertBytes = 65536
	maxBundleBytes   = 4 * 1024 * 1024
	maxExtraCABytes  = 1024 * 1024
	trustBundleName  = "tls-windows-roots.pem"
	trustTempPrefix  = ".tls-windows-roots-"
	trustTempSuffix  = ".tmp"
	pemCertHeader    = "-----BEGIN CERTIFICATE-----\n"
	pemCertFooter    = "-----END CERTIFICATE-----\n"
	pemLineLength    = 64
)

// configureWith is the logic of `windows_trust::configure` with the root source injected: it returns cfg
// unchanged (system trust) when there is no database path (the bundle lives in the database's folder), when
// roots returns no certificate, more than 4096 certificates or one longer than 65536 bytes, when the PEM text
// exceeds 4 MiB, or when the extra CA file is unreadable, larger than 1 MiB or not UTF-8. On success the
// bundle `<db folder>/tls-windows-roots.pem` is written (temporary file created exclusively, synced, the old
// bundle removed, the temporary renamed) and cfg points the core at it with FILE_ONLY trust; on an I/O failure
// the temporary file is removed and cfg keeps the system trust.
func configureWith(cfg dgcore.Config, roots func() [][]byte) dgcore.Config {
	if cfg.DBPath == "" {
		return cfg
	}
	dir := filepath.Dir(cfg.DBPath)
	certs := roots()
	if len(certs) == 0 || len(certs) > maxRootCerts {
		return cfg
	}
	var bundle bytes.Buffer
	for _, der := range certs {
		if len(der) > maxRootCertBytes {
			return cfg
		}
		bundle.WriteString(pemCertHeader)
		enc := base64.StdEncoding.EncodeToString(der)
		for len(enc) > 0 {
			n := min(pemLineLength, len(enc))
			bundle.WriteString(enc[:n])
			bundle.WriteByte('\n')
			enc = enc[n:]
		}
		bundle.WriteString(pemCertFooter)
		if bundle.Len() > maxBundleBytes {
			return cfg
		}
	}
	if cfg.TLSCAFile != "" {
		extra, err := os.ReadFile(cfg.TLSCAFile)
		if err != nil || len(extra) > maxExtraCABytes || !utf8.Valid(extra) {
			return cfg
		}
		bundle.Write(extra)
		bundle.WriteByte('\n')
	}
	dest := filepath.Join(dir, trustBundleName)
	tmp := filepath.Join(dir, trustTempPrefix+strconv.Itoa(os.Getpid())+trustTempSuffix)
	if err := writeBundle(dir, tmp, dest, bundle.Bytes()); err != nil {
		_ = os.Remove(tmp)
		return cfg
	}
	cfg.TLSCAFile = dest
	cfg.TLSTrustMode = dgcore.TLSTrustFileOnly
	return cfg
}

func writeBundle(dir, tmp, dest string, data []byte) error {
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if _, err := os.Stat(dest); err == nil {
		if err := os.Remove(dest); err != nil {
			return err
		}
	}
	return os.Rename(tmp, dest)
}

// filterRoots keeps the certificates rustls-native-certs keeps on Windows: time-valid at now and usable for TLS
// server authentication (no Extended Key Usage extension, or one that lists serverAuth). The Rust loader asks
// CAPI (CertGetEnhancedKeyUsage), which also honours the "EKU property" an administrator can set on a store entry
// without touching the certificate; this port reads the certificate's own extension only (no such CAPI wrapper in
// package syscall), so it can differ for entries whose usage was restricted by property. A certificate that Go's
// parser rejects is skipped (fewer roots than Rust, never more). Pure: testable on every OS.
func filterRoots(ders [][]byte, now time.Time) [][]byte {
	var out [][]byte
	for _, der := range ders {
		c, err := x509.ParseCertificate(der)
		if err != nil || now.Before(c.NotBefore) || now.After(c.NotAfter) {
			continue
		}
		usable := len(c.ExtKeyUsage) == 0 && len(c.UnknownExtKeyUsage) == 0
		for _, u := range c.ExtKeyUsage {
			if u == x509.ExtKeyUsageServerAuth {
				usable = true
			}
		}
		if usable {
			out = append(out, der)
		}
	}
	return out
}
