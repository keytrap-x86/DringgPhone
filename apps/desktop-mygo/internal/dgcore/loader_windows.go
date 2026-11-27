//go:build windows && !mygo_static

package dgcore

import (
	"fmt"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// libFileName is the platform file name of the desktop shared library.
const libFileName = "dringg.dll"

// openLibrary loads the core with LoadLibraryEx(absolute path, LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR |
// LOAD_LIBRARY_SEARCH_SYSTEM32): the DLLs the core depends on are looked for in the core's own folder and in System32
// only, never in the current directory, the application folder (when it differs) or PATH. The path must be absolute
// (the flag requires it). The handle is passed to purego.RegisterLibFunc as before (a uintptr module handle).
// Compiled for Windows from the Mac; NOT executed (docs/architecture/decisions/0016).
func openLibrary(path string) (uintptr, error) {
	if !filepath.IsAbs(path) {
		return 0, fmt.Errorf("the core library path %q is not absolute", path)
	}
	h, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	return uintptr(h), err
}
