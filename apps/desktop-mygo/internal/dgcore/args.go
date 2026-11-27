package dgcore

// Argument marshalling shared by every bound function. The rules (ADR 0016, ports of the Rust binding's
// fixed.rs): a string with an embedded NUL is refused as InvalidArg BEFORE the core is called (C would
// silently cut it); a value that does not fit a fixed C array is refused with the field name, never
// truncated; required strings are passed as a non-NULL (possibly empty) C string so that the core
// reports its own "x is required" message; text read back is repaired to valid UTF-8; the copy of a
// password is zeroed after the call. C strings are Go-heap byte slices: the slice lives until the
// caller's runtime.KeepAlive after the call, and the core copies what it keeps (header: input pointers
// are borrowed for the duration of the call only), so no Go pointer is retained by C.

import (
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"unsafe"
)

// argError is a failure detected by the binding before the core was called.
func argError(op, msg string) error {
	return &Error{Op: op, Status: ErrInvalidArg, Message: msg}
}

func hasNUL(s string) bool { return strings.IndexByte(s, 0) >= 0 }

// optStr returns a NUL-terminated copy of s, nil (NULL) for "".
func optStr(op, name, s string) (*byte, error) {
	if hasNUL(s) {
		return nil, argError(op, name+" contains a NUL byte")
	}
	return cstr(s), nil
}

// reqStr returns a NUL-terminated copy of s that is never NULL, also for "".
func reqStr(op, name, s string) (*byte, error) {
	if hasNUL(s) {
		return nil, argError(op, name+" contains a NUL byte")
	}
	b := make([]byte, len(s)+1)
	copy(b, s)
	return &b[0], nil
}

// secretStr is optStr for a password: the returned wipe function zeroes the byte copy (best effort:
// the Go string the caller holds cannot be zeroed).
func secretStr(op, name, s string) (p *byte, wipe func(), err error) {
	if hasNUL(s) {
		return nil, func() {}, argError(op, name+" contains a NUL byte")
	}
	if s == "" {
		return nil, func() {}, nil
	}
	b := make([]byte, len(s)+1)
	copy(b, s)
	return &b[0], func() {
		for i := range b {
			b[i] = 0
		}
		runtime.KeepAlive(b)
	}, nil
}

// setFixed writes value into dst (NUL-terminated, the rest zeroed). A value that does not fit with its
// terminator, or that contains a NUL, is refused; nothing is ever truncated.
func setFixed(op string, dst []byte, value, name string) error {
	if len(value) >= len(dst) {
		return argError(op, name+" is too long: "+strconv.Itoa(len(value))+" bytes, at most "+strconv.Itoa(len(dst)-1)+" fit")
	}
	if hasNUL(value) {
		return argError(op, name+" contains a NUL character")
	}
	for i := range dst {
		dst[i] = 0
	}
	copy(dst, value)
	return nil
}

// lossy repairs invalid UTF-8 (U+FFFD per invalid byte). Rust's from_utf8_lossy replaces a truncated
// multi-byte sequence by ONE U+FFFD, this by one per byte: only the count of replacement characters
// of such hostile input can differ.
func lossy(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			sb.WriteRune(utf8.RuneError)
		} else {
			sb.Write(b[:n])
		}
		b = b[n:]
	}
	return sb.String()
}

// fixedString reads a fixed C array: up to the first NUL or the end of the array.
func fixedString(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return lossy(b[:i])
		}
	}
	return lossy(b)
}

// goString copies a NUL-terminated C string (capped at 1 MiB), repairing invalid UTF-8.
func goString(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for n < 1<<20 && *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return lossy(unsafe.Slice(p, n))
}

func b2i(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

// fromMillis converts unix milliseconds; zero or negative (the core's "none") is the zero time.
func fromMillis(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}
