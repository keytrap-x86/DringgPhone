package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func TestInitials(t *testing.T) {
	cases := []struct{ name, want string }{
		{"Alice Martin", "AM"},
		{"alice martin", "AM"},
		{"Alice", "A"},
		{"  Jean-Pierre   de la Fontaine ", "JF"},
		{"Élodie Durand", "ÉD"},
		{"élodie durand", "ÉD"}, // decomposed e + combining acute stays together, upper-cased base
		{"(Office) Bob", "OB"},
		{"O'Brien", "O"},
		{"山田 太郎", "山太"},
		{"山田太郎", "山"},
		{"Иван Петров", "ИП"},
		{"محمد علي", "مع"},
		{"김 민수", "김민"},
		{"한 하", "한하"},   // conjoining jamo stay whole
		{"क्ष त्र", "क्षत्र"}, // a virama binds the next letter: conjuncts stay whole
		{"", ""},
		{"   ", ""},
		{"+33 1 23 45 67 89", ""},
		{"602", ""},
		{"sip:alice@example.org", "S"}, // an address has letters: callers pass display names, not addresses
		{"😀 Bob", "B"},
		{"😀", ""},
	}
	for _, c := range cases {
		if got := Initials(c.name); got != c.want {
			t.Errorf("Initials(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAvatarSizesAndFill(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		for _, size := range []float32{0, tokens.AvatarSmall, tokens.AvatarMedium, tokens.AvatarLarge, tokens.AvatarHuge} {
			var b ui.Rect
			tt := phoneView(t, kittest.Options{Dark: dark, W: 200, H: 160}, func(c *ui.Context, env theme.Env) {
				b = Avatar(c, AvatarProps{Name: "Alice Martin", Size: size, AccessLabel: "Alice Martin"}).Bounds()
			})
			want := size
			if want == 0 {
				want = tokens.AvatarMedium
			}
			if b.W != want || b.H != want {
				t.Errorf("size %v: box %vx%v", size, b.W, b.H)
			}
			// Off-centre inside the disc: the muted fill; the initials sit at the centre.
			if got := kittest.Pixel(tt, b.X+want*0.5, b.Y+want*0.12); !kittest.Near(got, pal.SurfaceMuted, 3) {
				t.Errorf("size %v dark=%v fill %+v, want %+v", size, dark, got, pal.SurfaceMuted)
			}
			// The corner is outside the circle: the surface shows.
			if got := kittest.Pixel(tt, b.X+0.5, b.Y+0.5); !kittest.Near(got, pal.Surface, 3) {
				t.Errorf("size %v corner %+v is not the surface", size, got)
			}
		}
	}
}

func TestAvatarInitialsAndFallbackGlyph(t *testing.T) {
	var with, without, empty ui.Rect
	tt := phoneView(t, kittest.Options{W: 340, H: 200}, func(c *ui.Context, env theme.Env) {
		ui.Row(c).Gap(16).Children(func() {
			with = Avatar(c, AvatarProps{Name: "Alice Martin", Size: tokens.AvatarHuge, Key: "a", AccessLabel: "Alice Martin"}).Bounds()
			without = Avatar(c, AvatarProps{Name: "+33 1 23 45", Size: tokens.AvatarHuge, Key: "b"}).Bounds()
			empty = Avatar(c, AvatarProps{Size: tokens.AvatarHuge, Key: "c"}).Bounds()
		})
	})
	mid := func(r ui.Rect) ui.Rect { return ui.Rect{X: r.X + 16, Y: r.Y + 16, W: r.W - 32, H: r.H - 32} }
	bg := tokens.Light.SurfaceMuted
	if ink(tt, mid(with), bg) == 0 || ink(tt, mid(without), bg) == 0 {
		t.Fatal("initials or the fallback glyph left no ink")
	}
	if maskDiff(inkMask(tt, mid(without), bg), inkMask(tt, mid(empty), bg)) != 0 {
		t.Error("a number and an empty name must both show the same fallback glyph")
	}
	if maskDiff(inkMask(tt, mid(with), bg), inkMask(tt, mid(without), bg)) < 0.02 {
		t.Error("initials and the fallback glyph must differ")
	}
	// Named avatars are images with a name; unnamed ones are decorative.
	if a, ok := tt.AccessByRole(ui.RoleImage, "Alice Martin"); !ok || a.Bounds.W != 72 {
		t.Errorf("named avatar: %+v %v", a, ok)
	}
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleImage && a.Name == "" {
			t.Error("a decorative avatar must be hidden from assistive technology")
		}
	}
}
