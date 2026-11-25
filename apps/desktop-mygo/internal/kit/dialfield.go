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
	// Status is the presence glyph on the avatar (StatusNone: none).
	Status PresenceStatus
	// Hint is the trailing text ("Enter", "09:12").
	Hint string
	// Fill is what Tab puts in the field; empty uses Address.
	Fill string
	// AccessLabel names the option ("Alice Martin, 602, Available"); empty
	// joins Name and Address.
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
	// 360. Zero uses the window width.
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
	// snapshot for the key handler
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
	total := len(st.rows) + off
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
		case st.open && st.hl >= off && st.hl-off < len(st.rows):
			st.accept = st.hl - off
		default:
			st.submit = true
		}
		return true
	case ui.KeyTab:
		if !st.open || len(st.rows) == 0 {
			return false
		}
		i := 0
		if st.hl >= off {
			i = st.hl - off
		}
		if i >= len(st.rows) {
			i = 0
		}
		k.SetText(st.rows[i].fill())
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
	w := p.Width
	if w == 0 {
		ww, _ := cc.Size()
		w = ww
	}
	root := ui.Column(cc).AlignSelf(ui.Stretch).MinWidth(0).Shrink(0)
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
	maxRows = min(maxRows, 8)

	box := ui.Box(c.Key("field")).AlignSelf(ui.Stretch).MinWidth(0).Height(tokens.DialFieldHeight)
	var field ui.Element
	backspace := false
	box.Children(func() {
		numberLike := p.NumberLike
		if numberLike == nil {
			numberLike = DefaultNumberLike
		}
		style := DialInputStyle(numberLike(*p.Value), w < tokens.DialCompactWidth)
		// The input first and always at the same place of the box.
		field = Input(c, InputProps{Key: "input", Value: p.Value, Placeholder: p.Placeholder, AccessLabel: p.AccessLabel, Height: tokens.DialFieldHeight,
			Text: &style, Disabled: p.Disabled, Invalid: p.Invalid, AutoFocus: p.AutoFocus, NoSuggestions: true})
		field = field.Padding(0, tokens.DialFieldPadX+tokens.DialFieldButton, 0, tokens.DialFieldPadX)
		if *p.Value == "" && p.Placeholder != "" {
			// The placeholder is drawn by hand at its own size: the field's text is 24 to
			// 28 DIPs, which "Number, SIP address or name" does not fit at 360; the
			// element's own placeholder stays, transparent, for assistive technology.
			field = field.PlaceholderColor(ui.Transparent)
			ui.Row(c.Key("ph")).Absolute().Left(tokens.DialFieldPadX).Right(tokens.DialFieldPadX + tokens.DialFieldButton).Top(0).Bottom(0).AlignItems(ui.Center).
				IgnoreInput(true).AccessHidden(true).Children(func() {
				Text(c, p.Placeholder, tokens.DialPlaceholder).SingleLine().TextColor(env.P.TextMuted)
			})
		}
		// The backspace button, in the field's end; it takes no space while the field is empty.
		ui.Row(c.Key("bs")).Absolute().Right(tokens.DialFieldButtonInset).Top((tokens.DialFieldHeight - tokens.DialFieldButton) / 2).Children(func() {
			if *p.Value == "" || p.Disabled {
				return
			}
			b := Button(c, ButtonProps{Key: "backspace", AccessLabel: p.BackspaceLabel, Icon: IconDelete, Variant: VariantGhost, Size: SizeIconLg, IconSize: 20})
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
				*p.Value = fixed
			}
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
	st.rows, st.callRow, st.open, st.ext = rows, callRow, open, p.Highlight
	if st.hl >= n+off {
		st.hl = -1
	}

	if backspace {
		*p.Value = trimLastRune(*p.Value)
		res.Backspace = true
		field.Focus()
	}
	field = field.Expanded(open).HasPopup(ui.PopupListBox).AutoComplete(ui.AutoCompleteList)
	field = field.OnTextKey(st.key)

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
		ui.Overlay(c, func() {
			panel := suggestionPanel(c, env, p.ListLabel, tokens.BorderWidth)
			panel = panel.AttachTo(box, ui.AnchorBottomLeft, ui.AnchorTopLeft).Margin(tokens.SuggestionPopupOffset, 0, 0, 0).
				Width(max(res.FieldRect.W, 0))
			panel.Children(list)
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
	row := func(i int, key any, leading func(bg ui.Color), name, addr, hint, access string) {
		e := ui.ButtonBase(c.Key(key))
		bg := ui.Transparent
		hl := i == shown
		if hl || e.Hovered() {
			bg = env.P.Hover
		}
		if e.Hovered() {
			hoveredNow = i
		}
		e = e.Role(ui.RoleOption).Label(access).Checked(hl).AccessSelected(hl).KeepFocus().TabStop(false).FocusRing(false).AlignSelf(ui.Stretch).
			MinHeight(tokens.SuggestionRowHeight).AlignItems(ui.Center).Gap(tokens.SuggestionGap).Padding(tokens.SuggestionRowPadY, tokens.SuggestionRowPadX).
			Radius(tokens.Radius).Cursor(ui.CursorPointer).Background(fade(e, env, "bg", bg))
		e.Children(func() {
			if hl {
				ui.Box(c.Key("mark")).Absolute().Left(0).Top(tokens.HighlightBarInset).Bottom(tokens.HighlightBarInset).Width(tokens.NavSelectedBarWidth).Radius(tokens.Radius).
					Background(env.P.Accent).IgnoreInput(true).AccessHidden(true)
			}
			leading(bg)
			ui.Column(c.Key("t")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				Text(c, name, tokens.SuggestionName).SingleLine().TextColor(env.P.Text)
				if addr != "" {
					Text(c, addr, tokens.SuggestionAddress).TruncateMiddle().SingleLine().TextColor(env.P.TextSecondary)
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
		}, p.CallLabel, "", p.CallHint, p.CallLabel)
	}
	group := ""
	for j, s := range rows {
		if s.Group != "" && s.Group != group {
			Text(c, s.Group, tokens.MenuHeading).TextColor(env.P.TextMuted).Role(ui.RoleHeading).
				Height(tokens.SuggestionHeadingH).Padding(tokens.SuggestionHeadingTop, tokens.SuggestionRowPadX, 0, tokens.SuggestionRowPadX)
		}
		group = s.Group
		access := s.AccessLabel
		if access == "" {
			access = s.Name
			if s.Address != "" {
				access = s.Name + ", " + s.Address
			}
		}
		row(j+off, j, func(bg ui.Color) {
			avatarWithPresence(c, env, s.Name, tokens.AvatarMedium, s.Status, bgOver(env, bg))
		}, s.Name, s.Address, s.Hint, access)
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

// trimLastRune removes the last character; a combining mark goes with the
// letter it modifies.
func trimLastRune(s string) string {
	if s == "" {
		return s
	}
	for len(s) > 0 {
		r, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
		if !unicode.In(r, unicode.Mn, unicode.Me) {
			break
		}
	}
	return s
}
