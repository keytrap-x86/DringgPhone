package secrets

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"

	"dringgphone/desktop/internal/core/domain"
)

// Redaction model.
//
// fmt cannot call methods on a value that is reached through an UNEXPORTED struct field (it prints the raw
// structure instead). Methods alone are therefore not enough: a secret byte slice that sits directly inside a struct
// would be printed in clear when that struct is nested in someone else's unexported field. So every secret-carrying
// type in this package holds its bytes in a secretBytes, whose bytes are behind a closure that fmt cannot walk into,
// AND carries redacting methods for the cases where fmt can call them (top level, value or pointer).

// noCopy marks a type that must not be copied after first use: `go vet` (copylocks) flags copies of any struct that
// contains it.
type noCopy struct{}

// Lock is a no-op: it only exists so that vet recognises noCopy as a lock.
func (*noCopy) Lock() {}

// Unlock is a no-op, see Lock.
func (*noCopy) Unlock() {}

// redacted is embedded in every type that holds or may hold secret bytes. Its value-receiver methods are promoted,
// so the embedding type redacts under every fmt verb, json.Marshal, encoding.TextMarshaler and slog, both by value
// and by pointer, without declaring a value receiver itself (which vet forbids on a type containing noCopy).
type redacted struct{}

// Format redacts under every verb.
func (redacted) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, domain.RedactedText) }

// String redacts.
func (redacted) String() string { return domain.RedactedText }

// GoString redacts.
func (redacted) GoString() string { return domain.RedactedText }

// MarshalJSON redacts.
func (redacted) MarshalJSON() ([]byte, error) { return json.Marshal(domain.RedactedText) }

// MarshalText redacts.
func (redacted) MarshalText() ([]byte, error) { return []byte(domain.RedactedText), nil }

// LogValue redacts (log/slog).
func (redacted) LogValue() slog.Value { return slog.StringValue(domain.RedactedText) }

// secretBytes owns plaintext secret bytes. The bytes are reachable only through a closure: fmt prints a func as an
// address under every verb and cannot walk into it. (A plain pointer is not enough: for a verb that does not fit the
// type, e.g. %s or %q on a pointer found in an unexported field, fmt "badVerb"-prints the POINTEE and follows
// further pointers, so a *[]byte would still be dumped.) A nil *secretBytes is empty.
type secretBytes struct {
	redacted
	get func() []byte
}

func newSecretBytes(b []byte) *secretBytes { return &secretBytes{get: func() []byte { return b }} }

// bytes returns the held slice (nil for a nil holder). The slice is NOT a copy.
func (s *secretBytes) bytes() []byte {
	if s == nil || s.get == nil {
		return nil
	}
	return s.get()
}

// wipe zeroes the held bytes in place. Safe on nil and idempotent.
func (s *secretBytes) wipe() { clear(s.bytes()) }
