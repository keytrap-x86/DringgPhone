//go:build !windows

package micaccess

// systemReader: there is no Windows registry here; Check never reads on another OS.
func systemReader() Reader { return nil }
