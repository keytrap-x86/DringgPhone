package tray

import (
	"bytes"
	"image/png"
	"sync"
)

// FakeSurface records what the tray was told. The zero value is ready. Safe for concurrent use.
type FakeSurface struct {
	mu        sync.Mutex
	CreateErr error
	creates   int
	icons     int
	tips      int
	menus     int
	destroys  int
	last      []Entry
	onSelect  func(string)
	iconWidth int
	// blockCreate, when set, makes Create wait for it (NewTray waiting for app readiness); entered gets a value.
	blockCreate, entered chan struct{}
}

// BlockCreate makes Create wait for a value on ch (entered, buffered, is told when Create started waiting).
func (f *FakeSurface) BlockCreate(ch, entered chan struct{}) {
	f.mu.Lock()
	f.blockCreate, f.entered = ch, entered
	f.mu.Unlock()
}

// IconWidth is the pixel width of the PNG given to the last Create.
func (f *FakeSurface) IconWidth() int { f.mu.Lock(); defer f.mu.Unlock(); return f.iconWidth }

// Create implements Surface.
func (f *FakeSurface) Create(icon []byte, template bool, tooltip string, entries []Entry, onSelect func(string)) (Handle, error) {
	f.mu.Lock()
	block, entered := f.blockCreate, f.entered
	f.mu.Unlock()
	if block != nil {
		if entered != nil {
			entered <- struct{}{}
		}
		<-block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if cfg, err := png.DecodeConfig(bytes.NewReader(icon)); err == nil {
		f.iconWidth = cfg.Width
	}
	if f.CreateErr != nil {
		return nil, f.CreateErr
	}
	f.creates++
	f.last = entries
	f.onSelect = onSelect
	return fakeHandle{f}, nil
}

// Counts: Create, SetIcon, SetToolTip, SetMenu, Destroy calls.
func (f *FakeSurface) Counts() (creates, icons, tips, menus, destroys int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.creates, f.icons, f.tips, f.menus, f.destroys
}

// Select simulates the user choosing a menu item.
func (f *FakeSurface) Select(id string) {
	f.mu.Lock()
	fn := f.onSelect
	f.mu.Unlock()
	if fn != nil {
		fn(id)
	}
}

type fakeHandle struct{ f *FakeSurface }

func (h fakeHandle) SetIcon([]byte, bool) { h.f.mu.Lock(); h.f.icons++; h.f.mu.Unlock() }
func (h fakeHandle) SetToolTip(string)    { h.f.mu.Lock(); h.f.tips++; h.f.mu.Unlock() }
func (h fakeHandle) SetMenu(e []Entry)    { h.f.mu.Lock(); h.f.menus++; h.f.last = e; h.f.mu.Unlock() }
func (h fakeHandle) Destroy()             { h.f.mu.Lock(); h.f.destroys++; h.f.mu.Unlock() }
