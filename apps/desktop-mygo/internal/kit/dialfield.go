package kit

import (
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// Suggestion is one row under the dial field: a contact or a recent
// destination (docs/ui-spec.md 4.1, 8.2). All strings are already translated
// and sanitised.
type Suggestion struct {
	// Group is the heading above the row ("Contacts", "Recent"): drawn when it
	// differs from the previous row's.
	Group string
	// Name is the primary text, Address the secondary text in Geist Mono.
	Name, Address string
	// Status is the presence glyph on the avatar (StatusNone: none); StatusLabel
	// is its translated text ("Available"), shown beside the address and in the
	// default accessible name.
	Status      PresenceStatus
	StatusLabel string
	// Hint is the trailing text ("Enter", "09:12").
	Hint string
	// Fill is what Tab puts in the field; empty uses Address.
	Fill string
	// AccessLabel names the option ("Alice Martin, 602, Available"); empty
	// joins Name, Address and StatusLabel.
	AccessLabel string
}

// fill is the text Tab puts in the field for this suggestion.
func (s Suggestion) fill() string {
	if s.Fill != "" {
		return s.Fill
	}
	return s.Address
}

// DialFieldProps describes the single dial input (docs/ui-spec.md 4.1): it takes
// a number, a SIP address or a name, and lists suggestions under it.
type DialFieldProps struct {
	// Probe is an optional development automation name for the editing element, rather than its wrapper.
	Probe string
	// Value is the field's text, owned by the caller (required).
	Value *string
	// Placeholder and AccessLabel ("Number, SIP address or name"); BackspaceLabel
	// names the backspace button ("Delete last character").
	Placeholder, AccessLabel, BackspaceLabel string
	// NumberLike says whether the text reads as a number, which draws it in
	// Geist Mono with tabular figures (anything else in Geist). nil uses
	// DefaultNumberLike; the application passes the core's own rule.
	NumberLike func(text string) bool
	// Sanitise is applied to every change of the text with the previous and the
	// new text (paste sanitising: the app passes the core's SanitiseChange); the
	// result replaces the field's text when it differs. nil keeps the text.
	Sanitise func(old, new string) string
	// Suggestions are the rows under the field (at most MaxRows including the
	// Call row; the surplus is cut). CallLabel is the first row ("Call "ali""),
	// empty for none; CallHint its trailing hint ("Enter").
	Suggestions []Suggestion
	CallLabel   string
	CallHint    string
	// ListLabel names the listbox ("Suggestions").
	ListLabel string
	// MaxRows is the largest number of rows shown, 1 to 8; zero is
	// tokens.SuggestionMaxRows (6).
	MaxRows int
	// Inline lays the suggestions out under the field in the flow (the compact
	// layout, where they replace the keypad) instead of in a popup that floats
	// over what is below it.
	Inline bool
	// Highlight is the row the arrows are on, an index into the rows (the Call
	// row is 0 when present), owned by the caller; nil keeps it inside. -1 is none.
	Highlight *int
	// Width is the room the field gets, to pick the compact text sizes below
	// 360. Zero uses the component's own width of the previous frame (the pane's, never the window's).
	Width     float32
	Disabled  bool
	Invalid   bool
	AutoFocus bool
	// Rects, when set, receives the popup's rectangle under "dialfield:<Key>"
	// while it shows and loses it when it closes (the inline list is part of the
	// flow and has none).
	Rects *OverlayRects
	Key   any
}

// DialFieldResult is what the field reports for one frame. The keyboard
// events are seen one frame after the key, as every MyGo input event is.
type DialFieldResult struct {
	// Changed: the text changed (typing, paste, backspace, Escape, Tab fill).
	Changed bool
	// Submit: Enter with no highlighted suggestion, or a press on the Call row:
	// the application places the call with the field's text.
	Submit bool
	// Accept is the index into Suggestions of the suggestion that Enter or a
	// press chose (the application calls it); -1 when none.
	Accept int
	// Filled: Tab put a suggestion's address in the field without calling.
	Filled bool
	// Cleared: the field was emptied by Escape (after the suggestions closed).
	Cleared bool
	// Closed: Escape closed the suggestions in this frame.
	Closed bool
	// Backspace: the backspace button removed the last character.
	Backspace bool
	// Open: the suggestions show. The application hides the keypad while true in
	// the compact layout.
	Open bool
	// Highlight is the highlighted row (-1 none; the Call row shows as the
	// default while it is -1), Focused the field's focus.
	Highlight int
	Focused   bool
	// FieldRect and ListRect are the committed rectangles of the field and the
	// suggestions (ListRect is zero while closed).
	FieldRect, ListRect ui.Rect
	// Input is the inner text input element, allowing callers to attach
	// accessibility relations such as ErrorMessage.
	Input ui.Element
}

// DefaultNumberLike is the rule used when none is given: non-empty text made of
// digits, spaces and the telephone characters + * # - . ( ) and nothing else.
// An address ("sip:alice@x.org") or a name is not number-like. The empty text
// is (the placeholder is then shown in the number font, which reads as a
// dialler).
func DefaultNumberLike(text string) bool {
	for _, r := range text {
		switch {
		case r >= '0' && r <= '9', r == ' ', r == '+', r == '*', r == '#', r == '-', r == '.', r == '(', r == ')', r == ' ':
		default:
			return false
		}
	}
	return true
}

// DialInputStyle picks the text style of the field: Geist Mono tabular for a
// number, Geist for anything else, one step smaller below 360 DIPs. Pure.
func DialInputStyle(numberLike, compact bool) tokens.TextStyle {
	switch {
	case numberLike && compact:
		return tokens.DialInputCompact
	case numberLike:
		return tokens.DialInput
	case compact:
		return tokens.DialInputSansCompact
	}
	return tokens.DialInputSans
}

// dialState is the field's plain state. The key handler (OnTextKey) runs between
// frames and touches only this struct and its key; the build copies what it
// needs into it and reads the events out of it.
type dialState struct {
	last      string
	hl        int // explicit highlight, -1 none
	dismissed bool
	hover     int // row last highlighted by the pointer
	// ext is the caller's highlight, written through by the key handler
	ext *int
	// snapshot for the key handler: text is the field's text the rows were built
	// for; a key that finds another text acts on the typed text, never on the
	// rows of the old list
	text    string
	rows    []Suggestion
	callRow bool
	open    bool
	// events set by the key handler
	submit, filled, cleared, closed bool
	accept                          int
}

const noAccept = -1

// key is the key handler of the input (OnTextKey).
func (st *dialState) key(k ui.TextKey) bool {
	if k.Mods != 0 {
		return false
	}
	off := 0
	if st.callRow {
		off = 1
	}
	// The text changed since the list was built (typed ahead of the next frame):
	// the rows are stale, so the typed text counts, not a row of the old list.
	stale := k.Text() != st.text
	total := len(st.rows) + off
	if stale {
		total = 0
	}
	switch k.Key {
	case ui.KeyDown, ui.KeyUp:
		if total == 0 {
			return false
		}
		if !st.open {
			st.dismissed = false // a closed list opens again at the first press
			return true
		}
		cur := st.hl
		if cur < 0 && st.callRow {
			cur = 0
		}
		switch {
		case k.Key == ui.KeyDown && cur < 0:
			cur = 0
		case k.Key == ui.KeyDown:
			cur = (cur + 1) % total
		case cur < 0:
			cur = total - 1
		default:
			cur = (cur - 1 + total) % total
		}
		st.hl = cur
		if st.ext != nil {
			*st.ext = cur
		}
		return true
	case ui.KeyEnter:
		switch {
		case !stale && st.open && st.hl >= off && st.hl-off < len(st.rows):
			st.accept = st.hl - off
		default:
			st.submit = true
		}
		return true
	case ui.KeyTab:
		if !st.open || len(st.rows) == 0 || stale {
			return false
		}
		i := 0
		if st.hl >= off {
			i = st.hl - off
		}
		if i >= len(st.rows) {
			i = 0
		}
		fill := st.rows[i].fill()
		if fill == k.Text() {
			// Nothing to fill: Tab leaves the field (the list is not a keyboard trap).
			return false
		}
		k.SetText(fill)
		st.filled = true
		return true
	case ui.KeyEscape:
		switch {
		case st.open:
			st.dismissed, st.closed = true, true
			return true
		case k.Text() != "":
			k.SetText("")
			st.cleared = true
			return true
		}
	}
	return false
}

// DialField draws the dial input and its suggestions. Keyboard: Up and Down move
// the highlight (wrapping) while the field keeps the focus; Enter calls the
// highlighted suggestion, else the typed text; Tab puts the highlighted (else
// the first) suggestion's address in the field without calling; Escape closes
// the suggestions, then clears the field. The pointer highlights the row under
// it when it moves onto a row (not every frame, so it never overrides the
// arrows), and a press on a row chooses it without taking the focus from the
// field. The input stays in the same place of the tree whatever its content,
// popup or inline layout and font, so typing never loses the focus.
func DialField(c *ui.Context, p DialFieldProps) DialFieldResult {
	res := DialFieldResult{Accept: noAccept, Highlight: -1}
	if p.Value == nil {
		return res
	}
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	env := theme.Of(cc)
	root := ui.Column(cc).AlignSelf(ui.Stretch).MinWidth(0).Shrink(0)
	w := paneWidth(cc, root, p.Width)
	if p.Rects != nil {
		// The popup's rectangle goes with the field: when the field stops being
		// built (a screen change) its stale rectangle must not keep a hole in the
		// native surface.
		rects, key := p.Rects, rectID("dialfield", "", p.Key)
		root = root.OnUnmount(func() { rects.Remove(key) })
	}
	root.Children(func() {
		dialFieldBody(c, env, &p, w, &res)
	})
	return res
}

func dialFieldBody(c *ui.Context, env theme.Env, p *DialFieldProps, w float32, res *DialFieldResult) {
	maxRows := p.MaxRows
	if maxRows <= 0 {
		maxRows = tokens.SuggestionMaxRows
	}
	maxRows = min(maxRows, tokens.SuggestionMaxRowsLimit)

	boxH := tokens.DialFieldHeight
	padX := tokens.DialFieldPadX
	if env.Compact {
		boxH = tokens.CompactDialFieldHeight
		padX = tokens.CompactDialFieldPadX
	}
	numberLike := p.NumberLike
	if numberLike == nil {
		numberLike = DefaultNumberLike
	}
	style := DialInputStyle(numberLike(*p.Value), w < tokens.DialCompactWidth)
	if sc := textScale(c); sc > 1 {
		need := float32(int(style.Size*sc*1.25 + 14))
		if need > boxH {
			boxH = need
		}
	}
	box := ui.Box(c.Key("field")).AlignSelf(ui.Stretch).MinWidth(0).Height(boxH)
	var field ui.Element
	backspace := false
	box.Children(func() {
		// The input first and always at the same place of the box.
		field = Input(c, InputProps{Key: "input", Value: p.Value, Placeholder: p.Placeholder, AccessLabel: p.AccessLabel, Height: boxH,
			Text: &style, Disabled: p.Disabled, Invalid: p.Invalid, AutoFocus: p.AutoFocus, NoSuggestions: true})
		field = Probe(c, p.Probe, field)
		field = field.Padding(0, padX+tokens.DialFieldButton, 0, padX)
		if env.HighContrast && field.Focused() {
			hcInputOutline(c, env) // see SearchField
		}
		if *p.Value == "" && p.Placeholder != "" {
			// The placeholder is drawn by hand at its own size: the field's text is 24 to
			// 28 DIPs, which "Number, SIP address or name" does not fit at 360; the
			// element's own placeholder stays, transparent, for assistive technology.
			field = field.PlaceholderColor(ui.Transparent)
			ui.Row(c.Key("ph")).Absolute().Left(padX).Right(padX + tokens.DialFieldButton).Top(0).Bottom(0).AlignItems(ui.Center).
				IgnoreInput(true).AccessHidden(true).Children(func() {
				Text(c, p.Placeholder, tokens.DialPlaceholder).SingleLine().TextColor(env.P.TextMuted)
			})
		}
		// The backspace button, in the field's end; it takes no space while the field is empty.
		ui.Row(c.Key("bs")).Absolute().Right(tokens.DialFieldButtonInset).Top((boxH - tokens.DialFieldButton) / 2).Children(func() {
			if *p.Value == "" || p.Disabled {
				return
			}
			b := Button(c, ButtonProps{Key: "backspace", AccessLabel: p.BackspaceLabel, Icon: IconDelete, Variant: VariantGhost, Size: SizeIconLg, IconSize: tokens.DialBackspaceIcon, StrongFocus: true})
			Tooltip(c, b, TooltipProps{Text: p.BackspaceLabel})
			backspace = b.Clicked()
		})
	})
	res.FieldRect = box.Bounds()
	st := ui.Local(field, "dial", func() dialState { return dialState{last: *p.Value, hl: -1, hover: -1, accept: noAccept} })

	// The caller's highlight first, so that the reset of a text change below wins
	// over it (and is written back at the end).
	if p.Highlight != nil {
		st.hl = *p.Highlight
	}
	// Text changes since the last frame: sanitise, reset the highlight.
	if *p.Value != st.last {
		if p.Sanitise != nil {
			if fixed := p.Sanitise(st.last, *p.Value); fixed != *p.Value {
				caret := caretAfterInsertion(st.last, *p.Value, fixed)
				*p.Value = fixed
				// The input put its caret after the text as pasted; the sanitised text
				// is shorter or different, so the caret goes right after the insertion.
				field = field.SetTextSelection(caret, caret)
			}
		}
		if !field.Focused() {
			// The text changed while the field had no focus: the application set it (the
			// keypad appended a digit). The input's caret stayed where it was, so it goes
			// to the end, where the Backspace button then deletes.
			n := utf8.RuneCountInString(*p.Value)
			field = field.SetTextSelection(n, n)
		}
		st.last = *p.Value
		st.hl, st.dismissed, st.hover = -1, false, -1
		res.Changed = true
	}
	// Events of the key handler, read out.
	res.Filled, res.Cleared, res.Closed = st.filled, st.cleared, st.closed
	res.Submit, res.Accept = st.submit, st.accept
	if st.filled || st.cleared {
		res.Changed = true
	}
	st.filled, st.cleared, st.closed, st.submit, st.accept = false, false, false, false, noAccept

	// What to show.
	callRow := p.CallLabel != "" && *p.Value != ""
	n := len(p.Suggestions)
	avail := maxRows
	off := 0
	if callRow {
		off, avail = 1, maxRows-1
	}
	n = min(n, max(avail, 0))
	rows := p.Suggestions[:n]
	focused := field.Focused()
	open := focused && !st.dismissed && !p.Disabled && (n > 0 || callRow)
	res.Focused, res.Open = focused, open
	st.rows, st.callRow, st.open, st.ext, st.text = rows, callRow, open, p.Highlight, *p.Value
	if st.hl >= n+off {
		st.hl = -1
	}

	if backspace {
		text, caret := deleteBeforeCaret(*p.Value, field)
		*p.Value = text
		st.last = text // not a typed change: no Sanitise, no highlight reset
		res.Backspace, res.Changed = true, true
		field = field.Focus().SetTextSelection(caret, caret)
		st.text = text
	}
	// A popup is announced only when the field can really have one: the transfer
	// destination, with no suggestions and no call row, is a plain field.
	if p.CallLabel != "" || len(p.Suggestions) > 0 {
		field = field.Role(ui.RoleComboBox).Expanded(open).HasPopup(ui.PopupListBox).AutoComplete(ui.AutoCompleteList)
	}
	field = field.OnTextKey(st.key)
	res.Input = field

	rectKey := rectID("dialfield", "", p.Key)
	if !open {
		res.Highlight = -1
		if p.Highlight != nil {
			*p.Highlight = st.hl
		}
		p.Rects.Remove(rectKey)
		return
	}
	var list func()
	list = func() {
		suggestionList(c, env, p, st, field, rows, callRow, res)
	}
	if p.Inline {
		ui.Column(c.Key("inline")).AlignSelf(ui.Stretch).MinWidth(0).Margin(tokens.SuggestionPopupOffset, 0, 0, 0).Children(func() {
			panel := suggestionPanel(c, env, p.ListLabel, tokens.BorderWidth)
			panel.Children(list)
			res.ListRect = panel.Bounds()
		})
	} else {
		winW, winH := c.Size()
		panelW := max(res.FieldRect.W, 0)
		if winW > 2*tokens.PopoverEdgeGap {
			panelW = min(panelW, winW-2*tokens.PopoverEdgeGap)
		}
		var maxH float32
		if winH > 0 && res.FieldRect.H > 0 {
			below := winH - (res.FieldRect.Y + res.FieldRect.H) - tokens.SuggestionPopupOffset - tokens.PopoverEdgeGap
			sugRowH := tokens.SuggestionRowHeight
			if env.Compact {
				sugRowH = tokens.CompactSuggestionRowHeight
			}
			minH := sugRowH + 2*tokens.SuggestionPad + 2*tokens.BorderWidth
			maxH = max(minH, below)
		}
		ui.Overlay(c, func() {
			panel := suggestionPanel(c, env, p.ListLabel, tokens.BorderWidth)
			panel = panel.AttachTo(box, ui.AnchorBottomLeft, ui.AnchorTopLeft).Margin(tokens.SuggestionPopupOffset, 0, 0, 0).
				AttachEdgeMargin(tokens.PopoverEdgeGap).Width(panelW)
			if maxH > 0 {
				panel = panel.MaxHeight(maxH)
			}
			panel.Children(func() {
				ui.Scroll(c.Key("suggestions-scroll")).MinHeight(0).Shrink(1).Children(list)
			})
			res.ListRect = panel.Bounds()
			p.Rects.Set(rectKey, res.ListRect)
		})
	}
	if p.Highlight != nil {
		*p.Highlight = st.hl
	}
}

// suggestionPanel is the listbox panel: raised surface, border, radius, the
// select shadow.
func suggestionPanel(c *ui.Context, env theme.Env, label string, border float32) ui.Element {
	sh := tokens.ShadowSelect
	return ui.Column(c.Key("panel")).Role(ui.RoleListBox).Label(label).Padding(tokens.SuggestionPad).Radius(tokens.Radius).
		Background(env.P.SurfaceRaised).Border(border, env.P.Border).Shadow(sh.X, sh.Y, sh.Blur, sh.Spread, sh.Resolve(env.P)).TextColor(env.P.Text)
}

// suggestionList builds the rows: the Call row, then each suggestion with its
// group heading.
func suggestionList(c *ui.Context, env theme.Env, p *DialFieldProps, st *dialState, field ui.Element, rows []Suggestion, callRow bool, res *DialFieldResult) {
	off := 0
	shown := st.hl
	if callRow {
		off = 1
		if shown < 0 {
			shown = 0 // the default action: Enter calls the typed text
		}
	}
	res.Highlight = st.hl
	hoveredNow := -1
	press := func(i int) {
		switch {
		case callRow && i == 0:
			res.Submit = true
		default:
			res.Accept = i - off
		}
	}
	sugRowH, sugGap := tokens.SuggestionRowHeight, tokens.SuggestionGap
	sugPadY, sugPadX := tokens.SuggestionRowPadY, tokens.SuggestionRowPadX
	sugHeadH, sugHeadTop := tokens.SuggestionHeadingH, tokens.SuggestionHeadingTop
	if env.Compact {
		sugRowH, sugGap = tokens.CompactSuggestionRowHeight, tokens.CompactSuggestionGap
		sugPadY, sugPadX = tokens.CompactSuggestionRowPadY, tokens.CompactSuggestionRowPadX
		sugHeadH, sugHeadTop = tokens.CompactSuggestionHeadingH, tokens.CompactSuggestionHeadingTop
	}
	total := len(rows) + off
	row := func(i int, key any, leading func(bg ui.Color), name, addr, statusLabel, hint, access string) {
		e := ui.ButtonBase(c.Key(key))
		bg := ui.Transparent
		hl := i == shown
		if hl || e.Hovered() {
			bg = env.P.Hover
		}
		if e.Hovered() {
			hoveredNow = i
		}
		e = e.Role(ui.RoleOption).PositionInSet(i+1, total).Label(access).Checked(hl).AccessSelected(hl).KeepFocus().TabStop(false).FocusRing(false).AlignSelf(ui.Stretch).
			MinHeight(sugRowH).AlignItems(ui.Center).Gap(sugGap).Padding(sugPadY, sugPadX).
			Radius(tokens.Radius).Cursor(ui.CursorPointer).Background(fade(e, env, "bg", bg))
		e.Children(func() {
			if hl {
				ui.Box(c.Key("mark")).Absolute().Left(0).Top(tokens.HighlightBarInset).Bottom(tokens.HighlightBarInset).Width(tokens.NavSelectedBarWidth).Radius(tokens.Radius).
					Background(env.P.Accent).IgnoreInput(true).AccessHidden(true)
			}
			leading(bg)
			ui.Column(c.Key("t")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				Text(c, name, tokens.SuggestionName).SingleLine().TextColor(env.P.Text)
				if addr != "" || statusLabel != "" {
					ui.Row(c.Key("detail")).AlignItems(ui.Center).Gap(tokens.CallGapNormal).MinWidth(0).Children(func() {
						if addr != "" {
							Text(c, addr, tokens.SuggestionAddress).TruncateMiddle().SingleLine().Shrink(1).MinWidth(0).TextColor(env.P.TextSecondary)
						}
						if statusLabel != "" {
							Text(c, statusLabel, tokens.CallRowState).SingleLine().Shrink(0).TextColor(env.P.TextSecondary)
						}
					})
				}
			})
			if hint != "" {
				Text(c, hint, tokens.SuggestionHint).SingleLine().Shrink(0).TextColor(env.P.TextMuted)
			}
		})
		if hl {
			field.ActiveDescendant(e)
		}
		if e.Clicked() {
			press(i)
		}
	}
	if callRow {
		row(0, "call", func(ui.Color) {
			ui.Box(c.Key("callicon")).Size(tokens.AvatarMedium, tokens.AvatarMedium).Shrink(0).Radius(tokens.AvatarMedium / 2).Center().
				Background(env.P.SuccessSolid).TextColor(env.P.OnSuccess).AccessHidden(true).Children(func() {
				ui.Icon(c, IconPhone).FontSize(tokens.ActionIconSize)
			})
		}, p.CallLabel, "", "", p.CallHint, p.CallLabel)
	}
	group := ""
	for j, s := range rows {
		if s.Group != "" && s.Group != group {
			Text(c, s.Group, tokens.MenuHeading).TextColor(env.P.TextMuted).Role(ui.RoleHeading).Level(3).
				MinHeight(sugHeadH).Padding(sugHeadTop, sugPadX, 0, sugPadX)
		}
		group = s.Group
		access := s.AccessLabel
		if access == "" {
			access = s.Name
			if s.Address != "" {
				if access != "" {
					access += ", "
				}
				access += s.Address
			}
			if s.StatusLabel != "" {
				if access != "" {
					access += ", "
				}
				access += s.StatusLabel
			}
		}
		row(j+off, j, func(bg ui.Color) {
			Avatar(c, AvatarProps{Key: "av", Name: s.Name, Size: tokens.AvatarMedium, Presence: s.Status, PresenceRing: bgOver(env, bg)})
		}, s.Name, s.Address, s.StatusLabel, s.Hint, access)
	}
	// The pointer highlights the row it moves onto, once; a resting pointer
	// leaves the arrows in charge.
	if hoveredNow != st.hover {
		st.hover = hoveredNow
		if hoveredNow >= 0 {
			st.hl = hoveredNow
			if callRow && hoveredNow == 0 {
				st.hl = 0
			}
			res.Highlight = st.hl
		}
	}
}

