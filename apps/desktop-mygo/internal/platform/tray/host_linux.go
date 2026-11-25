//go:build linux

package tray

import (
	"context"
	"os/exec"
	"time"
)

// busQueryTimeout bounds each helper process.
const busQueryTimeout = 2 * time.Second

// systemHostAvailable asks the SESSION bus whether the StatusNotifierWatcher has an owner, WITHOUT a D-Bus library
// (github.com/godbus/dbus is not in this module's go.sum, and no cgo): `gdbus` (GLib, present wherever GTK/MyGo
// runs), else `dbus-send`. Each call is bounded by busQueryTimeout; failure is "unknown" = unavailable
// (WatcherAvailable). Called once, on the tray worker goroutine.
func systemHostAvailable() bool { return WatcherAvailable(queryWatcherOwned) }

func queryWatcherOwned() (bool, error) {
	if path, err := exec.LookPath("gdbus"); err == nil {
		out, err := runBounded(path, "call", "--session", "--dest", "org.freedesktop.DBus", "--object-path",
			"/org/freedesktop/DBus", "--method", "org.freedesktop.DBus.NameHasOwner", StatusNotifierWatcher)
		if err == nil {
			return ParseGdbusBool(out)
		}
	}
	path, err := exec.LookPath("dbus-send")
	if err != nil {
		return false, err
	}
	out, err := runBounded(path, "--session", "--print-reply", "--dest=org.freedesktop.DBus", "/org/freedesktop/DBus",
		"org.freedesktop.DBus.NameHasOwner", "string:"+StatusNotifierWatcher)
	if err != nil {
		return false, err
	}
	return ParseDBusSendBool(out)
}

func runBounded(path string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), busQueryTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, args...).Output()
	return string(out), err
}
