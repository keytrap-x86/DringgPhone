// Package keytone plays the short tone of a dial key (0-9, "*", "#") when the user builds a number, over the MyGo audio
// package on the system default output (MyGo has no output-device selection, as for the ringtone). It is feedback for the
// user only: nothing here reaches a call, and the tones sent to a call (DTMF) never pass through this package.
//
// Play never blocks and never decodes: the sounds are decoded once by Preload (or by the worker before the first tone if
// Preload did not run), and each tone is handed to one worker goroutine through a bounded queue. A tone that does not fit
// the queue is dropped: late feedback is worse than none.
package keytone

import (
	"fmt"
	"sync"

	"github.com/egoist/mygo/audio"
	// MP3: the bundled tones are MP3 files; the package registers its decoder with mygo/audio. Pure Go.
	_ "github.com/egoist/mygo/audio/mp3"
)

// Keys are the keys that have a tone, in pad order.
const Keys = "123456789*0#"

// IsKey reports whether r has a tone.
func IsKey(r rune) bool { return r >= '0' && r <= '9' || r == '*' || r == '#' }

// Player plays key tones. Real: *MyGo; tests: *Fake. Both methods are safe from any goroutine.
type Player interface {
	// Preload decodes the sounds now, so that the first tone is not late. It may take a moment: never on the UI goroutine.
	// It returns the first decoding error (the other keys still play).
	Preload() error
	// Play plays the tone of r once, over any tone still sounding. It returns at once; a rune without a tone is ignored.
	Play(r rune)
}

// tone is a decoded sound that can be played over itself (real: *audio.Sound through mygoTone; tests: fakes).
type tone interface{ play() }

type mygoTone struct{ s *audio.Sound }

func (t mygoTone) play() { t.s.Play() }

// decodeMyGo decodes one bundled file. A decoder panic is an error (the files are the app's own, but nothing here may
// take the app down for a sound).
func decodeMyGo(data []byte) (t tone, err error) {
	defer func() {
		if r := recover(); r != nil {
			t, err = nil, fmt.Errorf("keytone: decoder failure: %v", r)
		}
	}()
	s, err := audio.DecodeSound(data)
	if err != nil {
		return nil, fmt.Errorf("keytone: decode: %w", err)
	}
	if s.Duration() <= 0 {
		return nil, fmt.Errorf("keytone: the sound has no length")
	}
	return mygoTone{s: s}, nil
}

// queueLen is how many tones may wait for the worker; more are dropped.
const queueLen = 8

// MyGo plays the bundled tones through mygo/audio. COMPILE-CHECKED ONLY against the real device (never run there by a
// test: it would make sound); the logic is tested through a fake decoder. The zero value with Files set is ready.
type MyGo struct {
	// Files are the encoded sounds by key (resources.KeyTones()). Read only.
	Files map[rune][]byte

	once   sync.Once
	queue  chan rune
	mu     sync.Mutex
	tones  map[rune]tone
	loaded bool
	decode func([]byte) (tone, error) // test seam; nil: decodeMyGo
}

var _ Player = (*MyGo)(nil)

// Preload implements Player. Idempotent; concurrent callers wait for the one decode.
func (m *MyGo) Preload() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.loaded {
		return nil
	}
	dec := m.decode
	if dec == nil {
		dec = decodeMyGo
	}
	var first error
	tones := make(map[rune]tone, len(m.Files))
	for _, r := range Keys {
		data, ok := m.Files[r]
		if !ok {
			continue
		}
		t, err := dec(data)
		if err != nil {
			if first == nil {
				first = fmt.Errorf("key %q: %w", r, err)
			}
			continue
		}
		tones[r] = t
	}
	m.tones, m.loaded = tones, true
	return first
}

// Play implements Player.
func (m *MyGo) Play(r rune) {
	if !IsKey(r) {
		return
	}
	m.once.Do(func() {
		m.queue = make(chan rune, queueLen)
		go m.run()
	})
	select {
	case m.queue <- r:
	default: // the worker is behind (the output is opening, or the sounds are still being decoded): drop
	}
}

// run is the worker: the only goroutine that plays. It lives as long as the process.
func (m *MyGo) run() {
	for r := range m.queue {
		_ = m.Preload() // a no-op once loaded
		m.mu.Lock()
		t := m.tones[r]
		m.mu.Unlock()
		if t != nil {
			playSafely(t)
		}
	}
}

func playSafely(t tone) {
	defer func() { _ = recover() }()
	t.play()
}

// Fake records the tones asked for instead of playing them.
type Fake struct {
	mu       sync.Mutex
	played   []rune
	preloads int
	// PreloadErr is what Preload answers.
	PreloadErr error
}

var _ Player = (*Fake)(nil)

// Preload implements Player.
func (f *Fake) Preload() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.preloads++
	return f.PreloadErr
}

// Play implements Player.
func (f *Fake) Play(r rune) {
	if !IsKey(r) {
		return
	}
	f.mu.Lock()
	f.played = append(f.played, r)
	f.mu.Unlock()
}

// Played are the tones asked for so far, in order.
func (f *Fake) Played() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return string(f.played)
}

// Preloads is how many times Preload was called.
func (f *Fake) Preloads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.preloads
}
