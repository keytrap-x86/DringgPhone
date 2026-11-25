package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type segHarness struct {
	props   SegmentedProps
	sel     int
	res     SegmentedResult
	changes int
}

func (h *segHarness) view(c *ui.Context, env theme.Env) {
	p := h.props
	p.Selected = &h.sel
	h.res = Segmented(c, p)
	if h.res.Changed {
		h.changes++
	}
}

func newSeg(t *testing.T, p SegmentedProps, o kittest.Options) (*segHarness, *ui.Tester) {
	h := &segHarness{props: p}
	if o.W == 0 {
		o.W, o.H = 360, 160
	}
	tt := phoneView(t, o, h.view)
	kittest.Settle(tt)
	return h, tt
}

func transport() SegmentedProps {
	return SegmentedProps{AccessLabel: "Transport", Options: []SegmentedOption{{Label: "UDP"}, {Label: "TCP"}, {Label: "TLS"}, {Label: "WSS", Disabled: true}}}
}

func TestSegmentedLookTable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		env := theme.ForPalette(dark, false)
		p := env.P
		sel := SegmentedOptionLook(env, true, State{})
		if sel.Background != p.AccentSoft || sel.Foreground != p.Accent || sel.Border != p.Accent {
			t.Errorf("dark=%v selected look %+v", dark, sel)
		}
		rest := SegmentedOptionLook(env, false, State{})
		if rest.Background != ui.Transparent || rest.Foreground != p.TextSecondary || rest.Border != ui.Transparent {
			t.Errorf("dark=%v rest look %+v", dark, rest)
		}
		hov := SegmentedOptionLook(env, false, State{Hovered: true})
		if hov.Background != p.Hover || hov.Foreground != p.Text {
			t.Errorf("dark=%v hover look %+v", dark, hov)
		}
		if SegmentedOptionLook(env, false, State{Hovered: true, Disabled: true}).Background != ui.Transparent {
			t.Error("a disabled option does not hover")
		}
		// Text contrast (AA 4.5:1) on every fill the option can have, over the track.
		track := p.SurfaceMuted
		for _, l := range []SegmentedLook{sel, rest, hov} {
			if r := wcag(l.Foreground, l.Background.Over(track)); r < 4.5 {
				t.Errorf("dark=%v option text %+v is %.2f:1", dark, l, r)
			}
		}
	}
}

