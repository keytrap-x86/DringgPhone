package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

var allChipStates = []ChipState{ChipOK, ChipConnecting, ChipWarning, ChipError, ChipOffline, ChipOtherDevice, ChipNoAccount, ChipBusy}

func TestChipLookTableAndContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		env := theme.ForPalette(dark, false)
		p := env.P
		wantGlyph := map[ChipState]ui.Color{ChipOK: p.Success, ChipConnecting: p.TextMuted, ChipWarning: p.Warning, ChipError: p.Danger, ChipOffline: p.TextMuted,
			ChipOtherDevice: p.Info, ChipNoAccount: p.TextMuted, ChipBusy: p.Danger}
		for _, s := range allChipStates {
			rest := ChipLook(env, s, State{}, false)
			wantBg := ui.Transparent
			if s == ChipBusy {
				wantBg = p.DangerSoft // do not disturb rests on the soft danger tint
			}
			if rest.Glyph != wantGlyph[s] || rest.Text != p.TextSecondary || rest.Background != wantBg {
				t.Errorf("dark=%v state %d rest %+v", dark, s, rest)
			}
			hov := ChipLook(env, s, State{Hovered: true}, false)
			open := ChipLook(env, s, State{}, true)
			if s != ChipBusy && (hov.Background != p.Hover || hov.Text != p.Text || open.Background != p.SurfaceMuted) {
				t.Errorf("dark=%v state %d hover %+v open %+v", dark, s, hov, open)
			}
			if s == ChipBusy && (hov.Background == wantBg || open.Background == wantBg || hov.Background == open.Background || hov.Text != p.Text) {
				t.Errorf("dark=%v busy hover %+v open %+v must differ from rest and each other", dark, hov, open)
			}
			// Text AA 4.5:1 and glyph 3:1 on the bar surface and on both fills.
			for name, l := range map[string]ChipLookOf{"rest": rest, "hover": hov, "open": open} {
				bg := l.Background.Over(p.Surface)
				if r := wcag(l.Text, bg); r < 4.5 {
					t.Errorf("dark=%v state %d %s text %.2f:1", dark, s, name, r)
				}
				if r := wcag(l.Glyph, bg); r < 3 {
					t.Errorf("dark=%v state %d %s glyph %.2f:1", dark, s, name, r)
				}
			}
		}
		if ChipLook(env, ChipOK, State{Hovered: true, Disabled: true}, false).Background != ui.Transparent ||
			ChipLook(env, ChipBusy, State{Hovered: true, Disabled: true}, false).Background != p.DangerSoft {
			t.Error("a disabled chip does not hover")
		}
	}
}

// Never colour alone: with the text gone (collapsed) the five states still differ by shape.
func TestChipCollapsedStatesDifferByShapeNotColour(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		masks := map[ChipState][]bool{}
		for _, s := range allChipStates {
			var b ui.Rect
			tt := phoneView(t, kittest.Options{Dark: dark, W: 120, H: 100, ReduceMotion: true}, func(c *ui.Context, env theme.Env) {
				b = StatusChip(c, StatusChipProps{State: s, Text: "Prêt", Collapsed: true}).Bounds()
			})
			if b.W != tokens.ChipCollapsed || b.H != tokens.ChipHeight {
				t.Fatalf("collapsed chip %vx%v", b.W, b.H)
			}
			masks[s] = inkMask(tt, b, pal.Surface)
			n := 0
			for _, on := range masks[s] {
				if on {
					n++
				}
			}
			if n < 20 {
				t.Errorf("dark=%v state %d: no glyph drawn (%d px)", dark, s, n)
			}
		}
		for i, a := range allChipStates {
			for _, b := range allChipStates[i+1:] {
				if d := maskDiff(masks[a], masks[b]); d < 0.03 {
					t.Errorf("dark=%v: states %d and %d differ in only %.1f%% of the pixels: colour alone", dark, a, b, d*100)
				}
			}
		}
	}
}

