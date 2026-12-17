package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// SelectOption is one choice of a Select. Value is what the caller stores;
// Label is the visible text, already translated.
type SelectOption struct {
	// Probe is an optional development automation name for this actual option.
	Probe        string
	Value, Label string
	Disabled     bool
	// Suffix is a short status that follows the label and is never truncated ("(non connecté)", "(par défaut)"): when the
	// label is too long for the trigger it is the label that is cut, not the suffix. It is part of the accessible value
	// and of the option's accessible name ("AirPods Pro de Jean-Baptiste (non connecté)").
	Suffix string
	// Group, when it changes from the previous option, starts a group and
	// shows as its heading (12px/16px, muted, padding 6/8).
	Group string
}

// SelectProps describes the app's list-choice control (ChoiceSelect, ui-spec
// 4.1): a trigger showing the choice and a chevron, and a list of options.
type SelectProps struct {
	// Value is the chosen option's Value, owned by the caller.
	Value   *string
	Options []SelectOption
	// Placeholder shows (muted) while Value matches no option.
	Placeholder string
	// AccessLabel names the control for screen readers.
	AccessLabel string
	// Small is the 32 high trigger (padding-block 6).
	Small    bool
	Invalid  bool
	Disabled bool
	// Height fixes the trigger height (the address select is 34, the
	// log one 32 and the form one 40); 0 keeps the minimum of 36 or 32.
	Height float32
	// MaxWidth caps the trigger (the log level select is 150 wide at most).
	MaxWidth float32
	// Text overrides the 14/20 text of the trigger (the options keep it).
	Text *tokens.TextStyle
	// Foreground overrides the trigger's text color (the local address
	// select uses the secondary color).
	Foreground *ui.Color
	// Background overrides the resting fill of the trigger (the settings fields
	// use the raised surface); hover still fills with --ui-hover.
	Background *ui.Color
	// Wrap lets the chosen value take up to two lines in the trigger (with its Suffix under it) and the long rows of the list
	// wrap to two lines instead of widening the list: the trigger grows in height (Height becomes a minimum). The default is one
	// line, cut with an ellipsis; a Suffix is kept whole either way.
	Wrap bool
	// Scrolls, when set, gives the list the scroll buttons of the original
	// (select-scroll-up/down-button: 24 high, 4 padding, 16 chevron, raised
	// surface, muted ink): they show while the list overflows its room in that
	// direction and scroll it while the pointer rests on them. The window keeps
	// one SelectScrolls for all its selects; nil leaves the list to the wheel,
	// the keys and the scroll bar.
	Scrolls *SelectScrolls
	// Open, when set, is the flag of the open list, owned by the caller (ui.SelectBaseOpen): the select sets it as it opens and
	// closes, and the caller may close it from outside (a screen that must never keep a popup over something more urgent sets it
	// false before it builds the select, so the list never shows and never takes a press meant for what is under it). nil keeps
	// the flag inside the toolkit, as before.
	Open *bool
	Key  any
}

// SelectScrolls keeps the scroll position of the open list of each select of
// a window, by the select's Key (or access label). The zero value is ready.
// Owned by the window that builds the selects; used on the UI thread only.
type SelectScrolls struct{ states map[any]*ui.ScrollState }

func (s *SelectScrolls) state(key any) *ui.ScrollState {
	if s == nil {
		return nil
	}
	if s.states == nil {
		s.states = map[any]*ui.ScrollState{}
	}
	if s.states[key] == nil {
		s.states[key] = &ui.ScrollState{}
	}
	return s.states[key]
}

// selectScrollStep is how far a scroll button moves the list each frame it is
// hovered, in DIPs.
const selectScrollStep = 6

// SelectLook is what the trigger draws.
type SelectLook struct {
	Background, Foreground, Border ui.Color
	Outline                        bool // 2 DIP accent outline at offset 2 (keyboard focus)
}

