// MyGo uses separate production and development ids (MyGoProductionAppID and MyGoDevAppID).
// Plain builds and tests resolve to a development identity (see identity_resolve.go and ReleaseBuild).
//
// DEVIATION FROM RUST (deliberate, protects user data). The Rust AppIdentity (`app_identity.rs`) maps ids that end in
// '.' or that consist only of dots to folder names ending in '.', for example `org.dringg.phone.desktop.dev.` ->
// `DringgPhoneDesktop.dev.` and `.` -> `DringgPhoneDesktop..`. Windows strips trailing dots and spaces from path
// components, so such a folder IS another folder there (`...dev.` is the dev folder). This Go port is STRICTER:
//   - an id that is empty or only dots after sanitising is the unbundled identity (never production);
//   - trailing dots of any other id are replaced by '_' (not trimmed: trimming would make `org.dringg.phone.desktop.`
//     collapse onto the production id and `...dev.` onto the dev id), so no derived name, folder, credential service
//     or preference key ends with '.' or a space and no distinct id can alias another folder;
//   - the zero value AppIdentity{} is the unbundled identity, exactly like NewAppIdentity("");
//   - Windows reserved device names (CON, NUL, COM1, ...) can never be a folder component, because every folder name
//     starts with the fixed prefix `DringgPhoneDesktop`, so an id suffix of `CON` gives `DringgPhoneDesktop.CON`.
// Known, accepted limitation inherited from the Rust mapping: an id that starts with `org.dringg.phone.desktop.` maps to
// the folder of its bare suffix, so `org.dringg.phone.desktop.X` and the id `X` share `DringgPhoneDesktop.X`. Ids come
// from build configuration, never from user input.
// Ids that differ only by letter case give folders that are the same on a case-insensitive file system (Windows,
// default macOS); ids are not case-folded, so choose ids that differ by more than case.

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
// Immutable value, comparable, safe for concurrent use. Build it with NewAppIdentity. The zero value is the unbundled
// identity (the same as NewAppIdentity of an absent id): every accessor treats an empty stored id as UnbundledAppID, so
// the zero value can never reach production data. The unbundled identity is always stored as the empty id, so
// == between two identities of the same id holds.
type AppIdentity struct {
	appID string
}

// NewAppIdentity: an absent or blank id becomes UnbundledAppID; anything else is trimmed and sanitised to ASCII
// letters, digits, '.', '-' and '_' (at most 120 characters), so it is safe as a path component, a credential
// service and a key.
//
// An id that is only dots after sanitising becomes UnbundledAppID, and trailing dots of other ids become '_' (see the
// deviation note at the top of this file).
func NewAppIdentity(appID domain.Option[string]) AppIdentity {
	raw := strings.TrimSpace(appID.UnwrapOr(""))
	if raw == "" {
		return AppIdentity{}
	}
	id := sanitizedAppID(raw)
	if strings.Trim(id, ".") == "" || id == UnbundledAppID {
		return AppIdentity{}
	}
	// Windows drops trailing dots (spaces cannot occur: they were replaced by '_'): replace them so the name cannot
	// alias the same name without the dots.
	trimmed := strings.TrimRight(id, ".")
	id = trimmed + strings.Repeat("_", len(id)-len(trimmed))
	return AppIdentity{appID: id}
}

// id is the effective application id: the unbundled id for the zero value.
func (a AppIdentity) id() string {
	if a.appID == "" {
		return UnbundledAppID
	}
	return a.appID
}

// ProductionIdentity is the identity of the production app.
func ProductionIdentity() AppIdentity { return NewAppIdentity(domain.Some(ProductionAppID)) }

// DefaultAppIdentity is the PRODUCTION identity (Rust `Default`). Only the release wiring may use it; everything else
// uses ResolveIdentity, ResolveIdentityFromEnvironment or DevAppIdentity.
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

// AppID is the sanitised application id (UnbundledAppID for the zero value).
func (a AppIdentity) AppID() string { return a.id() }

// IsProduction reports whether this is a known production identity. The legacy
// Rust and MyGo applications have distinct data and credential namespaces.
func (a AppIdentity) IsProduction() bool {
	return a.id() == ProductionAppID || a.id() == MyGoProductionAppID
}

// DataFolderName is `DringgPhoneDesktop` for the legacy Rust production id,
// otherwise `DringgPhoneDesktop.<suffix>` (MyGo always retains its full id).
func (a AppIdentity) DataFolderName() string {
	if a.id() == ProductionAppID {
		return "DringgPhoneDesktop"
	}
	id := a.id()
	if suffix, ok := strings.CutPrefix(id, ProductionAppID+"."); ok && suffix != "" {
		return "DringgPhoneDesktop." + suffix
	}
	return "DringgPhoneDesktop." + id
}

// CredentialService is the service name for the OS credential store.
func (a AppIdentity) CredentialService() string { return a.id() + ".sip" }

// LogSubsystem is the log subsystem name (the app id).
func (a AppIdentity) LogSubsystem() string { return a.id() }

// PrefKey is the namespaced preference key.
func (a AppIdentity) PrefKey(name string) string { return a.id() + ".pref." + name }

// DataDirectory is `<base>/<data folder>`.
func (a AppIdentity) DataDirectory(base string) string {
	return filepath.Join(base, a.DataFolderName())
}

// DatabasePath is `<base>/<data folder>/dringg.sqlite`: the core database sits in the identity's own folder.
func (a AppIdentity) DatabasePath(base string) string {
	return filepath.Join(a.DataDirectory(base), DatabaseFileName)
}
