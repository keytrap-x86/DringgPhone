package ringtone

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/resources"
)

func customOf(s *fakeSink, name string, fail bool) *Decoded {
	return &Decoded{snd: &fakeSound{s: s, name: name, failNew: fail}}
}

// The incoming-call guarantee: after Preload, any number of Start/Stop cycles decode nothing.
func TestPreloadDecodesOnceAndStartNeverDecodes(t *testing.T) {
	s := &fakeSink{}
	b := &MyGoBackend{WAV: []byte("x"), s: s}
	for range 3 {
		if err := b.Preload(); err != nil {
			t.Fatal(err)
		}
	}
	for range 5 {
		if err := b.Start(); err != nil {
			t.Fatal(err)
		}
		b.Stop()
	}
	if d, names := s.snapshot(); d != 1 || len(names) != 5 {
		t.Fatalf("decodes %d players %d", d, len(names))
	}
}

func TestStartWithoutPreloadStillRingsAndDecodesOnce(t *testing.T) {
	s := &fakeSink{}
	b := &MyGoBackend{WAV: []byte("x"), s: s}
	for range 3 {
		if err := b.Start(); err != nil {
			t.Fatal(err)
		}
		b.Stop()
	}
	if d, names := s.snapshot(); d != 1 || len(names) != 3 {
		t.Fatalf("decodes %d players %d", d, len(names))
	}
}

// A failed decode is not remembered: Start fails, the next one retries.
func TestFailedBuiltinDecodeIsRetried(t *testing.T) {
	s := &fakeSink{}
	b := &MyGoBackend{WAV: make([]byte, MaxWAVBytes+1), s: s}
	if err := b.Preload(); err == nil {
		t.Fatal("oversized built-in accepted")
	}
	if err := b.Start(); err == nil {
		t.Fatal("expected error")
	}
	b.WAV = []byte("x")
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	b.Stop()
}

// Preload in flight while Start runs: Start waits for it and nothing decodes twice (meaningful under -race).
func TestConcurrentPreloadAndStartDecodeOnce(t *testing.T) {
	for range 20 {
		s := &fakeSink{decGate: make(chan struct{})}
		b := &MyGoBackend{WAV: []byte("x"), s: s}
		var wg sync.WaitGroup
		errs := make(chan error, 3)
		for _, f := range []func() error{b.Preload, b.Start, b.Preload} {
			wg.Add(1)
			go func() { defer wg.Done(); errs <- f() }()
		}
		time.Sleep(time.Millisecond) // let them queue behind the gate
		close(s.decGate)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		b.Stop()
		if d, names := s.snapshot(); d != 1 || len(names) != 1 {
			t.Fatalf("decodes %d players %d", d, len(names))
		}
	}
}

func TestSetCustomChoosesTheNextStartOnly(t *testing.T) {
	s := &fakeSink{}
	b := &MyGoBackend{WAV: []byte("x"), s: s}
	if err := b.Preload(); err != nil {
		t.Fatal(err)
	}
	custom := customOf(s, "custom", false)
	b.SetCustom(custom)
	b.Start()
	b.Stop()
	b.SetCustom(nil)
	b.Start()
	b.Stop()
	// Set while playing: the running player is untouched, the next Start uses it.
	b.Start()
	b.SetCustom(custom)
	if plays, closes := s.players[2].counts(); plays != 1 || closes != 0 {
		t.Fatalf("running player disturbed: %d %d", plays, closes)
	}
	if err := b.Start(); err != nil { // idempotent while playing
		t.Fatal(err)
	}
	b.Stop()
	b.Start()
	b.Stop()
	_, names := s.snapshot()
	if want := []string{"custom", "builtin", "builtin", "custom"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("%v want %v", names, want)
	}
}

func TestSetCustomReleasesThePreviousSound(t *testing.T) {
	s := &fakeSink{}
	b := &MyGoBackend{WAV: []byte("x"), s: s}
	b.SetCustom(customOf(s, "a", false))
	b.SetCustom(nil)
	if b.custom != nil {
		t.Fatal("custom kept")
	}
}

func TestCustomPlayerFailureFallsBackToBuiltin(t *testing.T) {
	s := &fakeSink{}
	b := &MyGoBackend{WAV: []byte("x"), s: s}
	b.SetCustom(customOf(s, "custom", true))
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	if _, names := s.snapshot(); !reflect.DeepEqual(names, []string{"builtin"}) {
		t.Fatal(names)
	}
	if plays, _ := s.players[0].counts(); plays != 1 {
		t.Fatal("not playing")
	}
	b.Stop()
	// A zero Decoded (no sound) is ignored too.
	b.SetCustom(&Decoded{})
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	b.Stop()
}