// SelectTriggerLook returns what the closed select draws: surface fill, strong
// border, hover fill --ui-hover, the danger border when invalid, and the
// accent outline while the keyboard focus is on it.
func SelectTriggerLook(env theme.Env, s State, invalid bool) SelectLook {
	p := env.P
	l := SelectLook{Background: p.Surface, Foreground: p.Text, Border: p.BorderStrong}
	if s.Hovered && !s.Disabled {
		l.Background = p.Hover
	}
	if invalid {
		l.Border = p.Danger
	}
	l.Outline = s.Focus && !s.Disabled
	return l
}

// SelectItemHeight is the height of an option row: 6 + 20 + 6.
const SelectItemHeight = 2*tokens.SelectItemPadY + 20

// Select draws the drop-down and returns its trigger; read Changed() on it:
//
//	if kit.Select(c, kit.SelectProps{Value: &w.codec, Options: opts, AccessLabel: tr("Codec")}).Changed() { ... }
//
// A click, Enter, Space, Up or Down on the focused trigger opens the list;
// the arrows, Home and End move the highlight, Enter, Space or a click choose,
// Escape closes it and gives the focus back. A disabled select does none of
// it and shows at half opacity. Assistive technology sees a pop-up button
// whose value is the choice and, while open, a list of options.
func Select(c *ui.Context, p SelectProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	var sel ui.SelectParts[string]
	if p.Open != nil {
		sel = ui.SelectBaseOpen(cc, p.Value, p.Open)
	} else {
		sel = ui.SelectBase(cc, p.Value)
	}
	t := sel.Trigger
	st := stateOf(t, p.Disabled)
	look := SelectTriggerLook(env, st, p.Invalid)
	if p.Background != nil && !(st.Hovered && !st.Disabled) {
		look.Background = *p.Background
	}

	chosen, label, suffix, ok := "", p.Placeholder, "", false
	if p.Value != nil {
		chosen = *p.Value
	}
	for _, o := range p.Options {
		if o.Value == chosen {
			label, suffix, ok = o.Label, o.Suffix, true
			break
		}
	}
	text := tokens.SelectText
	if p.Text != nil {
		text = *p.Text
	}
	fg := look.Foreground
	if p.Foreground != nil {
		fg = *p.Foreground
	}
	if !ok {
		fg = env.P.TextMuted
	}

	padY, minH := tokens.SelectPadY, tokens.SelectMinHeight
	if p.Small {
		padY, minH = tokens.SelectPadYSmall, tokens.SelectMinHeightSmall
	}
	t = t.Label(p.AccessLabel).Value(joinSuffix(label, suffix)).Row().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(tokens.SelectGap).
		WidthPercent(100).MinWidth(0).Shrink(1).Radius(tokens.Radius).FocusRing(false).Disabled(p.Disabled).
		Invalid(p.Invalid)
	if p.Height > 0 && (p.Wrap || textScale(c) > 1) {
		t = t.MinHeight(p.Height).Padding(padY, tokens.SelectPadX)
	} else if p.Height > 0 {
		t = t.Height(p.Height).Padding(0, tokens.SelectPadX)
	} else {
		t = t.MinHeight(minH).Padding(padY, tokens.SelectPadX)
	}
	if p.MaxWidth > 0 {
		t = t.MaxWidth(p.MaxWidth)
	}
	if p.Disabled {
		t = t.Cursor(ui.CursorNotAllowed)
	} else {
		t = t.Cursor(ui.CursorPointer)
	}
	t = t.Background(fade(t, env, "bg", look.Background)).
		Border(tokens.BorderWidth, fade(t, env, "border", look.Border))
	if look.Outline {
		t = supportOutline(t, env, tokens.OutlineOffsetSelect)
	}
	t.Children(func() {
		selectValue(c, env, label, suffix, text, fg, p.Wrap, !ok)
		ui.Icon(c, IconChevronDown).FontSize(tokens.SelectChevron).Opacity(tokens.SelectChevronOpacity).Shrink(0)
	})

	tr := t.Bounds()
	width := tr.W
	winW, winH := c.Size()
	sel.Popup(func(panel ui.Element) {
		minW := tokens.SelectMenuMinWidth
		if width > minW {
			minW = width
		}
		if winW > 2*tokens.PopoverEdgeGap {
			minW = min(minW, winW-2*tokens.PopoverEdgeGap)
		}
		panel = panel.Margin(tokens.SelectMenuOffset, 0, 0, 0).Padding(tokens.SelectMenuPadding).
			AttachEdgeMargin(tokens.PopoverEdgeGap).Radius(tokens.Radius).MinWidth(minW)
		if p.Wrap {
			panel = panel.MaxWidth(minW) // a long row wraps at the width of the trigger instead of widening the list
		} else if winW > 2*tokens.PopoverEdgeGap {
			panel = panel.MaxWidth(winW - 2*tokens.PopoverEdgeGap)
		}
		panel = panel.
			Background(env.P.SurfaceRaised).Border(tokens.BorderWidth, env.P.Border)
		panel.Shadow(tokens.ShadowSelect.X, tokens.ShadowSelect.Y, tokens.ShadowSelect.Blur, tokens.ShadowSelect.Spread, tokens.ShadowSelect.Resolve(env.P))
		maxListH := tokens.SelectMenuMaxHeight
		if winH > 0 {
			chrome := 2*tokens.SelectMenuPadding + 2*tokens.BorderWidth + tokens.SelectMenuOffset + tokens.PopoverEdgeGap
			room := winH - chrome - tokens.PopoverEdgeGap
			if tr.H > 0 {
				below := winH - (tr.Y + tr.H) - chrome
				above := tr.Y - chrome
				room = max(below, above)
			}
			if room > 0 {
				maxListH = min(maxListH, max(tokens.SelectMenuMinListHeight, room))
			}
		}
		st := p.Scrolls.state(scrollKey(p))
		selectScrollButton(c, env, st, true)
		list := ui.Scroll(c).MaxHeight(maxListH).Shrink(1)
		if st != nil {
			list = list.TrackScroll(st)
		}
		list.Children(func() {
			group := ""
			for _, o := range p.Options {
				if o.Group != "" && o.Group != group {
					Text(c, o.Group, tokens.SelectHeading).TextColor(env.P.TextMuted).
						Padding(tokens.SelectHeadingPadY, tokens.SelectHeadingPadX)
				}
				group = o.Group
				selectItem(c, env, sel, o, o.Value == chosen && ok, p.Wrap)
			}
		})
		selectScrollButton(c, env, st, false)
	})
	return sel.Trigger
}

