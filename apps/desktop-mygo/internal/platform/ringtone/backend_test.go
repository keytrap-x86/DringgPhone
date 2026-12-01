package ringtone

import (
	"errors"
	"sync"
	"testing"
	"time"
)

type fakePlayer struct {
	mu            sync.Mutex
	plays, closes int
}

func (p *fakePlayer) Play()  { p.mu.Lock(); p.plays++; p.mu.Unlock() }
func (p *fakePlayer) Close() { p.mu.Lock(); p.closes++; p.mu.Unlock() }
func (p *fakePlayer) counts() (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.plays, p.closes
}

// fakeSound hands out fakePlayers; failNew makes player creation fail (a custom sound that cannot play).
type fakeSound struct {
	s       *fakeSink
	name    string
	failNew bool
}

func (f *fakeSound) newLoopingPlayer() (player, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	if f.failNew || f.s.newErr != nil {
		if f.s.newErr != nil {
			return nil, f.s.newErr
		}
		return nil, errors.New("player")
	}
	p := &fakePlayer{}
	f.s.players = append(f.s.players, p)
	f.s.names = append(f.s.names, f.name)
	return p, nil
}

func (f *fakeSound) duration() time.Duration { return time.Second }

type fakeSink struct {
	mu      sync.Mutex
	players []*fakePlayer
	names   []string // the sound each player was made from
	decodes int
	newErr  error
	devErr  error
	decGate chan struct{} // when set, decodeBuiltin waits for it to be closed
}

func (s *fakeSink) decodeBuiltin([]byte) (sound, error) {
	if s.decGate != nil {
		<-s.decGate
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.decodes++
	return &fakeSound{s: s, name: "builtin"}, nil
}

func (s *fakeSink) deviceErr() error { s.mu.Lock(); defer s.mu.Unlock(); return s.devErr }

func (s *fakeSink) snapshot() (decodes int, names []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.decodes, append([]string(nil), s.names...)
}

// M1: a stale device error never becomes the Start result; the player exists exactly while Start returned nil.
func TestBackendStartIgnoresAStaleDeviceError(t *testing.T) {
	s := &fakeSink{devErr: errors.New("stale open failure")}
	got := make(chan error, 2)
	b := &MyGoBackend{WAV: []byte("x"), s: s, delay: time.Millisecond, OnDeviceError: func(err error) { got <- err }}
	if err := b.Start(); err != nil {
		t.Fatalf("Start returned the device error: %v", err)
	}
	if err := b.Start(); err != nil || len(s.players) != 1 {
		t.Fatal("second Start must be a no-op", err, len(s.players))
	}
	select {
	case err := <-got:
		if err == nil {
			t.Fatal("nil error callback")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("device error not reported out of band")
	}
	b.Stop()
	if plays, closes := s.players[0].counts(); plays != 1 || closes != 1 {
		t.Fatalf("plays %d closes %d", plays, closes)
	}
	b.Stop() // idempotent
	if _, closes := s.players[0].counts(); closes != 1 {
		t.Fatal("closed twice")
	}
}

// M1: when Start fails no player exists and Stop is harmless; the device check of a stopped sound reports nothing.
func TestBackendStartFailureLeavesNoPlayerAndStaleCheckIsDropped(t *testing.T) {
	s := &fakeSink{newErr: errors.New("decode")}
	b := &MyGoBackend{WAV: []byte("x"), s: s}
	if err := b.Start(); err == nil {
		t.Fatal("expected error")
	}
	b.Stop()
	if len(s.players) != 0 {
		t.Fatal("player created")
	}
	s.newErr = nil
	s.devErr = errors.New("x")
	called := make(chan struct{}, 1)
	b = &MyGoBackend{WAV: []byte("x"), s: s, delay: 30 * time.Millisecond, OnDeviceError: func(error) { called <- struct{}{} }}
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	b.Stop() // before the delayed check
	select {
	case <-called:
		t.Fatal("reported an error for a sound that was already stopped")
	case <-time.After(150 * time.Millisecond):
	}
	if err := (&MyGoBackend{WAV: make([]byte, MaxWAVBytes+1), s: s}).Start(); err == nil {
		t.Fatal("oversized WAV accepted")
	}
}

// With the controller: a healthy player but a device error never makes the controller lose track of the sound.
func TestControllerWithBackendStaysInSyncWithTheDeviceError(t *testing.T) {
	s := &fakeSink{devErr: errors.New("stale")}
	b := &MyGoBackend{WAV: []byte("x"), s: s}
	c := NewController(b, func(error) { t.Error("device errors are not Start errors") })
	c.Set(true)
	eventually(t, c.Playing)
	c.Stop()
	eventually(t, func() bool { return !c.Playing() })
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if _, closes := s.players[0].counts(); closes != 1 {
		t.Fatalf("player not closed: %d", closes)
	}
}
