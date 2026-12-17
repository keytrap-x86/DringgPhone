package tokens

import "time"

// Kit lot 2 values: the composed call components. Section numbers name
// docs/ui-spec.md. No new colour: the call tints, the success and danger
// solids and the neutral surfaces of the generated palette cover every
// pair (checked by phone2_contrast_test.go).

// Ring pulse (docs/ui-spec.md 9, 10): MotionPulse is one cycle of the halo
// around a ringing avatar or icon. The halo grows from the avatar's size to
// PulseScale times it while its alpha falls from PulseAlpha to 0. Under
// reduced motion the halo is replaced by a still PulseStaticWidth ring.
const (
	MotionPulse              = 1200 * time.Millisecond
	PulseScale       float32 = 1.4
	PulseAlpha       float32 = 0.55
	PulseStaticWidth float32 = 2
	// PulseFrameRate is the rate of the painted pulse (frames a second): a
	// painted animation repaints without building the view.
	PulseFrameRate float32 = 30
	// PulseHaloAlpha and PulseHaloWidth are the start alpha and the stroke of
	// the halo of an incoming call's avatar: stronger than the generic pulse,
	// so that it is clear in the dark theme too.
	PulseHaloAlpha      float32 = 0.95
	PulseHaloWidth      float32 = 3
	PulseIconHalo       float32 = 1.7 // the halo of a state icon, as a multiple of the glyph
	StateIconSize       float32 = 14
	StateIconSizeLarge  float32 = 16
	SecurityIconSize    float32 = 13
	CallTintBorderWidth float32 = 1
)

// Voice visualizer (docs/ui-spec.md 10): a painted shape behind the avatar of a call with flowing media that follows how
// loud the remote party speaks. Painted at PulseFrameRate while there is sound, a slow idle re-check while silent.
// The core's level (0..1) is already logarithmic (the conference bridge's mu-law companded mean magnitude / 127); it is mapped
// linearly between VoiceGate and VoiceFull (chosen from the companding maths, not from real audio) and smoothed per painted frame
// at 30 frames a second (fast attack, slow release, frame-time independent).
const (
	// VoiceGate: a raw level up to it counts as silence (the core has no voice activity detection; line hiss, below about 0.15,
	// must not flicker). VoiceFull is the level that gives the full effect: target = clamp((raw-VoiceGate)/(VoiceFull-VoiceGate), 0, 1).
	// Ordinary speech reads roughly 0.4 to 0.7. Both numbers come from the companding maths, not from real audio.
	VoiceGate float32 = 0.16
	VoiceFull float32 = 0.70
	// VoiceAttack and VoiceRelease are the smoothing steps of one frame at PulseFrameRate; below VoiceSnapZero the level is 0.
	VoiceAttack   float32 = 0.5
	VoiceRelease  float32 = 0.12
	VoiceSnapZero float32 = 0.004
	// VoiceIdleCheck is how often a silent visualizer looks for speech again (no 30 fps frames, no view build).
	VoiceIdleCheck = 100 * time.Millisecond
	// VoiceHold keeps the still ring of reduced motion for this long after the last speech, so syllables do not blink it.
	VoiceHold = 250 * time.Millisecond
	// Soft halo: two discs, radius r + HaloBase + lvl*r*HaloGrow, alpha HaloAlpha.
	VoiceHaloBase0, VoiceHaloGrow0, VoiceHaloAlpha0 float32 = 2, 0.6, 0.16
	VoiceHaloBase1, VoiceHaloGrow1, VoiceHaloAlpha1 float32 = 1, 0.32, 0.26
	// Living blob: two closed paths of VoiceBlobPoints points, radius r + VoiceBlobBase + lvl*r*Grow*(0.6 + 0.4*w).
	VoiceBlobPoints                  = 64
	VoiceBlobBase            float32 = 1
	VoiceBlobGrow0           float32 = 0.52
	VoiceBlobGrow1           float32 = 0.30
	VoiceBlobAlpha0          float32 = 0.16
	VoiceBlobAlpha1          float32 = 0.30
	VoiceBlobMin, VoiceBlobW float32 = 0.6, 0.4
	// Voice ripples: VoiceRipples rings, ring k driven by the level VoiceRippleDelay*k frames ago (history of VoiceHistory
	// frames), radius r + RippleBase + k*r*RippleStep + h*r*RippleGrow, alpha min(1, h*RippleAlphaGain) * (RippleAlpha - k*RippleAlphaFall).
	VoiceRipples                  = 3
	VoiceHistory                  = 16
	VoiceRippleDelay              = 5
	VoiceRippleMin        float32 = 0.01
	VoiceRippleBase       float32 = 3
	VoiceRippleStep       float32 = 0.17
	VoiceRippleGrow       float32 = 0.2
	VoiceRippleAlphaGain  float32 = 2.2
	VoiceRippleAlpha      float32 = 0.8
	VoiceRippleAlphaFall  float32 = 0.24
	VoiceRippleWidth      float32 = 2
	VoiceRippleWidthSmall float32 = 1.5
	// VoiceSmallAvatar is the diameter below which the ripples use VoiceRippleWidthSmall.
	VoiceSmallAvatar float32 = 40
	// VoiceBoxScale and VoiceBoxPad size the painted box for the largest style: side = VoiceBoxScale*diameter + VoiceBoxPad
	// (the soft halo at level 1 reaches 1.6*diameter + 4).
	VoiceBoxScale float32 = 1.65
	VoiceBoxPad   float32 = 4
	// VoiceReachCard and VoiceReachCompact cap how far the modulation may reach beyond the avatar's edge. The call card reserves
	// the room for VoiceReachCard (CallCardAvatarAbove and CallCardAvatarBelow, always, so its height never depends on the
	// visualizer); the compact surface keeps its column gap. The amplitudes of the three styles are scaled so each style's
	// outermost edge at level 1 lands at the reach, so the shapes never touch text or the card's border.
	VoiceReachCard float32 = 24
	// CallCardAvatarAbove and CallCardAvatarBelow are the extra space around the avatar of the focused call card, on top of the
	// card's padding and gap, that make room for VoiceReachCard (8 above, 12 below).
	CallCardAvatarAbove = VoiceReachCard - CallCardPad
	CallCardAvatarBelow = VoiceReachCard - CallCardGap
	VoiceReachCompact   = CallActionGap
)

