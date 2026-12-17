package kit

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// CallBarProps describes the docked bar of the live call, shown when the user
// is on another destination (docs/ui-spec.md 4.4, 8.2).
type CallBarProps struct {
	// HangUpProbe names the actual guarded button for development automation.
	HangUpProbe string
	Name        string
	// AccessLabel names the bar ("Current call with Alice Martin").
	AccessLabel string
	Status      CallStatus
	// Duration is the formatted time, DurationLabel its accessible name.
	Duration, DurationLabel string
	// MuteLabel and HangUpLabel name the two icon buttons (required);
	// MuteOn is the mute state (the button is a toggle). MuteHint and
	// HangUpHint are the shortcut texts of their tooltips.
	MuteLabel, HangUpLabel string
	MuteHint, HangUpHint   string
	MuteOn                 bool
	// NoMute omits the mute control when the call has no active media (for example while held).
	NoMute bool
	// Count is the number of calls when more than one (a pill shows it); zero or
	// one shows none. CountLabel is its accessible name ("2 calls").
	Count      int
	CountLabel string
	// CallID identifies the call the bar shows (the application passes the
	// call's id). It must be comparable. The guard of the Hang up button and
	// its one-report latch are kept per CallID and start over when it changes,
	// so a bar that comes to show another call never carries an armed button
	// over to it. nil is one call.
	CallID any
	// Rearm re-arms Hang up after a hang up that failed: the application raises
	// the counter (monotonically) and the button reports once more.
	Rearm uint64

	// Latch is the screen's shared report latch (see CallLatch): set it when this control can be swapped for, or shown beside,
	// another one of the same call. Nil keeps the control's own.
	Latch *CallLatch // Width is the bar's width; below tokens.CallBarSmallWidth the avatar is 24
	// and the state text drops, keeping the duration. Zero uses the component's own width of the previous frame (the pane's, never the window's).
	Width float32
	Key   any
}

// CallBarResult is what the bar reports for one frame.
type CallBarResult struct {
	// Open: the bar (anywhere but its two buttons) was pressed, so the app goes
	// to the Calls destination.
	Open bool
	// Mute and HangUp: the buttons were pressed.
	Mute, HangUp bool
	// Guarded: a key press on Hang up was dropped by the guard in this frame.
	Guarded bool
	Rect    ui.Rect
}

// iconAction draws a square icon button for an action (an ActionProps with an
// Icon: its Label is the accessible name and the tooltip, Hint the shortcut text),
// that may be a toggle, with its tooltip; it reports a press. size is the side in DIPs.
func iconAction(c *ui.Context, g *callGuard, key any, a ActionProps, size float32) bool {
	env := theme.Of(c)
	e := ui.ButtonBase(c.Key(key))
	st := stateOf(e, a.Disabled)
	bg, fg, border := CallActionLook(env, st, a.On, a.OnTone)
	name := a.AccessLabel
	if name == "" {
		name = a.Label
	}
	e = e.Label(name).Size(size, size).Shrink(0).Radius(tokens.Radius).FocusRing(false).Center().Disabled(a.Disabled).
		Background(fade(e, env, "bg", bg)).TextColor(fade(e, env, "fg", fg)).Border(tokens.BorderWidth, fade(e, env, "border", border))
	if !a.Disabled {
		e = e.Cursor(ui.CursorPointer)
	}
	if a.Toggle {
		e = e.Role(ui.RoleToggleButton).Checked(a.On)
	}
	if st.Focus {
		e = supportOutline(e, env, tokens.OutlineOffsetSupport)
	}
	if s := pressScale(e, env, st.Pressed); s != 1 {
		e = e.Scale(s, s)
	}
	e.Children(func() { ui.Icon(c, a.Icon).FontSize(tokens.CallBarIcon).Shrink(0) })
	tip := a.tip()
	if tip == "" {
		tip = name
	}
	Tooltip(c, e, TooltipProps{Text: tip})
	return g.press(c, e, ControlNone, a.Disabled, nil, nil) // keys claimed, auto-repeat ignored
}

// CallControlRowProps describes the row of the live call's own controls: the
// Mute and Hold icon buttons and the Hang up button, as the call bar and the
// consultation panel show them. Mute and Hold are absent when they have neither
// Label nor Icon; Hang up is always shown.
//
// Name state ONE way (ActionProps): a toggle keeps a constant Label and sets
// Toggle and On; a label that swaps ("Hold", "Resume") sets On for the look only.
type CallControlRowProps struct {
	// HangUpProbe names the actual guarded button for development automation.
	HangUpProbe        string
	Mute, Hold, HangUp ActionProps
	// Size is the side of the buttons; zero is tokens.CallBarAction (36).
	Size float32
	// CallID and Rearm: see CallBarProps. They key the guard and the latch of
	// Hang up (Mute and Hold only ignore key auto-repeat).
	CallID any
	Rearm  uint64
	Latch  *CallLatch
	Key    any
}

