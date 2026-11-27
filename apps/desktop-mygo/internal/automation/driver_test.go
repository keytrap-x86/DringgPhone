//go:build !mygo_noinspector

package automation_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	native "github.com/egoist/mygo/dringg-native-automation"
	"github.com/egoist/mygo/dringg-native-automation/testhost"
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/automation"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/tokens"
)

func drive(t *testing.T, h *testhost.Host, fn func(context.Context) error) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- fn(ctx) }()
	for {
		h.Pump()
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			return ctx.Err()
		default:
			time.Sleep(time.Millisecond)
		}
	}
}

func TestNativeDriverUsesPaintedControlsAndFocusedText(t *testing.T) {
	if err := tokens.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	var h *testhost.Host
	d, err := automation.New(automation.Options{Post: func(f func()) { h.Post(f) }, WindowID: func() int {
		if h == nil {
			return 0
		}
		return h.Window().ID()
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	text, count := "old", 0
	h = testhost.New(1, 320, 240, func(c *ui.Context) {
		kit.BeginProbes(c, d.Probes())
		ui.Column(c).Fill().Children(func() {
			kit.Probe(c, "field-password", ui.TextInput(c, &text).Password().Label("Password").Height(40).Width(300))
			if kit.Probe(c, "call", ui.Button(c, "Go").Height(40).Width(200)).Clicked() {
				count++
			}
		})
	})
	defer h.Close()
	h.SetHidden(true)
	if err := drive(t, h, func(ctx context.Context) error { return d.Type(ctx, "field-password", "native-distinct-password") }); err != nil {
		t.Fatal(err)
	}
	if text != "native-distinct-password" {
		t.Fatal("native focused input was not replaced")
	}
	if h.Window().IsFocused() {
		t.Fatal("content-local focus activated the hidden OS window")
	}
	if err := drive(t, h, func(ctx context.Context) error { return d.Click(ctx, "call") }); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("native click count=%d", count)
	}
	if strings.Contains(fmt.Sprintf("%#v", d.Probes()), text) {
		t.Fatal("probe diagnostics contain typed text")
	}
}

func TestNativeDriverRefusesSecretWhenAnotherInputCoversTarget(t *testing.T) {
	var h *testhost.Host
	d, err := automation.New(automation.Options{Post: func(f func()) { h.Post(f) }, WindowID: func() int { return 2 }})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	password, other := "", "unchanged"
	h = testhost.New(2, 320, 240, func(c *ui.Context) {
		kit.BeginProbes(c, d.Probes())
		ui.Box(c).Fill().Children(func() {
			kit.Probe(c, "field-password", ui.TextInput(c.Key("password"), &password).Password().Label("Password").Absolute().Left(0).Top(0).Width(280).Height(40))
			ui.TextInput(c.Key("cover"), &other).Label("Other input").Absolute().Left(0).Top(0).Width(280).Height(40).ZIndex(10)
		})
	})
	defer h.Close()
	err = drive(t, h, func(ctx context.Context) error { return d.Type(ctx, "field-password", "must-not-leak") })
	if err == nil || !strings.Contains(err.Error(), "focus") {
		t.Fatalf("covered target: %v", err)
	}
	if password != "" || other != "unchanged" {
		t.Fatal("secret was inserted without exact target focus")
	}
}

func TestNativeDriverRevealsClippedControlAndMapsZoom(t *testing.T) {
	var h *testhost.Host
	d, err := automation.New(automation.Options{Post: func(f func()) { h.Post(f) }, WindowID: func() int { return 4 }})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	count := 0
	h = testhost.New(4, 360, 300, func(c *ui.Context) {
		c.SetZoom(1.5)
		kit.BeginProbes(c, d.Probes())
		ui.Scroll(c).Width(220).Height(140).Children(func() {
			ui.Column(c).Width(210).Children(func() {
				ui.Box(c).Height(320)
				if kit.Probe(c, "below-fold", ui.Button(c, "Below fold").Width(200).Height(40)).Clicked() {
					count++
				}
			})
		})
	})
	defer h.Close()
	if p, ok := d.Probes().Lookup("below-fold"); ok && p.Visible {
		t.Fatal("below-fold control started fully visible")
	}
	if err := drive(t, h, func(ctx context.Context) error { return d.Click(ctx, "below-fold") }); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("zoomed native hit count=%d", count)
	}
	p, ok := d.Probes().Lookup("below-fold")
	if !ok || !p.Visible || p.Bounds.X+p.Bounds.W > 360.5 || p.Bounds.Y+p.Bounds.H > 300.5 {
		t.Fatalf("painted surface-DIP bounds %+v %v", p, ok)
	}
}

func TestNativeDriverWaitsForEnabledControl(t *testing.T) {
	var h *testhost.Host
	d, err := automation.New(automation.Options{Post: func(f func()) { h.Post(f) }, WindowID: func() int { return 5 }})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	disabled, count := true, 0
	h = testhost.New(5, 240, 160, func(c *ui.Context) {
		kit.BeginProbes(c, d.Probes())
		if kit.Probe(c, "call", ui.Button(c, "Go").Disabled(disabled).Size(160, 40)).Clicked() {
			count++
		}
	})
	defer h.Close()
	err = drive(t, h, func(ctx context.Context) error {
		short, cancel := context.WithTimeout(ctx, 40*time.Millisecond)
		defer cancel()
		return d.Click(short, "call")
	})
	if !errors.Is(err, context.DeadlineExceeded) || count != 0 {
		t.Fatalf("disabled click result=%v count=%d", err, count)
	}
	disabled = false
	if err := drive(t, h, func(ctx context.Context) error { return d.Click(ctx, "call") }); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("enabled click count=%d", count)
	}
}

