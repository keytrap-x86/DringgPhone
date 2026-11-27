package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func TestPlacePopoverTable(t *testing.T) {
	off, edge := tokens.PopoverOffset, tokens.PopoverEdgeGap
	for _, tc := range []struct {
		name         string
		anchor       ui.Rect
		pw, ph       float32
		ww, wh       float32
		prefer       PopoverSide
		align        PopoverAlign
		side         PopoverSide
		x, y         float32
		wantMaxH     float32
		wantMaxHTrue bool
	}{
		{"below, start", ui.Rect{X: 100, Y: 10, W: 80, H: 24}, 300, 200, 1040, 700, PopoverBelow, PopoverAlignStart, PopoverBelow, 100, 10 + 24 + off, 700 - 34 - off - edge, true},
		{"below, end", ui.Rect{X: 600, Y: 10, W: 80, H: 24}, 300, 200, 1040, 700, PopoverBelow, PopoverAlignEnd, PopoverBelow, 600 + 80 - 300, 10 + 24 + off, 0, false},
		{"flips above when below is short and above has more", ui.Rect{X: 100, Y: 600, W: 80, H: 24}, 300, 300, 1040, 700, PopoverBelow, PopoverAlignStart, PopoverAbove, 100, 600 - off - 300, 0, false},
		{"stays below when both are short but below has more", ui.Rect{X: 100, Y: 100, W: 80, H: 24}, 300, 900, 1040, 700, PopoverBelow, PopoverAlignStart, PopoverBelow, 100, 100 + 24 + off, 700 - 124 - off - edge, true},
		{"prefers above in a bottom bar", ui.Rect{X: 100, Y: 650, W: 80, H: 40}, 300, 200, 1040, 700, PopoverAbove, PopoverAlignStart, PopoverAbove, 100, 650 - off - 200, 0, false},
		{"above flips below when above is short", ui.Rect{X: 100, Y: 20, W: 80, H: 24}, 300, 300, 1040, 700, PopoverAbove, PopoverAlignStart, PopoverBelow, 100, 20 + 24 + off, 0, false},
		{"moved into the window at the right edge", ui.Rect{X: 1000, Y: 10, W: 30, H: 24}, 300, 200, 1040, 700, PopoverBelow, PopoverAlignStart, PopoverBelow, 1040 - edge - 300, 10 + 24 + off, 0, false},
		{"moved into the window at the left edge (end aligned)", ui.Rect{X: 20, Y: 10, W: 30, H: 24}, 300, 200, 1040, 700, PopoverBelow, PopoverAlignEnd, PopoverBelow, edge, 10 + 24 + off, 0, false},
		{"320 wide window: the panel takes the width less the gaps", ui.Rect{X: 100, Y: 4, W: 120, H: 24}, 304, 200, 320, 480, PopoverBelow, PopoverAlignStart, PopoverBelow, edge, 4 + 24 + off, 0, false},
		{"320 wide, anchor at the right", ui.Rect{X: 280, Y: 4, W: 30, H: 24}, 304, 200, 320, 480, PopoverBelow, PopoverAlignEnd, PopoverBelow, edge, 4 + 24 + off, 0, false},
	} {
		got := PlacePopover(tc.anchor, tc.pw, tc.ph, tc.ww, tc.wh, tc.prefer, tc.align)
		if got.Side != tc.side || got.X != tc.x || got.Y != tc.y {
			t.Errorf("%s: %+v, want side %v x %v y %v", tc.name, got, tc.side, tc.x, tc.y)
		}
		if tc.wantMaxHTrue && got.MaxHeight != tc.wantMaxH {
			t.Errorf("%s: max height %v, want %v", tc.name, got.MaxHeight, tc.wantMaxH)
		}
		if got.X < edge-0.01 || got.X+tc.pw > tc.ww-edge+0.01 && tc.pw <= tc.ww-2*edge {
			t.Errorf("%s: x %v leaves the window", tc.name, got.X)
		}
	}
	// a short room keeps a usable height
	if got := PlacePopover(ui.Rect{X: 0, Y: 470, W: 10, H: 10}, 200, 300, 320, 480, PopoverBelow, PopoverAlignStart); got.MaxHeight < tokens.PopoverMinHeight {
		t.Errorf("max height %v under the minimum", got.MaxHeight)
	}
	if !PopoverFits(360) || !PopoverFits(1040) || PopoverFits(320) || PopoverFits(359) {
		t.Error("PopoverFits: a popover from 360, a dialog below")
	}
}

