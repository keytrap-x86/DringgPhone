package tokens

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Values that exist only in the source design spec ("ui-spec" below), not in the design inputs. Every
// group cites its section. Keep numbers exactly as the spec gives them.

// Border widths (ui-spec 1.4). Borders are 1 px everywhere.
const (
	BorderWidth       float32 = 1 // cards, inputs, dividers
	BorderWidthActive float32 = 2 // active tab underline, ID block corner brackets
	// ToggleOutline is the 3 px focus outline of a switch (1.9).
	ToggleOutline float32 = 3
)

// DisabledOpacity is the opacity of a disabled shadcn control (4.1);
// DisabledOpacityBar is the one of title bar and toolbar buttons (4.2).
const (
	DisabledOpacity    float32 = 0.5
	DisabledOpacityBar float32 = 0.45
	// DisabledSolidMinContrast is the contrast the label of a disabled SOLID button (default, destructive, success, danger)
	// keeps against its own dimmed fill. A disabled control is exempt from WCAG 1.4.3, but its label must stay readable: the
	// plain 50 % dim of the whole button left 2.4:1 to 2.9:1 in dark (the disabled Call and Transfer buttons), and the first
	// fix (3.2:1) still left the dark primary button as dark-blue text on grey. It is now the AA text ratio plus a small
	// margin for anti-aliasing: 4.55, under the 4.58 (the square root of 21) that the better of black or white guarantees
	// on any fill. The fill is still dimmed to DisabledOpacity, so a disabled button never looks enabled; the label is moved
	// away from the fill until it reaches this ratio.
	DisabledSolidMinContrast float32 = 4.55
)

// Focus ring (ui-spec 1.9). Two systems coexist.
const (
	// RingWidth is the shadcn ring around Button, Input, Checkbox, Badge:
	// border becomes the accent and a 3 px ring of the accent at 50 % shows.
	RingWidth float32 = 3
	RingAlpha float32 = 0.5
	// FieldRingAlpha is the strength of the 3 DIP ring of a focused text field, drawn in --ui-focus: stronger than RingAlpha
	// because the dark focus colour is a mid blue, whose 50 % ring over the near-black surface was under 3:1 (a white ring
	// was 5:1 but read as a bright box). 70 % keeps the ring above 3:1 on the surface and on the raised surface.
	FieldRingAlpha float32 = 0.7
	// OutlineWidth is the app-level 2 px accent outline; the offsets are the
	// ones the spec lists (titlebar and window buttons -2, select trigger 2,
	// support theme buttons and links 3).
	OutlineWidth         float32 = 2
	OutlineOffsetInset   float32 = -2
	OutlineOffsetSelect  float32 = 2
	OutlineOffsetSupport float32 = 3
	// CodeInputHalo is the 2 px accent-border halo of the focused code input.
	CodeInputHalo float32 = 2
)

// WindowBackgroundCSS is the BackgroundColor option of a window: MyGo picks
// light or dark with the appearance, so the first paint is right in both.
// Equal to Surface of each palette.
const WindowBackgroundCSS = "light-dark(#ffffff, #121212)"

// Shadow is a CSS box-shadow of the spec (1.5). Color says which token tints it.
type Shadow struct {
	X, Y, Blur, Spread float32
	Color              ShadowColorKind
}

// ShadowColorKind selects the color of a Shadow.
type ShadowColorKind uint8

const (
	ShadowBlack5       ShadowColorKind = iota // rgb(0 0 0 / 0.05), Tailwind shadow-xs
	ShadowBlack10                             // rgb(0 0 0 / 0.1), Tailwind shadow-sm
	ShadowToken                               // --ui-shadow-color
	ShadowDialog                              // --ui-dialog-shadow
	ShadowAccentBorder                        // --ui-accent-border
)

// Resolve returns the color of s in palette p.
func (s Shadow) Resolve(p *Palette) ui.Color {
	switch s.Color {
	case ShadowBlack5:
		return ui.RGBA(0, 0, 0, 0.05)
	case ShadowBlack10:
		return ui.RGBA(0, 0, 0, 0.1)
	case ShadowDialog:
		return p.DialogShadow
	case ShadowAccentBorder:
		return p.AccentBorder
	}
	return p.ShadowColor
}

