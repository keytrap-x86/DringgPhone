package tray

import (
	"errors"
	"strings"
)

// StatusNotifierWatcher is the session-bus name whose owner hosts tray icons (KDE, quickshell, GNOME with the
// AppIndicator extension...). MyGo itself watches the same name (internal/linux/trayhost.go).
const StatusNotifierWatcher = "org.kde.StatusNotifierWatcher"

// ErrBusAnswer is returned by the parsers for output they do not understand.
var ErrBusAnswer = errors.New("tray: unexpected D-Bus answer")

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

// ParseDBusSendBool reads the output of `dbus-send --print-reply ... NameHasOwner string:<name>`: a "method return"
// header line and a "   boolean true|false" line.
func ParseDBusSendBool(out string) (bool, error) {
	for _, line := range strings.Split(out, "\n") {
		switch strings.TrimSpace(line) {
		case "boolean true":
			return true, nil
		case "boolean false":
			return false, nil
		}
	}
	return false, ErrBusAnswer
}

// WatcherAvailable is the pure decision: the tray has a host when the query says the watcher has an owner. Any
// error (no bus tool, no bus, timeout, unparsable output) means "unknown", and unknown is treated as UNAVAILABLE so
// the app never hides into a tray that may not exist (it keeps its window instead).
func WatcherAvailable(query func() (bool, error)) bool {
	if query == nil {
		return false
	}
	owned, err := query()
	return err == nil && owned
}

// DefaultHostAvailable is the HostAvailable used when Options.HostAvailable is nil: on "linux" (and only in a build
// for Linux, where the bus query exists) the StatusNotifierWatcher check; nil (the tray is assumed to exist)
// elsewhere, where the OS always has a menu bar / notification area.
func DefaultHostAvailable(os string) func() bool {
	if os == "linux" {
		return systemHostAvailable
	}
	return nil
}
