//go:build !windows

package dns

// SystemServers is empty off Windows: the core reads /etc/resolv.conf itself.
func SystemServers() []string { return nil }
