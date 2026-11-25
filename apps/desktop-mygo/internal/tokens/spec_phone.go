package tokens

import "time"

// DringgPhone layout and component values. Section numbers name
// docs/ui-spec.md (the DringgPhone screen specification), not the "ui-spec"
// of the Dringg design system the other files of this package cite. The call
// colours (success-solid, on-success, call-live, call-held, call-ringing,
// call-ended) are design values and come from design/theme.css through the
// generator (Palette.SuccessSolid, Palette.CallLive, ...).

// Breakpoints and window modes (docs/ui-spec.md 3.1): the main window is
// compact below BreakpointMedium, medium below BreakpointWide, wide above.
// A switch needs Hysteresis more DIPs than the breakpoint to avoid flapping.
const (
	BreakpointMedium float32 = 680
	BreakpointWide   float32 = 1000
	Hysteresis       float32 = 16
)

// Title bar and window controls (docs/ui-spec.md 2.1, 3.2). The bar is
// TitlebarHeight (32) high. On macOS the native traffic lights stay and the
// bar leaves room after them; on Windows and Linux the kit draws the controls.
const (
	// TitleBarContentGap is the gap between the slots of the bar.
	TitleBarContentGap float32 = 8
	// TitleBarDragMinWidth is the least width the drag region keeps; below it
	// the right-hand actions win and the status area shrinks first.
	TitleBarDragMinWidth float32 = 24
	// TitleBarMacPadRight and TitleBarMacLightsGap: on macOS the bar pads 8 on
	// the right and leaves 12 after the native traffic lights.
	TitleBarMacPadRight  float32 = 8
	TitleBarMacLightsGap float32 = 12
	// TitleBarMacLightsWidth is the room reserved for the traffic lights when
	// MyGo reports none (a window not yet shown): three 12 DIP dots, 8 apart,
	// 13 in from the edge. Unverified on a device.
	TitleBarMacLightsWidth float32 = 13 + 3*12 + 2*8
	// TrafficLightX and TrafficLightY: the position of the traffic lights in a
	// 32 DIP bar (a guess carried from the sibling product, unverified).
	TrafficLightX = 13
	TrafficLightY = 9
	// TitleBarDividerW and TitleBarDividerH: the 1x16 rule before the window controls.
	TitleBarDividerW float32 = 1
	TitleBarDividerH float32 = 16
	// TitleBarActionSize and TitleBarActionIcon: the icon buttons of the bar
	// (shortcut help, settings): 28 square, 15 DIP glyph.
	TitleBarActionSize float32 = 28
	TitleBarActionIcon float32 = 15
	// Window controls: Windows 46x31, Linux 32x28 with a gap of 2 and 6 of
	// padding. Glyphs: minus 14, square or copy 12, x 16.
	WindowControlWinW      float32 = 46
	WindowControlWinH      float32 = 31
	WindowControlLinuxW    float32 = 32
	WindowControlLinuxH    float32 = 28
	WindowControlLinuxGap  float32 = 2
	WindowControlLinuxPadX float32 = 6
	WindowControlMinIcon   float32 = 14
	WindowControlMaxIcon   float32 = 12
	WindowControlCloseIcon float32 = 16
	// TitleBarInactiveAlpha dims the bar content of a window that is not active.
	TitleBarInactiveAlpha float32 = 0.6
)

// Navigation (docs/ui-spec.md 3.1, 8.2): the bottom bar of the compact mode
// and the left rail of the medium (56) and wide (176) modes.
const (
	NavRailWidth         float32 = 56
	NavRailWidthLabels   float32 = 176
	NavBottomHeight      float32 = 56
	NavRailItemHeight    float32 = 40
	NavRailPad           float32 = 8
	NavRailGap           float32 = 4
	NavIconSize          float32 = 20
	NavBottomIconSize    float32 = 22
	NavBottomLabelGap    float32 = 2
	NavRailLabelGap      float32 = 12
	NavRailItemPadX      float32 = 10
	NavBadgeHeight       float32 = 16
	NavBadgeMinWidth     float32 = 16
	NavBadgePadX         float32 = 4
	NavSelectedBarWidth  float32 = 3
	NavBottomLabelsWidth float32 = 360 // labels show from this window width up
)

// NavLabel is the label under a bottom bar icon or beside a rail icon: 11 medium.
var NavLabel = TextStyle{Size: 11, LineHeight: 1.3, Weight: WeightMedium}

