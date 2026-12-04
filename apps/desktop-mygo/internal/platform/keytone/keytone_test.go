package keytone

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"

	"dringgphone/desktop/resources"
)

// The bundled files: one per key, each decodes to a sound with a length. Decoding only: nothing is played and the audio
// device is never opened.
func TestBundledTonesDecode(t *testing.T) {
	files := resources.KeyTones()
	if len(files) != len(Keys) {
		t.Fatalf("%d bundled tones, want %d", len(files), len(Keys))
	}
	for _, r := range Keys {
		data, ok := files[r]
		if !ok || len(data) == 0 {
			t.Fatalf("no bundled tone for %q", r)
		}
		s, err := audio.DecodeSound(data)
		if err != nil {
			t.Fatalf("key %q: %v", r, err)
		}
		d := s.Duration()
		if d < 50*time.Millisecond || d > time.Second {
			t.Errorf("key %q lasts %v, want a short tone", r, d)
		}
		t.Logf("key %q: %v", r, d)
		if _, err := decodeMyGo(data); err != nil {
			t.Errorf("key %q: decodeMyGo: %v", r, err)
		}
	}
	if _, err := decodeMyGo([]byte("not a sound")); err == nil {
		t.Error("garbage decoded")
	}
}

type fakeTone struct {
	r   rune
	out chan<- rune
}

func (f fakeTone) play() { f.out <- f.r }

func fakeFiles() map[rune][]byte {
	m := map[rune][]byte{}
	for _, r := range Keys {
		m[r] = []byte(string(r))
	}
	return m
}

func TestPlayPlaysTheKeyOnTheWorkerAndIgnoresOtherRunes(t *testing.T) {
	out := make(chan rune, 16)
	var mu sync.Mutex
	decodes := 0
	m := &MyGo{Files: fakeFiles(), decode: func(b []byte) (tone, error) {
		mu.Lock()
		decodes++
		mu.Unlock()
		return fakeTone{r: []rune(string(b))[0], out: out}, nil
	}}
	if err := m.Preload(); err != nil {
		t.Fatal(err)
	}
	for _, r := range "5+a#" {
		m.Play(r)
	}
	for _, want := range "5#" {
		select {
		case got := <-out:
			if got != want {
				t.Fatalf("played %q, want %q", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%q was not played", want)
		}
	}
	select {
	case got := <-out:
		t.Fatalf("played %q, which has no tone", got)
	case <-time.After(50 * time.Millisecond):
	}
	_ = m.Preload()
	mu.Lock()
	defer mu.Unlock()
	if decodes != len(Keys) {
		t.Fatalf("%d decodes, want one per key (%d)", decodes, len(Keys))
	}
}

// Without a Preload the worker decodes before the first tone; a key whose file does not decode is silent, the others play.
func TestPlayWithoutPreloadAndWithABadFile(t *testing.T) {
	out := make(chan rune, 16)
	m := &MyGo{Files: fakeFiles(), decode: func(b []byte) (tone, error) {
		if string(b) == "7" {
			return nil, errors.New("bad")
		}
		return fakeTone{r: []rune(string(b))[0], out: out}, nil
	}}
	m.Play('7')
	m.Play('8')
	select {
	case got := <-out:
		if got != '8' {
			t.Fatalf("played %q, want 8", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("8 was not played")
	}
	if err := m.Preload(); err != nil {
		t.Fatalf("a second Preload decodes nothing and reports nothing: %v", err)
	}
	if err := (&MyGo{Files: fakeFiles(), decode: m.decode}).Preload(); err == nil {
		t.Fatal("the first Preload reports the bad file")
	}
}

// Play never waits for the worker: with the worker stuck in a tone, more tones than the queue holds are dropped.
func TestPlayNeverBlocks(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 64)
	m := &MyGo{Files: fakeFiles(), decode: func([]byte) (tone, error) { return blockTone{started: started, release: release}, nil }}
	defer close(release)
	done := make(chan struct{})
	go func() {
		for i := 0; i < 10*queueLen; i++ {
			m.Play('1')
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Play blocked")
	}
}

type blockTone struct {
	started chan<- struct{}
	release <-chan struct{}
}

func (b blockTone) play() { b.started <- struct{}{}; <-b.release }

func TestFake(t *testing.T) {
	f := &Fake{}
	_ = f.Preload()
	for _, r := range "1+*x" {
		f.Play(r)
	}
	if f.Played() != "1*" || f.Preloads() != 1 {
		t.Fatalf("played %q, preloads %d", f.Played(), f.Preloads())
	}
}
