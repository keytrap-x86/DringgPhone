// Package winreg is the pure model of the Windows registry content the app writes (all below HKEY_CURRENT_USER, never
// machine-wide) and the Registry abstraction the Windows logic of `autostart` and `urlhandler` runs against. Port of
// `registry_model.rs` and `win.rs` (the HKCU part). The real registry (registry_windows.go) is COMPILE-CHECKED ONLY;
// tests use Memory.
//
// Command lines follow the CommandLineToArgvW rules: every argument in double quotes, `\` before a `"` doubled, `"`
// escaped as `\"`.
package winreg

import (
	"strings"

	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/platform/desktopfile"
	"dringgphone/desktop/internal/platform/links"
)

// Key paths (below HKCU).
const (
	RunKey = `Software\Microsoft\Windows\CurrentVersion\Run`
	// StartupApprovedRunKey is where Task Manager's Startup apps stores the user's on/off (binary; first byte odd = disabled).
	StartupApprovedRunKey  = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	Classes                = `Software\Classes`
	RegisteredApplications = `Software\RegisteredApplications`
	URLAssociations        = `Software\Microsoft\Windows\Shell\Associations\UrlAssociations`
)

// Value is one REG_SZ value below HKCU; Name "" is the key's default value.
type Value struct {
	Key  string
	Name string
	Data string
}

// Registry is the HKCU registry as the app needs it. Implementations are safe for use from one goroutine at a time.
type Registry interface {
	ReadString(key, name string) (string, bool)
	ReadBinary(key, name string) ([]byte, bool)
	// WriteString creates the key when needed and writes a REG_SZ value.
	WriteString(key, name, data string) error
	// DeleteValue removes a value; a missing key or value is success.
	DeleteValue(key, name string) error
	// KeyExists reports whether the KEY exists (it may hold no value at all, or only subkeys): a class that uses only a key
	// default, DelegateExecute or subkeys is still somebody's class. For keys below `Software\Classes` the real
	// registry asks the merged view (HKCR), so a machine-wide class of another app counts too.
	KeyExists(key string) bool
}

