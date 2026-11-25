package domain

import (
	"fmt"
	"io"
	"log/slog"
)

// RedactedText is what every textual form of a Secret shows.
const RedactedText = "<redacted>"

// Secret is an opaque holder of a secret string (a password). Every way of turning it into text yields RedactedText:
// String, GoString, Format (all fmt verbs), MarshalJSON, MarshalText and LogValue (log/slog). The only way to read the
// text is the explicit Reveal call, which should happen only where the secret is handed to the engine or to the OS
// credential store.
//
// The text is kept behind a pointer in an unexported field. This matters: fmt cannot call Format on a value reached
// through an UNEXPORTED field of an enclosing struct and prints such values by reflection, and reflection would print
// an unexported string field verbatim. A pointer nested below the top level is printed as an address, never
// dereferenced, so a Secret inside any struct, slice, map or pointer shows no text with %v, %+v, %#v, %s, %q, %d or
// %x either (tests prove it).
//
// Consequences of the pointer: the zero value is a valid empty secret; copying a Secret shares the (immutable) text;
// == compares identity, not content (use Equal); a Secret is never printed and never encoded, so encoding/json
// writes the placeholder and cannot read a secret back (no UnmarshalJSON on purpose).
type Secret struct{ p *string }

// NewSecret wraps text. An empty text gives the zero Secret.
func NewSecret(text string) Secret {
	if text == "" {
		return Secret{}
	}
	return Secret{p: &text}
}

// Reveal returns the secret text. Call it only at the point of use.
func (s Secret) Reveal() string {
	if s.p == nil {
		return ""
	}
	return *s.p
}

// IsEmpty reports whether the secret text is empty.
func (s Secret) IsEmpty() bool { return s.p == nil || *s.p == "" }

// Equal compares the secret texts.
func (s Secret) Equal(o Secret) bool { return s.Reveal() == o.Reveal() }

// String is RedactedText.
func (Secret) String() string { return RedactedText }

// GoString is RedactedText (fmt %#v).
func (Secret) GoString() string { return RedactedText }

// Format prints RedactedText for every verb and flag.
func (Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, RedactedText) }

// MarshalJSON encodes the JSON string RedactedText.
func (Secret) MarshalJSON() ([]byte, error) { return []byte(`"` + RedactedText + `"`), nil }

// MarshalText encodes RedactedText.
func (Secret) MarshalText() ([]byte, error) { return []byte(RedactedText), nil }

// LogValue is the log/slog value: RedactedText.
func (Secret) LogValue() slog.Value { return slog.StringValue(RedactedText) }

// SomeSecret is Some(NewSecret(text)): a present optional secret. An empty text gives a present, empty secret (Rust
// Some("")); callers that treat empty as absent (Store.SaveAccount) apply that rule themselves.
func SomeSecret(text string) Option[Secret] { return Some(NewSecret(text)) }

// NoSecret is the absent optional secret (Rust None).
func NoSecret() Option[Secret] { return None[Secret]() }

// SecretOptionEqual compares two optional secrets by content: both absent, or both present with equal texts. Option[Secret]
// is comparable with == only by identity of the hidden pointer, so tests and callers use this.
func SecretOptionEqual(a, b Option[Secret]) bool {
	as, aok := a.Get()
	bs, bok := b.Get()
	if aok != bok {
		return false
	}
	return !aok || as.Equal(bs)
}

// RevealOr returns the text of an optional secret, or def when absent. Call it only at the point of use (the engine
// hand-off), like Reveal.
func RevealOr(o Option[Secret], def string) string {
	if s, ok := o.Get(); ok {
		return s.Reveal()
	}
	return def
}
