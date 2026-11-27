package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func TestEmptyStateLayoutAndAction(t *testing.T) {
	var state ui.Rect
	clicks := 0
	view := func(withAction bool) func(c *ui.Context, env theme.Env) {
		return func(c *ui.Context, env theme.Env) {
			p := EmptyStateProps{Icon: IconPhone, Title: "Aucun appel", Body: "Les appels apparaissent ici, avec leur durée et leur état.", Key: "e"}
			if withAction {
				p.Action = func() {
					if Button(c, ButtonProps{Label: "Composer", Variant: VariantOutline}).Clicked() {
						clicks++
					}
				}
			}
			state = EmptyState(c, p).Bounds()
		}
	}
	tt := phoneView(t, kittest.Options{W: 280, H: 400}, view(true))
	if state.W > tokens.EmptyMaxWidth+0.5 || state.X+state.W > 280 {
		t.Errorf("state %+v overflows 280 / max %v", state, tokens.EmptyMaxWidth)
	}
	if g, ok := tt.AccessByRole(ui.RoleGroup, "Aucun appel"); !ok || g.Bounds.H < 150 {
		t.Errorf("group %+v %v", g, ok)
	}
	if !tt.HasText("Les appels apparaissent ici, avec leur durée et leur état.") {
		t.Error("body missing")
	}
	// The body wraps inside 280 wide: it is taller than one line.
	if err := tt.Click("Composer"); err != nil || clicks != 1 {
		t.Fatalf("action click: %v %d", err, clicks)
	}
	// The icon sits in a muted 64 DIP square.
	icon := ui.Rect{X: state.X + state.W/2 - 32, Y: state.Y + tokens.EmptyPad + 1.5, W: 64, H: 64}
	if got := kittest.Pixel(tt, icon.X+3, icon.Y+3); !kittest.Near(got, tokens.Light.SurfaceMuted, 3) {
		t.Errorf("icon box %+v at %+v", got, icon)
	}
	// Without an action, no button.
	tt = phoneView(t, kittest.Options{W: 280, H: 400}, view(false))
	if _, ok := tt.Access("Composer"); ok {
		t.Error("no action, no button")
	}
}

func TestEmptyStateBothThemesAndTitleOnly(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		var r ui.Rect
		tt := phoneView(t, kittest.Options{Dark: dark, W: 360, H: 300}, func(c *ui.Context, env theme.Env) {
			r = EmptyState(c, EmptyStateProps{Title: "Aucun compte"}).Bounds()
		})
		if r.W == 0 || r.H == 0 {
			t.Fatalf("title-only state has no size %+v", r)
		}
		// Title ink in the text colour: some pixel is near the primary text colour.
		found := false
		img := kittest.ImageOf(tt)
		for y := int(r.Y); y < int(r.Y+r.H) && !found; y++ {
			for x := int(r.X); x < int(r.X+r.W); x++ {
				if kittest.Near(kittest.PixelAt(img, float32(x), float32(y)), pal.Text, 20) {
					found = true
					break
				}
			}
		}
		if !found {
			t.Errorf("dark=%v: no title ink in the text colour", dark)
		}
	}
}
