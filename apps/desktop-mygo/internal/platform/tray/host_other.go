//go:build !linux

package tray

// systemHostAvailable is nil off Linux: DefaultHostAvailable("linux") then assumes a host (the OS name can only be
// injected in tests there).
var systemHostAvailable func() bool
