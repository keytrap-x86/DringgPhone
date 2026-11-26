package audiohw

import (
	"testing"
	"time"
)

// Parity tests for the PLAT rows: IsActive is armed AND a callback is set.
// Parity rows: PLAT-154.
func TestIsActiveNeedsArmedAndCallback(t *testing.T) {
	s := New(time.Hour)
	s.SetActive(true)
	if s.IsActive() {
		t.Error("armed without a callback")
	}
	s.Start(func() {})
	if !s.IsActive() {
		t.Error("armed with a callback")
	}
	s.SetActive(false)
	if s.IsActive() {
		t.Error("disarmed")
	}
	s.SetActive(true)
	s.Stop()
	if s.IsActive() {
		t.Error("stopped")
	}
}