// bgOver is the colour a row's background shows, for the halo of the presence
// glyph: the row's fill over the panel.
func bgOver(env theme.Env, bg ui.Color) ui.Color {
	return bg.Over(env.P.SurfaceRaised)
}

// caretAfterInsertion returns the caret, in runes, to put in the sanitised
// text after a change of old into typed (a typed character or a paste): right
// after the insertion. The insertion is what lies between the common prefix and
// the common suffix of old and typed; fixed is what the sanitiser made of
// typed, which keeps the unchanged tail of old, so the caret is where that tail
// starts in fixed (the end when the tail did not survive).
func caretAfterInsertion(old, typed, fixed string) int {
	o, ty, fx := []rune(old), []rune(typed), []rune(fixed)
	pre := 0
	for pre < len(o) && pre < len(ty) && o[pre] == ty[pre] {
		pre++
	}
	suf := 0
	for suf < len(o)-pre && suf < len(ty)-pre && o[len(o)-1-suf] == ty[len(ty)-1-suf] {
		suf++
	}
	if suf > len(fx) {
		suf = 0
	}
	for i := 0; i < suf; i++ { // the tail must be intact in fixed
		if fx[len(fx)-1-i] != o[len(o)-1-i] {
			return len(fx)
		}
	}
	return len(fx) - suf
}

