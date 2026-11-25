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

// RunValueName is the Run value name: "Dringg Phone", or "Dringg Phone (<id>)" for non-production ids.
func RunValueName(id platform.AppIdentity) string { return desktopfile.DisplayName(id) }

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

// OpenCommand is the command a call link opens: `"<exe>" "%1"`.
func OpenCommand(exe string) string { return CommandLine(exe, "%1") }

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
		{caps, "ApplicationName", name},
		{caps, "ApplicationDescription", "SIP softphone"},
	}
	for _, s := range links.AllSchemes {
		out = append(out, Value{caps + `\URLAssociations`, s.String(), pid})
	}
	return append(out, Value{RegisteredApplications, name, caps})
}

// SchemeKeyValues are the identity-INDEPENDENT scheme classes `Software\Classes\sip|sips|tel` (12 values) that Windows
// uses while the user has made no choice. They are shared by every build of every identity, so they are written only by
// the production identity and only when absent or already ours (see urlhandler, PLAT-062 deviation).
func SchemeKeyValues(exe string) []Value {
	cmd := OpenCommand(exe)
	icon := QuoteArg(exe) + ",0"
	var out []Value
	for _, s := range links.AllSchemes {
		k := Classes + `\` + s.String()
		out = append(out,
			Value{k, "", "URL:" + strings.ToUpper(s.String()) + " link"},
			Value{k, "URL Protocol", ""},
			Value{k + `\DefaultIcon`, "", icon},
			Value{k + `\shell\open\command`, "", cmd},
		)
	}
	return out
}

// URLHandlerValues is everything Rust "Make Dringg Phone the handler" wrote, in order (22 values).
func URLHandlerValues(id platform.AppIdentity, exe string) []Value {
	return append(ProgIDValues(id, exe), SchemeKeyValues(exe)...)
}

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

// OwnerOf: the user's choice wins; without one, the per-user class command (PLAT-064). Absent values are "" with false.
func OwnerOf(userChoice string, class string, ourProgID, ourCommand string) SchemeOwner {
	if userChoice != "" {
		if strings.EqualFold(userChoice, ourProgID) {
			return OwnerUs
		}
		return OwnerOtherApp
	}
	switch {
	case class == ourCommand && class != "":
		return OwnerUs
	case class != "":
		return OwnerOtherApp
	}
	return OwnerNobody
}
