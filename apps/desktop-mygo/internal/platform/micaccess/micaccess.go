// Package micaccess is the microphone-access probe of the Audio settings pane (Rust `dringg-app-platform` audio.rs,
// `microphone_access`), as the Rust app does it and nothing more:
//
//	Windows  the registry, read only: `...\CapabilityAccessManager\ConsentStore\microphone` value `Value` in HKLM (the
//	         device switch) and in HKCU (the user's switch), and `...\microphone\NonPackaged` value `Value` in HKCU ("Let
//	         desktop apps access your microphone"). "Deny" (trimmed, case-insensitive) in any of them is Denied; the detail
//	         names the first one that denies, in that order. A missing value is NOT a denial (Rust: Allowed), so a machine
//	         with none of the three reads Granted.
//	Linux    nothing to probe: an unsandboxed app has no OS-level microphone permission (a Flatpak would ask the portal;
//	         Rust does not). Unknown.
//	macOS    not probed, on purpose: reading the state means asking AVFoundation, and a development run must never
//	         trigger the owner's permission prompt. Unknown. (Rust is the same: NotApplicable.)
//
// The probe never prompts, never writes, and reads three short registry values: it cannot block for a noticeable time,
// but it is still a system call, so the core runs it on the SLOW lane, never on the UI goroutine. The Windows reader is
// pure Go (golang.org/x/sys/windows/registry, no cgo) and COMPILED ONLY on this development machine: it has never run on
// Windows. The decision is unit-tested with an injected [Reader].
package micaccess

import (
	"strings"

	"dringgphone/desktop/internal/core/i18n"
)

// SettingsURIWindows is the page of the Windows privacy settings where the user turns the microphone on (the existing
// OS-open intent opens it: ms-settings: is the system's own scheme, never a link from the network).
const SettingsURIWindows = "ms-settings:privacy-microphone"

// The registry locations (Rust registry_model.rs MIC_CONSENT_KEY and MIC_CONSENT_NONPACKAGED_KEY).
const (
	ConsentKey            = `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone`
	ConsentNonPackagedKey = `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone\NonPackaged`
	valueName             = "Value"
)

// State is what the probe found.
type State int

const (
	// Unknown: nothing was probed on this OS (macOS and Linux), or the probe has not run yet. The pane shows nothing.
	Unknown State = iota
	// Granted: no privacy switch denies the microphone.
	Granted
	// Denied: a privacy switch of the OS is off; Reason says which, SettingsURI where to turn it on.
	Denied
)

func (s State) String() string {
	switch s {
	case Granted:
		return "granted"
	case Denied:
		return "denied"
	}
	return "unknown"
}

// Reason is which switch denies the microphone (only meaningful when the state is Denied).
type Reason int

const (
	ReasonNone Reason = iota
	// ReasonDevice: access for this device is off (HKLM).
	ReasonDevice
	// ReasonAccount: access for the user's account is off (HKCU).
	ReasonAccount
	// ReasonDesktopApps: "Let desktop apps access your microphone" is off (HKCU NonPackaged).
	ReasonDesktopApps
)

// Status is the result of a probe. Comparable; the zero value is Unknown.
type Status struct {
	State  State
	Reason Reason
	// SettingsURI is the page that fixes a denial ("" unless Denied).
	SettingsURI string
}

// Denied reports whether the pane shows the notice.
func (s Status) Denied() bool { return s.State == Denied }

// Title is the translated notice of a denial ("Microphone access is off in Windows settings"); "" when not Denied.
func (s Status) Title(loc i18n.Localizer) string {
	if s.State != Denied {
		return ""
	}
	return loc.T(i18n.MicOffInWindows)
}

// Detail is the translated reason of a denial; "" when not Denied.
func (s Status) Detail(loc i18n.Localizer) string {
	if s.State != Denied {
		return ""
	}
	switch s.Reason {
	case ReasonDevice:
		return loc.T(i18n.MicDeviceOff)
	case ReasonAccount:
		return loc.T(i18n.MicAccountOff)
	case ReasonDesktopApps:
		return loc.T(i18n.MicDesktopAppsOff)
	}
	return ""
}

// Hive names a registry hive.
type Hive int

const (
	LocalMachine Hive = iota
	CurrentUser
)

// Reader reads one registry string value. ok is false when the key or the value is missing or unreadable.
type Reader interface {
	ReadString(h Hive, key, name string) (value string, ok bool)
}

func denies(v string, ok bool) bool { return ok && strings.EqualFold(strings.TrimSpace(v), "Deny") }

// DecideWindows is Rust `decide_windows_microphone` over the three values (missing: ok false).
func DecideWindows(device string, deviceOK bool, user string, userOK bool, desktop string, desktopOK bool) Status {
	switch {
	case denies(device, deviceOK):
		return Status{State: Denied, Reason: ReasonDevice, SettingsURI: SettingsURIWindows}
	case denies(user, userOK):
		return Status{State: Denied, Reason: ReasonAccount, SettingsURI: SettingsURIWindows}
	case denies(desktop, desktopOK):
		return Status{State: Denied, Reason: ReasonDesktopApps, SettingsURI: SettingsURIWindows}
	}
	return Status{State: Granted}
}

// Check is the probe of goos over r: on Windows the three registry reads and the decision, on every other OS Unknown
// without touching r. A nil r on Windows is Unknown (no registry to read).
func Check(goos string, r Reader) Status {
	if goos != "windows" || r == nil {
		return Status{}
	}
	dev, dok := r.ReadString(LocalMachine, ConsentKey, valueName)
	usr, uok := r.ReadString(CurrentUser, ConsentKey, valueName)
	desk, kok := r.ReadString(CurrentUser, ConsentNonPackagedKey, valueName)
	return DecideWindows(dev, dok, usr, uok, desk, kok)
}

// Probe is a function that runs one probe (what the core stores in its integrations).
type Probe func() Status

// System is the probe of the running OS over the real registry (Windows) or nothing (elsewhere). goos is runtime.GOOS.
func System(goos string) Probe {
	r := systemReader()
	return func() Status { return Check(goos, r) }
}
