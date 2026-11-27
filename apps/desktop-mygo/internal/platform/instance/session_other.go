//go:build !windows

package instance

// currentSessionID is the Windows session id (only meaningful there).
func currentSessionID() string { return "" }