func scrollKey(p SelectProps) any {
	if p.Key != nil {
		return p.Key
	}
	return p.AccessLabel
}

// SelectScrollButtonHeight is a scroll button: 4 padding above and below its
// 16 DIP chevron (select-scroll-up-button.svelte:22-31).
const SelectScrollButtonHeight = 4 + 16 + 4

// selectScrollVisible says which scroll buttons the list shows: the up one once
// it is scrolled from its start, the down one while it has more below.
func selectScrollVisible(st *ui.ScrollState) (up, down bool) {
	if st == nil {
		return false, false
	}
	return st.Y > 0.5, st.Y < st.MaxY-0.5
}

// selectScrollButton draws the up or down scroll button when the list needs it
// and, while the pointer rests on it, scrolls the list a step per frame.
func selectScrollButton(c *ui.Context, env theme.Env, st *ui.ScrollState, up bool) {
	showUp, showDown := selectScrollVisible(st)
	if (up && !showUp) || (!up && !showDown) {
		return
	}
	key, icon := "scroll-down", IconChevronDown
	if up {
		key, icon = "scroll-up", IconChevronUp
	}
	b := ui.Box(c.Key(key)).Height(SelectScrollButtonHeight).Shrink(0).Background(env.P.SurfaceRaised).TextColor(env.P.TextMuted).
		AlignItems(ui.Center).Justify(ui.Center).Padding(4, 0).Cursor(ui.CursorDefault)
	b.Children(func() { ui.Icon(c, icon).FontSize(tokens.SelectChevron).Shrink(0) })
	if b.Hovered() {
		if up {
			st.Y -= selectScrollStep
		} else {
			st.Y += selectScrollStep
		}
		c.AnimationFrame()
	}
}

