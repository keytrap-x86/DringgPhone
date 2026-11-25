package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func TestModeForFirstFrameUsesRawBreakpoints(t *testing.T) {
	cases := []struct {
		w    float32
		want LayoutMode
	}{{0, ModeCompact}, {320, ModeCompact}, {679, ModeCompact}, {680, ModeMedium}, {690, ModeMedium}, {999, ModeMedium}, {1000, ModeWide}, {1600, ModeWide}}
	for _, c := range cases {
		if got := ModeFor(c.w, ModeUnset); got != c.want {
			t.Errorf("ModeFor(%v, unset) = %v, want %v", c.w, got, c.want)
		}
	}
}

func TestModeForHysteresisBand(t *testing.T) {
	// Going up needs 16 DIPs more than the breakpoint; going down happens at the breakpoint.
	up := []struct {
		w    float32
		prev LayoutMode
		want LayoutMode
	}{
		{680, ModeCompact, ModeCompact}, {690, ModeCompact, ModeCompact}, {695.9, ModeCompact, ModeCompact}, {696, ModeCompact, ModeMedium},
		{1000, ModeMedium, ModeMedium}, {1015.9, ModeMedium, ModeMedium}, {1016, ModeMedium, ModeWide},
		{679.9, ModeMedium, ModeCompact}, {680, ModeMedium, ModeMedium}, {690, ModeMedium, ModeMedium},
		{999.9, ModeWide, ModeMedium}, {1000, ModeWide, ModeWide}, {1010, ModeWide, ModeWide},
	}
	for _, c := range up {
		if got := ModeFor(c.w, c.prev); got != c.want {
			t.Errorf("ModeFor(%v, %v) = %v, want %v", c.w, c.prev, got, c.want)
		}
	}
}

func TestModeForJumpsAcrossBothBreakpoints(t *testing.T) {
	if got := ModeFor(1400, ModeCompact); got != ModeWide {
		t.Errorf("compact -> 1400: %v", got)
	}
	if got := ModeFor(320, ModeWide); got != ModeCompact {
		t.Errorf("wide -> 320: %v", got)
	}
	if got := ModeFor(1005, ModeCompact); got != ModeMedium {
		t.Errorf("compact -> 1005 stops at medium until 1016: %v", got)
	}
	if got := ModeFor(float32(nanF()), ModeWide); got != ModeCompact {
		t.Errorf("NaN width: %v", got)
	}
	if got := ModeFor(-5, ModeWide); got != ModeCompact {
		t.Errorf("negative width: %v", got)
	}
	if got := ModeFor(800, LayoutMode(77)); got != ModeMedium {
		t.Errorf("an out-of-range previous mode is treated as unset: %v", got)
	}
}

func nanF() float64 { z := 0.0; return z / z }

// A window dragged back and forth across 680 and 1000 must not flap: the mode
// changes once per crossing of the wider band.
func TestModeForDoesNotFlapWhileResizing(t *testing.T) {
	m := ModeUnset
	changes := 0
	step := func(w float32) {
		n := ModeFor(w, m)
		if n != m {
			changes++
		}
		m = n
	}
	for _, w := range []float32{670, 678, 682, 679, 685, 690, 681, 694, 679.5, 681} { // jitter around 680 from below: never leaves compact...
		step(w)
	}
	// ...and 682 etc. only after the unset start at 670: compact all along.
	if m != ModeCompact || changes != 1 {
		t.Errorf("jitter around 680 from compact: mode %v after %d changes", m, changes)
	}
	changes = 0
	for _, w := range []float32{700, 690, 684, 696, 690, 681, 700} { // entered medium at 700, jitter down to 681: stays
		step(w)
	}
	if m != ModeMedium || changes != 1 {
		t.Errorf("jitter above 680 from medium: mode %v after %d changes", m, changes)
	}
	changes = 0
	for _, w := range []float32{1005, 995, 1010, 1000, 1014, 1001} {
		step(w)
	}
	if m != ModeMedium && m != ModeWide || changes > 1 {
		t.Errorf("jitter around 1000: mode %v after %d changes", m, changes)
	}
}

