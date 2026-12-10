package tokens

// Values the kit components need that belong to no ui-spec section of their own.

// AdvancedSummary is the summary of a details block: 12, muted.
var AdvancedSummary = TextStyle{Size: 12, LineHeight: 1.5, Weight: WeightRegular}

// Disclosure marker of a <details> summary: a 10 DIP triangle, 4 from its label.
const (
	DisclosureMarker float32 = 10
	DisclosureGap    float32 = 4
)

// MenuMinScrollHeight is the least height a scrolling menu keeps, however
// little room the trigger leaves under it.
const MenuMinScrollHeight float32 = 120

// MenuTrailingCheckSize is the check mark at the end of an entry that keeps
// its icon first: `size-4`.
const MenuTrailingCheckSize float32 = 16

// Tokens added for the screens (kit lot 2). Names are final; the screens adopt them in place of their local constants.
const (
	// ListNarrowHistory and ListNarrowContacts are the list widths under which the trailing actions of the History and
	// the Contacts header collapse to icons. They were two local constants (310 and 340); the two widths are kept apart
	// because each is the width of its own longest label (Clear history, Import and Export).
	ListNarrowHistory  float32 = 310
	ListNarrowContacts float32 = 340
	// NotesFieldMinHeight is the least height of a multi-line notes field of a form (three lines), where TextAreaMinHeight
	// (100) is the security field's.
	NotesFieldMinHeight float32 = 76
	// ScrollbarGutter is the width a list or a body reserves for its scroll bar so rows never run under it (8). It is
	// SettingsBodyGutter under the name every screen can use.
	ScrollbarGutter float32 = SettingsBodyGutter
)

// Dialog action column (Dialog.Actions): the stacked buttons under the description of a small dialog. The gap from the
// description to the first button, and between the buttons, are the same in every dialog, so a screen adds no padding of
// its own (the screens used 8 and 16 for the same thing).
const (
	DialogActionsTop float32 = 16
	DialogActionsGap float32 = 8
)

// ButtonWrapPadY is the vertical padding of a Button with Wrap: the button is at least its size's height, and grows with
// the lines of its label.
const ButtonWrapPadY float32 = 6

// RowTrailPadEnd is the space between the revealed trailing button of a list row and the right edge of the row. It keeps
// the button, with its own 2 DIP focus outline kept 3 DIPs off its box, clear of the 2 DIP outline of the selected row.
const RowTrailPadEnd float32 = 8

// Select option with a suffix (SelectOption.Suffix) and a wrapping trigger: the lines the trigger and a row may take.
const (
	SelectWrapLines         = 2
	SelectSuffixGap float32 = 4
)

// Segmented control labels that do not fit (SegmentedProps.Wrap: a label takes up to SegmentedWrapLines lines;
// SegmentedWrapPadY keeps two lines off the pill's edge).
const (
	SegmentedWrapLines         = 2
	SegmentedWrapPadY  float32 = 2
	// SegmentedPadXTight is the side padding of an option when the labels do not fit with SegmentedPadX.
	SegmentedPadXTight float32 = 4
)

// IncomingBannerHostMin is the room the banner keeps for the host of "sip:<number>@host" beside the whole number.
const IncomingBannerHostMin float32 = 40

// MinTargetSize is the minimum pointer target size in DIPs (WCAG 2.2 SC 2.5.8).
const MinTargetSize float32 = 24
