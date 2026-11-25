package power

import (
	"errors"
	"runtime"
	"strings"

	"dringgphone/desktop/internal/core/platform"
)

// LogindName is the system-bus name MyGo's Linux backend listens to for PrepareForSleep
// (internal/linux/power.go subscribes to org.freedesktop.login1.Manager signals).
const LogindName = "org.freedesktop.login1"

// SelectSource picks the wake source for an OS name: MyGo's resume hook everywhere it can work, the clock-jump
// heuristic (Rust values: 5 s period, 15 s threshold) on Linux without logind (no PrepareForSleep signal exists
// there, MyGo's hook would never fire). logind reports whether the system bus name has an owner; nil or an answer of
// false on Linux selects the fallback ("unknown" = fallback: a spurious heuristic wake is harmless, a missing wake is
// not). Pure: tested with fakes on every OS.
func SelectSource(goos string, hooks Hooks, logind func() bool) platform.WakeSource {
	if goos == "linux" && (logind == nil || !logind()) {
		return NewClockJumpSource()
	}
	return NewSource(hooks)
}

// SystemSource is the wake source of this machine: MyGoHooks, or the clock-jump fallback on Linux without logind.
// On Linux it runs one bounded (2 s) `gdbus` query NOW, at construction, to see whether logind exists: call it once,
// off the UI thread, at wiring time. The source itself runs nothing until Start.
func SystemSource() platform.WakeSource {
	return SelectSource(runtime.GOOS, MyGoHooks{}, systemLogindPresent)
}

// ErrBusAnswer is returned by ParseGdbusBool for output it does not understand.
var ErrBusAnswer = errors.New("power: unexpected D-Bus answer")

// ParseGdbusBool reads the output of `gdbus call ... NameHasOwner <name>`: "(true,)" or "(false,)".
func ParseGdbusBool(out string) (bool, error) {
	switch strings.TrimSpace(out) {
	case "(true,)":
		return true, nil
	case "(false,)":
		return false, nil
	}
	return false, ErrBusAnswer
}
