//go:build !(darwin && !ios) && !windows && !linux

package secrets

func newSystemBackend() Backend { return unsupportedPlatform("this operating system") }