// CallCard (docs/ui-spec.md 4.3, 3.1): a 72 DIP avatar, then name, address,
// state line, duration, security and the action row. The card lays out in
// the compact form (2x2 grid of actions, hang up on its own row) when the
// width it gets is below CallCardCompactWidth, which is where the four FR
// labels no longer fit one row at 320 (UI-135, UI-254, UI-255).
const (
	CallCardPad            float32 = 16
	CallCardPadCompact     float32 = 12
	CallCardGap            float32 = 12
	CallCardGapCompact     float32 = 8
	CallCardCompactWidth   float32 = 480
	CallActionHeight       float32 = 40
	CallActionGap          float32 = 8
	CallActionMinWidth     float32 = 76
	CallActionHintGap      float32 = 6
	CallCardAvatar                 = AvatarHuge
	CallCardMaxWidth       float32 = 560
	CallTransferLineHeight float32 = 32
	CallEndedCollapsedH    float32 = 56
)

// Text styles of the call components (docs/ui-spec.md 9).
var (
	// CallerName is the name of a call card: 20 semibold (CallerNameRoomy 24
	// from 480 wide).
	CallerName      = TextStyle{Size: 20, LineHeight: 1.25, Weight: WeightSemibold6}
	CallerNameRoomy = TextStyle{Size: 24, LineHeight: 1.25, Weight: WeightSemibold6}
	// CallerNumber is an address under a name: Geist Mono 13.
	CallerNumber = TextStyle{Size: 13, LineHeight: 1.35, Weight: WeightRegular, Mono: true}
	// CallCaption is the account and codec line, a state detail: 12 secondary.
	CallCaption = TextStyle{Size: 12, LineHeight: 1.4, Weight: WeightRegular}
	// CallState is the state text of a card: 13 medium.
	CallState = TextStyle{Size: 13, LineHeight: 1.3, Weight: WeightMedium}
	// CallTimer is the duration of a card: Geist Mono 20 with tabular figures;
	// CallTimerSmall the one of a row or bar: 13.
	CallTimer      = TextStyle{Size: 20, LineHeight: 1.2, Weight: WeightMedium, Mono: true, Tabular: true}
	CallTimerSmall = TextStyle{Size: 13, LineHeight: 1.3, Weight: WeightMedium, Mono: true, Tabular: true}
	// CallRowName is the name of a call row or bar: 14 semibold.
	CallRowName = TextStyle{Size: 14, LineHeight: 1.3, Weight: WeightSemibold6}
	// ShortcutHint is the shortcut text under or beside a control: Geist Mono 11.
	ShortcutHint = TextStyle{Size: 11, LineHeight: 1.3, Weight: WeightRegular, Mono: true}
)