// CallControlRowResult is what the row reports for one frame.
type CallControlRowResult struct {
	Mute, Hold, HangUp bool
	// Guarded: a key press on Hang up was dropped by the guard in this frame.
	Guarded bool
	Rect    ui.Rect
}

// CallControlRow draws the mute, hold and hang up icon buttons in a row (the
// consultation panel's Controls slot, the call bar's right end).
func CallControlRow(c *ui.Context, p CallControlRowProps) CallControlRowResult {
	var res CallControlRowResult
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	size := p.Size
	if size == 0 {
		size = tokens.CallBarAction
	}
	row := ui.Row(cc).AlignItems(ui.Center).Gap(tokens.CallActionGap).Shrink(0)
	g, _ := guardOfL(row, p.CallID, p.Rearm, p.Latch)
	res.Rect = row.Bounds()
	row.Children(func() {
		if p.Mute.present() && p.Mute.Icon != nil {
			res.Mute = iconAction(c, g, "mute", p.Mute, size)
		}
		if p.Hold.present() && p.Hold.Icon != nil {
			res.Hold = iconAction(c, g, "hold", p.Hold, size)
		}
		res.HangUp = hangupButton(c, g, p.HangUp.name(), p.HangUp.Hint, size, p.HangUp.Disabled, &res.Guarded, p.HangUpProbe)
	})
	return res
}

// CallBar draws the bar: avatar, name, state and duration, a count pill when
// several calls exist, the mute toggle and the hang up button. Pressing
// anywhere else reports Open. It is rebuilt every frame while the duration
// ticks.
func CallBar(c *ui.Context, p CallBarProps) CallBarResult {
	var res CallBarResult
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	env := theme.Of(cc)
	e := ui.Row(cc)
	g, _ := guardOfL(e, p.CallID, p.Rearm, p.Latch)
	w := paneWidth(cc, e, p.Width)
	small := w < tokens.CallBarSmallWidth
	tone := CallToneColors(env, p.Status.Tone)
	if p.Status.Tone == ToneNone {
		tone = CallToneColors(env, ToneLive)
	}
	// A plain row; the "open" button is its first child (Tab reaches it first) and
	// holds the avatar, the texts and the count pill; the mute and hang up buttons
	// are its siblings, since a button cannot hold other buttons.
	bg := tone.Soft
	if e.Hovered() || e.FocusWithin() {
		bg = env.P.Hover.Alpha(tokens.HoverRowAlpha).Over(bg)
	}
	name := p.AccessLabel
	if name == "" {
		name = p.Name
	}
	scaled := textScale(c) > 1
	barH, barPadX, barGap := tokens.CallBarHeight, tokens.CallBarPadX, tokens.CallBarGap
	if env.Compact {
		barH, barPadX, barGap = tokens.CompactCallBarHeight, tokens.CompactCallBarPadX, tokens.CompactCallBarGap
	}
	e = e.AlignSelf(ui.Stretch).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).
		TextColor(env.P.Text).
		Background(fade(e, env, "bg", bg)).BorderWidth(tokens.BorderWidth, 0, tokens.BorderWidth, 0).BorderColor(tone.Border)
	if scaled {
		e = e.MinHeight(barH).Padding(tokens.CallGapSmall, 0)
	} else {
		e = e.Height(barH)
	}
	res.Rect = e.Bounds()
	av := tokens.CallBarAvatar
	if small {
		av = tokens.CallBarAvatarSmall
	}
	var mute, hang bool
	var open ui.Element
	e.Children(func() {
		// The content is capped (tokens.CallBarContentMax), so that on a very wide
		// window the name is not a screen away from its buttons.
		ui.Row(c.Key("content")).Grow(1).MaxWidth(tokens.CallBarContentMax).AlignItems(ui.Center).Padding(0, barPadX, 0, 0).Gap(barGap).Children(func() {
			open = ui.ButtonBase(c.Key("open"))
			st := stateOf(open, false)
			open = open.Label(name).Description(p.DurationLabel).Grow(1).Shrink(1).MinWidth(0).AlignSelf(ui.Stretch).AlignItems(ui.Center).
				Gap(barGap).Padding(0, 0, 0, barPadX).FocusRing(false).Cursor(ui.CursorPointer)
			if st.Focus {
				open = supportOutline(open, env, tokens.OutlineOffsetInset)
			}
			open.Children(func() {
				Avatar(c, AvatarProps{Key: "av", Name: p.Name, Size: av})
				ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Gap(tokens.CallBarTextGap).Children(func() {
					Text(c, p.Name, tokens.CallRowName).SingleLine()
					ui.Row(c.Key("state")).AlignItems(ui.Center).Gap(tokens.CallGapNormal).MinWidth(0).Children(func() {
						if !small {
							statusLineN(c, env, p.Status, tokens.CallRowState, "status", 1)
						} else {
							// Below 360 the state text drops but never to colour alone: the glyph stays.
							barStateGlyph(c, env, p.Status, tone)
						}
						if p.Duration != "" {
							Text(c, p.Duration, tokens.CallTimerSmall).SingleLine().Shrink(0).TextColor(env.P.TextSecondary)
						}
					})
				})
			})
			if p.Count > 1 {
				// Beside the button, not in it: a button's content is not read separately.
				ui.Row(c.Key("count")).IgnoreInput(true).Role(ui.RoleStatus).Label(p.CountLabel).MinHeight(tokens.CallBarPillHeight).MinWidth(tokens.CallBarPillHeight).
					Padding(0, tokens.CallBarPillPadX).Shrink(0).Center().Radius(tokens.CallBarPillHeight/2).Background(env.P.AccentSoft).
					Border(tokens.BorderWidth, env.P.Accent).TextColor(env.P.Accent).Children(func() {
					Text(c, countText(p.Count), tokens.NavBadgeText).SingleLine().Shrink(0)
				})
			}
			if !p.NoMute {
				mute = iconAction(c, g, "mute", ActionProps{Label: p.MuteLabel, Hint: p.MuteHint, Icon: muteIcon(p.MuteOn), Toggle: true, On: p.MuteOn}, tokens.CallBarAction)
			}
			hang = hangupButton(c, g, p.HangUpLabel, p.HangUpHint, tokens.CallBarAction, false, &res.Guarded, p.HangUpProbe)
		})
	})
	res.Mute, res.HangUp = mute, hang
	res.Open = open.Clicked()
	return res
}

