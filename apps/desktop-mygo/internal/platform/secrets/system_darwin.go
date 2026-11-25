//go:build darwin && !ios

package secrets

func newSystemBackend() Backend { return newSystemKeychain() }
