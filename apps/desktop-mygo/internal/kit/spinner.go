package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
)

// Spinner is the LoaderCircle of the source (motion-safe:animate-spin): the
// icon turns once a second, or stays still under reduced motion. Use it where
// the source shows a spinning icon of the given size (ui-spec 6). Call it
// during a frame; the color is the text color of the surroundings.
func Spinner(c *ui.Context, size float32) ui.Element {
	if theme.Of(c).ReduceMotion {
		return ui.Icon(c, IconLoaderCircle).FontSize(size).Shrink(0)
	}
	return ui.Spinner(c).FontSize(size).Shrink(0)
}