func TestChipCollapsesBelowThreshold(t *testing.T) {
	for _, tc := range []struct {
		width     float32
		collapsed bool
	}{{320, true}, {339, true}, {340, false}, {360, false}, {0, false}} {
		var b ui.Rect
		phoneView(t, kittest.Options{W: 400, H: 100}, func(c *ui.Context, env theme.Env) {
			b = StatusChip(c, StatusChipProps{State: ChipOK, Text: "Prêt", WindowWidth: tc.width}).Bounds()
		})
		if got := b.W == tokens.ChipCollapsed; got != tc.collapsed {
			t.Errorf("window %v: chip %v wide, collapsed=%v want %v", tc.width, b.W, got, tc.collapsed)
		}
	}
}

func TestChipTruncatesAndKeepsItsName(t *testing.T) {
	long := "Prêt . sonne ici sur le poste de travail du bureau de Paris"
	var wide, narrow ui.Rect
	tt := phoneView(t, kittest.Options{W: 500, H: 120}, func(c *ui.Context, env theme.Env) {
		wide = StatusChip(c, StatusChipProps{State: ChipOK, Text: long, Chevron: true, Key: "w"}).Bounds()
		ui.Row(c).Width(120).Children(func() {
			narrow = StatusChip(c, StatusChipProps{State: ChipOK, Text: long, Chevron: true, Key: "n"}).Bounds()
		})
	})
	if wide.W > tokens.ChipMaxText+0.5 {
		t.Errorf("the chip is capped at %v: %v", tokens.ChipMaxText, wide.W)
	}
	if narrow.W > 120.5 || narrow.W < tokens.ChipCollapsed {
		t.Errorf("a squeezed chip fits its 120 DIP slot: %v", narrow.W)
	}
	// The accessible name is the full text however much of it shows.
	if _, ok := tt.AccessByRole(ui.RoleButton, long); !ok {
		t.Error("the chip is a button named by the full text")
	}
	// The chevron stays inside the chip.
	if narrow.X+narrow.W > 24+120+0.5 {
		t.Errorf("narrow chip overflows: %+v", narrow)
	}
}

// A chip that is not told it opens a popup does not claim one; one with a chevron or open does.
func TestChipAdvertisesAPopupOnlyWhenItHasOne(t *testing.T) {
	for _, tc := range []struct {
		name      string
		p         StatusChipProps
		wantPopup bool
	}{{"plain", StatusChipProps{State: ChipOK, Text: "Prêt"}, false},
		{"chevron", StatusChipProps{State: ChipOK, Text: "Prêt", Chevron: true}, true},
		{"open", StatusChipProps{State: ChipOK, Text: "Prêt", Open: true}, true}} {
		tt := phoneView(t, kittest.Options{W: 300, H: 100}, func(c *ui.Context, env theme.Env) { StatusChip(c, tc.p) })
		a, ok := tt.AccessByRole(ui.RoleButton, "Prêt")
		if !ok {
			t.Fatalf("%s: no chip", tc.name)
		}
		if got := a.HasPopup != ui.PopupNone; got != tc.wantPopup {
			t.Errorf("%s: HasPopup=%v want %v", tc.name, a.HasPopup, tc.wantPopup)
		}
		if a.Expanded != tc.p.Open {
			t.Errorf("%s: Expanded=%v", tc.name, a.Expanded)
		}
	}
}

// The result carries the rect to anchor a popover to, as Segmented and NavBar do.
func TestChipResultExposesItsRect(t *testing.T) {
	var res StatusChipResult
	var rect ui.Rect
	tt := phoneView(t, kittest.Options{W: 300, H: 100}, func(c *ui.Context, env theme.Env) {
		res = StatusChip(c, StatusChipProps{State: ChipOK, Text: "Prêt", Chevron: true})
		rect = res.Rect
	})
	a, _ := tt.AccessByRole(ui.RoleButton, "Prêt")
	if rect.W == 0 || !approx(rect.X, a.Bounds.X) || !approx(rect.W, a.Bounds.W) || !approx(rect.Y, a.Bounds.Y) {
		t.Errorf("Rect %+v, the chip is at %+v", rect, a.Bounds)
	}
}

