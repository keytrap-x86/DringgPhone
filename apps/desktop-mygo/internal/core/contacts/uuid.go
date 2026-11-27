package contacts

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

// Uuid is the domain identity type (Rust: domain::Uuid, a u128): 16 big-endian bytes, so byte order is numeric
// order. Its text form is the lowercase hyphenated one the core stores.
type Uuid = domain.UUID

// IDGenerator supplies fresh contact identities (Rust platform::IdGenerator).
type IDGenerator = platform.IDGenerator

// SequentialIDs are deterministic ids for tests: 0xA0000001, 0xA0000002, ... (Rust platform::SequentialIds).
// The zero value is ready.
type SequentialIDs = platform.SequentialIDs

// ParseUuid parses the hyphenated or plain 32-digit hex form (any case). Anything else is not ok. It is an adapter
// over domain.ParseUUID, which accepts exactly the same set.
func ParseUuid(s string) (Uuid, bool) { return domain.ParseUUID(s).Get() }
