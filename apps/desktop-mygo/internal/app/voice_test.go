package app

import (
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
)

// The voice visualizer preference is published at once (a live call follows it without a restart), saved on the slow lane, and a
// fresh core reads it back; an engine without the optional level read answers "not available", never a failure.
func TestVoiceVisualizerPreferencePublishedSavedAndRead(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	if got := c.Snapshot().VoiceViz; got != present.VoiceVisualizerBlob {
		t.Fatalf("default %v, want the living blob", got)
	}
	saved := make(chan struct{}, 1)
	c.SetVoiceVisualizer(present.VoiceVisualizerHalo, func() { saved <- struct{}{} })
	if got := c.Snapshot().VoiceViz; got != present.VoiceVisualizerHalo {
		t.Fatalf("not published at once: %v", got)
	}
	select {
	case <-saved:
	case <-time.After(3 * time.Second):
		t.Fatal("the preference was not written")
	}
	if got := c.appPrefs.VoiceVisualizer(); got != present.VoiceVisualizerHalo {
		t.Fatalf("saved %v", got)
	}
	// the whole production chain (Core -> Store -> guarded -> gateway -> deferred -> engine) carries the level through; out of
	// range readings are clamped and an engine error is "not available"
	h.fe.SetAudioLevel(0.37, 0.9)
	if got, ok := c.VoiceLevel(5); !ok || got != 0.37 {
		t.Errorf("VoiceLevel = %v, %v; want 0.37 (the remote level, not the local one)", got, ok)
	}
	h.fe.SetAudioLevel(7, 0)
	if got, _ := c.VoiceLevel(5); got != 1 {
		t.Errorf("an out of range level is clamped to 1, got %v", got)
	}
	h.fe.FailNext("audioLevel", domain.NewEngineError(domain.ErrNotFound, "gone"), 1)
	if got, ok := c.VoiceLevel(5); ok || got != 0 {
		t.Errorf("an engine error must read as not available, got %v, %v", got, ok)
	}
	if got, ok := c.VoiceLevel(5); !ok || got != 1 {
		t.Errorf("the read recovers after one failure, got %v, %v", got, ok)
	}
	h.quit()
}

// The compact mode preference defaults to off, is published at once in Snapshot.CompactMode, and is persisted on the slow lane.
func TestCompactModePreferencePublishedSavedAndRead(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	if c.Snapshot().CompactMode {
		t.Fatal("default CompactMode = true, want false")
	}
	saved := make(chan struct{}, 1)
	c.SetCompactMode(true, func() { saved <- struct{}{} })
	if !c.Snapshot().CompactMode {
		t.Fatal("CompactMode not published at once")
	}
	select {
	case <-saved:
	case <-time.After(3 * time.Second):
		t.Fatal("compactMode was not persisted")
	}
	if !c.appPrefs.CompactMode() {
		t.Fatal("compactMode not saved to appPrefs")
	}
	c.SetCompactMode(false, func() { saved <- struct{}{} })
	if c.Snapshot().CompactMode {
		t.Fatal("CompactMode=false not published at once")
	}
	select {
	case <-saved:
	case <-time.After(3 * time.Second):
		t.Fatal("compactMode=false was not persisted")
	}
	if c.appPrefs.CompactMode() {
		t.Fatal("compactMode=false not saved to appPrefs")
	}
	h.quit()
}
