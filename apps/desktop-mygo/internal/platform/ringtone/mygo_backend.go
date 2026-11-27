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

// sink is where the backend gets its looping player and learns about device problems (real: mygoSink).
type sink interface {
	// newLoopingPlayer decodes lazily (once) and returns a new, not yet playing, looping player.
	newLoopingPlayer(wav []byte) (player, error)
	// deviceErr is why the last output open failed, nil if it did not. It is ASYNCHRONOUS and may describe an
	// earlier open: diagnostics only, never a Start result.
	deviceErr() error
}

type mygoSink struct{ sound *audio.Sound }

func (s *mygoSink) newLoopingPlayer(wav []byte) (player, error) {
	if s.sound == nil {
		if _, err := ParsePCM16(wav); err != nil {
			return nil, err
		}
		snd, err := audio.DecodeSound(wav)
		if err != nil {
			return nil, fmt.Errorf("ringtone: decode: %w", err)
		}
		s.sound = snd
	}
	p := s.sound.NewPlayer()
	p.SetLoop(true)
	return p, nil
}

func (*mygoSink) deviceErr() error { return audio.Err() }

// deviceCheckDelay is how long after Play the backend looks at the device state once (the open is asynchronous).
const deviceCheckDelay = 750 * time.Millisecond

// MyGoBackend plays WAV bytes in a loop through mygo/audio on the default output. COMPILE-CHECKED ONLY against the
// real device (never run there: it would make sound); the logic is tested through a fake sink. Start/Stop are
// called from the controller's worker goroutine only.
//
// State rule: b.player != nil exactly while a looping sound exists. Start returns nil as soon as the player was
// created and Play called; it returns an error only when no player exists (WAV rejected or decode failed, in which
// case nothing was created). It never returns audio.Err(): that value describes the PREVIOUS device open (MyGo
// opens the output asynchronously), so using it made the controller believe nothing played while a looping player
// existed that nothing would stop. A device that cannot be opened is reported through OnDeviceError instead (the
// player stays and is silent; MyGo retries the device every 2 s, so the ringtone starts if the device comes back).
type MyGoBackend struct {
	WAV []byte
	// OnDeviceError (optional) receives, once per Start and from a separate goroutine, the device error seen
	// deviceCheckDelay after Play if one is still reported. It may describe an earlier open.
	OnDeviceError func(error)

	mu     sync.Mutex
	s      sink
	player player
	gen    uint64
	delay  time.Duration // test override of deviceCheckDelay
}

var _ Backend = (*MyGoBackend)(nil)

func (b *MyGoBackend) sinkLocked() sink {
	if b.s == nil {
		b.s = &mygoSink{}
	}
	return b.s
}

// Start decodes the sound once (lazily) and starts a looping player. Idempotent while playing.
func (b *MyGoBackend) Start() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.player != nil {
		return nil
	}
	if len(b.WAV) > MaxWAVBytes {
		return errBadWAV
	}
	s := b.sinkLocked()
	p, err := s.newLoopingPlayer(b.WAV)
	if err != nil {
		return err
	}
	if p == nil {
		return errors.New("ringtone: no player")
	}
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