func TestSplitWidthsNeverOverflow(t *testing.T) {
	for w := float32(0); w <= 1700; w += 0.5 {
		for _, mode := range []LayoutMode{ModeCompact, ModeMedium, ModeWide} {
			nav, list, detail := SplitWidths(w, mode)
			if nav < 0 || list < 0 || detail < 0 {
				t.Fatalf("w=%v %v: negative pane %v %v %v", w, mode, nav, list, detail)
			}
			if mode != ModeCompact && nav+list+detail > w+0.001 {
				t.Fatalf("w=%v %v: %v + %v + %v overflow", w, mode, nav, list, detail)
			}
		}
	}
}

func TestSplitWidthsMatchTheSpecReferenceWidths(t *testing.T) {
	nav, list, detail := SplitWidths(760, ModeMedium)
	if nav != 56 || list != 288 || detail != 416 {
		t.Errorf("760: %v %v %v, want 56 288 416 (docs/ui-spec.md 3.1)", nav, list, detail)
	}
	nav, list, detail = SplitWidths(1040, ModeWide)
	if nav != 176 || list != 320 || detail != 544 {
		t.Errorf("1040: %v %v %v, want 176 320 544", nav, list, detail)
	}
	// The soft minimums: the spec's 360 detail does not fit at 680 (56 + 280 + 344).
	_, list, detail = SplitWidths(680, ModeMedium)
	if list != tokens.ListPaneMin || detail != 344 {
		t.Errorf("680: list %v detail %v", list, detail)
	}
	_, list, detail = SplitWidths(1000, ModeWide)
	if list != 320 || detail != 504 {
		t.Errorf("1000: list %v detail %v, want 320 and the spec's 504", list, detail)
	}
	if _, l, d := SplitWidths(999, ModeMedium); l != 320 || d != 623 {
		t.Errorf("999: %v %v", l, d)
	}
	if n, l, d := SplitWidths(500, ModeCompact); n != 0 || l != 500 || d != 500 {
		t.Errorf("compact: %v %v %v", n, l, d)
	}
}

func TestSplitLayoutNavVariant(t *testing.T) {
	for mode, want := range map[LayoutMode]NavVariant{ModeCompact: NavBottom, ModeMedium: NavRail, ModeWide: NavRailLabels, ModeUnset: NavBottom} {
		if got := (SplitLayout{Mode: mode}).NavVariant(); got != want {
			t.Errorf("%v: %v", mode, got)
		}
	}
}

type splitHarness struct {
	mode                 LayoutMode
	showDetail           bool
	res                  SplitViewResult
	navSel               int
	listBuilt            int
	detailBuilt          int
	got                  SplitLayout
	listRect, detailRect ui.Rect
	navRect              ui.Rect
	reduce               bool
}

func (h *splitHarness) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	items := []NavItem{{Icon: IconGrid3x3, Label: "Clavier"}, {Icon: IconPhone, Label: "Appels"}, {Icon: IconHistory, Label: "Historique"}, {Icon: IconUsers, Label: "Contacts"}}
	h.listBuilt, h.detailBuilt = 0, 0
	h.res = SplitView(c, SplitViewProps{Mode: &h.mode, ShowDetail: h.showDetail,
		Nav: func(l SplitLayout) {
			h.got = l
			h.navRect = NavBar(c, NavBarProps{Items: items, Selected: &h.navSel, Variant: l.NavVariant(), AccessLabel: "Navigation", WindowWidth: l.Width}).Rect
		},
		List: func(l SplitLayout) {
			h.listBuilt++
			h.listRect = ui.Box(c.Key("list-content")).Grow(1).Background(env.P.SurfaceMuted).Bounds()
			ui.Button(c, "Liste")
		},
		Detail: func(l SplitLayout) {
			h.detailBuilt++
			h.detailRect = ui.Box(c.Key("detail-content")).Grow(1).Bounds()
			ui.Button(c, "Détail")
		}})
}

