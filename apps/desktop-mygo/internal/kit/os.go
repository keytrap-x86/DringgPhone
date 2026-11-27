package kit

import "runtime"

// OS selects per-system chrome (the title bar, window controls). It is a
// value passed in, never runtime.GOOS read inside a view, so tests render all
// three layouts on any host.
type OS string

// The three window chromes (docs/ui-spec.md 2.1).
const (
	Darwin  OS = "darwin"
	Windows OS = "windows"
	Linux   OS = "linux"
)

// CurrentOS maps runtime.GOOS; unknown systems get the Linux layout.
func CurrentOS() OS {
	switch runtime.GOOS {
	case "darwin":
		return Darwin
	case "windows":
		return Windows
	}
	return Linux
}

// orCurrent returns o, or the host system when o is empty.
func (o OS) orCurrent() OS {
	if o == "" {
		return CurrentOS()
	}
	return o
}
