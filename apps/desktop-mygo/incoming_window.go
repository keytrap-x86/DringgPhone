package main

import (
	"errors"
	"strings"

	"github.com/egoist/mygo"

	"dringgphone/desktop/internal/tokens"
)

// MyGo v0.10.0 reports a native window creation failure by panicking with this
// exact prefix (window.go:newWindow). Translate only that documented failure;
// programmer errors, invalid options and view panics must still be visible.
func tryCreateWindow(create func() *mygo.Window) (w *mygo.Window, err error) {
	defer func() {
		if p := recover(); p != nil {
			if message, ok := p.(string); ok && strings.HasPrefix(message, "mygo: cannot create window:") {
				w, err = nil, errors.New("native window creation failed")
				return
			}
			panic(p)
		}
	}()
	w = create()
	if w == nil || w.IsDestroyed() {
		return nil, errors.New("native window creation failed")
	}
	return w, nil
}

// mainWindowDefaults are the preferred and minimum logical DIP sizes of the main window.
const (
	mainWindowDefaultWidth  = 960
	mainWindowDefaultHeight = 640
	mainWindowMinWidth      = 320
	mainWindowMinHeight     = 480
)

// mainWindowBounds computes the initial size and minimum size of the main window
// in logical DIPs, clamped to the primary display's work area. On scaled displays
// (such as 1366x768 or 1600x900 at 125% or 150% on Windows), the logical work
// area can be shorter than 640 or 480 DIPs; clamping keeps the title bar and
// bottom edge inside the screen and prevents WM_GETMINMAXINFO from blocking
// resizing to fit the work area.
func mainWindowBounds(work mygo.Rectangle) (width, height, minW, minH int) {
	width, height = mainWindowDefaultWidth, mainWindowDefaultHeight
	minW, minH = mainWindowMinWidth, mainWindowMinHeight
	if work.Width > 0 {
		minW = min(minW, work.Width)
		width = min(width, work.Width)
	}
	if work.Height > 0 {
		minH = min(minH, work.Height)
		height = min(height, work.Height)
	}
	return width, height, minW, minH
}

// incomingPosition places the panel inside the primary display's work area,
// including displays whose origins are negative. On unusually small work areas
// it pins to the origin rather than inventing an off-screen top-left corner.
func incomingPosition(work mygo.Rectangle) (x, y int) {
	margin := int(tokens.IncomingPad)
	x = max(work.X, work.X+work.Width-int(tokens.IncomingPopupWidth)-margin)
	y = max(work.Y, min(work.Y+margin, work.Y+work.Height-int(tokens.IncomingPopupHeight)))
	return
}
