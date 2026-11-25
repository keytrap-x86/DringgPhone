package ringtone

import (
	"bytes"
	"encoding/binary"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/resources"
)

func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	end := time.Now().Add(5 * time.Second)
	for !cond() && time.Now().Before(end) {
		time.Sleep(time.Millisecond)
	}
	if !cond() {
		t.Fatal("condition not reached")
	}
}

// Rust: ringtone.rs::embedded_ringtone_is_nonempty_pcm16
func TestEmbeddedRingtoneIsNonemptyPcm16(t *testing.T) {
	a, err := ParsePCM16(resources.RingtoneWAV)
	if err != nil {
		t.Fatal(err)
	}
	if a.Rate < 8000 || a.Rate > 192000 || a.Channels < 1 || a.Channels > 2 || len(a.Samples) <= int(a.Rate)*int(a.Channels)*2 {
		t.Fatalf("%+v", a.Rate)
	}
}

// Rust: ringtone.rs::wave_reader_rejects_truncated_and_non_pcm_audio
func TestWaveReaderRejectsTruncatedAndNonPcmAudio(t *testing.T) {
	w := resources.RingtoneWAV
	for _, n := range []int{0, 4, 11, 12, len(w) - 1} {
		if _, err := ParsePCM16(w[:n]); err == nil {
			t.Errorf("truncated %d accepted", n)
		}
	}
	c := bytes.Clone(w)
	i := bytes.Index(c, []byte("fmt "))
	c[i+8] = 3 // IEEE float
	if _, err := ParsePCM16(c); err == nil {
		t.Fatal("float accepted")
	}
}

// Rust: ringtone.rs::wave_reader_skips_padded_metadata
func TestWaveReaderSkipsPaddedMetadata(t *testing.T) {
	w := resources.RingtoneWAV
	junk := append([]byte("JUNK\x01\x00\x00\x00x"), 0)
	c := append(append(bytes.Clone(w[:12]), junk...), w[12:]...)
	binary.LittleEndian.PutUint32(c[4:8], uint32(len(c)-8))
	a, _ := ParsePCM16(w)
	b, err := ParsePCM16(c)
	if err != nil || !bytes.Equal(a.Samples, b.Samples) || a.Rate != b.Rate || a.Channels != b.Channels {
		t.Fatal(err)
	}
}

// Rust: ringtone.rs::sleeping_player
func TestSleepingPlayer(t *testing.T) {
	t.Skip("Rust #[ignore] subprocess fixture for the Linux pw-play/paplay cancellation tests; Go plays in-process through MyGo, there is no child process to kill")
}

// Rust: ringtone.rs::stop_kills_player_without_waiting_for_supervisor
func TestStopKillsPlayerWithoutWaitingForSupervisor(t *testing.T) {
	// Adapted: Stop must silence the backend promptly and must not wait for anything but the worker.
	b := &FakeBackend{}
	c := NewController(b, nil)
	defer c.Close()
	c.Set(true)
	eventually(t, b.Active)
	c.Stop()
	eventually(t, func() bool { return !b.Active() })
}

// Rust: ringtone.rs::stop_during_spawn_kills_child_before_audio_is_written
func TestStopDuringSpawnKillsChildBeforeAudioIsWritten(t *testing.T) {
	// Adapted: a Stop that arrives while Start is in flight leaves nothing playing, and the caller never blocks.
	b := &FakeBackend{BlockStart: make(chan struct{})}
	c := NewController(b, nil)
	defer c.Close()
	c.Set(true)
	done := make(chan struct{})
	go func() { c.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Stop blocked on a Start in flight")
	}
	b.BlockStart <- struct{}{}
	eventually(t, func() bool { return !b.Active() && !c.Playing() })
}

// new (no Rust test): PLAT-ringtone Start/stop storm under -race: no overlap, ends silent, caller never blocks.
func TestStartStopStorm(t *testing.T) {
	b := &FakeBackend{}
	c := NewController(b, nil)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				c.Set(i%2 == 0)
				if i%7 == 0 {
					c.Stop()
				}
			}
		}()
	}
	wg.Wait()
	c.Stop()
	eventually(t, func() bool { return !b.Active() && !c.Playing() })
	if _, _, ov := b.Counts(); ov != 0 {
		t.Fatalf("overlapping starts: %d", ov)
	}
	c.Close()
	if b.Active() {
		t.Fatal("Close left sound")
	}
}

// new (no Rust test): stop is idempotent and a failed start is reported once and retried on the next wish.
func TestStopIdempotentAndStartFailure(t *testing.T) {
	b := &FakeBackend{FailNext: true}
	var mu sync.Mutex
	errs := 0
	c := NewController(b, func(error) { mu.Lock(); errs++; mu.Unlock() })
	defer c.Close()
	c.Stop()
	c.Stop()
	c.Set(true)
	eventually(t, func() bool { mu.Lock(); defer mu.Unlock(); return errs == 1 })
	if c.Playing() {
		t.Fatal("playing after failure")
	}
	c.Set(true)
	eventually(t, b.Active)
	c.Stop()
	c.Stop()
	eventually(t, func() bool { return !b.Active() })
	if _, stops, _ := b.Counts(); stops != 1 {
		t.Fatalf("stops %d", stops)
	}
}

// new (no Rust test): Update follows present.ShouldRing (engine stopped never rings).
func TestUpdateFollowsShouldRing(t *testing.T) {
	b := &FakeBackend{}
	c := NewController(b, nil)
	defer c.Close()
	c.Update(state.NewAppState()) // engine not running: never rings
	time.Sleep(20 * time.Millisecond)
	if b.Active() {
		t.Fatal("rang with a stopped engine")
	}
}

// new (no Rust test): a ringing call starts the sound through present.ShouldRing, answering it stops the sound.
func TestUpdateStartsAndStopsWithTheCall(t *testing.T) {
	b := &FakeBackend{}
	c := NewController(b, nil)
	defer c.Close()
	s := state.NewAppState()
	s.Engine = state.EngineRunningStatus()
	s = state.Reduce(s, domain.CallStateEvent{Call: 2, Account: 1, State: domain.CallIncoming, Direction: domain.DirectionIncoming, RemoteURI: "sip:c@x"}, domain.Timestamp(0))
	c.Update(s)
	eventually(t, b.Active)
	s.MarkUserHandled(2)
	c.Update(s)
	eventually(t, func() bool { return !b.Active() })
}
