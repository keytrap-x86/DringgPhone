package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// ToggleProps describes a switch (ui-spec 4.3): 40x24, a 18 DIP round thumb that
// slides 16.
type ToggleProps struct {
	// On is the switch value, owned by the caller.
	On *bool
	// AccessLabel names the switch for screen readers.
	AccessLabel string
	Disabled    bool
	Key         any
}

// ToggleLook is what the switch draws.
type ToggleLook struct {
	Track, Thumb ui.Color
	Ringed       bool // the 3 DIP accent-border outline at offset 3 shows
	ThumbX       float32
}

// ToggleSwitchLook returns the colors of the switch: track --ui-toggle-track
// off and --ui-toggle-on on (the accent in light, a mid blue in dark where the accent is white), the white thumb, and the outline on keyboard focus.
func ToggleSwitchLook(env theme.Env, on bool, s State) ToggleLook {
	p := env.P
	l := ToggleLook{Track: p.ToggleTrack, Thumb: p.ToggleThumb, Ringed: s.Focus && !s.Disabled}
	if on {
		l.Track, l.ThumbX = p.ToggleOn, tokens.SwitchTravel
	}
	return l
}

// Toggle draws the switch. Read Changed() on the result; Space, Enter and a
// click flip it. Disabled: half opacity, no input. Assistive technology sees
// a switch, on or off. The track and the thumb take 150 ms, at once under
// reduced motion.
func Toggle(c *ui.Context, p ToggleProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	e := ui.SwitchBase(cc, p.On)
	on := p.On != nil && *p.On
	look := ToggleSwitchLook(env, on, stateOf(e, p.Disabled))

	e = e.Label(p.AccessLabel).Width(tokens.SwitchWidth).Height(tokens.SwitchHeight).
		Padding(tokens.SwitchPadding).Radius(tokens.Radius).Shrink(0).FocusRing(false).Disabled(p.Disabled)
	if p.Disabled {
		e = e.Cursor(ui.CursorNotAllowed)
	} else {
		e = e.Cursor(ui.CursorPointer)
	}
	e = e.Background(toggleFade(e, env, "track", look.Track))
	x := look.ThumbX
	if !env.ReduceMotion {
		x = e.AnimateWith("thumb", look.ThumbX, tokens.SwitchDuration, tokens.Ease)
	}
	return e.Children(func() {
		ui.Box(c).Width(tokens.SwitchThumb).Height(tokens.SwitchThumb).Radius(tokens.SwitchThumb/2).Shrink(0).
			Background(look.Thumb).Translate(x, 0).
			Shadow(tokens.ShadowSwitchThumb.X, tokens.ShadowSwitchThumb.Y, tokens.ShadowSwitchThumb.Blur,
				tokens.ShadowSwitchThumb.Spread, tokens.ShadowSwitchThumb.Resolve(env.P))
		if look.Ringed {
			// outline: 3px at offset 3 (support.css:31) in --ui-focus (the spec's accent-border was 2.6:1 on white); it follows the radius.
			edge := tokens.SwitchRingGap + tokens.ToggleOutline
			ui.Box(c).Absolute().Top(-edge).Right(-edge).Bottom(-edge).Left(-edge).
				Radius(tokens.Radius+edge).Border(tokens.ToggleOutline, env.P.Focus).IgnoreInput(true)
		}
	})
}

// toggleFade is fade over the switch's own 150 ms.
func toggleFade(e ui.Element, env theme.Env, key string, target ui.Color) ui.Color {
	if env.ReduceMotion {
		return target
	}
	return e.AnimateColor(key, target, ui.Animation{Duration: tokens.SwitchDuration, Ease: tokens.Ease})
}