// Named shadows (ui-spec 1.5). ShadowSM is the first layer of Tailwind
// shadow-sm; its second layer is ShadowSMInner.
var (
	ShadowXS          = Shadow{0, 1, 2, 0, ShadowBlack5}
	ShadowSM          = Shadow{0, 1, 3, 0, ShadowBlack10}
	ShadowSMInner     = Shadow{0, 1, 2, -1, ShadowBlack10}
	ShadowDialogLarge = Shadow{0, 20, 70, 0, ShadowDialog}
	ShadowDialogSmall = Shadow{0, 20, 60, 0, ShadowDialog}
	ShadowSelect      = Shadow{0, 4, 12, 0, ShadowDialog}
	ShadowMenu        = Shadow{0, 8, 28, 0, ShadowToken}
	ShadowTooltip     = Shadow{0, 2, 8, 0, ShadowToken}
	ShadowSwitchThumb = Shadow{0, 1, 3, 0, ShadowToken}
)

// SpacingSteps are the pixel values the app declares (ui-spec 1.6). There is
// no scale: use them as written.
var SpacingSteps = []float32{2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 30, 32, 34, 36, 38, 40}

// Structural spacing (ui-spec 1.6).
const (
	DialogHeadingTop     float32 = 24
	DialogBodySide       float32 = 25
	DialogFooterVertical float32 = 17
)

// Z layers (ui-spec 1.7). MyGo orders by tree and Overlay; Element.ZIndex is
// available where an explicit order is needed.
const (
	ZTitlebar      = 20
	ZSelect        = 50
	ZOverlay       = 100
	ZMenu          = 100
	ZDialog        = 101
	ZResizeHandles = 2147483647
)

// Window metrics (ui-spec 4.2): the default and the least size of the main window,
// and the integrated title bar.
const (
	WindowWidth, WindowHeight       = 1040, 680
	WindowMinWidth, WindowMinHeight = 480, 480

	TitlebarHeight      float32 = 32
	TitlebarPaddingLeft float32 = 12
	TitlebarBadgeSize   float32 = 23
	TitlebarWordmarkEm  float32 = 18
	TitlebarGap         float32 = 10
	// TitlebarCompactWidth is the width at and under which button labels hide (4.2).
	TitlebarCompactWidth float32 = 480
)

// Card (ui-spec 4.1, card*.svelte and the app.css overrides).
const (
	CardPaddingY  float32 = 24 // py-6
	CardGap       float32 = 24 // gap-6 between the card's children
	CardSide      float32 = 24 // px-6 of header, content and footer
	CardHeaderGap float32 = 6  // gap-1.5
	// .settings-card (app.css:54-55)
	CardSettingsGap      float32 = 18
	CardSettingsPaddingY float32 = 21
	CardSettingsSide     float32 = 21
	// CardTitleLineHeight is leading-none; the description is 14/20.
	CardTitleLineHeight       float32 = 1
	CardDescriptionLineHeight float32 = 20.0 / 14
)

// Badge (ui-spec 4.1, badge.svelte:5, app.css:44-51).
const (
	BadgeGap                  float32 = 4
	BadgePaddingX             float32 = 8
	BadgePaddingY             float32 = 2
	BadgeIconSize             float32 = 12
	BadgeDarkDestructiveAlpha float32 = 0.7
	// .status-badge
	BadgeStatusGap      float32 = 8
	BadgeStatusPaddingX float32 = 11
	BadgeStatusPaddingY float32 = 7
	BadgeStatusMaxWidth float32 = 310
	// .privacy-badge
	BadgePrivacyGap      float32 = 6
	BadgePrivacyPaddingX float32 = 10
	BadgePrivacyPaddingY float32 = 6
)

// Badge texts: the base is BadgeText; the two overrides are 400 12px and 500 10px.
var (
	BadgeStatusText  = TextStyle{Size: 12, LineHeight: px(12, 16), Weight: WeightRegular}
	BadgePrivacyText = TextStyle{Size: 10, LineHeight: px(10, 16), Weight: WeightMedium}
)

