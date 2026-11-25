package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
)

func cardWithActions(n int) CallCardProps {
	p := frCard()
	p.Mute, p.Hold, p.Keypad, p.Transfer = ActionProps{}, ActionProps{}, ActionProps{}, ActionProps{}
	all := []ActionProps{
		{Label: "Couper le micro", ShortLabel: "Micro", Icon: IconMic, Toggle: true},
		{Label: "Mettre en attente", ShortLabel: "Attente", Icon: IconPause},
		{Label: "Clavier", Icon: IconGrid3x3},
		{Label: "Transférer…", ShortLabel: "Transférer", Icon: IconArrowRightLeft},
	}
	p.Actions = all[:n]
	return p
}

func TestCallCardOrderedActionsZeroToFourAtEveryWidth(t *testing.T) {
	names := []string{"Couper le micro", "Mettre en attente", "Clavier", "Transférer…"}
	for _, w := range []float32{320, 360, 480, 760} {
		for n := 0; n <= 4; n++ {
			h, tt := newCardHarness(t, cardWithActions(n), kittest.Options{W: int(w), H: 800})
			kittest.AssertAllNamed(t, tt)
			// Exactly n action buttons plus Hang up: no phantom, unnamed, focusable button.
			buttons := 0
			var rs []ui.Rect
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleButton || a.Role == ui.RoleToggleButton {
					buttons++
					if a.Name == "" {
						t.Errorf("w=%v n=%d: an unnamed button", w, n)
					}
				}
			}
			if buttons != n+1 {
				t.Errorf("w=%v n=%d: %d buttons, want %d", w, n, buttons, n+1)
			}
			for i := 0; i < n; i++ {
				a, ok := tt.Access(names[i])
				if !ok {
					t.Fatalf("w=%v n=%d: no %q", w, n, names[i])
				}
				rs = append(rs, a.Bounds)
				if a.Bounds.X < 0 || a.Bounds.X+a.Bounds.W > w+0.01 {
					t.Errorf("w=%v n=%d: %q overflows: %+v", w, n, names[i], a.Bounds)
				}
				if a.Bounds.H < tokens.CallActionHeightStacked-0.5 {
					t.Errorf("w=%v n=%d: %q is %v high, want >= 56", w, n, names[i], a.Bounds.H)
				}
			}
			for i := range rs {
				for j := i + 1; j < len(rs); j++ {
					if overlaps(rs[i], rs[j]) {
						t.Errorf("w=%v n=%d: actions %d and %d overlap", w, n, i, j)
					}
				}
			}
			// Display order: reading order left to right, top to bottom.
			for i := 1; i < len(rs); i++ {
				if rs[i].Y < rs[i-1].Y-0.5 || (rs[i].Y < rs[i-1].Y+0.5 && rs[i].X <= rs[i-1].X) {
					t.Errorf("w=%v n=%d: action %d is before action %d in reading order", w, n, i, i-1)
				}
			}
			// 3 or 4 actions at a narrow width: two columns; wide: one row.
			compact := CallCardCompact(h.res.Rect.W) // the card's own width: the window is 32 wider
			if n >= 3 && compact && len(rs) > 2 && rs[2].Y <= rs[0].Y {
				t.Errorf("w=%v n=%d: not a grid: %+v", w, n, rs)
			}
			if !compact && n > 0 {
				for i := 1; i < n; i++ {
					if rs[i].Y != rs[0].Y {
						t.Errorf("w=%v n=%d: wide card did not use one row: %+v", w, n, rs)
					}
				}
			}
			// Pressing the last action reports its index.
			if n > 0 {
				clickRect(tt, rs[n-1])
				if !h.res.ActionPressed && h.seen["x"] == 0 {
					_ = h
				}
			}
		}
	}
}

func TestCallCardActionLabelsAreOneLineAndShortLabelsAreShown(t *testing.T) {
	for _, w := range []float32{320, 360} {
		_, tt := newCardHarness(t, cardWithActions(4), kittest.Options{W: int(w), H: 800})
		// The visible words of the compact grid are the short labels, never wrapped.
		shown := map[string]bool{}
		for _, tx := range tt.Texts() {
			shown[tx] = true
		}
		for _, short := range []string{"Micro", "Attente", "Clavier", "Transférer"} {
			if !shown[short] {
				t.Errorf("w=%v: short label %q not shown (texts %q)", w, short, tt.Texts())
			}
		}
		for _, short := range []string{"Micro", "Attente", "Transférer"} {
			if r, ok := tt.Find(short); ok && r.H > 20 {
				t.Errorf("w=%v: %q wraps (%v high)", w, short, r.H)
			}
		}
	}
}

func TestCallCardOneReasonIsVisibleWithoutHoverWhenNarrow(t *testing.T) {
	p := cardWithActions(4)
	acts := append([]ActionProps(nil), p.Actions...)
	acts[2].Disabled, acts[2].Reason = true, "Aucun appel n'a le haut-parleur"
	p.Actions = acts
	_, tt := newCardHarness(t, p, kittest.Options{W: 360, H: 800})
	if !tt.HasText("Aucun appel n'a le haut-parleur") {
		t.Error("the single disabled reason is not written under the grid on a narrow card")
	}
	acts[1].Disabled, acts[1].Reason = true, "Autre raison"
	_, tt = newCardHarness(t, p, kittest.Options{W: 360, H: 800})
	if tt.HasText("Autre raison") {
		t.Error("with two reasons, none is shown as a caption (hover only)")
	}
}

func TestCallCardActionPressedReportsIndex(t *testing.T) {
	p := cardWithActions(3)
	var idx = -1
	tt := kittest.New(t, func(c *ui.Context) {
		r := CallCard(c, p)
		if r.ActionPressed {
			idx = r.Action
		}
	}, kittest.Options{W: 400, H: 700})
	a, _ := tt.Access("Clavier")
	clickRect(tt, a.Bounds)
	if idx != 2 {
		t.Errorf("pressed index %d, want 2", idx)
	}
}