// joinSuffix is the text of a label and its suffix, as assistive technology reads it.
func joinSuffix(label, suffix string) string {
	if suffix == "" {
		return label
	}
	return label + " " + suffix
}

// selectValue draws the value of the trigger: the label, cut with an ellipsis when it does not fit, and the suffix beside
// it that never is. With wrap the label takes up to two lines and the suffix goes under it.
func selectValue(c *ui.Context, env theme.Env, label, suffix string, style tokens.TextStyle, fg ui.Color, wrap, placeholder bool) {
	if suffix == "" && !wrap {
		Text(c, label, style).TextColor(fg).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		return
	}
	if wrap {
		ui.Column(c.Key("value")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			Text(c, label, style).TextColor(fg).MaxLines(tokens.SelectWrapLines).MinWidth(0)
			if suffix != "" {
				Text(c, suffix, style).TextColor(selectSuffixColor(env, fg, placeholder)).SingleLine().Shrink(0)
			}
		})
		return
	}
	ui.Row(c.Key("value")).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center).Gap(tokens.SelectSuffixGap).Children(func() {
		Text(c, label, style).TextColor(fg).SingleLine().Shrink(1).MinWidth(0)
		Text(c, suffix, style).TextColor(selectSuffixColor(env, fg, placeholder)).SingleLine().Shrink(0)
	})
}

// selectSuffixColor is the suffix colour: the secondary text colour (4.5:1 on every surface), or the label's own colour when that
// is a muted placeholder.
func selectSuffixColor(env theme.Env, fg ui.Color, placeholder bool) ui.Color {
	if placeholder {
		return fg
	}
	return env.P.TextSecondary
}

func selectItem(c *ui.Context, env theme.Env, sel ui.SelectParts[string], o SelectOption, chosen, wrap bool) {
	item := sel.Item(o.Value).Label(joinSuffix(o.Label, o.Suffix)).Disabled(o.Disabled).Row().AlignItems(ui.Center).Gap(tokens.SelectItemGap).
		Padding(tokens.SelectItemPadY, tokens.SelectItemPadEnd, tokens.SelectItemPadY, tokens.SelectItemPadStart).
		Radius(tokens.Radius).Cursor(ui.CursorPointer)
	item = Probe(c, o.Probe, item)
	bg := ui.Transparent
	if item.Highlighted() && !o.Disabled {
		bg = env.P.Hover
	}
	item = item.Background(fade(item, env, "bg", bg))
	item.Children(func() {
		switch {
		case wrap:
			ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				Text(c, o.Label, tokens.SelectText).TextColor(env.P.Text).MaxLines(tokens.SelectWrapLines).MinWidth(0)
				if o.Suffix != "" {
					Text(c, o.Suffix, tokens.SelectText).TextColor(env.P.TextSecondary).SingleLine().Shrink(0)
				}
			})
		case o.Suffix != "":
			Text(c, o.Label, tokens.SelectText).TextColor(env.P.Text).SingleLine().Shrink(0)
			Text(c, o.Suffix, tokens.SelectText).TextColor(env.P.TextSecondary).SingleLine().Shrink(0)
		default:
			Text(c, o.Label, tokens.SelectText).TextColor(env.P.Text).SingleLine()
		}
		if chosen {
			ui.Row(c.Key("check")).Absolute().Right(tokens.SelectItemCheckEnd).Top(0).Bottom(0).AlignItems(ui.Center).IgnoreInput(true).Children(func() {
				ui.Icon(c, IconCheck).FontSize(tokens.SelectItemCheck).TextColor(env.P.Accent)
			})
		}
	})
}
