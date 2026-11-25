package platform

import (
	"path/filepath"
	"strings"

	"dringgphone/desktop/internal/core/domain"
)

// Application ids and file names.
const (
	// ProductionAppID is the production id `org.dringg.phone.desktop`. It deliberately differs from the macOS Swift
	// app's `org.dringg.phone`, so a Windows/Linux build never shares names with the macOS app's data.
	ProductionAppID = "org.dringg.phone.desktop"
	// UnbundledAppID is used when no id is given (tests, bare executables): never the production data.
	UnbundledAppID = "org.dringg.phone.desktop.unbundled"
	// DatabaseFileName is the core database file inside the data folder.
	DatabaseFileName = "dringg.sqlite"
)

// AppIdentity holds everything that must differ between two copies of the app (the owner's production build and a
// development build), derived from ONE application id: the data folder, the credential-store service, the log
// subsystem and the preference keys. A dev build therefore can never read or write production data.
//
// Immutable value, comparable, safe for concurrent use. Build it with NewAppIdentity; the zero value has an empty id
// and is not meaningful.
type AppIdentity struct {
	appID string
}

// NewAppIdentity: an absent or blank id becomes UnbundledAppID; anything else is trimmed and sanitised to ASCII
// letters, digits, '.', '-' and '_' (at most 120 characters), so it is safe as a path component, a credential
// service and a key.
func NewAppIdentity(appID domain.Option[string]) AppIdentity {
	raw := strings.TrimSpace(appID.UnwrapOr(""))
	id := UnbundledAppID
	if raw != "" {
		id = sanitizedAppID(raw)
	}
	return AppIdentity{appID: id}
}

// ProductionIdentity is the identity of the production app.
func ProductionIdentity() AppIdentity { return NewAppIdentity(domain.Some(ProductionAppID)) }

// DefaultAppIdentity is the production identity (Rust `Default`).
func DefaultAppIdentity() AppIdentity { return ProductionIdentity() }

func sanitizedAppID(id string) string {
	var b strings.Builder
	n := 0
	for _, c := range id {
		if n == 120 {
			break
		}
		if c < 0x80 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_') {
			b.WriteRune(c)
		} else {
			b.WriteByte('_')
		}
		n++
	}
	return b.String()
}

// AppID is the sanitised application id.
func (a AppIdentity) AppID() string { return a.appID }

// IsProduction reports whether this is the production id.
func (a AppIdentity) IsProduction() bool { return a.appID == ProductionAppID }

// DataFolderName is `DringgPhoneDesktop` for production, otherwise `DringgPhoneDesktop.<suffix>`
// (`DringgPhoneDesktop.dev`).
func (a AppIdentity) DataFolderName() string {
	if a.IsProduction() {
		return "DringgPhoneDesktop"
	}
	if suffix, ok := strings.CutPrefix(a.appID, ProductionAppID+"."); ok && suffix != "" {
		return "DringgPhoneDesktop." + suffix
	}
	return "DringgPhoneDesktop." + a.appID
}

// CredentialService is the service name for the OS credential store.
func (a AppIdentity) CredentialService() string { return a.appID + ".sip" }

// LogSubsystem is the log subsystem name (the app id).
func (a AppIdentity) LogSubsystem() string { return a.appID }

// PrefKey is the namespaced preference key.
func (a AppIdentity) PrefKey(name string) string { return a.appID + ".pref." + name }

// DataDirectory is `<base>/<data folder>`.
func (a AppIdentity) DataDirectory(base string) string {
	return filepath.Join(base, a.DataFolderName())
}

// DatabasePath is `<base>/<data folder>/dringg.sqlite`: the core database sits in the identity's own folder.
func (a AppIdentity) DatabasePath(base string) string {
	return filepath.Join(a.DataDirectory(base), DatabaseFileName)
}
