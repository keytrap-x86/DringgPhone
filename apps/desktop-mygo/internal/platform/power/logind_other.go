//go:build !linux

package power

// systemLogindPresent is only consulted on Linux (SelectSource); elsewhere MyGo's hook is always used.
func systemLogindPresent() bool { return true }