// popHarness shows an anchor button at a place of the window and a popover under it with two buttons in its body and a button
// outside, which takes the focus when clicked.
type popHarness struct {
	open     bool
	x, y     float32
	prefer   PopoverSide
	align    PopoverAlign
	res      PopoverResult
	closed   []CloseReason
	inside   []int
	outside  int
	anchorEl ui.Rect
	rects    OverlayRects
	tall     bool
}

func (h *popHarness) view(c *ui.Context, env theme.Env) {
	ui.Box(c.Key("anchor-place")).Absolute().Left(h.x).Top(h.y).Children(func() {
		b := Button(c, ButtonProps{Key: "anchor", Label: "Statut", Variant: VariantOutline, Size: SizeSm})
		h.anchorEl = b.Bounds()
		if b.Clicked() {
			h.open = !h.open
		}
		h.res = Popover(c, PopoverProps{Open: &h.open, Key: "pop", Anchor: b, AccessLabel: "Panneau de statut", Prefer: h.prefer, Align: h.align,
			Rects: &h.rects, Body: func() {
				Text(c, "Comptes", tokens.CardTitle)
				for i, n := range []string{"Premier", "Deuxième"} {
					if Button(c, ButtonProps{Key: i, Label: n, Variant: VariantOutline}).Clicked() {
						h.inside = append(h.inside, i)
					}
				}
				if h.tall {
					for i := 0; i < 30; i++ {
						Text(c, "ligne", tokens.Body)
					}
				}
			}})
		if h.res.Closed != CloseNone {
			h.closed = append(h.closed, h.res.Closed)
		}
	})
	ui.Box(c.Key("elsewhere")).Absolute().Right(10).Bottom(10).Children(func() {
		if Button(c, ButtonProps{Key: "else", Label: "Ailleurs", Variant: VariantOutline}).Clicked() {
			h.outside++
		}
	})
}

func newPop(t *testing.T, h *popHarness, o kittest.Options) *ui.Tester {
	if o.W == 0 {
		o.W, o.H = 400, 500
	}
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Box(c).Fill().Background(env.P.Surface).TextColor(env.P.Text).Children(func() { h.view(c, env) })
	}, o)
	kittest.Settle(tt)
	return tt
}

func panelOf(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	a, ok := tt.AccessByRole(ui.RoleDialog, "Panneau de statut")
	if !ok {
		t.Fatal("no popover (role dialog named Panneau de statut)")
	}
	return a.Bounds
}

func openPop(t *testing.T, h *popHarness, tt *ui.Tester) ui.Rect {
	t.Helper()
	if err := tt.Click("Statut"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		tt.Frame()
	}
	kittest.Settle(tt)
	return panelOf(t, tt)
}

