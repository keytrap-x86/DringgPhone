package platform

import (
	"sync/atomic"
	"time"

	"dringgphone/desktop/internal/core/domain"
)

// Clock injects time: nothing in the core reads the system clock by itself. Implementations must be safe for
// concurrent use.
type Clock interface {
	Now() domain.Timestamp
	// UTCOffsetMinutes is the offset of the local time zone from UTC in minutes at `at` (used for "Today"/"Yesterday"
	// and clock times).
	UTCOffsetMinutes(at domain.Timestamp) int32
}

// SystemClock is the wall clock (standard library only). The time zone offset is UTC: a platform package supplies the
// real one. Stateless, safe for concurrent use.
type SystemClock struct{}

// Now is the wall time in milliseconds since the Unix epoch.
func (SystemClock) Now() domain.Timestamp { return domain.Timestamp(time.Now().UnixMilli()) }

// UTCOffsetMinutes is always 0.
func (SystemClock) UTCOffsetMinutes(domain.Timestamp) int32 { return 0 }

// ManualClock is a clock the test moves by hand. Safe for concurrent use (atomics).
type ManualClock struct {
	now    atomic.Int64
	offset atomic.Int64
}

// NewManualClock starts at now with offset 0.
func NewManualClock(now domain.Timestamp) *ManualClock {
	c := &ManualClock{}
	c.now.Store(int64(now))
	return c
}

// Set moves the clock to t.
func (c *ManualClock) Set(t domain.Timestamp) { c.now.Store(int64(t)) }

// AdvanceSecs moves the clock forward by s seconds.
func (c *ManualClock) AdvanceSecs(s int64) { c.now.Add(s * 1000) }

// SetUTCOffsetMinutes sets the offset reported by UTCOffsetMinutes.
func (c *ManualClock) SetUTCOffsetMinutes(m int32) { c.offset.Store(int64(m)) }

// Now is the manual time.
func (c *ManualClock) Now() domain.Timestamp { return domain.Timestamp(c.now.Load()) }

// UTCOffsetMinutes is the manual offset.
func (c *ManualClock) UTCOffsetMinutes(domain.Timestamp) int32 { return int32(c.offset.Load()) }
