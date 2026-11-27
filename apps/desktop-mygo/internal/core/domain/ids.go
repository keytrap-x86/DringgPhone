package domain

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// AccountID is the id of a live account in the engine (assigned increasingly by the core).
type AccountID int32

// CallID is the id of a call in the engine.
type CallID int32

// PresenceID is an ephemeral SIP presence subscription, never reused within an engine lifetime.
type PresenceID int32

// UUID is a UUID (identity of a saved account; also the secret-store key), 16 bytes big-endian (Rust `u128`). It is
// comparable and usable as a map key. No randomness here: see platform.IDGenerator.
type UUID [16]byte

// UUIDFromUint64 returns the UUID whose 128-bit value is v (Rust `Uuid(v)` for small literals).
func UUIDFromUint64(v uint64) UUID {
	var u UUID
	binary.BigEndian.PutUint64(u[8:], v)
	return u
}

// UUIDFromRandomBytes builds a version-4 UUID from 16 random bytes (sets the version and variant bits).
func UUIDFromRandomBytes(b [16]byte) UUID {
	b[6] = b[6]&0x0F | 0x40
	b[8] = b[8]&0x3F | 0x80
	return UUID(b)
}

// ParseUUID parses the hyphenated or plain 32-digit hex form (any case). Anything else is absent.
func ParseUUID(s string) Option[UUID] {
	var hex []byte
	if len(s) == 36 {
		for _, i := range [...]int{8, 13, 18, 23} {
			if s[i] != '-' {
				return None[UUID]()
			}
		}
		for i := 0; i < len(s); i++ {
			if s[i] != '-' {
				hex = append(hex, s[i])
			}
		}
	} else {
		hex = []byte(s)
	}
	if len(hex) != 32 {
		return None[UUID]()
	}
	var u UUID
	for i := 0; i < 32; i++ {
		d, ok := hexDigit(hex[i])
		if !ok {
			return None[UUID]()
		}
		if i%2 == 0 {
			u[i/2] = d << 4
		} else {
			u[i/2] |= d
		}
	}
	return Some(u)
}

func hexDigit(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// Compare orders UUIDs by their 128-bit value (Rust `Ord`).
func (u UUID) Compare(o UUID) int { return bytes.Compare(u[:], o[:]) }

// String is the lowercase hyphenated form, as the core stores it (Rust `Display`).
func (u UUID) String() string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
}

// GoString is Rust's `Debug`: "Uuid(<hyphenated>)".
func (u UUID) GoString() string { return "Uuid(" + u.String() + ")" }
