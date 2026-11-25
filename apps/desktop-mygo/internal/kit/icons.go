package kit

import (
	"fmt"
	"strconv"
	"sync"

	"github.com/egoist/mygo/ui"
)

// Icons are Lucide shapes (ISC), the set @lucide/svelte 1.47 ships, parsed
// once from lucideShapes (icons_lucide.go). They are drawn with ui.Icon in the
// color of the text, at the element's font size, with stroke width 2 of the
// 24-unit box, as the Svelte icons do by default. Show one with
// ui.Icon(c, kit.IconCopy); the Svelte per-use stroke overrides (1.25, 1.65,
// 2.5 in wails-final:apps/desktop-native/docs/ui-spec.md section 6) come from StrokeIcon.
//
// The names are the Lucide components the Svelte app imports; the Lucide file
// name is given in lucideIcon calls (CircleHelp and Trash2 were renamed in
// Lucide 1.x).
var (
	IconArrowRight     = lucideIcon("arrow-right")
	IconArrowUpRight   = lucideIcon("arrow-up-right")
	IconChevronDown    = lucideIcon("chevron-down")
	IconChevronLeft    = lucideIcon("chevron-left")
	IconChevronRight   = lucideIcon("chevron-right")
	IconChevronUp      = lucideIcon("chevron-up")
	IconCircleAlert    = lucideIcon("circle-alert")
	IconCircleCheck    = lucideIcon("circle-check")
	IconCircleHelp     = lucideIcon("circle-question-mark")
	IconClock3         = lucideIcon("clock-3")
	IconCopy           = lucideIcon("copy")
	IconDownload       = lucideIcon("download")
	IconExpand         = lucideIcon("expand")
	IconImage          = lucideIcon("image")
	IconInfo           = lucideIcon("info")
	IconKeyboard       = lucideIcon("keyboard")
	IconLoaderCircle   = lucideIcon("loader-circle")
	IconLockKeyhole    = lucideIcon("lock-keyhole")
	IconMaximize       = lucideIcon("maximize")
	IconMinimize       = lucideIcon("minimize")
	IconMinus          = lucideIcon("minus")
	IconMonitor        = lucideIcon("monitor")
	IconMonitorUp      = lucideIcon("monitor-up")
	IconPause          = lucideIcon("pause")
	IconPlay           = lucideIcon("play")
	IconPencil         = lucideIcon("pencil")
	IconPlus           = lucideIcon("plus")
	IconPower          = lucideIcon("power")
	IconRefreshCw      = lucideIcon("refresh-cw")
	IconRotateCw       = lucideIcon("rotate-cw")
	IconSearch         = lucideIcon("search")
	IconSettings       = lucideIcon("settings")
	IconSettings2      = lucideIcon("settings-2")
	IconShrink         = lucideIcon("shrink")
	IconShieldCheck    = lucideIcon("shield-check")
	IconSquare         = lucideIcon("square")
	IconStar           = lucideIcon("star")
	IconTrash2         = lucideIcon("trash")
	IconTriangleAlert  = lucideIcon("triangle-alert")
	IconUserRound      = lucideIcon("user-round")
	IconVideo          = lucideIcon("video")
	IconBookUser       = lucideIcon("book-user")
	IconClipboardPaste = lucideIcon("clipboard-paste")
	IconCheck          = lucideIcon("check")
	IconX              = lucideIcon("x")
	IconActivity       = lucideIcon("activity")
)

// lucideIcon parses the Lucide icon called name (a key of lucideShapes). It
// panics for an unknown name: the names are fixed at compile time and
// TestLucideIconsParse checks each one.
func lucideIcon(name string) *ui.SVG {
	shapes, ok := lucideShapes[name]
	if !ok {
		panic(fmt.Sprintf("kit: unknown Lucide icon %q", name))
	}
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

var (
	strokeMu    sync.Mutex
	strokeCache = map[strokeKey]*ui.SVG{}
)

type strokeKey struct {
	name  string
	width float32
}

// StrokeIcon returns the Lucide icon called name (a key of the shapes, e.g.
// "monitor") drawn with a stroke width other than the default 2, for the
// per-use overrides of ui-spec 6: tokens.StrokeSection (1.65), StrokeEmpty
// (1.25) and StrokeSymbol (2.5, the macOS window symbols). It panics for an
// unknown name. Icons are cached; safe from any goroutine.
func StrokeIcon(name string, width float32) *ui.SVG {
	strokeMu.Lock()
	defer strokeMu.Unlock()
	k := strokeKey{name, width}
	if s, ok := strokeCache[k]; ok {
		return s
	}
	shapes, ok := lucideShapes[name]
	if !ok {
		panic(fmt.Sprintf("kit: unknown Lucide icon %q", name))
	}
	s := ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="` + strconv.FormatFloat(float64(width), 'f', -1, 32) + `" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
	strokeCache[k] = s
	return s
}
