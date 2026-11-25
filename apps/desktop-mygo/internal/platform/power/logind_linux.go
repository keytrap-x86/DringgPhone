//go:build linux

package power

import (
	"context"
	"os/exec"
	"time"
)

// systemLogindPresent asks the SYSTEM bus whether org.freedesktop.login1 has an owner, with `gdbus` (no D-Bus
// library in this module's go.sum, no cgo), bounded to 2 s. Any failure is "not present" (SelectSource then uses the
// clock-jump fallback).
func systemLogindPresent() bool {
	path, err := exec.LookPath("gdbus")
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "call", "--system", "--dest", "org.freedesktop.DBus", "--object-path",
		"/org/freedesktop/DBus", "--method", "org.freedesktop.DBus.NameHasOwner", LogindName).Output()
	if err != nil {
		return false
	}
	owned, err := ParseGdbusBool(string(out))
	return err == nil && owned
}
