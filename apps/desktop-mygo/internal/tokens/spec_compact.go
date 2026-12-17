package tokens

// Compact mode layout and spacing tokens (Settings > General > Compact mode).
// Balanced compact: tightens outer and inner padding, section/group gaps, list
// row heights, and chrome spacing while keeping typography, buttons, and inputs
// comfortable and readable.
const (
	// ThemeSpacingDefault and ThemeSpacingCompact are the ui.Theme.Spacing units
	// (4 default, 3 compact in MyGo). theme.Of reads c.Theme().Spacing to set
	// theme.Env.Compact.
	ThemeSpacingDefault float32 = 4
	ThemeSpacingCompact float32 = 3

	// Screen pane spacing (vm.Space).
	CompactPad      float32 = 10 // vs 16 (CallCardPad)
	CompactGap      float32 = 8  // vs 12 (CallCardGap)
	CompactGapSmall float32 = 5  // vs 8 (CallActionGap)

	// Card (kit.Card).
	CompactCardPaddingY         float32 = 14 // vs 24
	CompactCardGap              float32 = 12 // vs 24
	CompactCardSide             float32 = 14 // vs 24
	CompactCardHeaderGap        float32 = 4  // vs 6
	CompactCardSettingsPaddingY float32 = 12 // vs 21
	CompactCardSettingsGap      float32 = 10 // vs 18
	CompactCardSettingsSide     float32 = 12 // vs 21

	// Navigation (kit.NavBar, kit.SplitView).
	CompactNavRailWidth       float32 = 48  // vs 56
	CompactNavRailWidthLabels float32 = 148 // vs 176
	CompactNavBottomHeight    float32 = 50  // vs 56
	CompactNavRailItemHeight  float32 = 34  // vs 40
	CompactNavRailPad         float32 = 5   // vs 8
	CompactNavRailGap         float32 = 2   // vs 4
	CompactNavRailLabelGap    float32 = 8   // vs 12
	CompactNavRailItemPadX    float32 = 8   // vs 10

	// History, Contact, Settings pane, and generic ListRow.
	CompactRowHeight       float32 = 44 // vs 56
	CompactPaneRowHeight   float32 = 36 // vs 56 (Settings section rows)
	CompactRowPadY         float32 = 3  // vs 6
	CompactRowPadX         float32 = 8  // vs 12
	CompactRowGap          float32 = 8  // vs 10
	CompactListRowPaddingY float32 = 8  // vs 16
	CompactListRowGap      float32 = 8  // vs 10

	// Dial field, suggestions, and keypad gaps.
	CompactDialFieldHeight      float32 = 48 // vs 56
	CompactDialFieldPadX        float32 = 12 // vs 16
	CompactSuggestionRowHeight  float32 = 38 // vs 48
	CompactSuggestionHeadingH   float32 = 22 // vs 28
	CompactSuggestionRowPadY    float32 = 2  // vs 4
	CompactSuggestionRowPadX    float32 = 6  // vs 8
	CompactSuggestionGap        float32 = 8  // vs 10
	CompactSuggestionHeadingTop float32 = 4  // vs 8
	CompactKeyGapWide           float32 = 8  // vs 12
	CompactKeyGap               float32 = 6  // vs 8
	CompactKeyGapShort          float32 = 4  // vs 6

	// Call card, call row, call bar, incoming card, and transfer panel.
	CompactCallCardPad           float32 = 10 // vs 16
	CompactCallCardGap           float32 = 8  // vs 12
	CompactCallActionGap         float32 = 6  // vs 8
	CompactCallSectionTop        float32 = 2  // vs 4
	CompactCallEndedCollapsedH   float32 = 46 // vs 56
	CompactCallEndedPadY         float32 = 5  // vs 8
	CompactCallRowHeightWide     float32 = 46 // vs 56
	CompactCallRowHeightCompact  float32 = 72 // vs 80
	CompactCallRowPadY           float32 = 5  // vs 8
	CompactCallRowPadX           float32 = 8  // vs 12
	CompactCallRowGap            float32 = 6  // vs 8
	CompactCallBarHeight         float32 = 46 // vs 56
	CompactCallBarPadX           float32 = 8  // vs 12
	CompactCallBarGap            float32 = 8  // vs 10
	CompactIncomingBannerHeight  float32 = 68 // vs 80
	CompactIncomingPad           float32 = 10 // vs 16
	CompactIncomingGap           float32 = 8  // vs 12
	CompactIncomingBandPadY      float32 = 5  // vs 8
	CompactIncomingSurfaceExtraY float32 = 4  // vs 8
	CompactTransferPad           float32 = 10 // vs 16
	CompactTransferGap           float32 = 8  // vs 12
	CompactTransferResultH       float32 = 40 // vs 48
	CompactTransferResultGap     float32 = 2  // vs 4

	// Notices, alerts, bands, popovers, dialogs, empty states, shortcut sheet, form fields.
	CompactNoticePaddingY      float32 = 8  // vs 12
	CompactNoticePaddingX      float32 = 10 // vs 16
	CompactNoticeGap           float32 = 8  // vs 10
	CompactAlertPaddingY       float32 = 8  // vs 12
	CompactAlertPaddingX       float32 = 10 // vs 16
	CompactAlertIconGap        float32 = 8  // vs 12
	CompactBandPaddingY        float32 = 5  // vs 8
	CompactBandPaddingX        float32 = 12 // vs 20
	CompactBandGapY            float32 = 4  // vs 7
	CompactBandGapX            float32 = 10 // vs 16
	CompactPopoverPadding      float32 = 10 // vs 16
	CompactPopoverGap          float32 = 8  // vs 12
	CompactDialogPad           float32 = 16 // vs 24/25/26
	CompactDialogHeadingBottom float32 = 12 // vs 20
	CompactDialogFooterY       float32 = 12 // vs 17
	CompactDialogActionsTop    float32 = 10 // vs 16
	CompactDialogActionsGap    float32 = 6  // vs 8
	CompactEmptyPad            float32 = 14 // vs 24
	CompactEmptyGap            float32 = 8  // vs 12
	CompactEmptyActionTop      float32 = 4  // vs 8
	CompactShortcutGroupGap    float32 = 10 // vs 16
	CompactShortcutRowH        float32 = 26 // vs 32
	CompactFormFieldGap        float32 = 3  // vs 4
)