func TestCanceledNativePostCannotClickLater(t *testing.T) {
	var h *testhost.Host
	queued := make(chan struct{}, 8)
	d, err := automation.New(automation.Options{Post: func(f func()) { h.Post(f); queued <- struct{}{} }, WindowID: func() int { return 3 }})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	count := 0
	h = testhost.New(3, 320, 240, func(c *ui.Context) {
		kit.BeginProbes(c, d.Probes())
		if kit.Probe(c, "call", ui.Button(c, "Go").Size(160, 40)).Clicked() {
			count++
		}
	})
	defer h.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	done := make(chan error, 1)
	go func() { done <- d.Click(ctx, "call") }()
	<-queued
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled step: %v", err)
	}
	for i := 0; i < 4; i++ {
		h.Pump()
	}
	if count != 0 {
		t.Fatal("a canceled queued post clicked later")
	}
}

func TestNativeDriverRejectsStaleSemanticTarget(t *testing.T) {
	var h *testhost.Host
	allowed, count := false, 0
	d, err := automation.New(automation.Options{Post: func(f func()) { h.Post(f) }, WindowID: func() int { return 6 }, Validate: func(string) bool { return allowed }})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	h = testhost.New(6, 240, 160, func(c *ui.Context) {
		kit.BeginProbes(c, d.Probes())
		if kit.Probe(c, "call-own", ui.Button(c, "Go").Size(160, 40)).Clicked() {
			count++
		}
	})
	defer h.Close()
	err = drive(t, h, func(ctx context.Context) error {
		short, cancel := context.WithTimeout(ctx, 40*time.Millisecond)
		defer cancel()
		return d.Click(short, "call-own")
	})
	if !errors.Is(err, context.DeadlineExceeded) || count != 0 {
		t.Fatalf("stale target: err=%v count=%d", err, count)
	}
	allowed = true
	if err := drive(t, h, func(ctx context.Context) error { return d.Click(ctx, "call-own") }); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("validated click count=%d", count)
	}
}

func TestNativeDriverFailsClosedWhenMainWindowIsReplaced(t *testing.T) {
	var h *testhost.Host
	d, err := automation.New(automation.Options{Post: func(f func()) { h.Post(f) }, WindowID: func() int { return h.Window().ID() }})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	count := 0
	view := func(c *ui.Context) {
		kit.BeginProbes(c, d.Probes())
		if kit.Probe(c, "call", ui.Button(c, "Go").Size(160, 40)).Clicked() {
			count++
		}
	}
	h = testhost.New(7, 240, 160, view)
	if err := drive(t, h, func(ctx context.Context) error { return d.Click(ctx, "call") }); err != nil {
		t.Fatal(err)
	}
	h.Close()
	h = testhost.New(8, 240, 160, view)
	defer h.Close()
	err = drive(t, h, func(ctx context.Context) error { return d.Click(ctx, "call") })
	if !errors.Is(err, native.ErrClosed) || count != 1 {
		t.Fatalf("replacement reused old frame: err=%v count=%d", err, count)
	}
}
