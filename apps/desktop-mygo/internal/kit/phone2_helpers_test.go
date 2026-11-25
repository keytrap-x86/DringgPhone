package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
)

// stretchView renders body in a full-window column on the theme surface, padded
// by 16, children stretched, so a component takes the width it is given.
func stretchView(t testing.TB, o kittest.Options, body func(c *ui.Context, env theme.Env)) *ui.Tester {
	t.Helper()
	if o.W == 0 {
		o.W = 400
	}
	if o.H == 0 {
		o.H = 700
	}
	return kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Padding(16).Justify(ui.Start).AlignItems(ui.Stretch).Gap(8).Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
			body(c, env)
		})
	}, o)
}

// centre is the middle of a rectangle.
func centre(r ui.Rect) (x, y float32) { return r.X + r.W/2, r.Y + r.H/2 }

// clickRect clicks the middle of r and builds the frames that show its effect.
func clickRect(tt *ui.Tester, r ui.Rect) {
	x, y := centre(r)
	tt.ClickAt(x, y)
	tt.Frame()
	tt.Frame()
}

// rolesNamed counts the accessibility nodes of a role.
func countRole(tt *ui.Tester, role ui.Role) int {
	n := 0
	for _, a := range tt.AccessAll() {
		if a.Role == role {
			n++
		}
	}
	return n
}

// overlaps reports whether two rectangles share area (touching edges do not).
func overlaps(a, b ui.Rect) bool {
	return a.X < b.X+b.W-0.01 && b.X < a.X+a.W-0.01 && a.Y < b.Y+b.H-0.01 && b.Y < a.Y+a.H-0.01
}
