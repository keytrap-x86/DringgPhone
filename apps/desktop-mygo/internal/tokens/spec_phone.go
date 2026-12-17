package tokens

import (
	"time"

	"github.com/egoist/mygo/ui"
)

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
	// TextScaleMin and TextScaleMax bound the OS text scale factor (Windows
	// Accessibility -> Text size, e.g. 120% or 150%) applied to kit typography.
	TextScaleMin float32 = 0.85
	TextScaleMax float32 = 1.6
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
	// TitleBarTrailingGap is the gap between the right-hand actions (help, settings).
	TitleBarTrailingGap float32 = 2
	// TitleBarLeadingGap is the gap between the mark and the wordmark.
	TitleBarLeadingGap float32 = 8
)

// TitleBarWordmark is the style of the name next to the mark of the title bar.
var TitleBarWordmark = CardTitle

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
	// NavBottomItemPadX is the side padding of a bottom bar item, so a wide
	// label never touches its neighbour; NavIndicatorInsetX the room left on
	// each side of the selection bar of a bottom item; NavIndicatorInsetY the
	// room above and below the selection bar of a rail item.
	NavBottomItemPadX  float32 = 2
	NavIndicatorInsetX float32 = 14
	NavIndicatorInsetY float32 = 8
	// NavBadgeOverhang is how far a count pill hangs over the top of the icon
	// (bottom bar) and how far in from the icon's right edge it starts;
	// NavBadgeEdgeRight is the gap to the right edge of a collapsed rail item.
	NavBadgeOverhang  float32 = 6
	NavBadgeEdgeRight float32 = 1
	// NavRingBadgeSize is the diameter of the ringing badge (a call is coming
	// in); its halo pulses with the call pulse tokens.
	NavRingBadgeSize float32 = 16
	NavRingBadgeIcon float32 = 10
)

// NavLabel is the label under a bottom bar icon or beside a rail icon: 11 medium.
var NavLabel = TextStyle{Size: 11, LineHeight: 1.3, Weight: WeightMedium}

// NavBadgeText is the count of a nav badge: 10 semibold, tabular.
var NavBadgeText = TextStyle{Size: 10, LineHeight: 1.2, Weight: WeightSemibold6, Tabular: true}

// Dial keys (docs/ui-spec.md 3.1, 8.2): 80x44 on short zoomed viewports,
// 72x56 in the compact layout, 88x60 in the roomy compact one (W >= 480)
// and 96x64 in the wide one.
const (
	KeyShortWidth, KeyShortHeight     float32 = 80, 44
	KeyCompactWidth, KeyCompactHeight float32 = 72, 56
	KeyRoomyWidth, KeyRoomyHeight     float32 = 88, 60
	KeyWideWidth, KeyWideHeight       float32 = 96, 64
	// KeyGapShort is the gap for short keys; KeyGap is the gap between keys
	// (compact and roomy); KeyGapWide the wide one.
	KeyGapShort float32 = 6
	KeyGap      float32 = 8
	KeyGapWide  float32 = 12
	// KeyFlash is the pressed flash of a key, also for a typed digit (docs/ui-spec.md 10).
	KeyFlash = MotionFlash
	// KeyRoomyMinWidth is the window width from which the compact layout uses
	// the roomy keys (88x60).
	KeyRoomyMinWidth float32 = 480
	// KeyFlashAlphaLight and KeyFlashAlphaDark are the strength of the accent
	// fill of a pressed or flashing key, per theme. In dark the accent is white
	// on near-black, so the original 0.14 landed on #333333 next to the #242424
	// hover; 0.30 gives a fill that is clearly neither the rest nor the hover
	// one. In light 0.18 (0.14 before) keeps the tint 25 steps from the hover fill.
	KeyFlashAlphaLight float32 = 0.18
	KeyFlashAlphaDark  float32 = 0.30
)

// KeyFlashAlpha is the strength of the accent fill of a pressed or flashing
// dial key in a theme (a token with one value per theme).
func KeyFlashAlpha(dark bool) float32 {
	if dark {
		return KeyFlashAlphaDark
	}
	return KeyFlashAlphaLight
}

// ToggleOnAlphaLight and ToggleOnAlphaDark are the strength of the accent fill
// of a toggle button that is on (Button with Pressed true), per theme.
const (
	ToggleOnAlphaLight float32 = 0.12
	ToggleOnAlphaDark  float32 = 0.18
)

// ToggleOnHoverBoost adds this to the on-fill strength while a toggle that is
// on is hovered; ToggleOnDarken is how much a solid variant darkens when on.
const (
	ToggleOnHoverBoost float32 = 0.06
	ToggleOnDarken     float32 = 0.1
)

