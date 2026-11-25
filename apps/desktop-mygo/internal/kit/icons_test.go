package kit

import (
	"sort"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
)

// Every icon the app uses (the source design spec, section 6), by Lucide file name.
var specIcons = []string{
	"arrow-right", "arrow-up-right", "chevron-down", "chevron-left", "chevron-right", "chevron-up",
	"circle-alert", "circle-check", "circle-question-mark", "clock-3", "copy", "download", "expand",
	"image", "info", "keyboard", "loader-circle", "lock-keyhole", "maximize", "minimize", "minus",
	"monitor", "monitor-up", "pause", "play", "pencil", "plus", "power", "refresh-cw", "rotate-cw",
	"search", "settings", "settings-2", "shrink", "shield-check", "square", "star", "trash", "triangle-alert",
	"user-round", "video", "book-user", "clipboard-paste", "check", "x", "activity",
	// Softphone lot (docs/ui-spec.md 8.1).
	"phone", "phone-call", "phone-incoming", "phone-outgoing", "phone-missed", "phone-off", "phone-forwarded",
	"mic", "mic-off", "volume-2", "volume-x", "delete", "hash", "grid-3x3", "rotate-ccw-clock", "clock", "users",
	"user", "user-plus", "arrow-right-left", "lock", "upload", "wifi-off", "ellipsis", "laptop",
	// Status chip states.
	"bell-off", "user-round-x",
}

// TestLucideIconsParse fails when an icon does not parse or uses an SVG
// feature MyGo does not draw.
func TestLucideIconsParse(t *testing.T) {
	for _, name := range specIcons {
		if _, ok := lucideShapes[name]; !ok {
			t.Errorf("%s: missing from lucideShapes", name)
		}
	}
	names := make([]string, 0, len(lucideShapes))
	for name := range lucideShapes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		svg := lucideIcon(name)
		if u := svg.Unsupported(); len(u) > 0 {
			t.Errorf("%s: unsupported SVG features %v", name, u)
		}
		if w, h := svg.Size(); w != 24 || h != 24 {
			t.Errorf("%s: size %vx%v, want 24x24", name, w, h)
		}
	}
	if len(lucideShapes) != len(specIcons) {
		t.Errorf("%d icons in lucideShapes, %d in specIcons", len(lucideShapes), len(specIcons))
	}
}

// B-103: a stroke override really changes how much ink an icon draws, and the
// spec values are the ones of ui-spec 6 (default 2, section 1.65, empty
// monitor 1.25, macOS symbols 2.5).
func TestStrokeWidthsChangeTheInk(t *testing.T) {
	if tokens.StrokeSection != 1.65 || tokens.StrokeEmpty != 1.25 || tokens.StrokeSymbol != 2.5 {
		t.Fatalf("tokens %v %v %v", tokens.StrokeSection, tokens.StrokeEmpty, tokens.StrokeSymbol)
	}
	ink := func(icon *ui.SVG) int {
		tt := kittest.New(t, func(c *ui.Context) {
			ui.Box(c).Fill().Background(ui.Hex("#ffffff")).Center().Children(func() {
				ui.Icon(c, icon).FontSize(48).TextColor(ui.Hex("#000000"))
			})
		}, kittest.Options{W: 80, H: 80})
		n := 0
		img := kittest.ImageOf(tt)
		for y := float32(0); y < 80; y++ {
			for x := float32(0); x < 80; x++ {
				n += 255 - int(kittest.PixelAt(img, x, y).R)
			}
		}
		return n
	}
	thin, section, normal, heavy := ink(StrokeIcon("monitor", tokens.StrokeEmpty)), ink(StrokeIcon("monitor", tokens.StrokeSection)),
		ink(IconMonitor), ink(StrokeIcon("monitor", tokens.StrokeSymbol))
	if !(thin < section && section < normal && normal < heavy) {
		t.Errorf("ink must grow with the stroke width: 1.25=%d 1.65=%d 2=%d 2.5=%d", thin, section, normal, heavy)
	}
}
