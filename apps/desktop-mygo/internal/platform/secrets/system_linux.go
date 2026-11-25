//go:build linux

package secrets

// Not implemented: a pure-Go D-Bus client is not in the module graph (github.com/godbus/dbus/v5 is neither in go.mod
// nor in go.sum). Adding it is a go.mod/go.sum change outside this package's remit; see the report for the exact lines.
func newSystemBackend() Backend {
	return UnavailableBackend("the Linux Secret Service backend is not built: it needs the D-Bus client github.com/godbus/dbus/v5, which is not a module requirement yet")
}
