//go:build windows && mygo_static

package dgcore

import (
	"fmt"
	_ "runtime/cgo" // The static release uses Go's external linker with the native MSVC-ABI archive.

	"golang.org/x/sys/windows"
)

// libFileName remains the shared-build filename for the pure layout helpers. A static build never searches it.
const libFileName = "dringg.dll"

const staticallyLinkedCore = true

// openLibrary resolves symbols from the already loaded process image. The release linker exports every dg_*
// function from the statically linked core archive; no DLL is loaded, extracted or searched for.
// Load validates path against os.Executable before reaching this function.
func openLibrary(string) (uintptr, error) {
	var handle windows.Handle
	if err := windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, nil, &handle); err != nil {
		return 0, fmt.Errorf("get the statically linked process image: %w", err)
	}
	if handle == 0 {
		return 0, fmt.Errorf("the statically linked process image has no module handle")
	}
	return uintptr(handle), nil
}
