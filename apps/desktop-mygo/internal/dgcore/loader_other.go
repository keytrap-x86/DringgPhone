//go:build !darwin && !linux && !windows

package dgcore

import "errors"

const libFileName = "libdringg.so"

func openLibrary(string) (uintptr, error) {
	return 0, errors.New("dgcore: unsupported operating system")
}
