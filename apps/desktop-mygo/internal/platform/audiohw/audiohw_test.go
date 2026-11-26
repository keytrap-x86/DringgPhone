package audiohw

import (
	"sync/atomic"
	"testing"
	"time"
)

// Rust: audio.rs::polls_only_while_active
// Parity rows: PLAT-153, PLAT-154.
func TestPollsOnlyWhileActive(t *testing.T) {
	src := New(10 * time.Millisecond)
	var n atomic.Int32
	src.Start(func() { n.Add(1) })
	time.Sleep(80 * time.Millisecond)
	if n.Load() != 0 {
		t.Fatal("idle: no polling")
	}
	src.SetActive(true)
	end := time.Now().Add(5 * time.Second)
	for n.Load() < 3 && time.Now().Before(end) {
		time.Sleep(5 * time.Millisecond)
	}
	if n.Load() < 3 {
		t.Fatal("no polling while armed")
	}
	src.SetActive(false)
	time.Sleep(30 * time.Millisecond)
	after := n.Load()
	time.Sleep(80 * time.Millisecond)
	if n.Load() != after {
		t.Fatal("disarmed")
	}
	src.Stop()
	if src.IsActive() {
		t.Fatal("active after Stop")
	}
}

// new (no Rust test): PLAT audio hot-plug: Stop silences, a restart works, the callback may disarm itself
// (no deadlock), Stop twice is harmless.
// Parity rows: PLAT-155.
func TestRestartAndSelfDisarm(t *testing.T) {
	src := New(5 * time.Millisecond)
	var n atomic.Int32
	src.Start(func() { n.Add(1); src.SetActive(false) })
	src.SetActive(true)
	end := time.Now().Add(5 * time.Second)
	for n.Load() < 1 && time.Now().Before(end) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(40 * time.Millisecond)
	if n.Load() != 1 {
		t.Fatalf("self-disarm: %d callbacks", n.Load())
	}
	src.Stop()
	src.Stop()
	src.Start(func() { n.Add(10) })
	src.SetActive(true)
	end = time.Now().Add(5 * time.Second)
	for n.Load() < 11 && time.Now().Before(end) {
		time.Sleep(time.Millisecond)
	}
	if n.Load() < 11 {
		t.Fatal("restart did not poll")
	}
	src.Stop()
}
