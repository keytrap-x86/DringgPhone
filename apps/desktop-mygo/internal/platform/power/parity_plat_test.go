package power

import (
	"testing"
	"time"
)

// Parity tests for the PLAT rows: the wake decision is strictly "more than the threshold" and never fires backwards.
// Parity rows: PLAT-198.
func TestWallJumpIsStrictlyMoreThanTheThreshold(t *testing.T) {
	s := time.Second
	if IsWakeJump(20*s, 5*s, 15*s) {
		t.Error("exactly the threshold fires")
	}
	if !IsWakeJump(20*s+1, 5*s, 15*s) {
		t.Error("one nanosecond more must fire")
	}
	if IsWakeJump(0, 5*s, 15*s) || IsWakeJump(-100*s, 5*s, 15*s) {
		t.Error("a clock set backwards fires")
	}
}
