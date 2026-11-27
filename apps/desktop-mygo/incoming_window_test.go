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