// The panel sits under its anchor, aligned to it, inside the window, with role dialog and the required name, and is not modal:
// the rest of the window stays reachable. Checked at the places that matter: top left, top right (end aligned), 320 wide,
// near the bottom (flips above), a bottom bar preferring above, and both themes.
func TestPopoverPlacementAndFlip(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, tc := range []struct {
			name      string
			w, h      int
			x, y      float32
			prefer    PopoverSide
			align     PopoverAlign
			wantAbove bool
		}{
			{"top left", 1040, 600, 40, 8, PopoverBelow, PopoverAlignStart, false},
			{"top right end-aligned", 1040, 600, 900, 8, PopoverBelow, PopoverAlignEnd, false},
			{"360 wide", 360, 640, 120, 8, PopoverBelow, PopoverAlignStart, false},
			{"320 wide", 320, 480, 200, 8, PopoverBelow, PopoverAlignEnd, false},
			{"near the bottom: flips above", 1040, 420, 300, 380, PopoverBelow, PopoverAlignStart, true},
			{"bottom bar prefers above", 1040, 600, 300, 560, PopoverAbove, PopoverAlignStart, true},
		} {
			h := &popHarness{x: tc.x, y: tc.y, prefer: tc.prefer, align: tc.align}
			tt := newPop(t, h, kittest.Options{W: tc.w, H: tc.h, Dark: dark})
			p := openPop(t, h, tt)
			a := h.anchorEl
			if p.X < tokens.PopoverEdgeGap-0.5 || p.X+p.W > float32(tc.w)-tokens.PopoverEdgeGap+0.5 || p.Y < 0 || p.Y+p.H > float32(tc.h)+0.5 {
				t.Errorf("dark=%v %s: panel %+v leaves the %dx%d window", dark, tc.name, p, tc.w, tc.h)
			}
			if tc.wantAbove {
				if p.Y+p.H > a.Y+0.5 {
					t.Errorf("dark=%v %s: panel %+v is not above the anchor %+v", dark, tc.name, p, a)
				}
			} else if p.Y < a.Y+a.H-0.5 {
				t.Errorf("dark=%v %s: panel %+v is not below the anchor %+v", dark, tc.name, p, a)
			}
			gap := p.Y - (a.Y + a.H)
			if tc.wantAbove {
				gap = a.Y - (p.Y + p.H)
			}
			if abs32(gap-tokens.PopoverOffset) > 1 {
				t.Errorf("dark=%v %s: %v DIPs between the anchor and the panel, want %v", dark, tc.name, gap, tokens.PopoverOffset)
			}
			if p.W > tokens.PopoverWidth+0.5 || p.W < min(tokens.PopoverMinWidth, float32(tc.w)-2*tokens.PopoverEdgeGap)-0.5 {
				t.Errorf("dark=%v %s: panel is %v wide", dark, tc.name, p.W)
			}
			// aligned to the anchor edge unless the window moved it
			switch tc.align {
			case PopoverAlignStart:
				if want := min(a.X, float32(tc.w)-tokens.PopoverEdgeGap-p.W); abs32(p.X-max(want, tokens.PopoverEdgeGap)) > 1 {
					t.Errorf("dark=%v %s: start edge %v, want %v", dark, tc.name, p.X, want)
				}
			case PopoverAlignEnd:
				if want := max(a.X+a.W-p.W, tokens.PopoverEdgeGap); abs32(p.X-want) > 1 {
					t.Errorf("dark=%v %s: end edge: x %v, want %v", dark, tc.name, p.X, want)
				}
			}
			// the registry knows it, and the window behind is not modal: the button elsewhere still answers
			if r, ok := h.rects.Get("popover:pop"); !ok || r.W == 0 {
				t.Errorf("dark=%v %s: the overlay rectangle is not registered", dark, tc.name)
			}
			kittest.AssertAllNamed(t, tt)
		}
	}
}

// A panel taller than the room scrolls inside instead of leaving the window.
func TestPopoverTallBodyScrollsInsideTheRoom(t *testing.T) {
	h := &popHarness{x: 40, y: 8, tall: true}
	tt := newPop(t, h, kittest.Options{W: 360, H: 480})
	p := openPop(t, h, tt)
	if p.Y+p.H > 480+0.5 {
		t.Errorf("panel %+v leaves the window", p)
	}
	if p.H < tokens.PopoverMinHeight {
		t.Errorf("panel %v high", p.H)
	}
}

// Escape closes it and the focus goes back to the anchor.
func TestPopoverEscapeReturnsTheFocusToTheAnchor(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		h := &popHarness{x: 40, y: 8}
		tt := newPop(t, h, kittest.Options{ReduceMotion: reduce})
		openPop(t, h, tt)
		if !tt.Focused("Panneau de statut") {
			t.Fatalf("reduce=%v: the focus did not move into the panel on open: %v", reduce, focusedNames(tt))
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		kittest.Settle(tt)
		if h.open {
			t.Fatalf("reduce=%v: Escape did not close it", reduce)
		}
		if !tt.Focused("Statut") {
			t.Errorf("reduce=%v: the focus is on %v, want the anchor", reduce, focusedNames(tt))
		}
		if len(h.closed) != 1 || h.closed[0] != CloseDismiss {
			t.Errorf("reduce=%v: closed %v", reduce, h.closed)
		}
		if _, ok := tt.AccessByRole(ui.RoleDialog, "Panneau de statut"); ok && reduce {
			t.Errorf("reduce=%v: the panel is still there", reduce)
		}
		if _, ok := h.rects.Get("popover:pop"); ok {
			t.Errorf("reduce=%v: the rectangle stays registered", reduce)
		}
	}
}

