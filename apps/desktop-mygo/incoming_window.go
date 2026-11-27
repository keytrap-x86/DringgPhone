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

// incomingPosition places the panel inside the primary display's work area,
// including displays whose origins are negative. On unusually small work areas
// it pins to the origin rather than inventing an off-screen top-left corner.
func incomingPosition(work mygo.Rectangle) (x, y int) {
	margin := int(tokens.IncomingPad)
	x = max(work.X, work.X+work.Width-int(tokens.IncomingPopupWidth)-margin)
	y = max(work.Y, min(work.Y+margin, work.Y+work.Height-int(tokens.IncomingPopupHeight)))
	return
}