func TestSplitViewLaysOutEveryWidthWithoutOverflow(t *testing.T) {
	for _, w := range []int{320, 360, 480, 679, 680, 696, 760, 999, 1000, 1016, 1040, 1280, 1600} {
		h := &splitHarness{}
		tt := kittest.New(t, h.view, kittest.Options{W: w, H: 500})
		tt.Frame()
		l := h.res.Layout
		if h.res.Rect.W != float32(w) {
			t.Errorf("w=%d: container %v wide", w, h.res.Rect.W)
		}
		switch l.Mode {
		case ModeCompact:
			if h.navRect.H != tokens.NavBottomHeight || h.navRect.W != float32(w) {
				t.Errorf("w=%d: bottom bar %+v", w, h.navRect)
			}
			if h.listBuilt != 1 || h.detailBuilt != 0 {
				t.Errorf("w=%d compact: list=%d detail=%d, want only the list", w, h.listBuilt, h.detailBuilt)
			}
			if h.listRect.W > float32(w) {
				t.Errorf("w=%d: list content %v wide", w, h.listRect.W)
			}
		default:
			if h.listBuilt != 1 || h.detailBuilt != 1 {
				t.Errorf("w=%d: list=%d detail=%d", w, h.listBuilt, h.detailBuilt)
			}
			if got := h.navRect.W + h.listRect.W + h.detailRect.W; got > float32(w)+0.01 {
				t.Errorf("w=%d %v: nav %v + list %v + detail %v = %v overflows", w, l.Mode, h.navRect.W, h.listRect.W, h.detailRect.W, got)
			}
			if h.navRect.W != l.NavWidth {
				t.Errorf("w=%d: nav drew %v, layout says %v", w, h.navRect.W, l.NavWidth)
			}
		}
		if got := l.Mode; got != ModeFor(float32(w), ModeUnset) {
			t.Errorf("w=%d: mode %v", w, got)
		}
	}
}

func TestSplitViewKeepsHysteresisAcrossResizes(t *testing.T) {
	h := &splitHarness{}
	tt := kittest.New(t, h.view, kittest.Options{W: 700, H: 400})
	if h.res.Layout.Mode != ModeMedium {
		t.Fatalf("700: %v", h.res.Layout.Mode)
	}
	tt.SetSize(690, 400) // inside the band: stays medium
	tt.Frame()
	if h.res.Layout.Mode != ModeMedium {
		t.Errorf("690 from medium: %v", h.res.Layout.Mode)
	}
	tt.SetSize(679, 400)
	tt.Frame()
	if h.res.Layout.Mode != ModeCompact {
		t.Errorf("679: %v", h.res.Layout.Mode)
	}
	tt.SetSize(690, 400) // inside the band: stays compact
	tt.Frame()
	if h.res.Layout.Mode != ModeCompact {
		t.Errorf("690 from compact: %v", h.res.Layout.Mode)
	}
	tt.SetSize(696, 400)
	tt.Frame()
	if h.res.Layout.Mode != ModeMedium {
		t.Errorf("696: %v", h.res.Layout.Mode)
	}
}

func TestSplitViewCompactShowsListOrDetailAndTheSlideHonoursReducedMotion(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		h := &splitHarness{}
		tt := kittest.New(t, h.view, kittest.Options{W: 360, H: 500, ReduceMotion: reduce})
		if h.listBuilt != 1 || h.detailBuilt != 0 {
			t.Fatalf("reduce=%v list=%d detail=%d", reduce, h.listBuilt, h.detailBuilt)
		}
		h.showDetail = true
		tt.Frame()
		if h.listBuilt != 0 || h.detailBuilt != 1 {
			t.Errorf("reduce=%v after push: list=%d detail=%d", reduce, h.listBuilt, h.detailBuilt)
		}
		// The new pane is fully in place after the slide, at once under reduced motion.
		if reduce {
			if h.detailRect.X != 0 {
				t.Errorf("reduced motion: pane at x=%v right after the push", h.detailRect.X)
			}
		}
		kittest.Settle(tt)
		if h.detailRect.X != 0 || h.detailRect.W != 360 {
			t.Errorf("reduce=%v settled detail %+v", reduce, h.detailRect)
		}
		if _, ok := tt.Access("Liste"); ok {
			t.Errorf("reduce=%v: the hidden list still takes focus", reduce)
		}
	}
}

func TestSplitViewModeExposedToChildren(t *testing.T) {
	h := &splitHarness{}
	kittest.New(t, h.view, kittest.Options{W: 1040, H: 400})
	if h.got.Mode != ModeWide || h.got.ListWidth != 320 || h.got.DetailWidth != 544 || h.got.NavVariant() != NavRailLabels {
		t.Errorf("children saw %+v", h.got)
	}
}
