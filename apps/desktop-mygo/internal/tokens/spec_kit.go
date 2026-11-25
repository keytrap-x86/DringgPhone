package tokens

// Values the kit components need that the source app kept in files of its own
// screens (settings_panels.go, library_region.go, viewer_menu.go). They are
// copied here with their original names and values so that kit stays identical
// to the source; the screens themselves are not part of this module.

// AdvancedSummary is the summary of a details block: 12, muted.
var AdvancedSummary = TextStyle{Size: 12, LineHeight: 1.5, Weight: WeightRegular}

// Disclosure marker of a <details> summary: a 10 DIP triangle, 4 from its label.
const (
	DisclosureMarker float32 = 10
	DisclosureGap    float32 = 4
)

// LibraryNarrowWidth is the container width under which tabs use their narrow
// layout (kit/tabs.go).
const LibraryNarrowWidth float32 = 460

// MenuMinScrollHeight is the least height a scrolling menu keeps, however
// little room the trigger leaves under it.
const MenuMinScrollHeight float32 = 120

// MenuTrailingCheckSize is the check mark at the end of an entry that keeps
// its icon first: `size-4`.
const MenuTrailingCheckSize float32 = 16

// DiagnosticErrorMaxHeight caps the scrolling diagnostic block of an error notice
// (.diagnostic-error max-height; used by the kit tests of the notice).
const DiagnosticErrorMaxHeight float32 = 150
