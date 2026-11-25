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
	Name string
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
	// Count is the number of calls when more than one (a pill shows it); zero or
	// one shows none. CountLabel is its accessible name ("2 calls").
	Count      int
	CountLabel string
	// Width is the bar's width; below tokens.CallBarSmallWidth the avatar is 24
	// and the state text drops, keeping the duration. Zero uses the window width.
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
	Rect         ui.Rect
}

// iconToggle draws a square icon button that may be a toggle, with a tooltip;
// it reports a press. size is the side in DIPs.
func iconToggle(c *ui.Context, key, label, hint string, icon *ui.SVG, size float32, toggle, on bool, tone CallTone) bool {
	env := theme.Of(c)
	e := ui.ButtonBase(c.Key(key))
	st := stateOf(e, false)
	bg, fg, border := CallActionLook(env, st, on && toggle, tone)
	e = e.Label(label).Size(size, size).Shrink(0).Radius(tokens.Radius).FocusRing(false).Center().Cursor(ui.CursorPointer).
		Background(fade(e, env, "bg", bg)).TextColor(fade(e, env, "fg", fg)).Border(tokens.BorderWidth, fade(e, env, "border", border))
	if toggle {
		e = e.Role(ui.RoleToggleButton).Checked(on)
	}
	e = focusRing(e, st.Focus, ringColor(env))
	if s := pressScale(e, env, st.Pressed); s != 1 {
		e = e.Scale(s, s)
	}
	e.Children(func() { ui.Icon(c, icon).FontSize(tokens.CallBarIcon).Shrink(0) })
	tip := label
	if hint != "" {
		tip = hint
	}
	Tooltip(c, e, TooltipProps{Text: tip})
	return e.Clicked()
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
	w := p.Width
	if w == 0 {
		ww, _ := cc.Size()
		w = ww
	}
	small := w < tokens.CallBarSmallWidth
	tone := CallToneColors(env, p.Status.Tone)
	if p.Status.Tone == ToneNone {
		tone = CallToneColors(env, ToneLive)
	}
	// A plain row; the "open" button is its first child (Tab reaches it first) and
	// holds the avatar, the texts and the count pill; the mute and hang up buttons
	// are its siblings, since a button cannot hold other buttons.
	e := ui.Row(cc)
	bg := tone.Soft
	if e.Hovered() || e.FocusWithin() {
		bg = env.P.Hover.Alpha(tokens.HoverRowAlpha).Over(bg)
	}
	name := p.AccessLabel
	if name == "" {
		name = p.Name
	}
	e = e.AlignSelf(ui.Stretch).Height(tokens.CallBarHeight).Shrink(0).AlignItems(ui.Center).Padding(0, tokens.CallBarPadX, 0, 0).
		Gap(tokens.CallBarGap).TextColor(env.P.Text).
		Background(fade(e, env, "bg", bg)).BorderWidth(tokens.BorderWidth, 0, tokens.BorderWidth, 0).BorderColor(tone.Border)
	res.Rect = e.Bounds()
	av := tokens.CallBarAvatar
	if small {
		av = tokens.CallBarAvatarSmall
	}
	var mute, hang bool
	var open ui.Element
	e.Children(func() {
		open = ui.ButtonBase(c.Key("open"))
		st := stateOf(open, false)
		open = open.Label(name).Description(p.DurationLabel).Grow(1).Shrink(1).MinWidth(0).AlignSelf(ui.Stretch).AlignItems(ui.Center).
			Gap(tokens.CallBarGap).Padding(0, 0, 0, tokens.CallBarPadX).FocusRing(false).Cursor(ui.CursorPointer)
		if st.Focus {
			open = supportOutline(open, env, tokens.OutlineOffsetInset)
		}
		open.Children(func() {
			Avatar(c, AvatarProps{Key: "av", Name: p.Name, Size: av})
			ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Gap(tokens.CallBarTextGap).Children(func() {
				Text(c, p.Name, tokens.CallRowName).SingleLine()
				ui.Row(c.Key("state")).AlignItems(ui.Center).Gap(tokens.CallGapNormal).MinWidth(0).Children(func() {
					if !small {
						statusLine(c, env, p.Status, tokens.CallRowState, "status")
					}
					if p.Duration != "" {
						Text(c, p.Duration, tokens.CallTimerSmall).SingleLine().Shrink(0).TextColor(env.P.TextSecondary)
					}
				})
			})
		})
		if p.Count > 1 {
			// Beside the button, not in it: a button's content is not read separately.
			ui.Row(c.Key("count")).IgnoreInput(true).Role(ui.RoleStatus).Label(p.CountLabel).Height(tokens.CallBarPillHeight).MinWidth(tokens.CallBarPillHeight).
				Padding(0, tokens.CallBarPillPadX).Shrink(0).Center().Radius(tokens.CallBarPillHeight/2).Background(env.P.AccentSoft).
				Border(tokens.BorderWidth, env.P.Accent).TextColor(env.P.Accent).Children(func() {
				Text(c, countText(p.Count), tokens.NavBadgeText).SingleLine().Shrink(0)
			})
		}
		mute = iconToggle(c, "mute", p.MuteLabel, p.MuteHint, muteIcon(p.MuteOn), tokens.CallBarAction, true, p.MuteOn, ToneNone)
		hang = hangupButton(c, p.HangUpLabel, p.HangUpHint, tokens.CallBarAction)
	})
	res.Mute, res.HangUp = mute, hang
	res.Open = open.Clicked()
	return res
}

// muteIcon is the microphone, crossed when muted.
func muteIcon(on bool) *ui.SVG {
	if on {
		return IconMicOff
	}
	return IconMic
}

// hangupButton is the square danger icon button with a tooltip.
func hangupButton(c *ui.Context, label, hint string, size float32) bool {
	b := Button(c, ButtonProps{Key: "hangup", AccessLabel: label, Icon: IconPhoneOff, Variant: VariantDanger, Size: SizeIconSm, IconSize: tokens.CallBarIcon, Height: size}).Size(size, size)
	tip := label
	if hint != "" {
		tip = hint
	}
	Tooltip(c, b, TooltipProps{Text: tip})
	return b.Clicked()
}

// countText formats a call count: strconv.Itoa does not allocate below 100.
func countText(n int) string {
	if n > 99 {
		return "99+"
	}
	return strconv.Itoa(n)
}