func TestFakeBackendRecordsLibraryCalls(t *testing.T) {
	f := &FakeBackend{}
	var lib Library = f
	d := &Decoded{}
	lib.Preload()
	lib.SetCustom(d)
	lib.SetCustom(nil)
	if f.Preloads() != 1 || len(f.Customs()) != 2 || f.Customs()[0] != d || f.Custom() != nil {
		t.Fatal(f.Preloads(), f.Customs())
	}
	lib.SetCustom(d)
	if f.Custom() != d {
		t.Fatal("current custom")
	}
}

// wavBytes builds a WAV: tag/bits describe the samples, size is the data chunk's declared size.
func wavBytes(tag uint16, ch uint16, rate uint32, bits uint16, size uint32, payload []byte) []byte {
	le := binary.LittleEndian
	b := []byte("RIFF\x00\x00\x00\x00WAVEfmt ")
	b = le.AppendUint32(b, 16)
	b = le.AppendUint16(b, tag)
	b = le.AppendUint16(b, ch)
	b = le.AppendUint32(b, rate)
	b = le.AppendUint32(b, rate*uint32(ch)*uint32(bits/8))
	b = le.AppendUint16(b, ch*bits/8)
	b = le.AppendUint16(b, bits)
	b = append(b, "data"...)
	b = le.AppendUint32(b, size)
	return append(b, payload...)
}

func pcm16(rate uint32, seconds int) []byte {
	p := make([]byte, int(rate)*seconds*2)
	return wavBytes(1, 1, rate, 16, uint32(len(p)), p)
}

func TestDecodeCustom(t *testing.T) {
	over := MaxCustomBytes + 1
	rows := []struct {
		name string
		data []byte
		want error // nil: accepted
	}{
		{"pcm16", pcm16(8000, 2), nil},
		{"pcm16 stereo", wavBytes(1, 2, 8000, 16, 8000, make([]byte, 8000)), nil},
		{"8 bit", wavBytes(1, 1, 8000, 8, 8000, bytes.Repeat([]byte{128}, 8000)), nil},
		{"24 bit", wavBytes(1, 1, 8000, 24, 6000, make([]byte, 6000)), nil},
		{"float32", wavBytes(3, 1, 8000, 32, 16000, make([]byte, 16000)), nil},
		{"float64", wavBytes(3, 1, 8000, 64, 16000, make([]byte, 16000)), nil},
		{"exactly the duration cap", pcm16(8000, 60), nil},
		{"empty", nil, ErrUnsupported},
		{"garbage", bytes.Repeat([]byte{0xde, 0xad}, 100), ErrUnsupported},
		{"text file", []byte("this is not a ringtone, it is a letter\n"), ErrUnsupported},
		{"truncated header", pcm16(8000, 1)[:20], ErrUnsupported},
		{"only RIFF", []byte("RIFF"), ErrUnsupported},
		{"no data chunk", pcm16(8000, 1)[:36], ErrUnsupported},
		{"zero-length sound", wavBytes(1, 1, 8000, 16, 0, nil), ErrUnsupported},
		{"unsupported encoding (a-law)", wavBytes(6, 1, 8000, 8, 8, make([]byte, 8)), ErrUnsupported},
		{"file over MaxCustomBytes", make([]byte, over), ErrTooLarge},
		{"61 s header and data", pcm16(8000, 61), ErrTooLarge},
		{"header claims 1 hour, data tiny", wavBytes(1, 1, 8000, 16, 8000*2*3600, make([]byte, 100)), ErrTooLarge},
		{"streamed size 0xffffffff and short", wavBytes(1, 1, 8000, 16, 0xffffffff, make([]byte, 1000)), nil},
		{"streamed size 0xffffffff and long", wavBytes(1, 1, 8000, 16, 0xffffffff, make([]byte, 8000*2*61)), ErrTooLarge},
		{"streamed size 0 and long", wavBytes(1, 1, 8000, 16, 0, make([]byte, 8000*2*61)), ErrTooLarge},
	}
	for _, r := range rows {
		d, err := DecodeCustom(r.data)
		switch {
		case r.want == nil && (err != nil || d == nil || d.Duration() <= 0 || d.Duration() > MaxCustomDuration):
			t.Errorf("%s: %v %v", r.name, d, err)
		case r.want != nil && (!errors.Is(err, r.want) || d != nil):
			t.Errorf("%s: err=%v want %v", r.name, err, r.want)
		}
	}
	if d, _ := DecodeCustom(pcm16(8000, 2)); d.Duration() != 2*time.Second {
		t.Fatal(d.Duration())
	}
	var nilD *Decoded
	if nilD.Duration() != 0 {
		t.Fatal("nil duration")
	}
}

