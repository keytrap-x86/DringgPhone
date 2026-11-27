package tokens

// Text styles (ui-spec 1.3). LineHeight is a multiplier of Size, as MyGo's
// Element.LineHeight takes it. Spacing is in em (CSS letter-spacing) or px
// when SpacingPx is true; Style.LetterSpacingDIP converts it.
//
// Families: Sans is "Geist" (FontSans), Mono is "Geist Mono" (FontMono). The
// spec marks every ID, address, code, log and version number as mono.

// Weight names the spec's weights (1.3). MyGo snaps 450 to 500 and 550/650 to
// 600 on macOS: see docs/spike-ui.md.
const (
	WeightRegular    = 400
	WeightBook       = 450
	WeightMedium     = 500
	WeightSemibold5  = 550
	WeightSemibold6  = 600
	WeightSemibold65 = 650
	WeightBold       = 700
)

// FontSans and FontMono are the family lists handed to Element.Font, the
// stacks of theme.css as written (FontSansStack, FontMonoStack). MyGo takes
// the first family that exists and falls through unknown names, generic CSS
// names included (verified: docs/spike-ui.md).
const (
	FontSans = "Geist, Segoe UI, system-ui, sans-serif"
	FontMono = "Geist Mono, Consolas, monospace"
)

// TextStyle is one row of the typography table.
type TextStyle struct {
	Size       float32
	LineHeight float32 // multiplier; 0 keeps MyGo's default
	Weight     int
	Mono       bool
	Spacing    float32 // letter-spacing
	SpacingPx  bool    // Spacing is in px, otherwise in em
	Tabular    bool    // font-variant-numeric: tabular-nums
}

// LetterSpacingDIP returns the letter spacing in DIPs.
func (s TextStyle) LetterSpacingDIP() float32 {
	if s.SpacingPx {
		return s.Spacing
	}
	return s.Spacing * s.Size
}

// Family returns the font family list of the style.
func (s TextStyle) Family() string {
	if s.Mono {
		return FontMono
	}
	return FontSans
}

func px(size, line float32) float32 { return line / size }

// Named styles. Source lines are in ui-spec 1.3.
var (
	// Body: .support-theme 14px / 1.5 (support.css:3-5).
	Body = TextStyle{Size: 14, LineHeight: 1.5, Weight: WeightRegular}

	TitlebarVersion = TextStyle{Size: 10, LineHeight: 1.5, Weight: WeightRegular, Mono: true}
	TitlebarButton  = TextStyle{Size: 12, LineHeight: 1, Weight: WeightRegular}

	PageTitle = TextStyle{Size: 18, LineHeight: 1.3, Weight: WeightSemibold5, Spacing: -0.025}
	// ListRowName and ListRowMeta are the name (14 / 500) and the mono metadata
	// line (11) of a ListRow.
	ListRowName     = TextStyle{Size: 14, Weight: WeightMedium}
	ListRowMeta     = TextStyle{Size: 11, Weight: WeightRegular, Mono: true}
	CodeInput       = TextStyle{Size: 17, Weight: WeightMedium, Mono: true}
	CodePlaceholder = TextStyle{Size: 13, Weight: WeightRegular, Mono: true}

	DialogTitle       = TextStyle{Size: 21, Weight: WeightSemibold65, Spacing: -0.4, SpacingPx: true}
	DialogTitleLarge  = TextStyle{Size: 24, Weight: WeightSemibold5}
	DialogDescription = TextStyle{Size: 12, LineHeight: 1.6, Weight: WeightRegular}
	SettingsTab       = TextStyle{Size: 13, LineHeight: 1.3, Weight: WeightMedium}

	FieldLabel   = TextStyle{Size: 13, LineHeight: 1.5, Weight: WeightMedium}
	FieldHelp    = TextStyle{Size: 12, LineHeight: 1.7, Weight: WeightRegular}
	FieldError   = TextStyle{Size: 12, LineHeight: 1.5, Weight: WeightRegular}
	InlineNotice = TextStyle{Size: 12, LineHeight: 1.7, Weight: WeightRegular}
	TextAction   = TextStyle{Size: 12, LineHeight: 1.5, Weight: WeightMedium}

	ErrorNoticeTitle   = TextStyle{Size: 13, Weight: WeightSemibold6}
	ErrorNoticeBody    = TextStyle{Size: 13, Weight: WeightRegular}
	AnnouncementStrong = TextStyle{Size: 13, LineHeight: 1.5, Weight: WeightSemibold5}

	// Component text of the shadcn set (4.1).
	ButtonText      = TextStyle{Size: 14, LineHeight: px(14, 20), Weight: WeightMedium}
	ButtonSmallText = TextStyle{Size: 12, LineHeight: 1, Weight: WeightMedium}
	InputText       = TextStyle{Size: 14, LineHeight: px(14, 20), Weight: WeightRegular}
	BadgeText       = TextStyle{Size: 12, LineHeight: px(12, 16), Weight: WeightMedium}
	AlertText       = TextStyle{Size: 14, LineHeight: px(14, 20), Weight: WeightRegular}
	AlertTitle      = TextStyle{Size: 14, LineHeight: px(14, 20), Weight: WeightMedium, Spacing: -0.025}
	CardTitle       = TextStyle{Size: 14, Weight: WeightSemibold6}
	CardDescription = TextStyle{Size: 14, Weight: WeightRegular}

	// Small mono text.
	LogText = TextStyle{Size: 11, LineHeight: 1.6, Weight: WeightRegular, Mono: true}

	// Menu text (ui-spec 4.2).
	MenuItemText = TextStyle{Size: 13, Weight: WeightRegular}
	MenuHeading  = TextStyle{Size: 12, Weight: WeightSemibold6}
	MenuHelp     = TextStyle{Size: 11, Weight: WeightRegular}
	MenuShortcut = TextStyle{Size: 12, Weight: WeightRegular, Mono: true}
)

// Per-use icon stroke widths (ui-spec 6): Lucide draws 2 by default.
const (
	StrokeDefault float32 = 2
	StrokeSection float32 = 1.65 // .section-icon svg (app.css:58)
	StrokeEmpty   float32 = 1.25 // .empty-monitor svg (app.css:84)
	StrokeSymbol  float32 = 2.5  // macOS traffic-light symbols
)
