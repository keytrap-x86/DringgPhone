//go:build !mygo_noinspector

package nativeautomation

// Start installs the same native hook used by MyGo's own automation plugin,
// without importing that plugin or opening any transport.
func Start() (*Bridge, error) { return install() }
