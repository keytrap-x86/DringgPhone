package kit

import (
	"fmt"
	"sync"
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

func TestToneOfIsStableCaseInsensitiveAndNeutralWithoutInitials(t *testing.T) {
	// Pinned: a tone must not change from one release to the next (the same contact, the same tint).
	for name, want := range map[string]AvatarTone{
		"Alice Martin": toneWant["Alice Martin"], "Bob": toneWant["Bob"], "Élodie Durand": toneWant["Élodie Durand"],
		"山田 太郎": toneWant["山田 太郎"], "Zoé": toneWant["Zoé"],
	} {
		if got := ToneOf(name); got != want {
			t.Errorf("ToneOf(%q) = %d, want %d (pinned)", name, got, want)
		}
	}
	if ToneOf("alice martin") != ToneOf("  Alice Martin ") {
		t.Error("the tone ignores case and surrounding space")
	}
	for _, n := range []string{"", "   ", "+33 1 23 45", "602", "😀"} {
		if ToneOf(n) != ToneNeutral {
			t.Errorf("ToneOf(%q) = %d: a name without initials stays neutral", n, ToneOf(n))
		}
	}
	// Spread: 600 distinct names use all six tones, none hoarding more than a third.
	count := map[AvatarTone]int{}
	for i := 0; i < 600; i++ {
		count[ToneOf(fmt.Sprintf("Contact %d Martin", i))]++
	}
	for tn := Tone1; tn <= Tone6; tn++ {
		if count[tn] < 40 || count[tn] > 200 {
			t.Errorf("tone %d used %d times of 600", tn, count[tn])
		}
	}
	if count[ToneNeutral] != 0 {
		t.Error("names with initials are never neutral")
	}
}

// Pinned values of ToneOf (FNV-1a 32 of the lower-cased, trimmed name, mixed, modulo six).
var toneWant = map[string]AvatarTone{"Alice Martin": Tone4, "Bob": Tone6, "Élodie Durand": Tone1, "山田 太郎": Tone4, "Zoé": Tone2}

func TestAvatarToneFillsAndInitialsColour(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		for tn := Tone1; tn <= Tone6; tn++ {
			var b ui.Rect
			tt := phoneView(t, kittest.Options{Dark: dark, W: 120, H: 120}, func(c *ui.Context, env theme.Env) {
				b = Avatar(c, AvatarProps{Name: "Alice Martin", Size: tokens.AvatarHuge, Tone: tn}).Bounds()
			})
			want := tokens.AvatarToneFill(pal, int(tn))
			if got := kittest.Pixel(tt, b.X+b.W*0.5, b.Y+b.H*0.12); !kittest.Near(got, want, 3) {
				t.Errorf("dark=%v tone %d fill %+v, want %+v", dark, tn, got, want)
			}
			// Subtle: every tint is within a few steps of the track, not a saturated colour.
			if d := colourDistance(want, pal.SurfaceMuted); d > 90 {
				t.Errorf("dark=%v tone %d is not subtle: %d from the muted fill", dark, tn, d)
			}
		}
		// ToneAuto resolves through the hash; the zero value stays neutral.
		var b ui.Rect
		name := "Alice Martin"
		tt := phoneView(t, kittest.Options{Dark: dark, W: 120, H: 120}, func(c *ui.Context, env theme.Env) {
			b = Avatar(c, AvatarProps{Name: name, Size: tokens.AvatarHuge, Tone: ToneAuto}).Bounds()
		})
		if got := kittest.Pixel(tt, b.X+b.W*0.5, b.Y+b.H*0.12); !kittest.Near(got, tokens.AvatarToneFill(pal, int(ToneOf(name))), 3) {
			t.Errorf("dark=%v auto tone %+v", dark, got)
		}
	}
}

func TestAvatarInitialsAreReadableAtTheSmallSize(t *testing.T) {
	if got := tokens.AvatarInitials(tokens.AvatarSmall).Size; got < 11 {
		t.Fatalf("initials of the 24 avatar are %v DIPs", got)
	}
	// The ink of "AM" in a 24 avatar is at least 7 DIPs high (a 9.6 DIP text gave 6.5) and fits the disc.
	var b ui.Rect
	tt := phoneView(t, kittest.Options{W: 80, H: 80}, func(c *ui.Context, env theme.Env) {
		b = Avatar(c, AvatarProps{Name: "Alice Martin", Size: tokens.AvatarSmall}).Bounds()
	})
	img := kittest.ImageOf(tt)
	minY, maxY, minX, maxX := 1e9, -1.0, 1e9, -1.0
	for y := int(b.Y) + 3; y < int(b.Y+b.H)-3; y++ {
		for x := int(b.X) + 3; x < int(b.X+b.W)-3; x++ {
			if !kittest.Near(kittest.PixelAt(img, float32(x), float32(y)), tokens.Light.SurfaceMuted, 60) {
				minY, maxY = min(minY, float64(y)), max(maxY, float64(y))
				minX, maxX = min(minX, float64(x)), max(maxX, float64(x))
			}
		}
	}
	if h := maxY - minY + 1; h < 7 {
		t.Errorf("initials ink is %v high at the 24 size", h)
	}
	if w := maxX - minX + 1; w > 20 {
		t.Errorf("initials ink is %v wide: it must fit the 24 disc", w)
	}
}

