// Package ringtone plays the looping incoming-call ringtone (ported from Rust `ringtone.rs`) over the MyGo audio
// package on the system default output. MyGo v0.10.0 has no output-device selection: the ringtone follows the OS
// default device, as the Rust app did ("the operating system's default playback device, independently of the SIP
// speaker selection", ADR 0015); only the mechanism differs (Rust: WinMM PlaySound / pw-play / silent on macOS;
// here: one MyGo player on every OS, so macOS now rings too).
//
// Controller is the policy-free driver: the app calls Update(state) after every state change and the controller
// turns present.ShouldRing into start/stop. Goroutines: Update/Set/Stop never block (they record the wish and wake
// one worker goroutine, which is the only caller of the Backend). Stop is idempotent; rapid start/stop coalesce to
// the last wish; the backend is never started twice (no overlap).
package ringtone

import (
	"encoding/binary"
	"errors"
	"sync"
	"time"

	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// CloseTimeout bounds Close: the worker is waited for at most this long (see Close).
const CloseTimeout = 2 * time.Second

// closeTimeout is the value in force (a variable only so that tests can shorten it).
var closeTimeout = CloseTimeout

// ErrCloseTimeout is returned by Close when the worker did not end within CloseTimeout and was abandoned.
var ErrCloseTimeout = errors.New("ringtone: worker did not stop in time; abandoned")

// Backend is the sound output seam. Real: MyGoBackend; tests: FakeBackend.
//
// Contract (the controller relies on it, and enforces the part it can):
//   - Start returns nil if and only if a looping sound now exists that Stop will silence. The controller never
//     calls Start twice in a row without a Stop between.
//   - Start must NOT return an asynchronous or stale device error (MyGo: audio.Err() describes the PREVIOUS device
//     open, the open is asynchronous). Device errors are reported out of band by the backend itself.
//   - If Start returns an error nothing is playing. As a safety net the controller calls Stop after every failed
//     Start, so a backend that broke this rule still ends silent.
type Backend interface {
	Start() error
	Stop()
}

// Controller drives a Backend from the ringing wish.
//
// Failure rule (documented behaviour): when Start fails, the error is reported once to onError and the controller
// does NOT retry on later state changes while the wish stays "ring". A new attempt is made only after the wish went
// through false (Set(false) / Stop) and became true again. A Set(true) that arrives while a failing Start is in
// flight is kept (it is not wiped), and, if a Set(false) also arrived during that Start, the new true wish is
// attempted once more. So a broken backend costs one attempt per false -> true transition the caller makes, never one
// per state change.
type Controller struct {
	b       Backend
	onError func(error)

	mu      sync.Mutex
	want    bool
	playing bool
	closed  bool
	// failed: the last Start failed and no false wish was recorded since.
	failed bool
	// falseGen counts recorded false wishes.
	falseGen uint64
	wake     chan struct{}
	done     chan struct{}
}

// NewController starts the worker goroutine. onError (optional) receives backend start failures, on the worker
// goroutine; the message must not be shown to the user as is (Rust: logged, never blocks call handling).
func NewController(b Backend, onError func(error)) *Controller {
	c := &Controller{b: b, onError: onError, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go c.run()
	return c
}

// Update applies present.ShouldRing(s).
func (c *Controller) Update(s *state.AppState) { c.Set(present.ShouldRing(s)) }

// Set records whether the ringtone should play. Never blocks.
func (c *Controller) Set(ring bool) {
	c.mu.Lock()
	if !ring {
		c.falseGen++
		c.failed = false
	}
	c.want = ring
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// Stop is Set(false).
func (c *Controller) Stop() { c.Set(false) }

// Playing reports whether the backend is started (after the worker caught up).
func (c *Controller) Playing() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.playing }

// Close stops the sound and ends the worker. It waits for the worker at most CloseTimeout and then returns
// ErrCloseTimeout, abandoning the worker (it ends by itself when its backend call returns). Safe to call twice (the
// second call returns nil at once). Do not call it from the MyGo main thread if the backend marshals calls to it;
// from there it returns after the bound.
func (c *Controller) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed, c.want = true, false
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	t := time.NewTimer(closeTimeout)
	defer t.Stop()
	select {
	case <-c.done:
		return nil
	case <-t.C:
		return ErrCloseTimeout
	}
}

func (c *Controller) run() {
	defer close(c.done)
	for range c.wake {
		for {
			c.mu.Lock()
			want, playing, closed, failed, gen := c.want, c.playing, c.closed, c.failed, c.falseGen
			c.mu.Unlock()
			switch {
			case want && !playing && !failed:
				err := c.b.Start()
				if err != nil {
					c.b.Stop() // safety net: nothing may keep playing after a failed Start
				}
				c.mu.Lock()
				c.playing = err == nil
				// Not "failed" when a false wish arrived during Start: the wish is a new one.
				c.failed = err != nil && c.falseGen == gen
				c.mu.Unlock()
				if err != nil && c.onError != nil {
					c.onError(err)
				}
				continue // re-read the wish: it may have changed during Start
			case !want && playing:
				c.b.Stop()
				c.mu.Lock()
				c.playing = false
				c.mu.Unlock()
				continue
			}
			if closed {
				return
			}
			break
		}
	}
}

// PCM is the audio of a PCM16 WAV file.
type PCM struct {
	Samples  []byte
	Rate     uint32
	Channels uint16
}

var errBadWAV = errors.New("the ringtone is not a valid PCM16 WAV")

// MaxWAVBytes caps the input of ParsePCM16 and of the backend (a ringtone is a few hundred KB; MyGo decodes the
// whole sound into memory).
const MaxWAVBytes = 16 << 20

// maxFmtChunk is MyGo's own limit for the fmt chunk (audio/wav.go: size > 1<<16 is rejected).
const maxFmtChunk = 1 << 16

// ParsePCM16 is a PRE-CHECK of the bundled ringtone, not a decoder. It accepts a subset of what MyGo's WAV decoder
// (mygo/audio/wav.go, v0.10.0) accepts, so that an asset it passes is never rejected by MyGo for a reason it knows:
//   - the RIFF size field is ignored (MyGo ignores it); chunks are walked from offset 12, padded to even sizes,
//     unknown chunks skipped, and the walk stops at the FIRST data chunk (later chunks are not read);
//   - fmt must come before data (MyGo rejects data first), 16 <= size <= 65536 bytes; tag 1 (PCM) or 0xFFFE
//     (WAVE_FORMAT_EXTENSIBLE, size >= 40, PCM sub-format at offset 24); only 16-bit integer samples (MyGo also
//     takes 8/24/32-bit and float: out of scope for the bundled asset); channels >= 1, rate >= 1; the block align is
//     not checked (MyGo derives the frame size from channels*bits);
//   - data size 0 or 0xFFFFFFFF means a streamed file: the data runs to the end of the input (MyGo: length unknown);
//     otherwise the chunk must lie completely inside the input (STRICTER than MyGo, which would play a truncated
//     file: a truncated bundled asset is a build error);
//   - at least one whole frame of data; a trailing partial frame is dropped (MyGo floors the frame count);
//   - input longer than MaxWAVBytes is rejected.
func ParsePCM16(wav []byte) (PCM, error) {
	if len(wav) < 12 || len(wav) > MaxWAVBytes || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return PCM{}, errBadWAV
	}
	var (
		haveFmt  bool
		rate     uint32
		channels uint16
	)
	offset := uint64(12)
	for offset+8 <= uint64(len(wav)) {
		h := wav[offset : offset+8]
		size := uint64(binary.LittleEndian.Uint32(h[4:8]))
		start := offset + 8
		switch string(h[:4]) {
		case "fmt ":
			if size < 16 || size > maxFmtChunk || start+size > uint64(len(wav)) {
				return PCM{}, errBadWAV
			}
			data := wav[start : start+size]
			tag := binary.LittleEndian.Uint16(data[0:2])
			channels = binary.LittleEndian.Uint16(data[2:4])
			rate = binary.LittleEndian.Uint32(data[4:8])
			bits := binary.LittleEndian.Uint16(data[14:16])
			if tag == 0xfffe && size >= 40 {
				tag = binary.LittleEndian.Uint16(data[24:26])
			}
			if tag != 1 || bits != 16 || channels == 0 || rate == 0 {
				return PCM{}, errBadWAV
			}
			haveFmt = true
		case "data":
			if !haveFmt {
				return PCM{}, errBadWAV
			}
			end := start + size
			if size == 0 || size == 0xffffffff {
				end = uint64(len(wav))
			} else if end > uint64(len(wav)) {
				return PCM{}, errBadWAV
			}
			samples := wav[start:end]
			frame := int(channels) * 2
			samples = samples[:len(samples)/frame*frame]
			if len(samples) == 0 {
				return PCM{}, errBadWAV
			}
			return PCM{Samples: samples, Rate: rate, Channels: channels}, nil
		}
		offset = start + size + size%2
	}
	return PCM{}, errBadWAV
}