// QuoteArg quotes one argument for CommandLineToArgvW.
func QuoteArg(arg string) string {
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for _, c := range arg {
		switch c {
		case '\\':
			backslashes++
		case '"':
			b.WriteString(strings.Repeat(`\`, backslashes*2+1))
			b.WriteByte('"')
			backslashes = 0
		default:
			b.WriteString(strings.Repeat(`\`, backslashes))
			b.WriteRune(c)
			backslashes = 0
		}
	}
	b.WriteString(strings.Repeat(`\`, backslashes*2))
	b.WriteByte('"')
	return b.String()
}

// CommandLine is `"<exe>" "<arg>" ...` (placeholders such as %1 are quoted like any argument).
func CommandLine(exe string, args ...string) string {
	parts := []string{QuoteArg(exe)}
	for _, a := range args {
		parts = append(parts, QuoteArg(a))
	}
	return strings.Join(parts, " ")
}

// RunValueName is the owned Windows Run/RegisteredApplications value name. The MyGo release keeps a distinct human
// name so its registrations cannot replace the existing desktop app's "Dringg Phone" values.
func RunValueName(id platform.AppIdentity) string {
	if strings.EqualFold(id.AppID(), platform.MyGoReleaseAppID) {
		return "Dringg Phone MyGo"
	}
	return desktopfile.DisplayName(id)
}

// AutostartValue is the Run value that starts the app in the tray at login.
func AutostartValue(id platform.AppIdentity, exe string) Value {
	return Value{RunKey, RunValueName(id), CommandLine(exe, desktopfile.StartInTrayFlag)}
}

// StartupApproved is Task Manager's flag for our Run value: known=false without data; enabled=false when the user turned
// it off there (first byte odd).
func StartupApproved(data []byte) (enabled, known bool) {
	if len(data) == 0 {
		return false, false
	}
	return data[0]&1 == 0, true
}

// ProgID is `<data folder>.CallLink`: `DringgPhoneDesktop.CallLink` for production,
// `DringgPhoneDesktop.org.dringg.phone.mygo.dev.CallLink` for the MyGo development identity.
func ProgID(id platform.AppIdentity) string { return id.DataFolderName() + ".CallLink" }

// CapabilitiesKey is `Software\<data folder>\Capabilities`.
func CapabilitiesKey(id platform.AppIdentity) string {
	return `Software\` + id.DataFolderName() + `\Capabilities`
}

// ProgIDCommandKey is `Software\Classes\<ProgID>\shell\open\command` (where ProgIDValues writes our open command).
func ProgIDCommandKey(id platform.AppIdentity) string {
	return Classes + `\` + ProgID(id) + `\shell\open\command`
}

// OpenCommand is the command a call link opens: `"<exe>" --open-link "%1"`.
//
// SECURITY DEVIATION (F9, differs from the Rust app, which registered `"<exe>" "%1"`): the shell substitutes %1 textually, so
// a link such as `sip:a" --some-flag x "` would become extra ARGUMENTS of the launch. Everything after `--open-link` is
// data: the app reads its command line only through links.ParseInvocation, which honours no flag in a link launch and keeps
// the first link only. Affected inventory rows: every registered open command (ProgID shell\open\command and the three
// `Software\Classes\<scheme>\shell\open\command`), the exact-value row of the URL-handler registry model, and the
// ownership comparison (earlier registrations are recognised by the owner marker, LegacyOpenCommand as a fallback).
func OpenCommand(exe string) string { return QuoteArg(exe) + " " + links.OpenLinkFlag + ` "%1"` }

// LegacyOpenCommand is the command the Rust app (and earlier builds of this one) registered: `"<exe>" "%1"`. Only used to
// recognise an old registration as ours.
func LegacyOpenCommand(exe string) string { return CommandLine(exe, "%1") }

// OwnerValueName is the marker value we write into every scheme class we create (`Software\Classes\<scheme>`): its data is
// the app id. A class carrying it is ours whatever executable path its command names (a self-install at another path).
const OwnerValueName = "X-Dringg-AppId"

// ProgIDValues are the values that list the app in Settings > Default apps (10 values): the ProgID class, the
// capabilities with the three URL associations, and the RegisteredApplications entry. All names are derived from the
// identity, so no identity can touch another's keys.
func ProgIDValues(id platform.AppIdentity, exe string) []Value {
	pid, name, cmd := ProgID(id), RunValueName(id), OpenCommand(exe)
	icon := QuoteArg(exe) + ",0"
	caps := CapabilitiesKey(id)
	out := []Value{
		{Classes + `\` + pid, "", "Dringg Phone call link"},
		{Classes + `\` + pid, "URL Protocol", ""},
		{Classes + `\` + pid + `\DefaultIcon`, "", icon},
		{Classes + `\` + pid + `\shell\open\command`, "", cmd},
		{caps, "ApplicationName", desktopfile.DisplayName(id)},
		{caps, "ApplicationDescription", "SIP softphone"},
	}
	for _, s := range links.AllSchemes {
		out = append(out, Value{caps + `\URLAssociations`, s.String(), pid})
	}
	return append(out, Value{RegisteredApplications, name, caps})
}

// SchemeKeyValues are the identity-INDEPENDENT scheme classes `Software\Classes\sip|sips|tel` (15 values: the 12 of Rust plus
// the owner marker per class) that Windows uses while the user has made no choice. They are shared by every build of every
// identity, so they are written only by the production identity and only when the class key does not exist or is already
// ours (see urlhandler, PLAT-062 deviation).
func SchemeKeyValues(id platform.AppIdentity, exe string) []Value {
	cmd := OpenCommand(exe)
	icon := QuoteArg(exe) + ",0"
	var out []Value
	for _, s := range links.AllSchemes {
		k := Classes + `\` + s.String()
		out = append(out,
			Value{k, "", "URL:" + strings.ToUpper(s.String()) + " link"},
			Value{k, "URL Protocol", ""},
			Value{k, OwnerValueName, id.AppID()},
			Value{k + `\DefaultIcon`, "", icon},
			Value{k + `\shell\open\command`, "", cmd},
		)
	}
	return out
}

// URLHandlerValues is everything Rust "Make Dringg Phone the handler" wrote, in order (25 values: 22 plus the three markers).
func URLHandlerValues(id platform.AppIdentity, exe string) []Value {
	return append(ProgIDValues(id, exe), SchemeKeyValues(id, exe)...)
}

// SchemeClassKey is `Software\Classes\<scheme>`.
func SchemeClassKey(s links.Scheme) string { return Classes + `\` + s.String() }

// UserChoiceKey is `...\UrlAssociations\<scheme>\UserChoice` (value ProgId): the user's choice in Default apps.
func UserChoiceKey(s links.Scheme) string { return URLAssociations + `\` + s.String() + `\UserChoice` }

// SchemeCommandKey is `Software\Classes\<scheme>\shell\open\command`.
func SchemeCommandKey(s links.Scheme) string {
	return Classes + `\` + s.String() + `\shell\open\command`
}

// SchemeOwner says who opens a scheme.
type SchemeOwner int

const (
	OwnerUs SchemeOwner = iota + 1
	OwnerOtherApp
	OwnerNobody
)

// Ours is what identifies our registrations.
type Ours struct {
	ProgID string
	AppID  string
	// Commands are the open commands that count as ours when a class has no marker (the current and the legacy form for the
	// executable now running).
	Commands []string
}

// OwnerOf: the user's choice wins; without one, the per-user class (PLAT-064). Absent values are "". A class is ours when it
// carries our marker (any executable path: a previous self-install) or, without a marker, names exactly one of our commands.
func OwnerOf(userChoice, classCommand, classMarker string, ours Ours) SchemeOwner {
	if userChoice != "" {
		if strings.EqualFold(userChoice, ours.ProgID) {
			return OwnerUs
		}
		return OwnerOtherApp
	}
	if classCommand == "" {
		return OwnerNobody
	}
	if classMarker != "" && strings.EqualFold(classMarker, ours.AppID) {
		return OwnerUs
	}
	if classMarker == "" {
		for _, c := range ours.Commands {
			if c == classCommand {
				return OwnerUs
			}
		}
	}
	return OwnerOtherApp
}