// deleteBeforeCaret removes what the Backspace button removes: the selection
// of the input if there is one, else the grapheme cluster before the caret
// (a ZWJ emoji, a skin tone, a flag, a letter with its accents count as one).
// It returns the new text and the caret, in runes. With no usable caret
// at the start of the text it works at the end of the text (see below).
func deleteBeforeCaret(text string, field ui.Element) (string, int) {
	r := []rune(text)
	start, end := field.TextSelection()
	if start > end {
		start, end = end, start
	}
	start, end = max(0, min(start, len(r))), max(0, min(end, len(r)))
	if start == end {
		if end == 0 {
			// Nothing precedes a caret at 0, so Backspace there would do nothing: the
			// caret of an input whose text the application set (the keypad) never moved,
			// and the button then acts at the end.
			end = len(r)
		}
		start = prevGrapheme(r, end)
	}
	out := append(append(make([]rune, 0, len(r)), r[:start]...), r[end:]...)
	return string(out), start
}

// prevGrapheme returns the start, in runes, of the grapheme cluster that ends
// at i (an approximation of UAX 29 that covers marks, variation selectors, skin
// tones, ZWJ sequences, tag sequences and regional-indicator flags).
func prevGrapheme(r []rune, i int) int {
	if i <= 0 {
		return 0
	}
	i--
	for i > 0 {
		cur, prev := r[i], r[i-1]
		switch {
		case isExtend(cur):
			i--
			continue
		case prev == zwj:
			i--
			continue
		case isRegional(cur) && isRegional(prev):
			n := 0 // regional indicators in the run that ends at i, itself included
			for j := i; j >= 0 && isRegional(r[j]); j-- {
				n++
			}
			if n%2 == 0 {
				i--
			}
		}
		break
	}
	return i
}

const zwj = '\u200d'

func isRegional(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }

// isExtend reports a rune that attaches to the one before it: marks, the
// zero width joiner, variation selectors, emoji skin tone modifiers and tags.
func isExtend(r rune) bool {
	switch {
	case r == zwj, r >= 0x1F3FB && r <= 0x1F3FF, r >= 0xE0020 && r <= 0xE007F, r >= 0xFE00 && r <= 0xFE0F:
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc)
}
