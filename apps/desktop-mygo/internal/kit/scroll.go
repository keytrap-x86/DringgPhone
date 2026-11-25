package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
)

// ScrollProps describes a ScrollArea.
type ScrollProps struct {
	// MaxHeight caps the height; the area is as tall as its content below it.
	// Zero leaves the height to the parent (Grow it, or give it Height).
	MaxHeight float32
	// Horizontal scrolls sideways instead of vertically.
	Horizontal bool
	// Label names the area for assistive technology (tables, logs).
	Label string
}

// ScrollbarStyleOf is the scrollbar of ui-spec 1.1 for a palette: an 8 DIP bar
// of the scrollbar track color holding a 4 DIP pill thumb in the thumb, hover
// and active colors. Equal to the one theme.Build sets for the whole window,
// so every scroll area already follows the theme; use it to restate it on a
// single area (docs/spike-ui.md, scrollbars).
func ScrollbarStyleOf(env theme.Env) ui.ScrollbarStyle {
	p := env.P
	return ui.ScrollbarStyle{
		TrackWidth: 8, ThumbWidth: 4, Radius: 2, Flush: true, MinLength: 24,
		Track: p.ScrollbarTrack, Thumb: p.ScrollbarThumb,
		Hover: p.ScrollbarThumbHover, Active: p.ScrollbarThumbActive,
	}
}

// ScrollArea builds a scrolling container whose children are body. It owns no
// scroll position; MyGo keeps it per element identity.
func ScrollArea(c *ui.Context, p ScrollProps, body func()) ui.Element {
	env := theme.Of(c)
	var e ui.Element
	if p.Horizontal {
		e = ui.ScrollHorizontal(c)
	} else {
		e = ui.Scroll(c)
	}
	e = e.ScrollbarStyle(ScrollbarStyleOf(env))
	if p.MaxHeight > 0 {
		e = e.MaxHeight(p.MaxHeight)
	}
	if p.Label != "" {
		e = e.Label(p.Label)
	}
	return e.Children(body)
}
