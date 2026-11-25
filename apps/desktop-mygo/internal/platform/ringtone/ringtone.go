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

	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// Backend is the sound output seam. Start must be idempotent-safe (the controller never calls it twice in a row
// without Stop). Real: MyGoBackend; tests: FakeBackend.
type Backend interface {
	Start() error
	Stop()
}

// Controller drives a Backend from the ringing wish.
type Controller struct {
	b       Backend
	onError func(error)

	mu      sync.Mutex
	want    bool
	playing bool
	closed  bool
	wake    chan struct{}
	done    chan struct{}
}

// NewController starts the worker goroutine. onError (optional) receives backend start failures; the message must
// not be shown to the user as is (Rust: logged, never blocks call handling).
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

// Close stops the sound and ends the worker; waits for it.
func (c *Controller) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed, c.want = true, false
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	<-c.done
}

func (c *Controller) run() {
	defer close(c.done)
	for range c.wake {
		for {
			c.mu.Lock()
			want, playing, closed := c.want, c.playing, c.closed
			c.mu.Unlock()
			switch {
			case want && !playing:
				err := c.b.Start()
				c.mu.Lock()
				c.playing = err == nil
				c.mu.Unlock()
				if err != nil {
					if c.onError != nil {
						c.onError(err)
					}
					// Do not retry in a loop: the next Set(true) after a Set(false) tries again.
					c.mu.Lock()
					c.want = false
					c.mu.Unlock()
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

var errBadWAV = errors.New("the bundled ringtone is not a valid PCM16 WAV")

// ParsePCM16 accepts the bundled PCM16 WAVE format, skipping metadata chunks and their odd-byte padding (Rust `pcm`).
// Used to validate the embedded asset before handing it to the decoder.
func ParsePCM16(wav []byte) (PCM, error) {
	if len(wav) < 12 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return PCM{}, errBadWAV
	}
	length := uint64(binary.LittleEndian.Uint32(wav[4:8]))
	if length+8 > uint64(len(wav)) {
		return PCM{}, errBadWAV
	}
	wav = wav[:length+8]
	var (
		haveFmt         bool
		rate            uint32
		channels, align uint16
		samples         []byte
		haveData        bool
	)
	offset := uint64(12)
	for offset+8 <= uint64(len(wav)) {
		h := wav[offset : offset+8]
		size := uint64(binary.LittleEndian.Uint32(h[4:8]))
		start := offset + 8
		end := start + size
		if end > uint64(len(wav)) {
			return PCM{}, errBadWAV
		}
		data := wav[start:end]
		switch string(h[:4]) {
		case "fmt ":
			if len(data) >= 16 {
				tag := binary.LittleEndian.Uint16(data[0:2])
				channels = binary.LittleEndian.Uint16(data[2:4])
				rate = binary.LittleEndian.Uint32(data[4:8])
				align = binary.LittleEndian.Uint16(data[12:14])
				bits := binary.LittleEndian.Uint16(data[14:16])
				if tag != 1 || bits != 16 || channels == 0 || rate == 0 || uint32(channels)*2 != uint32(align) {
					return PCM{}, errBadWAV
				}
				haveFmt = true
			}
		case "data":
			samples, haveData = data, true
		}
		offset = end + size%2
	}
	if !haveFmt || !haveData || len(samples) == 0 || len(samples)%int(align) != 0 {
		return PCM{}, errBadWAV
	}
	return PCM{Samples: samples, Rate: rate, Channels: channels}, nil
}
