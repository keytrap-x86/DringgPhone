package ringtone

import (
	"fmt"
	"sync"

	"github.com/egoist/mygo/audio"
)

// MyGoBackend plays WAV bytes in a loop through mygo/audio on the default output. COMPILE-CHECKED ONLY: never run
// in tests (it would make sound). Start/Stop are called from the controller's worker goroutine only.
type MyGoBackend struct {
	WAV []byte

	mu     sync.Mutex
	sound  *audio.Sound
	player *audio.Player
}

var _ Backend = (*MyGoBackend)(nil)

// Start decodes the sound once (lazily) and starts a looping player.
func (b *MyGoBackend) Start() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.player != nil {
		return nil
	}
	if b.sound == nil {
		if _, err := ParsePCM16(b.WAV); err != nil {
			return err
		}
		s, err := audio.DecodeSound(b.WAV)
		if err != nil {
			return fmt.Errorf("ringtone: decode: %w", err)
		}
		b.sound = s
	}
	p := b.sound.NewPlayer()
	p.SetLoop(true)
	p.Play()
	b.player = p
	return audio.Err() // non-nil: not the system output (no device); the player is then silent
}

// Stop closes the player; a no-op when nothing plays.
func (b *MyGoBackend) Stop() {
	b.mu.Lock()
	p := b.player
	b.player = nil
	b.mu.Unlock()
	if p != nil {
		p.Close()
	}
}
