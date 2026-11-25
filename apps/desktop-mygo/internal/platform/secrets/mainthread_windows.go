//go:build windows

package secrets

import "golang.org/x/sys/windows"

// mainThreadID is captured during package initialisation, which the Go runtime runs on the main OS thread.
var mainThreadID = windows.GetCurrentThreadId()

func mainThreadPredicate() func() bool {
	return func() bool { return windows.GetCurrentThreadId() == mainThreadID }
}