// Alert (ui-spec 4.1, alert.svelte:5, app.css:72-73,106).
const (
	AlertPaddingX                    float32 = 16
	AlertPaddingY                    float32 = 12
	AlertIconGap                     float32 = 12 // gap-x-3 with an icon
	AlertRowGap                      float32 = 2  // gap-y-0.5
	AlertIconSize                    float32 = 16
	AlertIconOffset                  float32 = 2 // translate-y-0.5
	AlertTitleMinHeight              float32 = 16
	AlertDescriptionLineHeight       float32 = 1.625 // leading-relaxed
	AlertDestructiveDescriptionAlpha float32 = 0.9
	AlertMarginBottom                float32 = 20 // error and warning variants
)

// Notices (ui-spec 4.2 ErrorNotice).
const (
	NoticePaddingY    float32 = 12
	NoticePaddingX    float32 = 16
	NoticeGap         float32 = 10
	NoticeIconSize    float32 = 18
	NoticeIconOffset  float32 = 2
	NoticeMaxHeightVH float32 = 0.35 // max-height 35vh
	NoticeMessageTop  float32 = 3
	NoticeDetailsTop  float32 = 7
	NoticePreTop      float32 = 8
	// NoticeCloseSize is the dismiss button of ErrorNotice: size="icon-sm" = size-8.
	NoticeCloseSize float32 = 32
)

// Notice texts.
var (
	NoticeSummaryText = TextStyle{Size: 12, LineHeight: 1.5, Weight: WeightRegular}
	NoticePreText     = TextStyle{Size: 11, LineHeight: 1.5, Weight: WeightRegular, Mono: true}
)

// Announcement band and update banner (ui-spec 4.2).
const (
	BandPaddingY          float32 = 8
	BandPaddingX          float32 = 20
	BandGapY              float32 = 7
	BandGapX              float32 = 16
	BandCompactPaddingX   float32 = 12 // at 480 and under
	BandCompactGapX       float32 = 8
	BandCopyGap           float32 = 9
	BandIconSize          float32 = 17
	BandActionsGap        float32 = 10
	BandActionsGapCompact float32 = 4
	BandButtonMinHeight   float32 = 30
	BandDismissWidth      float32 = 30
	BandOpenPaddingX      float32 = 10
	BandOpenPaddingY      float32 = 3
	BandErrorIndent       float32 = 26
	BandFocusOffset       float32 = 2

	UpdateBannerPaddingY  float32 = 10
	UpdateBannerPaddingX  float32 = 20
	UpdateBannerGapY      float32 = 10
	UpdateBannerGapX      float32 = 18
	UpdateBannerIconSize  float32 = 16
	UpdateBannerCopyMin   float32 = 180
	UpdateBannerCopyGap   float32 = 10
	UpdateBannerDetailTop float32 = 2
)

// Band texts.
var BandOpenText = TextStyle{Size: 12, LineHeight: 1.5, Weight: WeightSemibold5}

// List rows (ui-spec 5.3.1).
const (
	ListRowPaddingY    float32 = 16 // list row
	ListRowGap         float32 = 10
	ListRowIconSize    float32 = 20
	ListRowTextGap     float32 = 3
	ListRowActionsGap  float32 = 4
	ListRowNarrowWidth float32 = 460 // container query of 5.3.1
	ListRowPresenceTop float32 = 2
	ListRowPresenceDot float32 = 6
)

// ListRowPresenceText is the 11 px presence label; the name (ListRowName, 14/500)
// and the metadata (ListRowMeta, mono 11) are in typography.go.
var ListRowPresenceText = TextStyle{Size: 11, Weight: WeightRegular}

