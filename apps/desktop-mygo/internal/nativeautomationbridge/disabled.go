//go:build mygo_noinspector

package nativeautomation

// Start fails explicitly when MyGo compiled the native hook out. A user-facing
// autopilot must never silently substitute direct application-core operations.
func Start() (*Bridge, error) { return nil, ErrUnavailable }
