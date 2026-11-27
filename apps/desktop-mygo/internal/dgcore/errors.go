package dgcore

import (
	"errors"
	"fmt"
	"runtime"
)

// ErrDestroyed is returned by calls on an engine after Destroy.
var ErrDestroyed = errors.New("dgcore: engine destroyed")

// ErrReentrantDestroy is returned by Destroy when called from the engine's own OnEvent/OnLog
// handler: destroy waits for the handler goroutines to finish, so it would deadlock.
var ErrReentrantDestroy = errors.New("dgcore: Destroy called from a handler of the same engine")

// Error is a failed dg_* call with the core's detail text.
type Error struct {
	Op      string
	Status  Status
	Message string // dg_last_error_message of the calling thread; may be empty
}

func (e *Error) Error() string {
	s := statusName(e.Status)
	if e.Message != "" {
		return fmt.Sprintf("%s: %s (%d): %s", e.Op, s, int32(e.Status), e.Message)
	}
	return fmt.Sprintf("%s: %s (%d)", e.Op, s, int32(e.Status))
}

// call runs one dg_* call that returns a dg_status and, on failure, fetches the thread-local
// last-error text. dg_last_error_message is per OS thread, and a goroutine may migrate
// between two calls: the call and the fetch run under LockOSThread so they share a thread.
func call(op string, f func() int32) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	st := Status(f())
	if st == OK {
		return nil
	}
	return &Error{Op: op, Status: st, Message: goString(api.lastError())}
}

// statusName is the core's name for a status (dg_status_string) when the library is loaded, else the
// binding's own table (errors built before Load, unit tests).
func statusName(s Status) string {
	if api.statusString != nil {
		if n := goString(api.statusString(int32(s))); n != "" {
			return n
		}
	}
	switch s {
	case OK:
		return "ok"
	case ErrInvalidArg:
		return "invalid argument"
	case ErrInvalidState:
		return "invalid state"
	case ErrNotFound:
		return "not found"
	case ErrAlreadyExists:
		return "already exists"
	case ErrABIMismatch:
		return "ABI mismatch"
	case ErrSIP:
		return "SIP error"
	case ErrMedia:
		return "media error"
	case ErrStorage:
		return "storage error"
	case ErrLimit:
		return "limit reached"
	case ErrInternal:
		return "internal error"
	}
	return "unknown status"
}
