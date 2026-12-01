package calls

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
)

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// The poller reads at its period, publishes into the meter's atomic and ends when stopped, and its Stop never blocks, even while
// a read waits for the engine thread (the read in flight is not published).
func TestVoicePollerReadsAndStops(t *testing.T) {
	var reads atomic.Int32
	m := kit.NewVoiceMeter()
	read := func(call domain.CallID) (float32, bool) {
		if call != 7 {
			t.Errorf("read of call %d, want 7", call)
		}
		reads.Add(1)
		return 0.5, true
	}
	p := startVoicePoller(read, 7, m, 5*time.Millisecond, 20*time.Millisecond, time.Hour)
	waitFor(t, "several reads", func() bool { return reads.Load() >= 3 })
	if got := m.Raw(); got != 0.5 {
		t.Errorf("the meter holds %v, want 0.5", got)
	}
	p.Stop()
	p.Stop() // idempotent
	select {
	case <-p.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("the poller goroutine did not end after Stop")
	}
	if got := m.Raw(); got != 0 {
		t.Errorf("a stopped poller leaves %v in the meter, want 0", got)
	}
	n := reads.Load()
	time.Sleep(30 * time.Millisecond)
	if reads.Load() != n {
		t.Error("the poller kept reading after it ended")
	}
}

func TestVoicePollerStopDoesNotWaitForTheEngine(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	m := kit.NewVoiceMeter()
	p := startVoicePoller(func(domain.CallID) (float32, bool) {
		once.Do(func() { close(entered) })
		<-release // the engine thread is busy
		return 0.9, true
	}, 1, m, time.Millisecond, time.Millisecond, time.Hour)
	<-entered
	start := time.Now()
	p.Stop()
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Errorf("Stop blocked for %v behind a read in flight", d)
	}
	select {
	case <-p.Done():
		t.Fatal("the goroutine ended while its read was still blocked")
	default:
	}
	close(release)
	select {
	case <-p.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("the goroutine did not end once the read returned")
	}
	if got := m.Raw(); got != 0 {
		t.Errorf("the value read while stopping was published: %v", got)
	}
}

// A failing read (engine not running, unknown call) puts 0 in the meter and slows the polling down; it recovers.
func TestVoicePollerFailureFallsToZeroAndBacksOff(t *testing.T) {
	var fail atomic.Bool
	var reads atomic.Int32
	m := kit.NewVoiceMeter()
	p := startVoicePoller(func(domain.CallID) (float32, bool) {
		reads.Add(1)
		if fail.Load() {
			return 0, false
		}
		return 0.6, true
	}, 1, m, 2*time.Millisecond, 60*time.Millisecond, time.Hour)
	defer func() { p.Stop(); <-p.Done() }()
	waitFor(t, "a level", func() bool { return m.Raw() == 0.6 })
	fail.Store(true)
	waitFor(t, "0 after a failure", func() bool { return m.Raw() == 0 })
	n := reads.Load()
	time.Sleep(120 * time.Millisecond)
	if got := reads.Load() - n; got > 4 {
		t.Errorf("%d reads in 120 ms while failing: no back-off", got)
	}
	fail.Store(false)
	waitFor(t, "recovery", func() bool { return m.Raw() == 0.6 })
}

func TestVoiceStyleMapping(t *testing.T) {
	for v, want := range map[present.VoiceVisualizer]kit.VoiceStyle{
		present.VoiceVisualizerBlob: kit.VoiceBlob, present.VoiceVisualizerRipples: kit.VoiceRipples,
		present.VoiceVisualizerHalo: kit.VoiceHalo, present.VoiceVisualizerOff: kit.VoiceOff,
	} {
		if got := voiceStyle(v); got != want {
			t.Errorf("voiceStyle(%v) = %v, want %v", v, got, want)
		}
	}
	if voiceStyle(present.VoiceVisualizer(99)) != kit.VoiceBlob {
		t.Error("an unknown value maps to the default")
	}
}

func TestVoiceFlowing(t *testing.T) {
	base := domain.CallInfo{State: domain.CallActive, Media: domain.MediaActive}
	if !voiceFlowing(base) {
		t.Error("an active call with active media flows")
	}
	cases := map[string]domain.CallInfo{
		"ringing":     {State: domain.CallRinging, Media: domain.MediaInactive},
		"incoming":    {State: domain.CallIncoming},
		"connecting":  {State: domain.CallConnecting, Media: domain.MediaActive},
		"ended":       {State: domain.CallEnded, Media: domain.MediaActive},
		"local hold":  {State: domain.CallActive, Media: domain.MediaLocalHold},
		"remote hold": {State: domain.CallActive, Media: domain.MediaRemoteHold},
		"media error": {State: domain.CallActive, Media: domain.MediaError},
		"hold asked":  {State: domain.CallActive, Media: domain.MediaActive, HoldRequested: true},
	}
	for name, c := range cases {
		if voiceFlowing(c) {
			t.Errorf("%s: media must not count as flowing", name)
		}
	}
}

// While nobody paints the visualizer (a minimized or occluded window) the poller stops reading the engine, and it resumes with the
// next paint.
func TestVoicePollerPausesWhileNothingIsPainted(t *testing.T) {
	var reads atomic.Int32
	m := kit.NewVoiceMeter()
	p := startVoicePoller(func(domain.CallID) (float32, bool) { reads.Add(1); return 0.5, true }, 1, m, 2*time.Millisecond, 5*time.Millisecond, 40*time.Millisecond)
	defer func() { p.Stop(); <-p.Done() }()
	waitFor(t, "reads while the meter is young", func() bool { return reads.Load() >= 3 })
	time.Sleep(120 * time.Millisecond) // older than the stale window, never painted
	n := reads.Load()
	time.Sleep(100 * time.Millisecond)
	if got := reads.Load() - n; got != 0 {
		t.Errorf("%d engine reads while nothing is painted", got)
	}
	if m.Raw() != 0 {
		t.Errorf("a paused poller leaves %v in the meter", m.Raw())
	}
	for i := 0; i < 20; i++ { // painting resumes
		m.Touch()
		time.Sleep(5 * time.Millisecond)
	}
	if reads.Load() == n {
		t.Error("the poller did not resume after a paint")
	}
}
