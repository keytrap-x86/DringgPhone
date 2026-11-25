//go:build windows

package dgcore

import "syscall"

// libFileName is the platform file name of the desktop shared library.
const libFileName = "dringg.dll"

// openLibrary uses the standard library's LoadLibrary (no cgo, no x/sys needed). Compiled
// for Windows from the Mac; NOT executed (docs/architecture/decisions/0016).
func openLibrary(path string) (uintptr, error) {
	h, err := syscall.LoadLibrary(path)
	return uintptr(h), err
}