// A press outside closes it and goes on to what is under the pointer: the other control answers, keeps the focus it took (the
// anchor does not steal it back), and so does a press on empty space; a press on the anchor toggles it.
func TestPopoverOutsidePressDismissesAndPassesThrough(t *testing.T) {
	h := &popHarness{x: 40, y: 8}
	tt := newPop(t, h, kittest.Options{ReduceMotion: true})
	openPop(t, h, tt)
	if err := tt.Click("Ailleurs"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if h.open || h.outside != 1 {
		t.Fatalf("open=%v outside=%d: the press did not close it and reach the button", h.open, h.outside)
	}
	if !tt.Focused("Ailleurs") {
		t.Errorf("the focus is on %v, want the control that was pressed", focusedNames(tt))
	}
	if len(h.closed) != 1 || h.closed[0] != CloseDismiss {
		t.Errorf("closed %v", h.closed)
	}
	// a press on empty space
	openPop(t, h, tt)
	tt.ClickAt(5, 450)
	tt.Frame()
	tt.Frame()
	if h.open {
		t.Error("a press on empty space left it open")
	}
	// a press on the anchor is not outside: it toggles
	openPop(t, h, tt)
	if err := tt.Click("Statut"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if h.open {
		t.Error("a second press on the anchor did not close it")
	}
	// a press inside keeps it open and reaches the control
	openPop(t, h, tt)
	if err := tt.Click("Deuxième"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !h.open || len(h.inside) != 1 || h.inside[0] != 1 {
		t.Errorf("open=%v inside=%v: a press inside", h.open, h.inside)
	}
}

// The tab order inside: the panel, then its controls in order; Tab past the last control closes it (the focus left); Shift+Tab
// from the first control goes back to the panel.
func TestPopoverTabOrderAndFocusLeaving(t *testing.T) {
	h := &popHarness{x: 40, y: 8}
	tt := newPop(t, h, kittest.Options{ReduceMotion: true})
	openPop(t, h, tt)
	step := func(mods ui.Modifiers) []string {
		tt.Key(mods, ui.KeyTab)
		tt.Frame()
		tt.Frame()
		return focusedNames(tt)
	}
	if got := focusedNames(tt); len(got) != 1 || got[0] != "Panneau de statut" {
		t.Fatalf("on open: %v", got)
	}
	if got := step(0); len(got) != 1 || got[0] != "Premier" {
		t.Fatalf("first Tab: %v", got)
	}
	if got := step(0); len(got) != 1 || got[0] != "Deuxième" {
		t.Fatalf("second Tab: %v", got)
	}
	if got := step(ui.Shift); len(got) != 1 || got[0] != "Premier" {
		t.Fatalf("Shift+Tab: %v", got)
	}
	step(0) // Deuxième
	if !h.open {
		t.Fatal("closed while the focus was inside")
	}
	step(0) // past the last control
	if h.open {
		t.Errorf("Tab past the last control left it open (focus %v)", focusedNames(tt))
	}
	if len(h.closed) != 1 || h.closed[0] != CloseFocus {
		t.Errorf("closed %v, want [CloseFocus]", h.closed)
	}
}

// The application closing it (a control inside navigates away) returns the focus to the anchor.
func TestPopoverClosedByTheApplicationReturnsTheFocus(t *testing.T) {
	h := &popHarness{x: 40, y: 8}
	tt := newPop(t, h, kittest.Options{ReduceMotion: true})
	openPop(t, h, tt)
	h.open = false
	tt.Frame()
	tt.Frame()
	if !tt.Focused("Statut") {
		t.Errorf("focus %v, want the anchor", focusedNames(tt))
	}
	if h.open {
		t.Error("reopened")
	}
}

// Both themes draw the panel: the raised surface with the border, over the page, and the anchor is not covered.
func TestPopoverPixelsBothThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		env := theme.ForPalette(dark, false)
		h := &popHarness{x: 40, y: 8}
		tt := newPop(t, h, kittest.Options{W: 520, H: 400, Dark: dark, ReduceMotion: true})
		p := openPop(t, h, tt)
		img := kittest.ImageOf(tt)
		if got := kittest.PixelAt(img, p.X+p.W-8, p.Y+p.H-3); !kittest.Near(got, env.P.SurfaceRaised, 4) {
			t.Errorf("dark=%v: panel fill %v, want %v", dark, got, env.P.SurfaceRaised)
		}
		if got := kittest.PixelAt(img, p.X+p.W/2, p.Y); !kittest.Near(got, env.P.Border, 40) {
			t.Errorf("dark=%v: panel border %v, want near %v", dark, got, env.P.Border)
		}
		if got := kittest.PixelAt(img, p.X+p.W+20, p.Y+p.H/2); !kittest.Near(got, env.P.Surface, 4) {
			t.Errorf("dark=%v: the page beside the panel %v changed (no backdrop)", dark, got)
		}
	}
}