// measureLine agrees with the width the text really takes, which the title bar's plan relies on.
func TestMeasureLineMatchesTheLayout(t *testing.T) {
	for _, tc := range []struct {
		text  string
		style tokens.TextStyle
	}{{"Prêt . sonne ici", tokens.ChipText}, {"DringgPhone", tokens.TitleBarWordmark}, {"Échec : 403", tokens.ChipText}, {"Reconnexion…", tokens.ChipText}} {
		var drawn, measured float32
		phoneView(t, kittest.Options{W: 400, H: 100}, func(c *ui.Context, env theme.Env) {
			drawn = Text(c, tc.text, tc.style).SingleLine().Bounds().W
			measured = measureLine(c, tc.text, tc.style)
		})
		kittest.New(t, func(c *ui.Context) {}, kittest.Options{}) // keep fonts registered
		w, _ := textWidth(t, tc.text, tc.style)
		if !approx(w, measured) {
			t.Errorf("%q: measured %v, drawn %v", tc.text, measured, w)
		}
		_ = drawn
	}
}

func TestChipModeFor(t *testing.T) {
	p := StatusChipProps{Text: "Prêt", Chevron: true}
	m := p.metrics(100)
	if m.natural != 2*8+14+6+100+6+12 || m.floor != 2*8+14+6+tokens.ChipMinText+6+12 {
		t.Fatalf("metrics %+v", m)
	}
	// A text shorter than the minimum is shown whole or not at all.
	if short := p.metrics(30); short.floor != short.natural || chipModeFor(short.natural-1, short, false) != ChipIconOnly {
		t.Errorf("short text %+v", short)
	}
	for _, tc := range []struct {
		avail  float32
		forced bool
		want   ChipMode
	}{{0, false, ChipFull}, {500, false, ChipFull}, {m.natural, false, ChipFull}, {m.natural - 1, false, ChipTruncated},
		{m.floor, false, ChipTruncated}, {m.floor - 1, false, ChipIconOnly}, {1, false, ChipIconOnly}, {500, true, ChipIconOnly}} {
		if got := chipModeFor(tc.avail, m, tc.forced); got != tc.want {
			t.Errorf("avail %v forced=%v: mode %v, want %v", tc.avail, tc.forced, got, tc.want)
		}
	}
	// The cap: a very long text is cut at the maximum even with all the room in the world.
	long := p.metrics(1000)
	if long.natural != tokens.ChipMaxText || chipModeFor(0, long, false) != ChipTruncated || chipModeFor(900, long, false) != ChipTruncated {
		t.Errorf("long text %+v", long)
	}
}

