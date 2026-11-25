//go:build darwin || linux

package dgcore

import "github.com/ebitengine/purego"

// libFileName is the platform file name of the desktop shared library.
const libFileName = "libdringg" + libExt

func openLibrary(path string) (uintptr, error) {
	// RTLD_LOCAL: the core's symbols (PJSIP, OpenSSL) must not leak into the process namespace.
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
}
