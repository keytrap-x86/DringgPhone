package main

import (
	"testing"

	"github.com/egoist/mygo"
)

// Parity row UI-017: no native window is opened; MyGo's precise failure contract is injected.
func TestNativeWindowFailureIsTranslatedWithoutSwallowingBugs(t *testing.T) {
	for _, create := range []func() *mygo.Window{
		func() *mygo.Window { panic("mygo: cannot create window: injected native failure") },
		func() *mygo.Window { return nil },
	} {
		if w, err := tryCreateWindow(create); w != nil || err == nil {
			t.Fatalf("window=%v error=%v", w, err)
		}
	}
	defer func() {
		if p := recover(); p != "programmer bug" {
			t.Fatalf("unexpected recovery: %v", p)
		}
	}()
	_, _ = tryCreateWindow(func() *mygo.Window { panic("programmer bug") })
}

func TestIncomingPanelPositionFitsWorkArea(t *testing.T) {
	for _, work := range []mygo.Rectangle{
		{X: 0, Y: 25, Width: 1440, Height: 850},
		{X: -1920, Y: -200, Width: 1920, Height: 1080},
		{X: 100, Y: 40, Width: 300, Height: 100},
	} {
		x, y := incomingPosition(work)
		if x < work.X || y < work.Y {
			t.Fatalf("work=%+v x=%d y=%d", work, x, y)
		}
		if work.Width >= 380 && x+380 > work.X+work.Width {
			t.Fatal("panel exceeds right edge")
		}
		if work.Height >= 148 && y+148 > work.Y+work.Height {
			t.Fatal("panel exceeds bottom edge")
		}
	}
}

func TestMainWindowBoundsClampToScaledWorkArea(t *testing.T) {
	cases := []struct {
		name                             string
		work                             mygo.Rectangle
		wantW, wantH, wantMinW, wantMinH int
	}{
		{"unknown-zero", mygo.Rectangle{}, 960, 640, 320, 480},
		{"1080p-100pct", mygo.Rectangle{Width: 1920, Height: 1040}, 960, 640, 320, 480},
		{"1080p-150pct", mygo.Rectangle{Width: 1280, Height: 672}, 960, 640, 320, 480},
		{"900p-150pct", mygo.Rectangle{Width: 1067, Height: 552}, 960, 552, 320, 480},
		{"768p-125pct", mygo.Rectangle{Width: 1093, Height: 566}, 960, 566, 320, 480},
		{"768p-150pct", mygo.Rectangle{Width: 911, Height: 464}, 911, 464, 320, 464},
		{"720p-150pct", mygo.Rectangle{Width: 853, Height: 432}, 853, 432, 320, 432},
		{"ultra-tiny", mygo.Rectangle{Width: 280, Height: 300}, 280, 300, 280, 300},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h, minW, minH := mainWindowBounds(tc.work)
			if w != tc.wantW || h != tc.wantH || minW != tc.wantMinW || minH != tc.wantMinH {
				t.Fatalf("mainWindowBounds(%+v) = (%d,%d min %d,%d), want (%d,%d min %d,%d)",
					tc.work, w, h, minW, minH, tc.wantW, tc.wantH, tc.wantMinW, tc.wantMinH)
			}
			if minW > w || minH > h {
				t.Fatalf("min size (%d,%d) exceeds initial size (%d,%d)", minW, minH, w, h)
			}
		})
	}
}
