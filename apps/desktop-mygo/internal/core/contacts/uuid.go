package contacts

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"sync/atomic"
)

// Uuid is a local stand-in for domain::Uuid (Rust: a u128). Big-endian bytes, so byte order is numeric order.
type Uuid [16]byte

// String is the lowercase hyphenated form, as the core stores it.
func (u Uuid) String() string {
	h := hex.EncodeToString(u[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// Compare orders identities numerically (Rust's derived Ord on u128).
func (u Uuid) Compare(o Uuid) int { return bytes.Compare(u[:], o[:]) }

// ParseUuid parses the hyphenated or plain 32-digit hex form (any case). Anything else is not ok.
func ParseUuid(s string) (Uuid, bool) {
	hexs := s
	if len(s) == 36 {
		for _, i := range [...]int{8, 13, 18, 23} {
			if s[i] != '-' {
				return Uuid{}, false
			}
		}
		hexs = strings.ReplaceAll(s, "-", "")
	}
	if len(hexs) != 32 {
		return Uuid{}, false
	}
	var u Uuid
	if _, err := hex.Decode(u[:], []byte(hexs)); err != nil {
		return Uuid{}, false
	}
	return u, true
}

// IDGenerator supplies fresh contact identities (Rust platform::IdGenerator). Implementations must be safe for
// concurrent use only if the caller shares them.
type IDGenerator interface {
	NewUUID() Uuid
}

// SequentialIDs are deterministic ids for tests: 0xA0000001, 0xA0000002, ... (Rust platform::SequentialIds).
type SequentialIDs struct{ counter atomic.Uint64 }

// NewUUID implements IDGenerator.
func (s *SequentialIDs) NewUUID() Uuid {
	n := 0xA000_0000 + s.counter.Add(1) // Rust: 0xA000_0000 + fetch_add(1) + 1
	var u Uuid
	binary.BigEndian.PutUint64(u[8:], n)
	return u
}