// Form controls (ui-spec 4.1 Input, Checkbox, Label, Select; 4.3 Switch).
// Added by the form-control components of internal/kit.
const (
	// Input (input.svelte:43): h-9, px-3, py-1.
	InputHeight   float32 = 36
	InputPaddingX float32 = 12
	InputPaddingY float32 = 4
	// Field variants (4.1 "Overrides in use").
	FieldHeightSupport float32 = 39 // support.css:21 .field [data-slot=input]
	FieldHeightApp     float32 = 38 // app.css:64
	FieldHeightRow     float32 = 40 // form row
	CodeInputHeight    float32 = 44
	SearchInputHeight  float32 = 38 // search field
	SearchInputPadLeft float32 = 34
	SearchIconSize     float32 = 15 // icon Search 15, absolute left 11
	SearchIconLeft     float32 = 11
	LogSearchHeight    float32 = 32 // log search field
	LogSearchPadY      float32 = 5
	LogSearchPadX      float32 = 8
	// Security textarea (support.css:32): min-height 100, padding 11px 12px.
	TextAreaMinHeight float32 = 100
	TextAreaPadY      float32 = 11
	TextAreaPadX      float32 = 12
	// DisabledOpacityTextArea is .security-addresses:disabled (support.css:32).
	DisabledOpacityTextArea float32 = 0.55
	// InvalidRingAlphaLight/Dark: aria-invalid ring of destructive (4.1).
	InvalidRingAlphaLight float32 = 0.2
	InvalidRingAlphaDark  float32 = 0.4
	// InputDarkFillAlpha is dark:bg-input/30 (Input, Checkbox, outline Button).
	InputDarkFillAlpha float32 = 0.3

	// Checkbox (checkbox.svelte:20): size-4, indicator size-3.5.
	CheckboxSize          float32 = 16
	CheckboxIconSize      float32 = 14
	CheckGapSupport       float32 = 10 // .support-check
	CheckMarginTopSupport float32 = 3
	CheckGapCompact       float32 = 9 // .check-field (app.css:66)
	CheckMarginTopCompact float32 = 1

	// Switch .lan-toggle (support.css:31).
	SwitchWidth    float32 = 40
	SwitchHeight   float32 = 24
	SwitchPadding  float32 = 3
	SwitchThumb    float32 = 18
	SwitchTravel   float32 = 16
	SwitchRingGap  float32 = 3 // outline-offset
	SwitchDuration         = 150 * time.Millisecond

	// Select trigger and content (select-trigger.svelte, select-content.svelte, select-item.svelte).
	SelectMinHeight      float32 = 36
	SelectMinHeightSmall float32 = 32
	SelectPadY           float32 = 8
	SelectPadYSmall      float32 = 6
	SelectPadX           float32 = 12
	SelectGap            float32 = 8
	SelectChevron        float32 = 16
	SelectChevronOpacity float32 = 0.6
	SelectMenuMinWidth   float32 = 128 // 8rem
	SelectMenuOffset     float32 = 4   // sideOffset
	SelectMenuPadding    float32 = 4
	SelectItemPadY       float32 = 6
	SelectItemPadStart   float32 = 8
	SelectItemPadEnd     float32 = 32
	SelectItemGap        float32 = 8
	SelectItemCheck      float32 = 16 // at inline-end 8
	SelectItemCheckEnd   float32 = 8
	SelectHeadingPadY    float32 = 6
	SelectHeadingPadX    float32 = 8
)

// Text of the form controls (ui-spec 1.3 and 4.1).
var (
	FieldInputSupport = TextStyle{Size: 13, LineHeight: 1.5, Weight: WeightRegular}
	FieldInputApp     = TextStyle{Size: 12, LineHeight: 1.5, Weight: WeightRegular}
	FieldInputSearch  = TextStyle{Size: 13, LineHeight: 1.5, Weight: WeightRegular}
	FieldInputLog     = TextStyle{Size: 12, LineHeight: 1.5, Weight: WeightRegular}
	// TextAreaText is .security-addresses: 13px/1.6 mono (8.1: Geist Mono replaces the system mono).
	TextAreaText = TextStyle{Size: 13, LineHeight: 1.6, Weight: WeightRegular, Mono: true}

	// Label (label.svelte:16 and its overrides).
	LabelDefault      = TextStyle{Size: 14, LineHeight: 1, Weight: WeightMedium}
	LabelField        = TextStyle{Size: 13, LineHeight: 1.5, Weight: WeightMedium}  // support.css:21
	LabelFieldCompact = TextStyle{Size: 12, LineHeight: 1.5, Weight: WeightMedium}  // support.css:15, home.css:15
	LabelCheck        = TextStyle{Size: 13, LineHeight: 1.6, Weight: WeightMedium}  // .support-check
	LabelCheckCompact = TextStyle{Size: 11, LineHeight: 1.6, Weight: WeightRegular} // .check-field

	SelectText    = TextStyle{Size: 14, LineHeight: px(14, 20), Weight: WeightRegular}
	SelectHeading = TextStyle{Size: 12, LineHeight: px(12, 16), Weight: WeightRegular}
)