// CallRow (docs/ui-spec.md 4.4): a secondary call of the list. Compact is
// two lines (name and duration, then state and actions); wide is one line.
const (
	CallRowHeightWide    float32 = 56
	CallRowHeightCompact float32 = 80
	CallRowPadX          float32 = 12
	CallRowGap           float32 = 8
	CallRowAction        float32 = 32 // icon quick action, 32 square
	CallRowAvatar                = AvatarMedium
	CallRowWideWidth     float32 = 360 // a row at least this wide uses the one-line form
)

// CallBar (docs/ui-spec.md 4.4, 8.2): docked above the bottom bar or under
// the title bar while a live call exists and another destination shows.
const (
	CallBarHeight      float32 = 56
	CallBarPadX        float32 = 12
	CallBarGap         float32 = 10
	CallBarAvatar              = AvatarMedium
	CallBarAvatarSmall         = AvatarSmall // below CallBarSmallWidth
	CallBarSmallWidth  float32 = 360
	CallBarAction      float32 = 36
	CallBarPillHeight  float32 = 18
	// CallBarContentMax caps the content of the bar on a very wide window.
	CallBarContentMax float32 = 640
)

// IncomingCallCard (docs/ui-spec.md 4.2, 6). Surface is the full card, Banner
// the 80 DIP pinned bar above an active call, Popup the 380x148 content of the
// always-on-top window.
const (
	IncomingBannerHeight  float32 = 80
	IncomingPopupWidth    float32 = 380
	IncomingPopupHeight   float32 = 148
	IncomingBannerAvatar          = AvatarLarge
	IncomingPopupAvatar           = AvatarLarge
	IncomingSurfaceAvatar         = AvatarHuge
	IncomingPad           float32 = 16
	IncomingGap           float32 = 12
	IncomingButtonMin     float32 = 120
	// IncomingGuard is the delay after the card appears during which Enter
	// and Space on a focused Answer or Decline do nothing (docs/ui-spec.md 4.2,
	// UI-090): a stray key from typing never answers.
	IncomingGuard = 600 * time.Millisecond
)

// IncomingName is the caller of a surface card (24 semibold); IncomingLabel
// the "Incoming call" label above it; IncomingBannerName the banner's name.
var (
	IncomingLabel      = TextStyle{Size: 12, LineHeight: 1.3, Weight: WeightSemibold6, Spacing: 0.04}
	IncomingBannerName = TextStyle{Size: 15, LineHeight: 1.3, Weight: WeightSemibold6}
	// IncomingSurfaceLabel is the "Incoming call" label of the surface card (16,
	// the size of a body text, so that it is read first); IncomingPopupLabel the
	// 14 one of the popup's band; IncomingPopupName the name of the popup, two
	// lines of which plus the address fit its 148 DIPs.
	IncomingSurfaceLabel = TextStyle{Size: 16, LineHeight: 1.3, Weight: WeightSemibold6}
	IncomingPopupLabel   = TextStyle{Size: 14, LineHeight: 1.3, Weight: WeightSemibold6}
	IncomingPopupName    = TextStyle{Size: 15, LineHeight: 1.25, Weight: WeightSemibold6}
)