// NavBadgeText is the count of a nav badge: 10 semibold, tabular.
var NavBadgeText = TextStyle{Size: 10, LineHeight: 1.2, Weight: WeightSemibold6, Tabular: true}

// Dial keys (docs/ui-spec.md 3.1, 8.2): 72x56 in the compact layout, 88x60 in
// the roomy compact one (W >= 480) and 96x64 in the wide one.
const (
	KeyCompactWidth, KeyCompactHeight float32 = 72, 56
	KeyRoomyWidth, KeyRoomyHeight     float32 = 88, 60
	KeyWideWidth, KeyWideHeight       float32 = 96, 64
	// KeyGap is the gap between keys (compact and roomy); KeyGapWide the wide one.
	KeyGap     float32 = 8
	KeyGapWide float32 = 12
	// KeyFlash is the pressed flash of a key, also for a typed digit (docs/ui-spec.md 10).
	KeyFlash = MotionFlash
)

// MotionFlash is the hold of the dial key flash (docs/ui-spec.md 10): 180 ms,
// kept under reduced motion (it is feedback, not decoration; only the fade goes).
const MotionFlash = 180 * time.Millisecond

// KeyDigit is the digit of a dial key: Geist Mono 22 medium with tabular
// figures; KeyLetters the letters under it: 10, 0.1em apart.
var (
	KeyDigit   = TextStyle{Size: 22, LineHeight: 1.1, Weight: WeightMedium, Mono: true, Tabular: true}
	KeyLetters = TextStyle{Size: 10, LineHeight: 1.1, Weight: WeightMedium, Spacing: 0.1}
)

// Avatar sizes (docs/ui-spec.md 8.2) and the initials text of each.
const (
	AvatarSmall  float32 = 24
	AvatarMedium float32 = 32
	AvatarLarge  float32 = 48
	AvatarHuge   float32 = 72
)

// AvatarInitials returns the text style of the initials of an avatar of size.
func AvatarInitials(size float32) TextStyle {
	return TextStyle{Size: size * 0.4, LineHeight: 1, Weight: WeightMedium}
}

// Status chip (docs/ui-spec.md 5, 8.2): 24 high, a 14 DIP glyph, 12 medium text.
const (
	ChipHeight    float32 = 24
	ChipPadX      float32 = 8
	ChipGap       float32 = 6
	ChipGlyph     float32 = 14
	ChipChevron   float32 = 12
	ChipMaxText   float32 = 240
	ChipCollapsed float32 = 24 // width of the collapsed chip (glyph only)
	// ChipCollapseWidth is the window width below which the chip shows its
	// glyph only (docs/ui-spec.md 3.1: collapses to the dot at < 340).
	ChipCollapseWidth float32 = 340
)

// ChipText is the text of the status chip.
var ChipText = TextStyle{Size: 12, LineHeight: 1.3, Weight: WeightMedium}

// Segmented control (docs/ui-spec.md 8.2).
const (
	SegmentedHeight      float32 = 32
	SegmentedHeightTouch float32 = 40
	SegmentedPad         float32 = 2
	SegmentedGap         float32 = 2
	SegmentedPadX        float32 = 12
	SegmentedIcon        float32 = 14
)

// SegmentedText is the label of a segment.
var SegmentedText = TextStyle{Size: 13, LineHeight: 1.3, Weight: WeightMedium}

// Empty state (docs/ui-spec.md 4.1, 4.4).
const (
	EmptyIconSize   float32 = 40
	EmptyIconBox    float32 = 64
	EmptyGap        float32 = 12
	EmptyMaxWidth   float32 = 320
	EmptyPad        float32 = 24
	EmptyActionTop  float32 = 8
	EmptyIconStroke         = StrokeEmpty
)

// Empty state texts: title 16 semibold, body 13 secondary.
var (
	EmptyTitle = TextStyle{Size: 16, LineHeight: 1.3, Weight: WeightSemibold6}
	EmptyBody  = TextStyle{Size: 13, LineHeight: 1.5, Weight: WeightRegular}
)

// Control heights of the phone screens (docs/ui-spec.md 4, 9): 32 with a
// pointer, 40 in the compact layout (touch) and 56 for the call and answer buttons.
const (
	ControlHeight      float32 = 32
	ControlHeightTouch float32 = 40
	ControlHeightLg    float32 = 56
)

// CallButtonText is the label of a call or answer button (56 high): 16 semibold.
var CallButtonText = TextStyle{Size: 16, LineHeight: 1.25, Weight: WeightSemibold6}
