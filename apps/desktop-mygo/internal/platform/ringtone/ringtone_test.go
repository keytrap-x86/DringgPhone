package ringtone

import (
	"bytes"
	"encoding/binary"
	"errors"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/resources"

	"github.com/egoist/mygo/audio"
)

func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	end := time.Now().Add(5 * time.Second)
	for {
		if cond() { // evaluated once per round: a condition that flips must not be re-read after it held
			return
		}
		if !time.Now().Before(end) {
			t.Fatal("condition not reached")
		}
		time.Sleep(time.Millisecond)
	}
}

// Rust: ringtone.rs::embedded_ringtone_is_nonempty_pcm16
// PLAT-143: the ringtone is a nonempty embedded PCM16 asset.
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

// waitEntered waits until the worker is inside Start (never blocks forever).
func waitEntered(t *testing.T, ch chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("the worker never entered Start")
	}
}

// Rust: ringtone.rs::stop_during_spawn_kills_child_before_audio_is_written
func TestStopDuringSpawnKillsChildBeforeAudioIsWritten(t *testing.T) {
	// Adapted: a Stop that arrives while Start is in flight leaves nothing playing, and the caller never blocks.
	b := &FakeBackend{BlockStart: make(chan struct{}), Entered: make(chan struct{}, 1)}
	c := NewController(b, nil)
	defer c.Close()
	c.Set(true)
	waitEntered(t, b.Entered) // Start is now in flight: the Stop below really arrives during it
	done := make(chan struct{})
	go func() { c.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Stop blocked on a Start in flight")
	}
	select {
	case b.BlockStart <- struct{}{}:
	case <-time.After(5 * time.Second):
		t.Fatal("Start never released")
	}
	// The Start that was in flight completes (the sound did start) and the worker then silences it: wait for the
	// Stop, not for the transient "nothing yet" state before Start returned.
	eventually(t, func() bool { _, stops, _ := b.Counts(); return stops >= 1 && !b.Active() && !c.Playing() })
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

// new (no Rust test): stop is idempotent and a failed start is reported once and retried on the next false -> true
// transition (not on every state change).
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
	c.Set(true) // same wish again: no new attempt
	c.Set(true)
	time.Sleep(30 * time.Millisecond)
	if b.Attempts() != 1 {
		t.Fatalf("retried without a false -> true transition: %d attempts", b.Attempts())
	}
	c.Set(false)
	c.Set(true)
	eventually(t, b.Active)
	c.Stop()
	c.Stop()
	eventually(t, func() bool { return !b.Active() })
}

// new: a broken backend is not retried on every state change; one attempt per false -> true transition.
func TestBrokenBackendIsNotRetriedWithoutBound(t *testing.T) {
	b := &FakeBackend{FailAlways: true}
	var mu sync.Mutex
	errs := 0
	c := NewController(b, func(error) { mu.Lock(); errs++; mu.Unlock() })
	defer c.Close()
	for i := 0; i < 50; i++ {
		c.Set(true)
	}
	eventually(t, func() bool { mu.Lock(); defer mu.Unlock(); return errs == 1 })
	time.Sleep(30 * time.Millisecond)
	if b.Attempts() != 1 {
		t.Fatalf("attempts %d", b.Attempts())
	}
	c.Set(false)
	c.Set(true)
	eventually(t, func() bool { mu.Lock(); defer mu.Unlock(); return errs == 2 })
	if b.Attempts() != 2 {
		t.Fatalf("attempts %d", b.Attempts())
	}
}

// new: M1 fake reproducing "Start plays but returns a stale error": the controller must not believe the sound does
// not play while it does: it silences the backend (safety net) and reports the error once.
func TestStartReturningAStaleErrorWhilePlayingEndsSilent(t *testing.T) {
	b := &FakeBackend{StaleErrorWhilePlaying: true}
	var mu sync.Mutex
	errs := 0
	c := NewController(b, func(error) { mu.Lock(); errs++; mu.Unlock() })
	defer c.Close()
	c.Set(true)
	eventually(t, func() bool { mu.Lock(); defer mu.Unlock(); return errs == 1 })
	eventually(t, func() bool { return !b.Active() })
	if c.Playing() {
		t.Fatal("controller believes it plays")
	}
}