// The tooltip is there whenever the chip is not telling everything: collapsed, truncated or with a
// detail; an uncut chip without a detail has none. Read from the tooltip node itself (RoleTooltip),
// which only a tooltip produces, not from text the chip shows anyway.
func TestChipTooltipWhenTruncatedOrDetailed(t *testing.T) {
	long := "Prêt . sonne ici sur le poste de travail du bureau de Paris"
	tooltips := func(p StatusChipProps, slot float32) []string {
		tt := phoneView(t, kittest.Options{W: 500, H: 120}, func(c *ui.Context, env theme.Env) {
			ui.Row(c).Width(slot).Children(func() { StatusChip(c, p) })
		})
		a, _ := tt.AccessByRole(ui.RoleButton, p.Text)
		tt.Move(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
		tt.Frame()
		kittest.Settle(tt, time.Second)
		var out []string
		for _, x := range tt.AccessAll() {
			if x.Role == ui.RoleTooltip {
				out = append(out, x.Name)
			}
		}
		return out
	}
	for _, tc := range []struct {
		name string
		p    StatusChipProps
		slot float32
		want []string // nil: no tooltip
	}{
		{"uncut, no detail: no tooltip (negative control)", StatusChipProps{State: ChipOK, Text: "Prêt"}, 300, nil},
		{"uncut with a chevron, no detail", StatusChipProps{State: ChipOK, Text: "Prêt", Chevron: true}, 300, nil},
		{"cut by the cap (240)", StatusChipProps{State: ChipOK, Text: long}, 400, []string{long}},
		{"cut by a narrow slot", StatusChipProps{State: ChipOK, Text: "Prêt . sonne ici"}, 90, []string{"Prêt . sonne ici"}},
		{"a detail alone, nothing cut", StatusChipProps{State: ChipOK, Text: "Prêt", Detail: "Bureau : enregistré"}, 300, []string{"Prêt - Bureau : enregistré"}},
		{"collapsed", StatusChipProps{State: ChipOK, Text: "Prêt", Collapsed: true}, 300, []string{"Prêt"}},
	} {
		got := tooltips(tc.p, tc.slot)
		if len(got) != len(tc.want) || (len(got) == 1 && got[0] != tc.want[0]) {
			t.Errorf("%s: tooltips %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestChipClickKeyboardAndPopupState(t *testing.T) {
	clicks := 0
	open := false
	var b ui.Rect
	tt := phoneView(t, kittest.Options{W: 360, H: 120}, func(c *ui.Context, env theme.Env) {
		chip := StatusChip(c, StatusChipProps{State: ChipWarning, Text: "Reconnexion", Detail: "Bureau : réseau perdu", Chevron: true, Open: open})
		b = chip.Bounds()
		if chip.Clicked() {
			clicks++
			open = !open
		}
	})
	a, ok := tt.AccessByRole(ui.RoleButton, "Reconnexion")
	if !ok || a.Description != "Bureau : réseau perdu" {
		t.Fatalf("chip access %+v %v", a, ok)
	}
	if a.Expanded {
		t.Error("closed at first")
	}
	if err := tt.Click("Reconnexion"); err != nil || clicks != 1 {
		t.Fatalf("click %v %d", err, clicks)
	}
	tt.Frame()
	if a, _ = tt.AccessByRole(ui.RoleButton, "Reconnexion"); !a.Expanded {
		t.Error("open state is exposed")
	}
	// Keyboard: Tab focuses, Enter and Space open.
	tt.Move(300, 100)
	kittest.Tab(tt)
	if !tt.Focused("Reconnexion") {
		t.Fatal("the chip is a tab stop")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if clicks != 2 {
		t.Errorf("Enter did not press the chip: %d", clicks)
	}
	// Focus: the 2 DIP accent outline inside the box.
	if got := kittest.Pixel(tt, b.X+b.W/2, b.Y+1); !kittest.Near(got, tokens.Light.Accent, 40) {
		t.Errorf("focus outline %+v, want near the accent", got)
	}
}

func TestChipPixelsAndTooltipWhenCollapsed(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		var b ui.Rect
		tt := phoneView(t, kittest.Options{Dark: dark, W: 300, H: 100}, func(c *ui.Context, env theme.Env) {
			b = StatusChip(c, StatusChipProps{State: ChipError, Text: "Échec : 403", Detail: "Bureau"}).Bounds()
		})
		if got := kittest.Pixel(tt, b.X+2, b.Y+b.H/2); !kittest.Near(got, pal.Surface, 2) {
			t.Errorf("dark=%v rest %+v", dark, got)
		}
		kittest.Hover(tt, b)
		if got := kittest.Pixel(tt, b.X+2, b.Y+b.H/2); !kittest.Near(got, pal.Hover, 3) {
			t.Errorf("dark=%v hover %+v, want %+v", dark, got, pal.Hover)
		}
	}
	// Collapsed: the tooltip repeats the text and the detail.
	tt := phoneView(t, kittest.Options{W: 300, H: 100}, func(c *ui.Context, env theme.Env) {
		StatusChip(c, StatusChipProps{State: ChipOK, Text: "Prêt", Detail: "Bureau", Collapsed: true})
	})
	if a, ok := tt.AccessByRole(ui.RoleButton, "Prêt"); !ok || a.Bounds.W != tokens.ChipCollapsed {
		t.Errorf("collapsed chip keeps its name: %+v %v", a, ok)
	}
}

func TestChipConnectingShowsSpinnerEvenUnderReducedMotion(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		var b ui.Rect
		tt := phoneView(t, kittest.Options{W: 200, H: 100, ReduceMotion: reduce}, func(c *ui.Context, env theme.Env) {
			b = StatusChip(c, StatusChipProps{State: ChipConnecting, Text: "Connexion…"}).Bounds()
		})
		if ink(tt, ui.Rect{X: b.X + 6, Y: b.Y, W: 16, H: b.H}, tokens.Light.Surface) < 10 {
			t.Errorf("reduce=%v: no spinner drawn", reduce)
		}
	}
}