// barStateGlyph is the state of a bar too narrow for its text: the glyph of the
// state in the tone's colour (a spinner for a connecting call), named by the
// state's text for assistive technology, with the detail as its tooltip.
func barStateGlyph(c *ui.Context, env theme.Env, st CallStatus, tone ToneColors) {
	var el ui.Element
	switch {
	case st.Glyph == GlyphSpinner:
		el = ui.Row(c.Key("state-glyph")).AlignItems(ui.Center).Shrink(0).Children(func() {
			Spinner(c, tokens.StateIconSize)
		})
	case st.Icon != nil:
		el = ui.Icon(c, st.Icon).FontSize(tokens.StateIconSize).Shrink(0).TextColor(tone.Text)
	default:
		// A state with no glyph keeps its word, shortened by the layout, rather than nothing.
		el = Text(c, st.Text, tokens.CallRowState).SingleLine().Shrink(1).MinWidth(0).TextColor(tone.Text)
	}
	tip := st.Detail
	if tip == "" {
		tip = st.Text
	}
	if tip != "" {
		Tooltip(c, el, TooltipProps{Text: tip})
	}
}

// muteIcon is the microphone, crossed when muted.
func muteIcon(on bool) *ui.SVG {
	if on {
		return IconMicOff
	}
	return IconMic
}

// hangupButton is the square danger icon button with a tooltip.
func hangupButton(c *ui.Context, g *callGuard, label, hint string, size float32, disabled bool, guarded *bool, probe string) bool {
	b := Button(c, ButtonProps{Key: "hangup", AccessLabel: label, Icon: IconPhoneOff, Variant: VariantDanger, Size: SizeIconSm, IconSize: tokens.CallBarIcon, Height: size, Disabled: disabled}).Size(size, size)
	b = Probe(c, probe, b)
	tip := label
	if hint != "" {
		tip = hint
	}
	Tooltip(c, b, TooltipProps{Text: tip})
	return g.press(c, b, ControlHangUp, disabled, guarded, nil)
}

// countText formats a call count: strconv.Itoa does not allocate below 100.
func countText(n int) string {
	if n > 99 {
		return "99+"
	}
	return strconv.Itoa(n)
}