// Incoming card metrics: below IncomingStackWidth the surface's two buttons are
// stacked, each full width (side by side the longest French label would clip);
// the band is the ringing-tint header of the surface and the popup;
// IncomingBannerMinText is the width the banner keeps for its text before it
// drops the labels of its buttons; IncomingFocusInset the inset of the focus
// outline of the card itself.
const (
	IncomingStackWidth    float32 = 340
	IncomingBandPadY      float32 = 8
	IncomingPopupBandPadY float32 = 3
	IncomingBannerMinText float32 = 150
	IncomingPopupPadY     float32 = 8
	IncomingPopupGap      float32 = 8
	IncomingPopupButtonH  float32 = 40
	// IncomingButtonPadX is the side padding of a labelled large button (with its icon); IconButtonLg the side of an icon-only one.
	IncomingButtonPadX float32 = 16
	// IncomingBandIconSurface and IncomingBandIconPopup are the phone-incoming glyphs of the band.
	IncomingBandIconSurface float32 = 18
	IncomingBandIconPopup   float32 = 16
	IconButtonLg            float32 = 40
	// CallNoticeButton and CallNoticeIcon are the dismiss button of a notice line and its glyph.
	CallNoticeButton float32 = 24
	CallNoticeIcon   float32 = 14
	// IncomingFocusWidth is the outline of the card while its own focus stop has the focus.
	IncomingFocusWidth float32 = OutlineWidth
)

// DialField and its suggestions (docs/ui-spec.md 4.1, 8.2).
const (
	// DialFieldHeight is ControlHeightLg (56): the field is the first thing the
	// user sees and types into.
	DialFieldHeight       float32 = ControlHeightLg
	DialFieldPadX         float32 = 16
	DialFieldGap          float32 = 4
	DialFieldButton       float32 = 40 // the backspace button
	SuggestionRowHeight   float32 = 48
	SuggestionHeadingH    float32 = 28
	SuggestionPad         float32 = 4
	SuggestionRowPadX     float32 = 8
	SuggestionGap         float32 = 10
	SuggestionMaxRows             = 6 // the default of DialFieldProps.MaxRows (docs/ui-spec.md 4.1)
	SuggestionPopupOffset float32 = 4
	PresenceGlyph         float32 = 8
	// SuggestionMaxRowsLimit is the largest MaxRows; DialBackspaceIcon the glyph of the backspace button.
	SuggestionMaxRowsLimit         = 8
	DialBackspaceIcon      float32 = 20
)

// DialInput is the typed text of a number-like content (Geist Mono 28 with
// tabular figures); DialInputSans the same field when the content is a name or
// an address (Geist 24 medium: mono letters would be too wide).
var (
	DialInput     = TextStyle{Size: 28, LineHeight: 1.15, Weight: WeightMedium, Mono: true, Tabular: true}
	DialInputSans = TextStyle{Size: 24, LineHeight: 1.15, Weight: WeightMedium}
	// DialInputCompact are the 320 DIP wide variants: 24 mono, 22 sans.
	DialInputCompact     = TextStyle{Size: 24, LineHeight: 1.15, Weight: WeightMedium, Mono: true, Tabular: true}
	DialInputSansCompact = TextStyle{Size: 20, LineHeight: 1.15, Weight: WeightMedium}
	// DialPlaceholder is the hint of an empty field: 16 regular, in the muted colour.
	DialPlaceholder   = TextStyle{Size: 16, LineHeight: 1.3, Weight: WeightRegular}
	SuggestionName    = TextStyle{Size: 14, LineHeight: 1.3, Weight: WeightMedium}
	SuggestionAddress = TextStyle{Size: 12, LineHeight: 1.3, Weight: WeightRegular, Mono: true}
	SuggestionHint    = TextStyle{Size: 11, LineHeight: 1.3, Weight: WeightMedium}
)

// SearchField (docs/ui-spec.md 4.7, 4.8, 8.2): the list search; 36 high, the
// clear button 28 square inside the field's end.
const (
	SearchFieldHeight      float32 = 36
	SearchFieldClear       float32 = 28
	SearchFieldHintGap     float32 = 6
	SearchFieldPadEnd      float32 = 6
	SearchFieldIcon        float32 = 16
	SearchFieldIconLeft    float32 = 12
	SearchFieldPadStart    float32 = 36
	SearchFieldHintReserve float32 = 56 // room kept for the shortcut hint at the end of an empty field
	SearchFieldClearIcon   float32 = 14
)

