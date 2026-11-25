//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly && !windows

package instance

// NewManager on an OS without a transport: single instance is unavailable (the app runs anyway).
func NewManager(ep Endpoint) Manager { return unavailable{} }

type unavailable struct{}

func (unavailable) Acquire(Forwarded) (Result, error) {
	return Result{}, setupError(nil, "not supported on this OS")
}
