package domain

import (
	"errors"
	"strconv"

	"dringgphone/desktop/internal/core/i18n"
)

// ErrorKind is the status code of the core ABI (`dg_status`), plus ErrorKindOther for errors that did not come from
// the core, plus any unrecognised status kept as ErrorKindUnknown(n) (Rust `Unknown(i32)`). The zero value is
// Unknown(0), which Rust's from_raw(0) also yields.
type ErrorKind int64

// ErrorKind values (the core's raw statuses, except Other).
const (
	ErrInvalidArgument ErrorKind = 1
	ErrInvalidState    ErrorKind = 2
	ErrNotFound        ErrorKind = 3
	ErrAlreadyExists   ErrorKind = 4
	ErrAbiMismatch     ErrorKind = 5
	ErrSip             ErrorKind = 6
	ErrMedia           ErrorKind = 7
	ErrStorage         ErrorKind = 8
	ErrLimit           ErrorKind = 9
	ErrInternal        ErrorKind = 100
	// ErrOther is not a core status (adapter or platform failure). It lies outside the int32 range of raw statuses
	// so that it can never collide with an Unknown(n).
	ErrOther ErrorKind = 1 << 40
)

// ErrorKindUnknown is `ErrorKind::Unknown(n)`; n should not be a known status.
func ErrorKindUnknown(n int32) ErrorKind { return ErrorKind(n) }

// ErrorKindFromRaw decodes a core status: known statuses map to their kind, anything else is Unknown(raw).
func ErrorKindFromRaw(raw int32) ErrorKind { return ErrorKind(raw) }

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (k ErrorKind) String() string {
	switch k {
	case ErrInvalidArgument:
		return "InvalidArgument"
	case ErrInvalidState:
		return "InvalidState"
	case ErrNotFound:
		return "NotFound"
	case ErrAlreadyExists:
		return "AlreadyExists"
	case ErrAbiMismatch:
		return "AbiMismatch"
	case ErrSip:
		return "Sip"
	case ErrMedia:
		return "Media"
	case ErrStorage:
		return "Storage"
	case ErrLimit:
		return "Limit"
	case ErrInternal:
		return "Internal"
	case ErrOther:
		return "Other"
	}
	return "Unknown(" + strconv.FormatInt(int64(k), 10) + ")"
}

// EngineError is a failed engine operation. Message comes from the core (never contains secrets) and is untrusted
// text. It is a comparable value type implementing error; it is returned as `error` and recovered with errors.As. Return values, not pointers.
// Return values, not pointers.
type EngineError struct {
	Kind ErrorKind
	// Status is the raw status number (0 when not from the core).
	Status  int32
	Message string
}

// NewEngineError builds an error that did not come from the core status codes (Status 0).
func NewEngineError(kind ErrorKind, message string) EngineError {
	return EngineError{Kind: kind, Message: message}
}

// EngineErrorFromStatus builds an error from a core status number.
func EngineErrorFromStatus(status int32, message string) EngineError {
	return EngineError{Kind: ErrorKindFromRaw(status), Status: status, Message: message}
}

// As lets errors.As find an EngineError whether the chain holds the value or a *EngineError (value receivers make both
// implement error). It supports targets of type *EngineError (the usual `var e EngineError; errors.As(err, &e)`, which
// plain errors.As misses for a pointer in the chain) and **EngineError. Code SHOULD return values, not pointers; this
// is the safety net. See also AsEngineError.
func (e EngineError) As(target any) bool {
	switch t := target.(type) {
	case *EngineError:
		*t = e
		return true
	case **EngineError:
		c := e
		*t = &c
		return true
	}
	return false
}

// AsEngineError extracts the first EngineError (value or pointer) of err's chain.
func AsEngineError(err error) (EngineError, bool) {
	var e EngineError
	if err != nil && errors.As(err, &e) {
		return e, true
	}
	return EngineError{}, false
}

// Error is "<Kind>(<status>): <message>" (Rust `Display`).
func (e EngineError) Error() string {
	return e.Kind.String() + "(" + strconv.Itoa(int(e.Status)) + "): " + e.Message
}

// PresentableError is an error in a form the UI can show directly.
type PresentableError struct {
	Title  string
	Detail string
	Code   Option[ErrorKind]
}

// NewPresentableError builds an error without a code.
func NewPresentableError(title, detail string) PresentableError {
	return PresentableError{Title: title, Detail: detail}
}

// PresentableErrorFromEngine localizes e with loc. action names what was attempted ("Place call"; one of the
// i18n Action* messages). Never includes secrets: the message comes from the core (and is not translated).
func PresentableErrorFromEngine(loc i18n.Localizer, e EngineError, action i18n.Msg) PresentableError {
	var m i18n.Msg
	switch e.Kind {
	case ErrInvalidArgument:
		m = i18n.ErrValueRejected
	case ErrInvalidState:
		m = i18n.ErrInvalidState
	case ErrNotFound:
		m = i18n.ErrNotFound
	case ErrAlreadyExists:
		m = i18n.ErrAlreadyExists
	case ErrSip:
		m = i18n.ErrSip
	case ErrMedia:
		m = i18n.ErrMedia
	default:
		m = i18n.ErrEngineGeneric
	}
	hint := loc.T(m)
	detail := hint
	if e.Message != "" {
		detail = hint + " " + e.Message
	}
	return PresentableError{Title: FailedTitle(loc, action), Detail: detail, Code: Some(e.Kind)}
}

// FailedTitle is "Place call failed".
func FailedTitle(loc i18n.Localizer, action i18n.Msg) string {
	return loc.Tr(i18n.ActionFailed, i18n.A("action", loc.T(action)))
}

// EngineNotRunning is the error shown when no engine runs.
func EngineNotRunning(loc i18n.Localizer, action i18n.Msg) PresentableError {
	return NewPresentableError(FailedTitle(loc, action), loc.T(i18n.ErrEngineNotRunning))
}
