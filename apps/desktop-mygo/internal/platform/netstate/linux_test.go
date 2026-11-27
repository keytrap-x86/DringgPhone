//go:build linux

package netstate

import (
	"testing"

	"dringgphone/desktop/internal/core/platform"
)

// Rust: network/linux.rs::probe_reads_this_machine
func TestProbeReadsThisMachine(t *testing.T) {
	found := false
	for _, i := range LinuxFacts() {
		found = found || i.Kind == platform.InterfaceLoopback
	}
	if !found {
		t.Fatal("no loopback")
	}
	_ = LinuxProbe()
}
