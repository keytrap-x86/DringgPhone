package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// MenuProps describes one dropdown menu: a trigger button and the popup it
// opens (ui-spec 4.2, the viewer's .viewer-size-menu).
type MenuProps struct {
	// Open is the application's flag: the menu shows while *Open is true.
	// The trigger, a press outside, Escape, Tab and a chosen item set it.
	// Nil never shows.
	Open *bool
	// Key gives a stable identity; each menu of a view needs its own.
	Key any
	// Label names the trigger button for screen readers.
	Label string
	// Disabled disables the trigger (and so the menu).
	Disabled bool
	// Trigger styles the trigger button and builds its children. The kit
	// does not draw the toolbar buttons itself: the viewer toolbar owns them.
	Trigger func(t ui.Element)
	// MinWidth defaults to tokens.MenuMinWidth (276); the options menu uses
	// tokens.MenuMinWidthOptions (288) and the codec menu MenuMinWidthCodec (210).
	MinWidth float32

	// Rects, when set, receives the popup's rectangle under RectKey while it
	// shows, for the video cut-outs (D-46). The default RectKey is
	// "menu:<Key>", so menus with distinct Keys never overwrite each other.
	Rects   *OverlayRects
	RectKey string
}

// MenuResult is what a menu reports for one frame.
type MenuResult struct {
	// Open is true while the popup is built in this frame.
	Open bool
	// Popup and Trigger are committed rectangles of the previous frame.
	Popup, Trigger ui.Rect
}

// MenuItemProps describes one entry of a menu.
type MenuItemProps struct {
	// Label is the bold first line (13 / 500 when Detail is set). Already
	// translated.
	Label string
	// Detail is the muted 12 px mono second line (a shortcut or a
	// resolution).
	Detail string
	// Icon is drawn before the label (16 DIPs) in place of the check slot.
	Icon *ui.SVG
	// Strong draws a single-line label at weight 500 (13 / 500), as an entry
	// with a Detail does; the default single line is the lighter menu item.
	Strong bool
	// Spinner turns the Icon into a spinner (still under reduced motion): a
	// choice that is being applied.
	Spinner bool
	// Disabled grays the entry to 45 %, keeps it focusable out of the keys'
	// way and reports no choice.
	Disabled bool
	// KeepOpen leaves the menu open after the choice (a toggle flipped
	// repeatedly).
	KeepOpen bool
}

// MenuBuilder adds entries to the popup being built. It is only valid inside
// the build function given to Menu.
type MenuBuilder struct {
	// ctx and parts are read through closures: the frame's context and menu
	// parts are build values that must not be kept in a struct.
	ctx   func() *ui.Context
	env   theme.Env
	parts func() ui.MenuParts
}