// ToggleOnShade is the color a solid variant darkens toward when it is on.
var ToggleOnShade = ui.Hex("#000000")

// ToggleOnAlpha is the accent fill strength of a toggle that is on.
func ToggleOnAlpha(dark bool) float32 {
	if dark {
		return ToggleOnAlphaDark
	}
	return ToggleOnAlphaLight
}

// MotionFlash is the hold of the dial key flash (docs/ui-spec.md 10): 180 ms,
// kept under reduced motion (it is feedback, not decoration; only the fade goes).
const MotionFlash = 180 * time.Millisecond

// KeyLongPress is how long a dial key with a long-press value (0, which gives +) is held before it reports that value: the
// usual phone gesture, 500 ms. It is not an animation, so reduced motion does not change it.
const KeyLongPress = 500 * time.Millisecond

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

// Avatar initials: 0.4 of the diameter, never under AvatarInitialsMin (an
// avatar of 24 would give 9.6 DIPs, too small to read). AvatarInitialsSmall,
// Medium, Large and Huge are the styles of the four sizes.
const (
	AvatarInitialsRatio float32 = 0.4
	AvatarInitialsMin   float32 = 11
	// AvatarGlyphRatio is the size of the person glyph of a nameless avatar,
	// as a share of its diameter.
	AvatarGlyphRatio float32 = 0.5
)

// AvatarInitials returns the text style of the initials of an avatar of size.
func AvatarInitials(size float32) TextStyle {
	s := size * AvatarInitialsRatio
	if s < AvatarInitialsMin {
		s = AvatarInitialsMin
	}
	return TextStyle{Size: s, LineHeight: 1, Weight: WeightMedium}
}

// The initials of the four avatar sizes.
var (
	AvatarInitialsSmall  = AvatarInitials(AvatarSmall)
	AvatarInitialsMedium = AvatarInitials(AvatarMedium)
	AvatarInitialsLarge  = AvatarInitials(AvatarLarge)
	AvatarInitialsHuge   = AvatarInitials(AvatarHuge)
)

// AvatarToneCount is the number of avatar tones (avatar-tone-1..6 in
// design/theme.css).
const AvatarToneCount = 6

// AvatarToneFill returns the fill of tone n (1..6, wrapped) of a palette: a
// subtle tint under the initials, which stay the text color.
func AvatarToneFill(p *Palette, n int) ui.Color {
	switch ((n-1)%AvatarToneCount + AvatarToneCount) % AvatarToneCount {
	case 0:
		return p.AvatarTone1
	case 1:
		return p.AvatarTone2
	case 2:
		return p.AvatarTone3
	case 3:
		return p.AvatarTone4
	case 4:
		return p.AvatarTone5
	}
	return p.AvatarTone6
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
	// glyph only (docs/ui-spec.md 3.1: collapses to the dot at < 340). It is
	// the fallback of a chip that is not told the room it really has
	// (StatusChipProps.WindowWidth); a chip in a TitleBar decides from the
	// width available to it.
	ChipCollapseWidth float32 = 340
	// ChipMinText is the least width of the text of a truncated chip: under it
	// the chip would show a fragment ("Pr...") and shows its glyph only.
	ChipMinText float32 = 56
)

// ChipBusyHoverAlpha and ChipBusyOpenAlpha are the strength of the text color laid over
// the soft danger tint of the do-not-disturb chip when it is hovered and when it is open.
const (
	ChipBusyHoverAlpha float32 = 0.06
	ChipBusyOpenAlpha  float32 = 0.10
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
	// SegmentedSegGap is the gap between the icon and the label of a segment.
	SegmentedSegGap float32 = 6
	// SegmentedThumbLiftDark is the strength of the text color over the track that
	// makes the selected pill of a dark control, SegmentedThumbBorderDark that of the
	// strong border around it.
	SegmentedThumbLiftDark   float32 = 0.12
	SegmentedThumbBorderDark float32 = 0.6
)

// SegmentedThumb returns the fill and the border of the selected segment, a
// raised pill over the track (SurfaceMuted): in light the surface with the
// regular border, in dark a lighter step than the track (the text color at
// 12 % over it) with the strong border at 60 %. The fill is never the track's.
func SegmentedThumb(p *Palette, dark bool) (fill, border ui.Color) {
	if dark {
		return p.Text.Alpha(SegmentedThumbLiftDark).Over(p.SurfaceMuted), p.BorderStrong.Alpha(SegmentedThumbBorderDark)
	}
	return p.Surface, p.Border
}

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