// Overlay components: dialogs, menus, tabs and tooltips. Values come from
// the source design spec; each group cites its section.
// Dialog geometry (ui-spec 4.3, 4.2 AnnouncementBand, 5.3).
const (
	DialogWidth             float32 = 580 // .support-dialog: min(580px, 100vw - 32px)
	DialogNarrowWidth       float32 = 530
	DialogAnnouncementWidth float32 = 540 // .announcement-dialog max-width
	DialogSmallWidth        float32 = 440
	DialogEdgeGutter        float32 = 32 // 100vw - 32px on every width

	DialogMaxHeightGap             float32 = 40 // max-height: calc(100dvh - 40px)
	DialogAnnouncementMaxHeightGap float32 = 48 // calc(100dvh - 48px)

	// Settings dialog: width clamp(580px, 72vw, 1120px), height min(960px, 84dvh).
	DialogSettingsMinWidth  float32 = 580
	DialogSettingsWidthVW   float32 = 0.72
	DialogSettingsMaxWidth  float32 = 1120
	DialogSettingsMaxHeight float32 = 960
	DialogSettingsHeightVH  float32 = 0.84

	// DialogCompactWidth is the window width at and under which the
	// paddings shrink to 21 (media query max-width: 680px).
	DialogCompactWidth float32 = 680

	DialogHeadingPaddingBottom float32 = 20
	DialogHeadingGap           float32 = 18
	DialogCompactPadding       float32 = 21 // heading, body and footer side at <= 680
	DialogFooterCompactY       float32 = 15
	DialogBodyPaddingY         float32 = 24
	DialogFooterGap            float32 = 18
	DialogFooterNoteMaxWidth   float32 = 260
	DialogFooterNoteMaxCompact float32 = 190
	DialogDescriptionGap       float32 = 6
	DialogFooterButtonGap      float32 = 8
	// Forms that replace the body (.password-connect-form, deny dialog):
	// padding 0 25 18, and 0 21 16 at <= 680.
	DialogFormPaddingBottom        float32 = 18
	DialogFormPaddingBottomCompact float32 = 16
	// DialogSettingsTitleLineHeight is .settings-dialog .dialog-title line-height.
	DialogSettingsTitleLineHeight float32 = 1.3
	DialogCloseSize               float32 = 30
	DialogCloseIcon               float32 = 19

	// Corner accent bar (home.css:96).
	DialogAccentBarWidth  float32 = 28
	DialogAccentBarHeight float32 = 3

	// DialogBackdropBlur is the backdrop-filter blur of the overlay in CSS
	// pixels. MyGo has no backdrop blur (Element.Blur blurs the element
	// itself), so it is documented here and not drawn (parity B-65).
	DialogBackdropBlur float32 = 3

	// Small dialog.
	DialogSmallPadding        float32 = 26
	DialogSmallCloseInset     float32 = 14
	DialogSmallClosePadding   float32 = 4
	DialogSmallCloseIcon      float32 = 17
	DialogSmallTitleMarginEnd float32 = 24
	DialogSmallTitleMarginBot float32 = 8
	SettingsGutter            float32 = 25 // --settings-gutter
	SettingsGutterCompact     float32 = 21
	TabsPanelFadeDuration             = MotionDuration
)

// Dialog text styles not in typography.go.
var (
	DialogFooterNote       = TextStyle{Size: 10, LineHeight: 1.6, Weight: WeightRegular}
	DialogSmallTitle       = TextStyle{Size: 18, Weight: WeightSemibold6}
	DialogSmallDescription = TextStyle{Size: 13, LineHeight: 1.6, Weight: WeightRegular}
)