// Menu builds a trigger and, while *p.Open is true, its popup, anchored below
// the trigger with its right edge on the trigger's (align end, offset 7 DIPs,
// ui-spec 4.2). build adds the entries with the MenuBuilder, every frame:
//
//	r := kit.Menu(c, kit.MenuProps{Open: &w.menu, Label: tr("Écrans"), Trigger: styleTrigger}, func(m *kit.MenuBuilder) {
//		m.Heading(tr("Écrans"))
//		if m.Radio(kit.MenuItemProps{Label: tr("Écran 1"), Detail: "1920 × 1080"}, current == 0) { choose(0) }
//	})
//
// Keys come from MyGo's menu: Enter, Space or Up/Down open it from the focused
// trigger (the first item is highlighted); Up, Down, Home, End and typing
// the first letters move the highlight past disabled entries; Enter and
// Space choose; Escape and Tab close it and give the focus back to the
// trigger; a press outside closes it and goes on to what is under the pointer.
//
// The popup is at most the window width minus 20 DIPs wide, and as high as
// the room below the trigger leaves; its entries scroll when they do not fit. Motion: it scales from 0.985 and fades in 140 ms (out
// 100 ms), at once under reduced motion.
func Menu(c *ui.Context, p MenuProps, build func(m *MenuBuilder)) MenuResult {
	var res MenuResult
	if p.Open == nil {
		return res
	}
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	env := theme.Of(cc)
	w, wh := cc.Size()
	key := rectID("menu", p.RectKey, p.Key)
	parts := ui.MenuBase(cc, p.Open)
	t := parts.Trigger.Label(p.Label).Disabled(p.Disabled).FocusRing(false)
	if !p.Disabled {
		t = t.Cursor(ui.CursorPointer)
	}
	if p.Trigger != nil {
		p.Trigger(t)
	}
	res.Trigger = t.Bounds()

	minW := p.MinWidth
	if minW == 0 {
		minW = tokens.MenuMinWidth
	}
	// The popup never grows past the window: its entries scroll inside it from
	// the trigger down to 10 DIPs above the window's bottom edge. (The source's
	// menu has no maximum height but Chromium keeps its content on screen, so
	// a tall menu, the options menu at 760x520, would otherwise be cut.)
	maxH := float32(0)
	if tb := res.Trigger; tb.H > 0 {
		maxH = max(tokens.MenuMinScrollHeight, wh-(tb.Y+tb.H)-tokens.MenuOffset-tokens.MenuEdgeGap/2)
	}
	var popup ui.Element
	shown := false
	m := &MenuBuilder{ctx: func() *ui.Context { return cc }, env: env, parts: func() ui.MenuParts { return parts }}
	popup = parts.Popup(func(panel ui.Element) {
		shown = true
		sh := tokens.ShadowViewerMenu
		tr := ui.ElementTransition{Duration: tokens.MotionDuration, ExitDuration: tokens.MotionExit, Ease: tokens.Ease, Shadows: true,
			Enter: &ui.Motion{Scale: tokens.MotionDialogScale, Flip: true}, Exit: &ui.Motion{Scale: tokens.MotionDialogScale, Flip: true}}
		if env.ReduceMotion {
			tr.Duration, tr.ExitDuration = -1, -1
		}
		panel.AttachTo(t, ui.AnchorBottomRight, ui.AnchorTopRight).Margin(tokens.MenuOffset, 0, 0, 0).AttachEdgeMargin(tokens.MenuEdgeGap/2).AttachedOrigin().
			MinWidth(minW).MaxWidth(w-tokens.MenuEdgeGap).
			Padding(tokens.MenuPadding+tokens.MenuTopBorderWidth, tokens.MenuPadding, tokens.MenuPadding).
			Background(env.P.Surface).BorderWidth(0, tokens.BorderWidth, tokens.BorderWidth).BorderColor(env.P.Border).Radius(tokens.Radius).
			Shadow(sh.X, sh.Y, sh.Blur, sh.Spread, sh.Resolve(env.P)).TextColor(env.P.Text).Transition(tr)
		// border-top-color: the accent line across the top edge. The top
		// border is the padding row it is drawn over (MyGo has one border
		// color per element); the corners keep the radius clear.
		ui.Box(cc.Key("menu-top")).Absolute().Top(0).Left(tokens.Radius / 2).Right(tokens.Radius / 2).Height(tokens.MenuTopBorderWidth).
			Background(env.P.Accent).IgnoreInput(true)
		if maxH > 0 {
			panel = panel.MaxHeight(maxH)
		}
		if build != nil {
			// Always built, so the tree is the same in the first frame, before
			// the trigger is measured, and in the next ones.
			ui.Scroll(cc.Key("menu-scroll")).MinHeight(0).Shrink(1).Children(func() { build(m) })
		}
	})
	res.Open = shown
	if shown {
		res.Popup = popup.Bounds()
		p.Rects.Set(key, res.Popup)
	} else {
		p.Rects.Remove(key)
	}
	return res
}

// Heading adds a group heading: 12 / 600 muted, padding 8 / 10.
func (m *MenuBuilder) Heading(text string) {
	Text(m.ctx(), text, tokens.ViewerMenuHeading).TextColor(m.env.P.TextMuted).
		Padding(tokens.MenuHeadingPadY, tokens.MenuHeadingPadX).Role(ui.RoleHeading)
}

// Separator adds the 1 DIP rule with 5 DIP margins.
func (m *MenuBuilder) Separator() {
	ui.Box(m.ctx()).Height(tokens.BorderWidth).Margin(tokens.MenuSeparatorMargin).Background(m.env.P.Border).
		Role(ui.RoleSeparator).Shrink(0)
}

// Help adds a one-line muted 11 px help row (.viewer-menu-help); an icon may
// lead it. It is not an item: keys skip it.
func (m *MenuBuilder) Help(text string, icon *ui.SVG) {
	ui.Row(m.ctx()).AlignItems(ui.Center).Gap(tokens.MenuHelpGap).Padding(tokens.MenuHelpPadY, tokens.MenuHelpPadX).
		Role(ui.RoleStatus).Children(func() {
		if icon != nil {
			ui.Icon(m.ctx(), icon).FontSize(tokens.MenuIconSize).Shrink(0).TextColor(m.env.P.TextMuted)
		}
		Text(m.ctx(), text, tokens.ViewerMenuHelp).TextColor(m.env.P.TextMuted).SingleLine()
	})
}

// Note adds a wrapped help paragraph under an item (.viewer-action-help:
// 260 wide at most, 11 / 1.5, padding 0 10 10).
func (m *MenuBuilder) Note(text string) {
	Text(m.ctx(), text, tokens.MenuNoteText).
		TextColor(m.env.P.TextMuted).MaxWidth(tokens.MenuNoteMaxWidth).Padding(0, tokens.MenuHelpPadX, tokens.MenuHelpPadX, tokens.MenuHelpPadX)
}

