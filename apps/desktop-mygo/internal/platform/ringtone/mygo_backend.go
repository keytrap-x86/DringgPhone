package ringtone

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
)

// player is the part of audio.Player the backend uses (a seam for tests).
type player interface {
	Play()
	Close()
}

// sink is where the backend decodes the built-in ringtone and learns about device problems (real: mygoSink).
type sink interface {
	// decodeBuiltin decodes the built-in WAV into memory. It never plays and never opens the device.
	decodeBuiltin(wav []byte) (sound, error)
	// deviceErr is why the last output open failed, nil if it did not. It is ASYNCHRONOUS and may describe an
	// earlier open: diagnostics only, never a Start result.
	deviceErr() error
}

type mygoSink struct{}

func (*mygoSink) decodeBuiltin(wav []byte) (sound, error) {
	if _, err := ParsePCM16(wav); err != nil {
		return nil, err
	}
	snd, err := audio.DecodeSound(wav)
	if err != nil {
		return nil, fmt.Errorf("ringtone: decode: %w", err)
	}
	return mygoSound{s: snd}, nil
}

func (*mygoSink) deviceErr() error { return audio.Err() }

// Library is what the app uses of a backend that keeps its sounds in memory. *MyGoBackend and *FakeBackend
// implement it.
type Library interface {
	// Preload decodes the built-in ringtone now, so that Start never decodes. Idempotent, safe from any goroutine,
	// safe concurrently with Start.
	Preload() error
	// SetCustom makes d the ringtone of the NEXT Start (nil: the built-in one). A ring already playing keeps its
	// sound until it stops. The previous custom sound is released (no reference is kept once no player uses it).
	SetCustom(d *Decoded)
}

// deviceCheckDelay is how long after Play the backend looks at the device state once (the open is asynchronous).
const deviceCheckDelay = 750 * time.Millisecond

// MyGoBackend plays a ringtone in a loop through mygo/audio on the default output: the custom sound set by
// SetCustom, else the built-in WAV. COMPILE-CHECKED ONLY against the real device (never run there: it would make
// sound); the logic is tested through a fake sink. Start/Stop are called from the controller's worker goroutine
// only; Preload and SetCustom may be called from any goroutine.
//
// Decoding: the built-in WAV is decoded exactly once per backend, by Preload or by the first Start if Preload has not
// run (a call that rings before the preload finished still rings; Start waits for a Preload in flight instead of
// decoding twice). After that Start decodes nothing: it picks the sound, creates a looping player and plays. A failed
// decode is not remembered: Start returns the error and the next Start tries again.
//
// State rule: b.player != nil exactly while a looping sound exists. Start returns nil as soon as the player was
// created and Play called; it returns an error only when no player exists (WAV rejected or decode failed, in which
// case nothing was created). If a custom sound cannot make a player, the built-in one is used in the same Start (and a
// custom sound still plays if the built-in one could not be decoded). It
// never returns audio.Err(): that value describes the PREVIOUS device open (MyGo opens the output asynchronously),
// so using it made the controller believe nothing played while a looping player existed that nothing would stop. A
// device that cannot be opened is reported through OnDeviceError instead (the player stays and is silent; MyGo
// retries the device every 2 s, so the ringtone starts if the device comes back).
type MyGoBackend struct {
	WAV []byte
	// OnDeviceError (optional) receives, once per Start and from a separate goroutine, the device error seen
	// deviceCheckDelay after Play if one is still reported. It may describe an earlier open.
	OnDeviceError func(error)

	decMu   sync.Mutex // serializes the built-in decode; never held together with mu
	builtin sound      // guarded by decMu

	mu     sync.Mutex
	s      sink
	custom *Decoded
	player player
	gen    uint64
	delay  time.Duration // test override of deviceCheckDelay
}

var (
	_ Backend = (*MyGoBackend)(nil)
	_ Library = (*MyGoBackend)(nil)
)

func (b *MyGoBackend) sinkLocked() sink {
	if b.s == nil {
		b.s = &mygoSink{}
	}
	return b.s
}

// builtinSound returns the built-in sound, decoding it on first use. Concurrent callers wait for the one decode.
func (b *MyGoBackend) builtinSound() (sound, error) {
	b.mu.Lock()
	s := b.sinkLocked()
	b.mu.Unlock()
	b.decMu.Lock()
	defer b.decMu.Unlock()
	if b.builtin != nil {
		return b.builtin, nil
	}
	if len(b.WAV) > MaxWAVBytes {
		return nil, errBadWAV
	}
	snd, err := s.decodeBuiltin(b.WAV)
	if err != nil {
		return nil, err
	}
	if snd == nil {
		return nil, errors.New("ringtone: no sound")
	}
	b.builtin = snd
	return snd, nil
}

// Preload implements Library: decodes the built-in ringtone now.
func (b *MyGoBackend) Preload() error {
	_, err := b.builtinSound()
	return err
}

// SetCustom implements Library: a pointer swap that never waits for a playing sound.
func (b *MyGoBackend) SetCustom(d *Decoded) {
	b.mu.Lock()
	b.custom = d
	b.mu.Unlock()
}

// newPlayer asks a sound for a looping player, turning a panic or a nil player into an error.
func newPlayer(snd sound) (p player, err error) {
	defer func() {
		if r := recover(); r != nil {
			p, err = nil, fmt.Errorf("ringtone: player: %v", r)
		}
	}()
	p, err = snd.newLoopingPlayer()
	if err == nil && p == nil {
		err = errors.New("ringtone: no player")
	}
	return p, err
}

// Start starts a looping player of the custom or built-in sound. Idempotent while playing.
func (b *MyGoBackend) Start() error {
	b.mu.Lock()
	playing := b.player != nil
	b.mu.Unlock()
	if playing {
		return nil
	}
	builtin, berr := b.builtinSound() // decodes only when no Preload ran; waits for one in flight
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.player != nil {
		return nil
	}
	var p player
	if c := b.custom; c != nil && c.snd != nil {
		if cp, err := newPlayer(c.snd); err == nil {
			p = cp
		}
	}
	if p == nil { // no custom sound, or it cannot play: the built-in ringtone is the ultimate fallback
		if berr != nil {
			return berr
		}
		var err error
		if p, err = newPlayer(builtin); err != nil {
			return err
		}
	}
	s := b.sinkLocked()
	p.Play()
	b.player = p
	b.gen++
	gen := b.gen
	if cb := b.OnDeviceError; cb != nil {
		delay := b.delay
		if delay <= 0 {
			delay = deviceCheckDelay
		}
		go b.checkDevice(s, gen, delay, cb)
	}
	return nil
}

func (b *MyGoBackend) checkDevice(s sink, gen uint64, delay time.Duration, cb func(error)) {
	time.Sleep(delay)
	b.mu.Lock()
	current := b.player != nil && b.gen == gen
	b.mu.Unlock()
	if !current {
		return // stopped or restarted meanwhile: the error would describe a sound that is gone
	}
	if err := s.deviceErr(); err != nil {
		cb(err)
	}
}

// Stop closes the player; a no-op when nothing plays.
func (b *MyGoBackend) Stop() {
	b.mu.Lock()
	p := b.player
	b.player = nil
	b.gen++
	b.mu.Unlock()
	if p != nil {
		p.Close()
	}
}