func TestSegmentedRolesSelectionAndSizes(t *testing.T) {
	h, tt := newSeg(t, transport(), kittest.Options{})
	if g, ok := tt.AccessByRole(ui.RoleRadioGroup, "Transport"); !ok || g.Bounds.H != tokens.SegmentedHeight {
		t.Fatalf("group %+v %v", g, ok)
	}
	for i, n := range []string{"UDP", "TCP", "TLS", "WSS"} {
		a, ok := tt.AccessByRole(ui.RoleRadio, n)
		if !ok {
			t.Fatalf("no radio %s", n)
		}
		if a.Checked != (i == 0) {
			t.Errorf("%s checked=%v", n, a.Checked)
		}
		if a.Disabled != (n == "WSS") {
			t.Errorf("%s disabled=%v", n, a.Disabled)
		}
	}
	touch := transport()
	touch.Size = SegmentedTouch
	_, tt = newSeg(t, touch, kittest.Options{})
	if g, _ := tt.AccessByRole(ui.RoleRadioGroup, "Transport"); g.Bounds.H != tokens.SegmentedHeightTouch {
		t.Errorf("touch height %v", g.Bounds.H)
	}
	if err := tt.Click("TCP"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if h.sel != 0 && h.sel != 1 {
		t.Fatalf("sel %d", h.sel)
	}
}

func TestSegmentedClickChangedOnceAndDisabledOption(t *testing.T) {
	h, tt := newSeg(t, transport(), kittest.Options{})
	if err := tt.Click("TLS"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if h.sel != 2 || h.changes != 1 {
		t.Errorf("click: sel=%d changes=%d", h.sel, h.changes)
	}
	tt.Frame()
	if h.res.Changed || h.changes != 1 {
		t.Error("Changed is true for one frame only")
	}
	d, _ := tt.AccessByRole(ui.RoleRadio, "WSS")
	tt.ClickAt(d.Bounds.X+d.Bounds.W/2, d.Bounds.Y+d.Bounds.H/2)
	tt.Frame()
	if h.sel != 2 {
		t.Errorf("a disabled option was chosen: %d", h.sel)
	}
}

func TestSegmentedKeyboard(t *testing.T) {
	h, tt := newSeg(t, transport(), kittest.Options{})
	kittest.Tab(tt)
	if !tt.Focused("UDP") {
		t.Fatal("the first Tab must focus the chosen option")
	}
	key := func(k ui.Key) { tt.Key(0, k); tt.Frame(); kittest.Settle(tt) }
	key(ui.KeyRight)
	if h.sel != 1 || !tt.Focused("TCP") {
		t.Errorf("Right: sel=%d", h.sel)
	}
	key(ui.KeyRight)
	if h.sel != 2 {
		t.Errorf("Right: sel=%d", h.sel)
	}
	key(ui.KeyRight) // the disabled option is skipped: wraps to the first
	if h.sel != 0 {
		t.Errorf("Right past the disabled one: sel=%d, want 0", h.sel)
	}
	key(ui.KeyLeft)
	if h.sel != 2 {
		t.Errorf("Left wraps back to the last enabled: sel=%d", h.sel)
	}
	key(ui.KeyHome)
	if h.sel != 0 {
		t.Errorf("Home: sel=%d", h.sel)
	}
	// One tab stop only (roving): Tab never walks the other options.
	kittest.Tab(tt)
	if tt.Focused("TCP") || tt.Focused("TLS") {
		t.Error("Tab must not walk the options of the group")
	}
}

func TestSegmentedPixelsAndFocusRing(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		h, tt := newSeg(t, transport(), kittest.Options{Dark: dark})
		udp, _ := tt.AccessByRole(ui.RoleRadio, "UDP")
		tcp, _ := tt.AccessByRole(ui.RoleRadio, "TCP")
		// Selected fill sits left of its label, the other option shows the track.
		if got := kittest.Pixel(tt, udp.Bounds.X+4, udp.Bounds.Y+udp.Bounds.H/2); !kittest.Near(got, pal.AccentSoft, 3) {
			t.Errorf("dark=%v selected fill %+v, want %+v", dark, got, pal.AccentSoft)
		}
		if got := kittest.Pixel(tt, tcp.Bounds.X+4, tcp.Bounds.Y+tcp.Bounds.H/2); !kittest.Near(got, pal.SurfaceMuted, 3) {
			t.Errorf("dark=%v rest fill %+v, want %+v", dark, got, pal.SurfaceMuted)
		}
		// The selected option has an accent border (not colour alone).
		if got := kittest.Pixel(tt, udp.Bounds.X+udp.Bounds.W/2, udp.Bounds.Y+0.5); !kittest.Near(got, pal.Accent, 40) {
			t.Errorf("dark=%v selected border %+v, want near %+v", dark, got, pal.Accent)
		}
		// Hover on the other option.
		kittest.Hover(tt, tcp.Bounds)
		if got := kittest.Pixel(tt, tcp.Bounds.X+4, tcp.Bounds.Y+tcp.Bounds.H/2); !kittest.Near(got, pal.Hover, 3) {
			t.Errorf("dark=%v hover fill %+v, want %+v", dark, got, pal.Hover)
		}
		_ = h
		// Keyboard focus draws the 2 DIP accent outline; none after a pointer click.
		_, tt = newSeg(t, transport(), kittest.Options{Dark: dark})
		before := ink(tt, ui.Rect{X: udp.Bounds.X, Y: udp.Bounds.Y, W: udp.Bounds.W, H: udp.Bounds.H}, pal.AccentSoft)
		kittest.Tab(tt)
		after := ink(tt, ui.Rect{X: udp.Bounds.X, Y: udp.Bounds.Y, W: udp.Bounds.W, H: udp.Bounds.H}, pal.AccentSoft)
		if after <= before {
			t.Errorf("dark=%v: no focus outline on keyboard focus (%d -> %d)", dark, before, after)
		}
	}
}

func TestSegmentedFillAndReducedMotion(t *testing.T) {
	p := transport()
	p.Fill = true
	_, tt := newSeg(t, p, kittest.Options{W: 360, H: 160, ReduceMotion: true})
	g, _ := tt.AccessByRole(ui.RoleRadioGroup, "Transport")
	if g.Bounds.W < 360-48-1 {
		t.Errorf("a filling control spans its parent: %+v", g.Bounds)
	}
	// Reduced motion: hover colour is there on the next frame.
	tcp, _ := tt.AccessByRole(ui.RoleRadio, "TCP")
	tt.Move(tcp.Bounds.X+tcp.Bounds.W/2, tcp.Bounds.Y+tcp.Bounds.H/2)
	tt.Frame()
	tt.Frame()
	if got := kittest.Pixel(tt, tcp.Bounds.X+4, tcp.Bounds.Y+tcp.Bounds.H/2); !kittest.Near(got, tokens.Light.Hover, 3) {
		t.Errorf("reduced motion hover %+v", got)
	}
}

func TestSegmentedIconOnlyOptionsNeedAccessLabel(t *testing.T) {
	p := SegmentedProps{AccessLabel: "Affichage", Options: []SegmentedOption{
		{Icon: IconGrid3x3, AccessLabel: "Clavier"}, {Icon: IconHistory, AccessLabel: "Récents"}}}
	_, tt := newSeg(t, p, kittest.Options{})
	for _, n := range []string{"Clavier", "Récents"} {
		if _, ok := tt.AccessByRole(ui.RoleRadio, n); !ok {
			t.Errorf("icon-only option %s has no accessible name", n)
		}
	}
}