// SplitView (docs/ui-spec.md 3.1): the list pane takes ListPaneFraction of the
// room beside the rail in the medium mode, clamped to the 280..320 DIPs of the
// spec; the wide mode fixes it at 320. The detail pane takes the rest. The
// spec's minimum detail widths (360 medium, 504 wide) cannot always hold at
// the lowest widths of a mode (680 - 56 - 280 = 344): the panes then shrink
// the list first and the detail never overflows (SplitView.Widths).
const (
	ListPaneMin      float32 = 280
	ListPaneMax      float32 = 320
	ListPaneFraction float32 = 0.41
)

// TransferPanel (docs/ui-spec.md 4.5, 4.6).
const (
	TransferPad        float32 = 16
	TransferGap        float32 = 12
	TransferResultH    float32 = 48
	TransferMaxResult          = 8
	TransferResultGap  float32 = 4
	TransferResultsMH  float32 = 4 * TransferResultH // the results list scrolls past four rows
	TransferCloseIcon  float32 = 16
	TransferCloseSize  float32 = 28
	TransferResultPadY float32 = 4
)

// Key caps and the shortcut sheet (docs/ui-spec.md 7.1, 8.2).
const (
	KeyCapHeight   float32 = 24
	KeyCapMinWidth float32 = 24
	KeyCapPadX     float32 = 6
	KeyCapGap      float32 = 4
	KeyCapRadius   float32 = 4
	ShortcutRowH   float32 = 32
)

// KeyCap is the label of a key cap: Geist Mono 12 medium.
var KeyCap = TextStyle{Size: 12, LineHeight: 1, Weight: WeightMedium, Mono: true}

// History and contact rows (docs/ui-spec.md 4.7, 4.8).
const (
	RowHeight  float32 = 56
	RowPadX    float32 = 12
	RowGap     float32 = 10
	RowAction  float32 = 32
	RowDirIcon float32 = 18
	// RowFocusWidth is the outline of the current row of a list that has the focus.
	RowFocusWidth float32 = 2
	// FocusOutlineWidth is the width of the outline drawn by hand around a focused input in high contrast.
	FocusOutlineWidth float32 = 2
)

// HistoryTime is the time of a history row: Geist Mono 12 tabular.
var HistoryTime = TextStyle{Size: 12, LineHeight: 1.3, Weight: WeightRegular, Mono: true, Tabular: true}

// CallRowState is the state text of a call row: 12 medium.
var CallRowState = TextStyle{Size: 12, LineHeight: 1.3, Weight: WeightMedium}

// CallActionHeightStacked is the least height of an action with its icon over
// its label (the single-row layout from tokens.CallCardCompactWidth up).
const CallActionHeightStacked float32 = 56

// IncomingBannerLabelWidth is the banner width from which Decline and Answer
// carry their labels; below it they are 40 square icon buttons (the name needs the room).
const IncomingBannerLabelWidth float32 = 500

