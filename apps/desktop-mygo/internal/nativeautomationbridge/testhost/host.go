// Package testhost attaches real MyGo native Content to a memory-only surface.
// It is imported by tests only, never by the DringgPhone executable. Unlike
// ui.Tester it exercises the actual windowHost/surface.Conn dispatch path.
package testhost

import (
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/surface"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type memorySurface struct {
	platform.Surface // unsupported operations fail; no native backend is constructed
	w, h             float64
	requested        atomic.Bool
	hidden           atomic.Bool
}

func (*memorySurface) Native() platform.SurfaceNative           { return platform.SurfaceNative{} }
func (s *memorySurface) Size() (float64, float64, float64)      { return s.w, s.h, 1 }
func (s *memorySurface) RequestFrame()                          { s.requested.Store(true) }
func (*memorySurface) RefreshRate() float64                     { return 0 }
func (*memorySurface) PresentPixels([]byte, int, int, int)      {}
func (*memorySurface) SetCursor(platform.Cursor)                {}
func (*memorySurface) SetTextInput(platform.TextInputState)     {}
func (*memorySurface) UpdateAccessibility(*platform.AccessTree) {}
func (*memorySurface) SetDropFormats([]transfer.Format)         {}
func (s *memorySurface) Occluded() bool                         { return s.hidden.Load() }

// Host is an explicit UI-thread pump. Background posts enqueue; Pump is the
// only method that runs them. Frame drawing stays entirely in memory.
type Host struct {
	mu      sync.Mutex
	queue   []func()
	surface *memorySurface
	conn    *surface.Conn
	window  *Window
	first   bool
}

// Window implements the identity and UIWindow lifecycle used by production
// code, while creating no platform window and performing no native OS action.
type Window struct {
	h                   *Host
	id                  int
	focused, destroyed  atomic.Bool
	closed, focus, blur map[int]func()
	next                int
}

func (w *Window) ID() int           { return w.id }
func (w *Window) IsFocused() bool   { return w.focused.Load() }
func (w *Window) IsDestroyed() bool { return w.destroyed.Load() }
func (w *Window) Show()             { w.h.SetHidden(false) }
func (w *Window) Update(fn func()) {
	w.h.Post(func() {
		if !w.IsDestroyed() {
			fn()
			w.h.conn.Changed()
		}
	})
}
func (w *Window) OnClosed(fn func()) func() {
	w.next++
	id := w.next
	w.closed[id] = fn
	return func() { delete(w.closed, id) }
}
func (w *Window) OnFocus(fn func()) func() {
	w.next++
	id := w.next
	w.focus[id] = fn
	return func() { delete(w.focus, id) }
}
func (w *Window) OnBlur(fn func()) func() {
	w.next++
	id := w.next
	w.blur[id] = fn
	return func() { delete(w.blur, id) }
}

// New attaches a real native Content/windowHost. The bridge hook must already
// be explicitly enabled. Fonts are registered by the test's usual kit setup.
func New(id, width, height int, view func(*ui.Context)) *Host {
	h := &Host{surface: &memorySurface{w: float64(width), h: float64(height)}}
	h.window = &Window{h: h, id: id, closed: map[int]func(){}, focus: map[int]func(){}, blur: map[int]func(){}}
	h.window.focused.Store(true)
	h.conn = &surface.Conn{Surface: h.surface, Window: h.window, Active: h.window.IsFocused,
		IsDark: func() bool { return false }, Preferences: func() platform.Preferences { return platform.Preferences{ReduceMotion: true} },
		Locale: func() string { return "en" }, Invalidate: func() { h.surface.RequestFrame() }, Post: h.Post}
	ui.View(view).AttachContent(h.conn)
	h.Frame() // the same first-frame readiness contract as a hidden native window
	return h
}
func (h *Host) Window() *Window { return h.window }
func (h *Host) Post(fn func())  { h.mu.Lock(); h.queue = append(h.queue, fn); h.mu.Unlock() }

func (h *Host) Pump() {
	h.mu.Lock()
	q := h.queue
	h.queue = nil
	h.mu.Unlock()
	for _, fn := range q {
		fn()
	}
	if !h.window.IsDestroyed() && (!h.surface.hidden.Load() || !h.first) && h.surface.requested.Swap(false) {
		h.Frame()
	}
}
func (h *Host) Frame() {
	if h.window.IsDestroyed() {
		return
	}
	h.surface.requested.Store(false)
	h.conn.Event(platform.SurfaceEvent{Kind: platform.SurfaceFrame})
	h.first = true
}
func (h *Host) SetHidden(hidden bool) {
	if h.window.IsDestroyed() {
		return
	}
	h.surface.hidden.Store(hidden)
	h.window.focused.Store(!hidden)
	kind, focus := platform.SurfaceShown, platform.SurfaceFocus
	callbacks := h.window.focus
	if hidden {
		kind, focus = platform.SurfaceHidden, platform.SurfaceBlur
		callbacks = h.window.blur
	}
	h.conn.Event(platform.SurfaceEvent{Kind: focus})
	h.conn.Event(platform.SurfaceEvent{Kind: kind})
	for _, fn := range callbacks {
		fn()
	}
}
func (h *Host) Close() {
	if h.window.destroyed.Swap(true) {
		return
	}
	h.conn.Detach()
	callbacks := make([]func(), 0, len(h.window.closed))
	for _, fn := range h.window.closed {
		callbacks = append(callbacks, fn)
	}
	for _, fn := range callbacks {
		fn()
	}
	clear(h.window.closed)
	clear(h.window.focus)
	clear(h.window.blur)
}
