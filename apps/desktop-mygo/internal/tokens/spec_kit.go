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
