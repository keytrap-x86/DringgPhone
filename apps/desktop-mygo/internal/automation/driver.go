// Package automation drives only the application's own native MyGo content.
// It is created solely for --autopilot and never opens a transport or captures
// a window. Every business action remains a native widget event.
package automation

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	native "github.com/egoist/mygo/dringg-native-automation"

	"dringgphone/desktop/internal/kit"
)

var errWaiting = errors.New("waiting for native control paint")

// Options binds the adapter to the application's UI dispatcher and MAIN window
// identity. Post must always enqueue, never invoke inline on a worker.
type Options struct {
	Post     func(func())
	WindowID func() int
	// Validate may reject a stale semantic target, for example when the account
	// behind a call-UUID probe changed after paint. It runs with dispatch on the
	// UI thread and must only read state, never mutate a model or block.
	Validate func(string) bool
}

// Driver implements app.AutopilotUI. Public methods wait only on the scenario's
// worker; target access and input always run in a bounded, cancellation-checked
// UI post. Call Close on the UI thread before the event loop ends.
type Driver struct {
	opts     Options
	bridge   *native.Bridge
	probes   kit.Probes
	closed   atomic.Bool
	windowID int // UI-thread owned; a replacement must earn a fresh painted frame
}

func New(opts Options) (*Driver, error) {
	if opts.Post == nil || opts.WindowID == nil {
		return nil, errors.New("native autopilot requires a UI dispatcher and main window identity")
	}
	b, err := native.Start()
	if err != nil {
		return nil, err
	}
	return &Driver{opts: opts, bridge: b}, nil
}

// Probes is attached to the main view only. Ordinary launches create no Driver.
func (d *Driver) Probes() *kit.Probes { return &d.probes }

func (d *Driver) Close() {
	if d == nil || d.closed.Swap(true) {
		return
	}
	d.bridge.Close()
	d.probes.Clear()
}

type postedResult struct{ err error }

func (d *Driver) invoke(ctx context.Context, fn func(*native.Target) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d.closed.Load() {
		return native.ErrClosed
	}
	done := make(chan postedResult, 1)
	d.opts.Post(func() {
		if err := ctx.Err(); err != nil {
			done <- postedResult{err}
			return
		}
		if d.closed.Load() {
			done <- postedResult{native.ErrClosed}
			return
		}
		id := d.opts.WindowID()
		t, ok := d.bridge.Target(id)
		if !ok {
			done <- postedResult{errWaiting}
			return
		}
		if d.windowID != id {
			replaced := d.windowID != 0
			d.windowID = id
			d.probes.Clear()
			_ = t.Refresh()
			if replaced {
				done <- postedResult{native.ErrClosed}
				return
			}
			done <- postedResult{errWaiting}
			return
		}
		done <- postedResult{fn(t)}
	})
	select {
	case result := <-done:
		return result.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *Driver) until(ctx context.Context, fn func(*native.Target) error) error {
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("native autopilot step requires a deadline")
	}
	for {
		err := d.invoke(ctx, fn)
		if !errors.Is(err, errWaiting) {
			return err
		}
		timer := time.NewTimer(5 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// Click uses the control's fresh painted centre. Clipped controls reveal their
// own scroll position first; an obsolete frame can never supply click geometry.
func (d *Driver) Click(ctx context.Context, name string) error {
	if name == "" || len(name) > 128 {
		return errors.New("invalid native autopilot probe name")
	}
	requested := false
	var before uint64
	return d.until(ctx, func(t *native.Target) error {
		if !requested {
			requested = true
			before = d.probes.Frame()
			d.probes.Reveal(name)
			if err := t.Refresh(); err != nil {
				return err
			}
		}
		if err := t.Settle(); err != nil {
			return err
		}
		if d.probes.Frame() <= before {
			return errWaiting
		}
		p, ok := d.probes.Lookup(name)
		if !ok || !p.Visible || p.Disabled {
			return errWaiting
		}
		finish, err := t.InputFocus()
		if err != nil {
			return err
		}
		defer finish()
		// InputFocus can build a new pass; read its bounds again atomically.
		p, ok = d.probes.Lookup(name)
		if !ok || !p.Visible || p.Disabled {
			return errWaiting
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.opts.Validate != nil && !d.opts.Validate(name) {
			return errWaiting
		}
		r := p.Bounds
		return t.Click(float64(r.X+r.W/2), float64(r.Y+r.H/2))
	})
}

// Type first clicks the requested input, then checks the exact persistent
// focus identity immediately before selecting/replacing text. A covered or
// missing password field therefore cannot redirect a secret into another input.
func (d *Driver) Type(ctx context.Context, name, text string) error {
	if err := d.Click(ctx, name); err != nil {
		return err
	}
	return d.until(ctx, func(t *native.Target) error {
		finish, err := t.InputFocus()
		if err != nil {
			return err
		}
		defer finish()
		p, ok := d.probes.Lookup(name)
		focused, focusErr := t.FocusedID()
		if focusErr != nil {
			return focusErr
		}
		if !ok || p.Disabled || p.ID == 0 || focused != p.ID {
			return errors.New("native autopilot target did not receive text focus")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := t.SelectAll(); err != nil {
			return err
		}
		focused, focusErr = t.FocusedID()
		if focusErr != nil {
			return focusErr
		}
		if focused != p.ID {
			return errors.New("native autopilot target lost text focus")
		}
		return t.Text(ctx, text)
	})
}

// Format never includes queued input, fields or private window state.
func (d *Driver) Format(s fmt.State, _ rune) {
	if d == nil {
		_, _ = fmt.Fprint(s, "NativeAutopilot{nil}")
		return
	}
	_, _ = fmt.Fprintf(s, "NativeAutopilot{closed:%t}", d.closed.Load())
}
