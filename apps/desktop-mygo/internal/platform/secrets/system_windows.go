//go:build windows

package secrets

func newSystemBackend() Backend { return newSystemCredMan() }
