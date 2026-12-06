package engine

// The Windows trust bundle (port of windows_trust.rs). The C core accepts PEM anchors but has no Windows
// system trust store (dg_tls_trust SYSTEM is unimplemented there: dg_engine_create with TLS fails), so the
// app reads the Windows ROOT store itself, writes the certificates plus the optional extra CA file as one PEM
// bundle next to the database and switches the engine to FILE_ONLY trust on that bundle.
//
// This file is portable and unit-tested on every OS; only reading the store ([nativeRootEntries]) is
// Windows-only (trust_windows.go, compile-checked from other systems, NOT executed). On other systems
// configureTrust changes nothing: the core's SYSTEM trust (Keychain, /etc/ssl) is used.

import (
	"bytes"
	"crypto/x509"
	"encoding/base64"
	"os"
	"path/filepath"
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
	if err := writeBundle(dir, dest, bundle.Bytes()); err != nil {
		return cfg
	}
	cfg.TLSCAFile = dest
	cfg.TLSTrustMode = dgcore.TLSTrustFileOnly
	return cfg
}

func writeBundle(dir, dest string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, trustTempPrefix+"*"+trustTempSuffix)
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dest); err != nil { // replaces dest atomically (MoveFileEx REPLACE_EXISTING on Windows)
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// serverAuthOID is id-kp-serverAuth (rustls-native-certs: PKIX_SERVER_AUTH).
const serverAuthOID = "1.3.6.1.5.5.7.3.1"

// cryptENotFound is CRYPT_E_NOT_FOUND (0x80092004), the last-error value with which CertGetEnhancedKeyUsage
// reports "this certificate carries no usage restriction at all".
const cryptENotFound = 0x80092004

// enhancedUsage is the answer of CAPI's CertGetEnhancedKeyUsage (flags 0) for one certificate context: the
// union of the certificate's own EKU extension AND the EKU property that an administrator can set on the store
// entry (certmgr: "Enable only the following purposes") to disable a root for server authentication without
// touching the certificate. It is plain data so that the decision below is testable on every OS; only the
// Windows wrapper (trust_windows.go) produces it from a real store.
type enhancedUsage struct {
	// AllUses: the call succeeded with a zero-length result and last error CRYPT_E_NOT_FOUND: no restriction,
	// every use is allowed (schannel ValidUses::All).
	AllUses bool
	// OIDs is the list of allowed usages (schannel ValidUses::Oids). Empty with AllUses false means the usage
	// list is empty: NO use is allowed.
	OIDs []string
	// Failed: the query itself failed (a call returned FALSE, or a zero-count answer came with a last error
	// other than CRYPT_E_NOT_FOUND / success). The Rust crate unwraps that error and panics; this port excludes
	// the certificate (never trust more than Rust would).
	Failed bool
}

// classifyUsage is the interpretation of the second CertGetEnhancedKeyUsage call, exactly schannel's
// CertContext::valid_uses: count is cUsageIdentifier, oids the identifiers, lastError the thread's last error
// right after the call. With count == 0: CRYPT_E_NOT_FOUND = all uses, success (0) = empty list (none
// allowed), anything else = failure. With count > 0 the last error is not consulted.
func classifyUsage(oids []string, lastError uint32) enhancedUsage {
	if len(oids) == 0 {
		switch lastError {
		case cryptENotFound:
			return enhancedUsage{AllUses: true}
		case 0:
			return enhancedUsage{}
		}
		return enhancedUsage{Failed: true}
	}
	return enhancedUsage{OIDs: oids}
}

// serverAuthAllowed is rustls-native-certs' usable_for_rustls: all uses allowed, or serverAuth in the list.
// An empty list allows nothing; a failed query allows nothing.
func serverAuthAllowed(u enhancedUsage) bool {
	if u.Failed {
		return false
	}
	if u.AllUses {
		return true
	}
	for _, o := range u.OIDs {
		if o == serverAuthOID {
			return true
		}
	}
	return false
}

// rootEntry is one entry of the ROOT store as the Windows reader returns it.
type rootEntry struct {
	DER   []byte
	Usage enhancedUsage
}

// filterRoots keeps what rustls-native-certs keeps on Windows (windows.rs): entries whose CAPI enhanced key
// usage allows server authentication ([serverAuthAllowed]: honours the store-entry EKU property, not only the
// certificate's extension) and that are time-valid at now (CertVerifyTimeValidity: NotBefore <= now <=
// NotAfter, both inclusive; here read from the DER). A certificate that Go's parser rejects is skipped (fewer
// roots than Rust, never more). Pure: testable on every OS.
func filterRoots(entries []rootEntry, now time.Time) [][]byte {
	var out [][]byte
	for _, e := range entries {
		if !serverAuthAllowed(e.Usage) {
			continue
		}
		c, err := x509.ParseCertificate(e.DER)
		if err != nil || now.Before(c.NotBefore) || now.After(c.NotAfter) {
			continue
		}
		out = append(out, e.DER)
	}
	return out
}
