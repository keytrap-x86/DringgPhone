package platform

import (
	"sync/atomic"

	"dringgphone/desktop/internal/core/domain"
)

// IDGenerator is the source of new account identities (random in production, sequential in tests). Implementations
// must be safe for concurrent use.
type IDGenerator interface {
	NewUUID() domain.UUID
}

// SequentialIDs gives deterministic ids for tests: 0xA0000001, 0xA0000002, ... Safe for concurrent use (atomic). The
// zero value is ready.
type SequentialIDs struct {
	n atomic.Uint64
}

// NewUUID returns UUID(0xA000_0000 + n + 1) for n = 0, 1, ...
func (s *SequentialIDs) NewUUID() domain.UUID {
	return domain.UUIDFromUint64(0xA000_0000 + (s.n.Add(1) - 1) + 1)
}