// Random mutations of a valid header (and a few sizes) never panic and never return an unclassified error.
func TestDecodeCustomSurvivesMutatedHeaders(t *testing.T) {
	base := pcm16(8000, 1)
	rng := rand.New(rand.NewSource(1))
	for i := range 20000 {
		b := bytes.Clone(base)
		for range 1 + rng.Intn(4) {
			b[rng.Intn(48)] = byte(rng.Intn(256))
		}
		if i%7 == 0 {
			b = b[:rng.Intn(len(b))]
		}
		d, err := DecodeCustom(b)
		if err == nil && (d == nil || d.Duration() <= 0 || d.Duration() > MaxCustomDuration) {
			t.Fatalf("accepted %x: %v", b[:48], d)
		}
		if err != nil && !errors.Is(err, ErrUnsupported) && !errors.Is(err, ErrTooLarge) {
			t.Fatalf("unclassified error %v for %x", err, b[:min(48, len(b))])
		}
	}
}

// The real bundled asset goes through the real sink path used by Preload (decode only: nothing is played).
func TestBundledRingtonePreloadsThroughTheRealSink(t *testing.T) {
	b := &MyGoBackend{WAV: resources.RingtoneWAV}
	if err := b.Preload(); err != nil {
		t.Fatal(err)
	}
	if b.builtin == nil || b.builtin.duration() <= 0 {
		t.Fatal("no built-in sound")
	}
	p, err := b.builtin.newLoopingPlayer() // creates a player without opening the device; never Play()ed
	if err != nil || p == nil {
		t.Fatal(err)
	}
	p.Close()
	// A real custom sound is accepted by SetCustom too.
	d, err := DecodeCustom(resources.RingtoneWAV)
	if err != nil {
		t.Fatal(err)
	}
	b.SetCustom(d)
}

// A custom sound still rings when the built-in one cannot be decoded; without a custom sound that Start fails.
func TestCustomPlaysWhenBuiltinCannotBeDecoded(t *testing.T) {
	s := &fakeSink{}
	b := &MyGoBackend{WAV: make([]byte, MaxWAVBytes+1), s: s}
	if err := b.Start(); err == nil {
		t.Fatal("an undecodable built-in ringtone started")
	}
	b.SetCustom(customOf(s, "mine", false))
	if err := b.Start(); err != nil {
		t.Fatalf("the custom sound did not play: %v", err)
	}
	b.Stop()
}

// repoMP3 is the repository's own MP3 of the ringtone (assets/audio, the file the bundled WAV was decoded from).
func repoMP3(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "assets", "audio", "ringtone.mp3"))
	if err != nil {
		t.Fatalf("the repository's MP3 fixture: %v", err)
	}
	return data
}

// An MP3 is accepted as a custom ringtone: it decodes to about the length of the bundled WAV it was the source of, and a
// player can be made from it (never played here).
func TestDecodeCustomAcceptsMP3(t *testing.T) {
	d, err := DecodeCustom(repoMP3(t))
	if err != nil {
		t.Fatal(err)
	}
	wav, err := DecodeCustom(resources.RingtoneWAV)
	if err != nil {
		t.Fatal(err)
	}
	if diff := d.Duration() - wav.Duration(); diff < -200*time.Millisecond || diff > 200*time.Millisecond {
		t.Fatalf("MP3 %v, WAV %v", d.Duration(), wav.Duration())
	}
	p, err := newPlayer(d.snd)
	if err != nil {
		t.Fatal(err)
	}
	p.Close()
}

// Damaged MP3 data never panics and is never something else than accepted, unsupported or too large.
func TestDecodeCustomSurvivesDamagedMP3(t *testing.T) {
	good := repoMP3(t)
	rng := rand.New(rand.NewSource(7))
	inputs := [][]byte{[]byte("ID3"), []byte("ID3\x04\x00\x00\x00\x00\x00\x00"), {0xff, 0xfb}, good[:100], good[:len(good)/2], append([]byte("ID3\x03\x00\x00\x7f\x7f\x7f\x7f"), good[:2000]...)}
	for range 60 {
		m := append([]byte(nil), good[:8192]...)
		for range 1 + rng.Intn(40) {
			m[rng.Intn(len(m))] = byte(rng.Intn(256))
		}
		inputs = append(inputs, m)
	}
	for i, in := range inputs {
		if _, err := DecodeCustom(in); err != nil && !errors.Is(err, ErrUnsupported) && !errors.Is(err, ErrTooLarge) {
			t.Fatalf("input %d: unclassified error %v", i, err)
		}
	}
}
