// Package nativeautomation is a locally authored compatibility shim for MyGo
// v0.10.0's native surface hook. Its module prefix permits Go's checked internal
// imports. It is not an upstream MyGo package. No listener, page API or capture
// API is imported or exposed.
package nativeautomation

import (
	"context"
	"errors"
	"math"
	"runtime"
	"unicode/utf8"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/surface"
)

var ErrUnavailable = errors.New("native UI automation is unavailable in this build")
var ErrClosed = errors.New("native UI automation target closed")

// Window is the native identity and lifecycle needed by the shim. *mygo.Window
// implements it; the memory-only test host implements the same narrow contract.
type Window interface {
	ID() int
	IsFocused() bool
	IsDestroyed() bool
	OnClosed(func()) func()
}

// Bridge is enabled explicitly before the first native Content attaches. All
// methods run on the UI thread. Close detaches and disables the hook.
type Bridge struct {
	targets map[int]*Target
	enabled bool
}

// Target sends app-local events to the actual native windowHost. It never
// synthesizes system-wide keys, activates an OS window or reads input values.
type Target struct {
	conn    *surface.Conn
	content surface.Automated
	window  Window
	off     func()
	owner   *Bridge
	closed  bool
}

func install() (*Bridge, error) {
	if surface.Automate != nil {
		return nil, errors.New("native UI automation hook is already owned")
	}
	b := &Bridge{targets: map[int]*Target{}, enabled: true}
	surface.Automate = func(c *surface.Conn, a surface.Automated) {
		if !b.enabled {
			return
		}
		w, ok := c.Window.(Window)
		if !ok || w.IsDestroyed() {
			return
		}
		if old := b.targets[w.ID()]; old != nil {
			old.closed = true
			if old.off != nil {
				old.off()
			}
		}
		t := &Target{conn: c, content: a, window: w, owner: b}
		b.targets[w.ID()] = t
		t.off = w.OnClosed(func() {
			t.closed = true
			if b.targets[w.ID()] == t {
				delete(b.targets, w.ID())
			}
		})
	}
	return b, nil
}

func (b *Bridge) Target(id int) (*Target, bool) {
	if b == nil || !b.enabled {
		return nil, false
	}
	t := b.targets[id]
	return t, t != nil && !t.window.IsDestroyed()
}

func (b *Bridge) Close() {
	if b == nil || !b.enabled {
		return
	}
	b.enabled = false
	surface.Automate = nil
	for _, t := range b.targets {
		t.closed = true
		if t.off != nil {
			t.off()
		}
	}
	clear(b.targets)
}

func (t *Target) alive() error {
	if t == nil || t.closed || t.owner == nil || !t.owner.enabled || t.window.IsDestroyed() || t.conn.Event == nil {
		return ErrClosed
	}
	return nil
}

// Refresh requests a fresh build. Settle uses MyGo's own hidden-window path,
// which builds a waiting frame without presenting or creating another window.
func (t *Target) Refresh() error {
	if err := t.alive(); err != nil {
		return err
	}
	if t.conn.Changed != nil {
		t.conn.Changed()
	}
	t.content.Settle()
	return nil
}
func (t *Target) Settle() error {
	if err := t.alive(); err != nil {
		return err
	}
	t.content.Settle()
	return nil
}

// FocusedID reads only the current focus identity. The transient upstream tree
// is neither retained nor exposed; values and labels never leave this shim.
func (t *Target) FocusedID() (uint64, error) {
	if err := t.alive(); err != nil {
		return 0, err
	}
	tree, _ := t.content.AutomationTree()
	if tree == nil {
		return 0, nil
	}
	return tree.Focus, nil
}

// InputFocus temporarily gives only the content's input state focus. The
// returned function restores the actual native window's focus state, and never
// calls the native window's Focus/Show or MainUI foreground callbacks.
func (t *Target) InputFocus() (func(), error) {
	if err := t.alive(); err != nil {
		return nil, err
	}
	t.conn.Event(platform.SurfaceEvent{Kind: platform.SurfaceFocus})
	t.content.Settle()
	return func() {
		if t.alive() != nil {
			return
		}
		kind := platform.SurfaceBlur
		if t.window.IsFocused() {
			kind = platform.SurfaceFocus
		}
		t.conn.Event(platform.SurfaceEvent{Kind: kind})
		t.content.Settle()
	}, nil
}

func (t *Target) Click(x, y float64) error {
	if err := t.alive(); err != nil {
		return err
	}
	if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return errors.New("native pointer coordinates must be finite")
	}
	for _, kind := range []platform.SurfaceEventKind{platform.PointerMove, platform.PointerDown, platform.PointerUp} {
		t.conn.Event(platform.SurfaceEvent{Kind: kind, X: x, Y: y, Button: 0, Clicks: 1})
	}
	t.content.Settle()
	return nil
}

// SelectAll sends the platform's normal editing shortcut, never a model setter.
func (t *Target) SelectAll() error {
	if err := t.alive(); err != nil {
		return err
	}
	mod := platform.ModCtrl
	if runtime.GOOS == "darwin" {
		mod = platform.ModSuper
	}
	for _, kind := range []platform.SurfaceEventKind{platform.KeyPressed, platform.KeyReleased} {
		t.conn.Event(platform.SurfaceEvent{Kind: kind, Key: platform.KeyA, PhysicalKey: platform.KeyA, Mods: mod})
	}
	t.content.Settle()
	return nil
}

// Text sends committed keyboard characters to the focused native control.
// Nothing in the shim records or formats the supplied text.
func (t *Target) Text(ctx context.Context, text string) error {
	if err := t.alive(); err != nil {
		return err
	}
	if len(text) > 65536 || !utf8.ValidString(text) {
		return errors.New("native text input exceeds its bounded valid-text contract")
	}
	for _, r := range text {
		if err := ctx.Err(); err != nil {
			return err
		}
		t.conn.Event(platform.SurfaceEvent{Kind: platform.TextInput, Text: string(r)})
	}
	t.content.Settle()
	return nil
}