// Popover: the non-modal panel anchored to a control (kit.Popover; the status panel under the status chip).
const (
	// PopoverWidth is the width the panel takes in a window with room for it; the window less twice PopoverEdgeGap is the cap.
	PopoverWidth float32 = 360
	// PopoverMinWidth is the narrowest a panel that fits its content goes.
	PopoverMinWidth float32 = 240
	// PopoverOffset is the gap between the anchor and the panel; PopoverEdgeGap how near the window's edge the panel may come.
	PopoverOffset  float32 = 6
	PopoverEdgeGap float32 = 8
	// PopoverPadding is the padding of the panel; PopoverMinHeight the least height it keeps when the room is short (it scrolls).
	PopoverPadding float32 = 16
	// PopoverGap is the space between the blocks of a panel's body (title, rows).
	PopoverGap       float32 = 12
	PopoverMinHeight float32 = 120
	// PopoverMinWindowWidth is the window width from which the status panel is a popover; narrower, a popover would span the
	// whole window (at 320 it is 304 of 320 wide, with no room beside it to point to its anchor), so a modal Dialog is used.
	PopoverMinWindowWidth float32 = 360
)

// Menus (ui-spec 4.2).
const (
	MenuMinWidth       float32 = 276
	MenuEdgeGap        float32 = 20 // max-width: calc(100vw - 20px)
	MenuPadding        float32 = 5
	MenuOffset         float32 = 7 // sideOffset
	MenuTopBorderWidth float32 = 1

	MenuHeadingPadY     float32 = 8
	MenuHeadingPadX     float32 = 10
	MenuItemMinHeight   float32 = 46
	MenuItemPadding     float32 = 10
	MenuItemGap         float32 = 9
	MenuItemDetailGap   float32 = 3 // margin-top of the small line
	MenuCheckWidth      float32 = 16
	MenuSeparatorMargin float32 = 5
	MenuHelpPadY        float32 = 9
	MenuHelpPadX        float32 = 10
	MenuHelpGap         float32 = 8
	MenuProgressHeight  float32 = 5
	MenuProgressInset   float32 = 10 // width calc(100% - 20px), margin 0 10px
	MenuProgressBottom  float32 = 8
)

// Menu texts (ui-spec 4.2): item 13, strong 13/500, small 12 muted.
var (
	MenuItemStrong = TextStyle{Size: 13, Weight: WeightMedium}
	MenuItemSmall  = TextStyle{Size: 12, Weight: WeightRegular}
	// MenuNoteText is the muted help paragraph under an item: 11 / 1.5.
	MenuNoteText = TextStyle{Size: 11, LineHeight: 1.5, Weight: WeightRegular}
)

// Tabs (ui-spec 4.3 settings, 4.2 sliding indicator).
const (
	TabsIndicatorHeight float32 = 2
	TabsMinHeight       float32 = 32
	TabsPaddingY        float32 = 6
	TabsPaddingX        float32 = 10
	TabsGap             float32 = 4
	// TabsIconGap and TabsIconSize are the gap and size of the icon of a tab.
	TabsIconGap  float32 = 7
	TabsIconSize float32 = 14
)

// Tooltip (ui-spec 8.12 leaves the native title tooltip UNCLEAR): port
// decisions, not source values.
const (
	TooltipPaddingX float32 = 8
	TooltipPaddingY float32 = 4
	TooltipMaxWidth float32 = 300
)

// TooltipText is the 12 px tip text.
var TooltipText = TextStyle{Size: 12, LineHeight: 1.4, Weight: WeightRegular}

// Menu note and icon sizes (ui-spec 4.2, size-3.5 icons).
const (
	MenuNoteMaxWidth float32 = 260
	MenuIconSize     float32 = 14
)

// SettingsFooterButtonPadX is `.dialog-footer [data-slot=button]{padding-inline:20px}`
// (support.css:26), the footer button of the settings dialog.
const SettingsFooterButtonPadX float32 = 20

// SettingsBodyGutter is the 8 DIP scrollbar gutter that the settings dialog
// body reserves (`scrollbar-gutter: stable`, home.css:109), also when nothing
// scrolls.
const SettingsBodyGutter float32 = 8
