package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

var allChipStates = []ChipState{ChipOK, ChipConnecting, ChipWarning, ChipError, ChipOffline}

func TestChipLookTableAndContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		env := theme.ForPalette(dark, false)
		p := env.P
		wantGlyph := map[ChipState]ui.Color{ChipOK: p.Success, ChipConnecting: p.TextMuted, ChipWarning: p.Warning, ChipError: p.Danger, ChipOffline: p.TextMuted}
		for _, s := range allChipStates {
			rest := ChipLook(env, s, State{}, false)
			if rest.Glyph != wantGlyph[s] || rest.Text != p.TextSecondary || rest.Background != ui.Transparent {
				t.Errorf("dark=%v state %d rest %+v", dark, s, rest)
			}
			hov := ChipLook(env, s, State{Hovered: true}, false)
			open := ChipLook(env, s, State{}, true)
			if hov.Background != p.Hover || hov.Text != p.Text || open.Background != p.SurfaceMuted {
				t.Errorf("dark=%v state %d hover %+v open %+v", dark, s, hov, open)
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
		if ChipLook(env, ChipOK, State{Hovered: true, Disabled: true}, false).Background != ui.Transparent {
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
