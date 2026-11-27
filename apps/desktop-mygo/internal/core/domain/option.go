package domain

import (
	"fmt"
	"io"
)

// Option is Rust's `Option<T>`: either absent (the zero value) or present with a value. It is a plain value type; it
// is comparable with == when T is. Formatting prints "None" or "Some(<value>)" and formats the value through its own
// fmt.Formatter, so redacting types stay redacted when wrapped.
type Option[T any] struct {
	value T
	ok    bool
}

// Some returns a present Option.
func Some[T any](v T) Option[T] { return Option[T]{value: v, ok: true} }

// None returns an absent Option.
func None[T any]() Option[T] { return Option[T]{} }

// IsSome reports whether a value is present.
func (o Option[T]) IsSome() bool { return o.ok }

// IsNone reports whether no value is present.
func (o Option[T]) IsNone() bool { return !o.ok }

// Get returns the value and whether it is present.
func (o Option[T]) Get() (T, bool) { return o.value, o.ok }

// Unwrap returns the value and panics when absent (Rust `unwrap`).
func (o Option[T]) Unwrap() T {
	if !o.ok {
		panic("domain.Option: Unwrap of None")
	}
	return o.value
}

// UnwrapOr returns the value, or def when absent.
func (o Option[T]) UnwrapOr(def T) T {
	if o.ok {
		return o.value
	}
	return def
}

// Format implements fmt.Formatter.
func (o Option[T]) Format(s fmt.State, verb rune) {
	if !o.ok {
		_, _ = io.WriteString(s, "None")
		return
	}
	_, _ = io.WriteString(s, "Some(")
	_, _ = fmt.Fprintf(s, fmt.FormatString(s, verb), o.value)
	_, _ = io.WriteString(s, ")")
}