func TestAvatarPresenceCompositionPoint(t *testing.T) {
	var plain, with ui.Rect
	tt := phoneView(t, kittest.Options{W: 160, H: 120}, func(c *ui.Context, env theme.Env) {
		ui.Row(c).Gap(24).Children(func() {
			plain = Avatar(c, AvatarProps{Name: "Alice Martin", Size: tokens.AvatarLarge, Key: "a", AccessLabel: "Alice Martin"}).Bounds()
			with = Avatar(c, AvatarProps{Name: "Alice Martin", Size: tokens.AvatarLarge, Key: "b", Presence: StatusAvailable, AccessLabel: "Alice Martin, disponible"}).Bounds()
		})
	})
	if with.W != plain.W || with.H != plain.H {
		t.Errorf("the presence does not change the avatar's box: %+v vs %+v", with, plain)
	}
	if a, ok := tt.AccessByRole(ui.RoleImage, "Alice Martin, disponible"); !ok || a.Bounds.W != tokens.AvatarLarge {
		t.Errorf("the composition is one image named for the presence: %+v %v", a, ok)
	}
	// The glyph sits on the bottom right corner, outside the disc's clip, in the success color.
	gx, gy := with.X+with.W-tokens.PresenceGlyph/2, with.Y+with.H-tokens.PresenceGlyph/2
	if got := kittest.Pixel(tt, gx, gy); !kittest.Near(got, tokens.Light.Success, 8) {
		t.Errorf("presence glyph %+v at (%v,%v), want the success color %+v", got, gx, gy, tokens.Light.Success)
	}
	// The same spot of the plain avatar is the disc (muted).
	if got := kittest.Pixel(tt, plain.X+plain.W-tokens.PresenceGlyph/2, plain.Y+plain.H-tokens.PresenceGlyph/2); kittest.Near(got, tokens.Light.Success, 20) {
		t.Errorf("no glyph without presence: %+v", got)
	}
}

func TestInitialsCacheIsBoundedAndConsistent(t *testing.T) {
	if Initials("Alice Martin") != "AM" || Initials("Alice Martin") != computeInitials("Alice Martin") {
		t.Fatal("cached initials differ")
	}
	for i := 0; i < 3*initialsCacheMax; i++ {
		n := fmt.Sprintf("Prénom%d Nom%d", i, i)
		if got, want := Initials(n), computeInitials(n); got != want {
			t.Fatalf("%q: %q vs %q", n, got, want)
		}
	}
	for i := 0; i < 3*initialsCacheMax; i++ {
		n := fmt.Sprintf("Prénom%d Nom%d", i, i)
		if got, want := ToneOf(n), computeTone(n); got != want {
			t.Fatalf("%q: tone %d vs %d", n, got, want)
		}
	}
	initialsCache.Lock()
	size := len(initialsCache.m)
	initialsCache.Unlock()
	if size > initialsCacheMax {
		t.Errorf("the cache holds %d names, bound %d", size, initialsCacheMax)
	}
	// Concurrent use is safe (-race).
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				_ = Initials(fmt.Sprintf("Nom %d Test", i%700))
			}
		}()
	}
	wg.Wait()
}

func TestAvatarCallerSuppliedInitialsWinAndSkipTheWork(t *testing.T) {
	var b ui.Rect
	tt := phoneView(t, kittest.Options{W: 120, H: 120}, func(c *ui.Context, env theme.Env) {
		b = Avatar(c, AvatarProps{Name: "+33 1 23", Initials: "ZZ", Size: tokens.AvatarHuge}).Bounds()
	})
	if ink(tt, ui.Rect{X: b.X + 20, Y: b.Y + 20, W: 32, H: 32}, tokens.Light.SurfaceMuted) == 0 {
		t.Error("the supplied initials are drawn even though the name has none")
	}
}

// Allocations: Initials was recomputed (strings.Fields and the upper-casing) in every frame of every avatar.
// BenchmarkInitialsUncached is that cost (computeInitials, the old Initials); BenchmarkInitials the cached one.
func BenchmarkInitialsUncached(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = computeInitials("Jean-Pierre de la Fontaine")
	}
}

func BenchmarkToneUncached(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = computeTone("Jean-Pierre de la Fontaine")
	}
}

func BenchmarkToneOf(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = ToneOf("Jean-Pierre de la Fontaine")
	}
}

func BenchmarkInitials(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = Initials("Jean-Pierre de la Fontaine")
	}
}