// new: a Set(true) that arrives during a failing Start is kept; if a false wish came in between, the new true
// wish is attempted again (it is a new transition), otherwise it is not.
func TestSetTrueDuringFailingStartIsNotWiped(t *testing.T) {
	b := &FakeBackend{FailNext: true, BlockStart: make(chan struct{}), Entered: make(chan struct{}, 4)}
	c := NewController(b, nil)
	defer c.Close()
	c.Set(true)
	waitEntered(t, b.Entered)
	c.Set(false)
	c.Set(true)                // arrives during Start
	b.BlockStart <- struct{}{} // first Start fails (FailNext)
	waitEntered(t, b.Entered)  // the kept wish is attempted again
	b.BlockStart <- struct{}{} // second succeeds
	eventually(t, b.Active)
	if !c.Playing() {
		t.Fatal("not playing")
	}
}

// new: Close is bounded (a stuck backend), idempotent, and leaves the sound off.
func TestCloseIsBoundedAndIdempotent(t *testing.T) {
	defer shortenCloseTimeout(200 * time.Millisecond)()
	b := &FakeBackend{BlockStart: make(chan struct{}), Entered: make(chan struct{}, 1)}
	c := NewController(b, nil)
	c.Set(true)
	waitEntered(t, b.Entered) // worker stuck inside Start
	start := time.Now()
	if err := c.Close(); !errors.Is(err, ErrCloseTimeout) {
		t.Fatalf("expected the timeout, got %v", err)
	}
	if d := time.Since(start); d < closeTimeout-100*time.Millisecond || d > closeTimeout+2*time.Second {
		t.Fatalf("not bounded: %v", d)
	}
	if err := c.Close(); err != nil {
		t.Fatal("double Close:", err)
	}
	b.BlockStart <- struct{}{} // the abandoned worker finishes and silences the sound by itself
	eventually(t, func() bool { return !b.Active() })

	b2 := &FakeBackend{}
	c2 := NewController(b2, nil)
	c2.Set(true)
	eventually(t, b2.Active)
	if err := c2.Close(); err != nil || b2.Active() {
		t.Fatal(err, b2.Active())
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

// new: ParsePCM16 versus the MyGo decoder for the listed cases.
func TestParsePCM16AgreesWithTheMyGoDecoder(t *testing.T) {
	le := binary.LittleEndian
	fmtChunk := func(tag uint16, ch uint16, rate uint32, bits uint16, ext bool) []byte {
		n := 16
		if ext {
			n = 40
		}
		b := make([]byte, 8+n)
		copy(b, "fmt ")
		le.PutUint32(b[4:], uint32(n))
		le.PutUint16(b[8:], tag)
		le.PutUint16(b[10:], ch)
		le.PutUint32(b[12:], rate)
		le.PutUint16(b[20:], ch*bits/8)
		le.PutUint16(b[22:], bits)
		if ext {
			le.PutUint16(b[16:], 22) // cbSize
			le.PutUint16(b[32:], 1)  // sub-format tag at data offset 24
		}
		return b
	}
	dataChunk := func(size uint32, payload []byte) []byte {
		b := make([]byte, 8, 8+len(payload))
		copy(b, "data")
		le.PutUint32(b[4:], size)
		return append(b, payload...)
	}
	file := func(parts ...[]byte) []byte {
		b := []byte("RIFF\x00\x00\x00\x00WAVE")
		for _, p := range parts {
			b = append(b, p...)
		}
		return b
	}
	pcm := make([]byte, 8)
	std := fmtChunk(1, 1, 8000, 16, false)
	rows := []struct {
		name string
		wav  []byte
		ok   bool // ParsePCM16 accepts (the pre-check subset)
		mygo bool // MyGo's decoder accepts (audio.DecodeSound; decoding only, nothing is played)
	}{
		{"plain", file(std, dataChunk(8, pcm)), true, true},
		{"extensible PCM", file(fmtChunk(0xfffe, 2, 8000, 16, true), dataChunk(8, pcm)), true, true},
		{"extensible tag without room for a sub-format", file(fmtChunk(0xfffe, 2, 8000, 16, false), dataChunk(8, pcm)), false, false},
		{"streamed data size 0xffffffff", file(std, dataChunk(0xffffffff, pcm)), true, true},
		{"streamed data size 0", file(std, dataChunk(0, pcm)), true, true},
		{"data before fmt", file(dataChunk(8, pcm), std), false, false},
		{"data size beyond input (stricter on purpose)", file(std, dataChunk(100, pcm)), false, true},
		{"float (outside the subset)", file(fmtChunk(3, 1, 8000, 32, false), dataChunk(8, pcm)), false, true},
		{"24 bit (outside the subset)", file(fmtChunk(1, 1, 8000, 24, false), dataChunk(6, pcm[:6])), false, true},
		{"zero channels", file(fmtChunk(1, 0, 8000, 16, false), dataChunk(8, pcm)), false, false},
		{"zero rate", file(fmtChunk(1, 1, 0, 16, false), dataChunk(8, pcm)), false, false},
		{"no whole frame (empty sound: stricter on purpose)", file(fmtChunk(1, 2, 8000, 16, false), dataChunk(3, pcm[:3])), false, true},
		{"empty data (stricter on purpose)", file(std, dataChunk(0, nil)), false, true},
		{"chunks after data are not read", file(std, dataChunk(8, pcm), []byte("JUNK\xff\xff\xff\x7fx")), true, true},
		{"odd metadata chunk padded", file([]byte("LIST\x01\x00\x00\x00x\x00"), std, dataChunk(8, pcm)), true, true},
		{"no data chunk", file(std), false, false},
		{"oversize (cap)", append(file(std, dataChunk(0, nil)), make([]byte, MaxWAVBytes)...), false, true},
	}
	for _, r := range rows {
		_, err := ParsePCM16(r.wav)
		if (err == nil) != r.ok {
			t.Errorf("%s: ParsePCM16 err=%v want ok=%v", r.name, err, r.ok)
		}
		_, merr := audio.DecodeSound(r.wav)
		if (merr == nil) != r.mygo {
			t.Errorf("%s: MyGo decoder err=%v want ok=%v", r.name, merr, r.mygo)
		}
		if err == nil && merr != nil {
			t.Errorf("%s: ParsePCM16 accepted what MyGo rejects: %v", r.name, merr)
		}
	}
	// A trailing partial frame is dropped like MyGo's floor.
	p, err := ParsePCM16(file(fmtChunk(1, 2, 8000, 16, false), dataChunk(7, pcm[:7])))
	if err != nil || len(p.Samples) != 4 {
		t.Fatal(err, len(p.Samples))
	}
}

func shortenCloseTimeout(d time.Duration) (restore func()) {
	old := closeTimeout
	closeTimeout = d
	return func() { closeTimeout = old }
}

// new: the bundled asset passes the pre-check AND MyGo's real decoder (decode only, nothing is played).
// PLAT-143: the actual embedded asset decodes without opening an audio device.
func TestEmbeddedRingtoneDecodesWithMyGo(t *testing.T) {
	if _, err := ParsePCM16(resources.RingtoneWAV); err != nil {
		t.Fatal(err)
	}
	if s, err := audio.DecodeSound(resources.RingtoneWAV); err != nil || s.Duration() <= 0 {
		t.Fatal(err)
	}
}