// Spacing and small metrics of the call components (docs/ui-spec.md 9: 4 DIP
// grid). They are named once here so that no component writes a literal.
const (
	CallGapTight  float32 = 2
	CallGapSmall  float32 = 4
	CallGapMid    float32 = 6
	CallGapNormal float32 = 8
	// CallSectionTop is the extra space above the state line and the action rows.
	CallSectionTop float32 = 4
	// CallActionPadX is the horizontal padding of an action button; CallActionPadStacked
	// the padding of one with its icon over its label.
	CallActionPadX       float32 = 12
	CallActionPadStacked float32 = 6
	// ActionIconSize is the 16 DIP glyph of an action, a more button and a check;
	// CallBarIcon the 18 DIP glyph of the bar's icon buttons.
	ActionIconSize float32 = 16
	CallBarIcon    float32 = 18
	// CallRowPadY and CallEndedPadY are the vertical padding of a row and of the
	// collapsed card; CallBarTextGap the gap between the name and the state of the bar.
	CallRowPadY     float32 = 8
	CallEndedPadY   float32 = 8
	CallBarTextGap  float32 = 1
	CallBarPillPadX float32 = 6
	// CallCardRoomyWidth is the card width from which the name is 24 DIPs.
	CallCardRoomyWidth float32 = 480
	// IncomingBorderWidth is the 2 DIP border of the incoming card; IncomingSurfaceExtraY
	// the extra vertical padding of the full surface card.
	IncomingBorderWidth   float32 = 3
	IncomingSurfaceExtraY float32 = 8
	// PulseIconHaloBorder is the border of the small halo of a ringing state icon;
	// PulseStaticGap the gap between the avatar and its still ring.
	PulseIconHaloBorder float32 = 1.5
	PulseStaticGap      float32 = 1
	// HoverRowAlpha is the alpha of the hover fill laid over a row or a tinted
	// bar; DarkHoverFillAlpha the alpha of the dark theme's hovered action fill.
	HoverRowAlpha      float32 = 0.6
	DarkHoverFillAlpha float32 = 0.5
	// SelectionBarInset is the space above and below the 3 DIP selection bar of a
	// row; HighlightBarInset the one of a highlighted suggestion.
	SelectionBarInset float32 = 6
	HighlightBarInset float32 = 8
	// DialFieldButtonInset is the space between the backspace button and the
	// field's end; DialCompactWidth the width below which the field uses the smaller text.
	DialFieldButtonInset float32 = 4
	DialCompactWidth     float32 = 360
	// SuggestionRowPadY and SuggestionHeadingTop are the vertical padding of a
	// suggestion row and the space above a group heading.
	SuggestionRowPadY    float32 = 4
	SuggestionHeadingTop float32 = 8
	// Presence glyph shapes: the ring of an away or offline status, the bar of a
	// busy one, the dot of an away one, and the halo that separates the glyph
	// from the avatar.
	PresenceAwayBorder    float32 = 2
	PresenceOfflineBorder float32 = 1.5
	PresenceBarInset      float32 = 4
	PresenceBarHeight     float32 = 2
	PresenceDotSize       float32 = 2.5
	PresenceHaloOffset    float32 = 2
	// RowPadY is the vertical padding of a history or contact row.
	RowPadY float32 = 6
	// ShortcutGroupGap is the space between groups of the shortcut sheet;
	// ShortcutTagPadX and ShortcutTagPadY the padding of the "New" tag.
	ShortcutGroupGap float32 = 16
	ShortcutTagPadX  float32 = 5
	ShortcutTagPadY  float32 = 1
	// TransferWideWidth is the panel width from which its footer buttons share
	// one row at the end.
	TransferWideWidth float32 = 400
)

// KeyCapEdgeWidth is the thicker bottom edge of a key cap.
const KeyCapEdgeWidth float32 = 2

// CallRowStackedWidth is the row width below which two or more quick actions leave
// the second line for a line of their own (the state text would be squeezed to a
// word otherwise). A single button stays on the second line.
const CallRowStackedWidth float32 = 320

// Compact pane slide (docs/ui-spec.md 10): the pane comes in from 8 % of its width
// to the side it is on, from an opacity that is not 0 (a fully transparent element
// would take no first paint).
const (
	MotionSlideOffsetPercent float32 = 8
	MotionSlideStartOpacity  float32 = 0.01
)

// IncomingPopupCompactPadY and IncomingPopupCompactGap tighten the fixed-size
// popup slightly when OS text scaling exceeds 125% so caller details and action
// buttons stay unclipped inside the 380x148 window.
const (
	IncomingPopupCompactBandPadY float32 = 2
	IncomingPopupCompactPadY     float32 = 4
	IncomingPopupCompactGap      float32 = 4
	SelectMenuMaxHeight          float32 = 260
	SelectMenuMinListHeight      float32 = 96
)

// CopiedConfirmation is how long a CopyButton shows its confirmation.
const CopiedConfirmation = 1500 * time.Millisecond

// MoveNoticeDuration is how long the window's short notice about a move it did not make stays ("finish or decline the call first").
const MoveNoticeDuration = 5 * time.Second