// Progress adds the 5 DIP bar of the clipboard transfer (value 0 to 1),
// inset 10 DIPs with 8 below.
func (m *MenuBuilder) Progress(label string, value float32) {
	if value < 0 {
		value = 0
	}
	if value > 1 {
		value = 1
	}
	track := ui.Box(m.ctx()).Height(tokens.MenuProgressHeight).Margin(0, tokens.MenuProgressInset, tokens.MenuProgressBottom).
		Radius(tokens.MenuProgressHeight / 2).Background(m.env.P.SurfaceMuted).Clip().Role(ui.RoleProgress).Label(label)
	track.Children(func() {
		ui.Box(m.ctx()).Absolute().Top(0).Bottom(0).Left(0).Background(m.env.P.Accent).WidthPercent(value * 100)
	})
}

// Item adds an action entry and reports whether it was chosen in this frame.
func (m *MenuBuilder) Item(p MenuItemProps) bool {
	return m.entry(p, m.parts().Item(), slotNone, false)
}

// Check adds a check box entry showing a check mark while checked, and
// reports a choice; the caller flips its flag.
func (m *MenuBuilder) Check(p MenuItemProps, checked bool) bool {
	return m.entry(p, m.parts().CheckItem(checked), slotCheck, checked)
}

// Radio adds a radio entry showing a check mark while selected, and reports
// a choice; the caller stores it.
func (m *MenuBuilder) Radio(p MenuItemProps, selected bool) bool {
	return m.entry(p, m.parts().RadioItem(selected), slotCheck, selected)
}

// IconCheck adds an entry that keeps its Icon in the leading slot and shows a
// check mark at the trailing edge while selected (the choice is read from the
// check mark, as in the viewer's quality and size menus), and reports a choice.
func (m *MenuBuilder) IconCheck(p MenuItemProps, selected bool) bool {
	return m.entry(p, m.parts().RadioItem(selected), slotTrailing, selected)
}

type menuSlot uint8

const (
	slotNone     menuSlot = iota // action entry: no check column
	slotCheck                    // check or radio entry: 16 DIP check column
	slotTrailing                 // icon first, check mark at the trailing edge
)

func (m *MenuBuilder) entry(p MenuItemProps, it ui.Element, slot menuSlot, on bool) bool {
	env := m.env
	hl := it.Highlighted() && !p.Disabled
	bg, fg := ui.Transparent, env.P.Text
	if hl {
		bg, fg = env.P.AccentSoft, env.P.Accent
	}
	it = it.Disabled(p.Disabled).DimDisabled(false).Label(p.Label).
		Padding(tokens.MenuItemPadding).MinHeight(tokens.MenuItemMinHeight).Gap(tokens.MenuItemGap).
		AlignItems(ui.Center).Radius(tokens.Radius).Shrink(0).
		Background(fade(it, env, "bg", bg)).TextColor(fade(it, env, "fg", fg))
	if p.Disabled {
		it = it.Opacity(tokens.DisabledOpacityBar)
	} else {
		it = it.Cursor(ui.CursorPointer)
	}
	if p.Detail != "" {
		it = it.Description(p.Detail)
	}
	if p.KeepOpen {
		it = it.KeepOpen()
	}
	it.Children(func() {
		switch {
		case slot == slotCheck:
			ui.Row(m.ctx()).Width(tokens.MenuCheckWidth).Shrink(0).Center().Children(func() {
				if on {
					ui.Icon(m.ctx(), IconCheck).FontSize(tokens.MenuIconSize).TextColor(env.P.Accent)
				}
			})
		case p.Spinner:
			Spinner(m.ctx(), tokens.MenuCheckWidth)
		case p.Icon != nil:
			ui.Icon(m.ctx(), p.Icon).FontSize(tokens.MenuCheckWidth).Shrink(0)
		}
		col := ui.Column(m.ctx()).Shrink(1).MinWidth(0)
		if slot == slotTrailing {
			col = col.Grow(1)
		}
		col.Children(func() {
			switch {
			case p.Detail != "":
				Text(m.ctx(), p.Label, tokens.MenuItemStrong)
				Text(m.ctx(), p.Detail, tokens.ViewerShortcut).TextColor(env.P.TextMuted).
					Margin(tokens.MenuItemDetailGap, 0, 0, 0)
			case p.Strong:
				Text(m.ctx(), p.Label, tokens.MenuItemStrong)
			default:
				Text(m.ctx(), p.Label, tokens.ViewerMenuItem)
			}
		})
		if slot == slotTrailing && on {
			// The trailing <Check class="size-4" /> of the clipboard entry is 16, the
			// leading check of a radio 14.
			ui.Icon(m.ctx(), IconCheck).FontSize(tokens.MenuTrailingCheckSize).TextColor(env.P.Accent).Shrink(0)
		}
	})
	return it.Clicked() && !p.Disabled
}
