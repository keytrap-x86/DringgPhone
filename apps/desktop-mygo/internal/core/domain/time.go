package domain

import "math"

// Timestamp is a point in time, milliseconds since the Unix epoch. Time is always injected (see platform.Clock).
type Timestamp int64

// TimestampFromSecs converts whole seconds.
func TimestampFromSecs(s int64) Timestamp { return Timestamp(s * 1000) }

// Millis returns the milliseconds since the epoch.
func (t Timestamp) Millis() int64 { return int64(t) }

// PlusSecs adds seconds (fractions truncated toward zero after the conversion to milliseconds; the sum and the
// conversion saturate like Rust's `as i64` and `saturating_add`; NaN counts as 0).
func (t Timestamp) PlusSecs(s float64) Timestamp {
	return Timestamp(saturatingAdd(int64(t), saturatingFloatToInt64(s*1000.0)))
}

// SecsSince returns the seconds from earlier to t (negative when earlier is later).
func (t Timestamp) SecsSince(earlier Timestamp) float64 {
	return float64(int64(t)-int64(earlier)) / 1000.0
}

func saturatingFloatToInt64(f float64) int64 {
	switch {
	case math.IsNaN(f):
		return 0
	case f >= math.MaxInt64:
		return math.MaxInt64
	case f <= math.MinInt64:
		return math.MinInt64
	}
	return int64(f)
}

func saturatingAdd(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	if b < 0 && a < math.MinInt64-b {
		return math.MinInt64
	}
	return a + b
}
