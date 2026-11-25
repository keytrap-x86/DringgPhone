package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func TestScrollbarStyleColors(t *testing.T) {
	for _, dark := range []bool{false, true} {
		env := theme.ForPalette(dark, false)
		s := ScrollbarStyleOf(env)
		p := palette(dark)
		if s.Track != p.ScrollbarTrack || s.Thumb != p.ScrollbarThumb || s.Hover != p.ScrollbarThumbHover || s.Active != p.ScrollbarThumbActive {
			t.Errorf("dark=%v colors %+v", dark, s)
		}
		if s.TrackWidth != 8 || s.ThumbWidth != 4 {
			t.Errorf("bar %v thumb %v, want 8 and 4", s.TrackWidth, s.ThumbWidth)
		}
	}
	if got, want := ScrollbarStyleOf(theme.ForPalette(false, false)).Thumb, ui.Hex("#d6d3d1"); got != want {
		t.Errorf("light thumb %+v", got)
	}
	if got, want := ScrollbarStyleOf(theme.ForPalette(true, false)).Thumb, ui.Hex("#737373"); got != want {
		t.Errorf("dark thumb %+v", got)
	}
}

func TestScrollAreaCapsHeightAndDrawsThumb(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var area, short ui.Rect
		tt := bsurface(t, kittest.Options{Dark: dark, W: 300, H: 400}, func(c *ui.Context) {
			area = ScrollArea(c, ScrollProps{MaxHeight: 100, Label: "Journal"}, func() {
				for i := 0; i < 20; i++ {
					Text(c, "ligne", tokens.Body).Height(20)
				}
			}).Width(200).Bounds()
			short = ScrollArea(c, ScrollProps{MaxHeight: 100}, func() {
				Text(c, "une ligne", tokens.Body)
			}).Width(200).Bounds()
		})
		if area.H != 100 {
			t.Errorf("long content is capped at 100, got %v", area.H)
		}
		if short.H >= 100 {
			t.Errorf("short content stays short, got %v", short.H)
		}
		// With the pointer over the area the bar shows its thumb color in the right 4 DIPs.
		tt.Move(area.X+50, area.Y+50)
		tt.Frame()
		kittest.Settle(tt)
		p := palette(dark)
		found := false
		for y := area.Y; y < area.Y+area.H && !found; y++ {
			for x := area.X + area.W - 8; x < area.X+area.W; x++ {
				if kittest.Near(kittest.Pixel(tt, x, y), p.ScrollbarThumb, 3) {
					found = true
					break
				}
			}
		}
		if !found {
			t.Errorf("dark=%v: no thumb pixels in the scrollbar color", dark)
		}
		if _, ok := tt.Access("Journal"); !ok {
			t.Error("scroll area is not named")
		}
	}
}

func TestScrollAreaScrolls(t *testing.T) {
	var last ui.Rect
	var area ui.Rect
	tt := bsurface(t, kittest.Options{W: 300, H: 400}, func(c *ui.Context) {
		area = ScrollArea(c, ScrollProps{MaxHeight: 100}, func() {
			for i := 0; i < 10; i++ {
				b := ui.Box(c).Height(30)
				last = b.Bounds()
			}
		}).Width(200).Bounds()
	})
	before := last.Y
	tt.Scroll(area.X+50, area.Y+50, 0, 60)
	tt.Frame()
	kittest.Settle(tt)
	if last.Y >= before {
		t.Errorf("content did not scroll: %v -> %v", before, last.Y)
	}
}
