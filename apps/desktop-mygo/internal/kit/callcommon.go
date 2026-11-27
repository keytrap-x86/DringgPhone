package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// CallTone is the colour family of a call state (docs/ui-spec.md 4.4, 9: "live
// = call-live, held = call-held, ringing = call-ringing, failed = danger, ended
// = muted"). The state is never told by the tone alone: every use pairs it with
// text and a glyph.
type CallTone uint8

const (
	// ToneNone is the zero value: neutral text on the surface.
	ToneNone CallTone = iota
	ToneLive
	ToneHeld
	ToneRinging
	ToneEnded
	ToneDanger
)

// ToneColors are the three colours of a tone: Text and glyphs, the Soft tint
// of a surface carrying that state, and the Border of that surface.
type ToneColors struct {
	Text, Soft, Border ui.Color
}

// CallToneColors returns the colours of a tone in a theme. Text over Soft
// holds 4.5:1 in both themes (phone2_contrast_test.go); secondary text on a
// tint is TextSecondary, never TextMuted (dark muted text falls to 4.3:1 there).
func CallToneColors(env theme.Env, t CallTone) ToneColors {
	p := env.P
	switch t {
	case ToneLive:
		return ToneColors{p.CallLive, p.CallLiveSoft, p.CallLiveBorder}
	case ToneHeld:
		return ToneColors{p.CallHeld, p.CallHeldSoft, p.CallHeldBorder}
	case ToneRinging:
		return ToneColors{p.CallRinging, p.CallRingingSoft, p.CallRingingBorder}
	case ToneEnded:
		return ToneColors{p.CallEnded, p.CallEndedSoft, p.CallEndedBorder}
	case ToneDanger:
		return ToneColors{p.Danger, p.DangerSoft, p.DangerBorder}
	}
	return ToneColors{p.TextSecondary, p.SurfaceMuted, p.Border}
}

// StateGlyph is how the icon of a call state moves: the three kinds of
// present.StateIcon, without importing it.
type StateGlyph uint8

const (
	// GlyphStatic is a plain icon (the zero value).
	GlyphStatic StateGlyph = iota
	// GlyphSpinner is the turning indicator (still under reduced motion).
	GlyphSpinner
	// GlyphRinging is the icon with the ring pulse (a still ring under
	// reduced motion).
	GlyphRinging
)

// CallStatus is the state line of a call: tone, glyph, text and an optional
// detail (tooltip and description). Strings arrive already translated.
type CallStatus struct {
	Tone  CallTone
	Glyph StateGlyph
	// Icon is the glyph for GlyphStatic and GlyphRinging; nil draws none.
	Icon   *ui.SVG
	Text   string
	Detail string
}

// pulsePhase returns the progress 0..1 of the ring pulse of element e, and
// whether the pulse runs at all: never under reduced motion, where callers
// draw the still ring instead (docs/ui-spec.md 10). Loop keeps frames
// coming only while the element is built, so a pulse stops with its card.
func pulsePhase(e ui.Element, env theme.Env) (float32, bool) {
	if env.ReduceMotion {
		return 0, false
	}
	return e.Loop("pulse", tokens.MotionPulse, ui.Linear), true
}

// pulsePainter returns the Draw callback of a painted ring pulse: a stroked
// circle that grows from `size` to `size*maxScale` while it fades out, once
// per tokens.MotionPulse. It is painted, not built: AnimationFrameRate asks
// for repaints at tokens.PulseFrameRate without building the view, so a
// ringing call costs the idle build count (callbench_test.go measures it).
// The box it is drawn on is centred on the pulsing circle.
func pulsePainter(col ui.Color, size, maxScale, startAlpha, width float32) func(p *ui.Painter, r ui.Rect) {
	return func(p *ui.Painter, r ui.Rect) {
		p.AnimationFrameRate(tokens.PulseFrameRate)
		period := int64(tokens.MotionPulse)
		phase := float32(p.Now().UnixNano()%period) / float32(period)
		d := size * (1 + (maxScale-1)*phase)
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		p.Stroke(ui.Rect{X: cx - d/2, Y: cy - d/2, W: d, H: d}, col.Alpha(startAlpha*(1-phase)), d/2, width)
	}
}

// pulseHalo draws the ring pulse around a round parent of the given diameter:
// a halo that grows to tokens.PulseScale times the size while it fades out
// (painted, see pulsePainter); under reduced motion a still
// tokens.PulseStaticWidth ring of the ringing colour. It must be called inside
// the parent, which is positioned (a Box). It takes no input and is hidden
// from assistive technology.
func pulseHalo(c *ui.Context, env theme.Env, size float32) {
	col := env.P.CallRinging
	if !env.ReduceMotion {
		side := size*tokens.PulseScale + 2*tokens.PulseHaloWidth
		off := (side - size) / 2
		ui.Box(c.Key("halo")).Absolute().Left(-off).Top(-off).Size(side, side).IgnoreInput(true).AccessHidden(true).
			Draw(pulsePainter(col, size, tokens.PulseScale, tokens.PulseHaloAlpha, tokens.PulseHaloWidth))
		return
	}
	g := tokens.PulseStaticWidth + tokens.PulseStaticGap
	ui.Box(c.Key("halo")).Absolute().Left(-g).Top(-g).Size(size+2*g, size+2*g).Radius(size/2+g).
		Border(tokens.PulseStaticWidth, col).IgnoreInput(true).AccessHidden(true)
}

// ringingAvatar draws an avatar with the ring pulse around it. The wrapper has
// the avatar's size, so the layout is the same with or without motion.
func ringingAvatar(c *ui.Context, env theme.Env, name string, size float32) {
	w := ui.Box(c.Key("ringing-avatar")).Size(size, size).Shrink(0)
	w.Children(func() {
		Avatar(c, AvatarProps{Key: "av", Name: name, Size: size})
		pulseHalo(c, env, size)
	})
}

// statusLine draws the state line: glyph, then text in the tone's colour, in
// the given style. Its accessible role is status; Detail is its description.
func statusLine(c *ui.Context, env theme.Env, st CallStatus, style tokens.TextStyle, key any) ui.Element {
	return statusLineN(c, env, st, style, key, 2)
}

// statusLineN is statusLine with the number of lines the text may take. A
// failure reads "Échec : 503 Service Unavailable": the text wraps to a second
// line rather than cut its SIP code with an ellipsis. Detail is also a tooltip,
// so that a sighted user sees the reason that a screen reader reads.
func statusLineN(c *ui.Context, env theme.Env, st CallStatus, style tokens.TextStyle, key any, lines int) ui.Element {
	tone := CallToneColors(env, st.Tone)
	row := ui.Row(c.Key(key)).AlignItems(ui.Center).Gap(tokens.CallGapMid).Shrink(1).MinWidth(0).Role(ui.RoleStatus).Label(st.Text).TextColor(tone.Text)
	if st.Detail != "" {
		row = row.Description(st.Detail)
	}
	row = row.Children(func() {
		switch st.Glyph {
		case GlyphSpinner:
			Spinner(c, tokens.StateIconSize)
		case GlyphRinging:
			if st.Icon != nil {
				g := ui.Box(c.Key("g")).Size(tokens.StateIconSize, tokens.StateIconSize).Shrink(0).Center()
				g.Children(func() {
					ui.Icon(c, st.Icon).FontSize(tokens.StateIconSize).Shrink(0)
					if !env.ReduceMotion {
						side := tokens.StateIconSize * tokens.PulseIconHalo
						off := (side - tokens.StateIconSize) / 2
						ui.Box(c.Key("h")).Absolute().Left(-off).Top(-off).Size(side, side).IgnoreInput(true).AccessHidden(true).
							Draw(pulsePainter(tone.Text, tokens.StateIconSize, tokens.PulseIconHalo, tokens.PulseAlpha, tokens.PulseIconHaloBorder))
					}
				})
			}
		default:
			if st.Icon != nil {
				ui.Icon(c, st.Icon).FontSize(tokens.StateIconSize).Shrink(0)
			}
		}
		Text(c, st.Text, style).MaxLines(lines).Shrink(1).MinWidth(0)
	})
	if st.Detail != "" {
		Tooltip(c, row, TooltipProps{Text: st.Detail})
	}
	return row
}

// CallActionLook returns the colours of a Mute, Hold, Keypad or Transfer
// button. At rest it is the outline button (surface, border); toggled on it
// takes the fill of the tone (accent when ToneNone: soft fill, 1 DIP accent
// border and accent text, so the state is also read from the border and the
// aria-pressed state). A disabled button is the rest look at half opacity.
func CallActionLook(env theme.Env, s State, on bool, tone CallTone) (bg, fg, border ui.Color) {
	p := env.P
	bg, fg, border = p.Surface, p.Text, p.Border
	if env.Dark {
		bg, border = p.BorderStrong.Alpha(tokens.InputDarkFillAlpha).Over(p.Surface), p.BorderStrong
	}
	switch {
	case on && tone != ToneNone:
		t := CallToneColors(env, tone)
		bg, fg, border = t.Soft, t.Text, t.Border
	case on:
		bg, fg, border = p.AccentSoft, p.Accent, p.Accent
	case s.Hovered && !s.Disabled:
		bg, fg = p.AccentSoft, p.Accent
		if env.Dark {
			bg = p.BorderStrong.Alpha(tokens.DarkHoverFillAlpha).Over(p.Surface)
			fg = p.Text
		}
	}
	if s.Hovered && on && !s.Disabled {
		border = fg
	}
	if s.Focus && !s.Disabled {
		border = p.Focus
	}
	return bg, fg, border
}

// ActionProps describes one action button of a call card or an incoming card.
type ActionProps struct {
	// Handle optionally binds the actual action button for focus restoration.
	Handle *ui.Handle
	// Label is the visible text; AccessLabel the accessible name ("Keypad for
	// Alice", defaults to Label). An action with neither Label nor Icon is
	// absent (the card draws no empty button for it). ShortLabel is the visible
	// text of the compact layout only (a card below tokens.CallCardCompactWidth, where
	// the actions are a grid of two columns; wider cards show Label): the application supplies it ("Mute", not "Mute the microphone");
	// the accessible name stays AccessLabel or Label.
	Label, AccessLabel, ShortLabel string
	Icon                           *ui.SVG
	// Hint is the shortcut text in the tooltip and description ("Cmd+Shift+M"),
	// for the keys the app handles itself.
	Hint string
	// Toggle makes the action a toggle button reporting aria-pressed; On is its
	// state, OnTone the tone it shows when on (ToneNone: accent). Name a state
	// ONE way: a toggle keeps a constant Label ("Microphone", pressed or not);
	// an action whose label swaps ("Mettre en attente", then "Reprendre") sets
	// On for the look only and leaves Toggle false, so the name never says the
	// opposite of the pressed state. kit never combines the two.
	Toggle, On bool
	OnTone     CallTone
	// Disabled disables the action; Reason says why in the tooltip and the
	// description (a disabled control takes no focus, so the reason is also
	// kept on a wrapper that does).
	Disabled bool
	Reason   string
	Key      any
}

// name is the accessible name: AccessLabel, else Label.
func (a ActionProps) name() string {
	if a.AccessLabel != "" {
		return a.AccessLabel
	}
	return a.Label
}

// tip is the tooltip text of the action: the reason when disabled, else the
// label with its shortcut.
func (a ActionProps) tip() string {
	switch {
	case a.Disabled && a.Reason != "":
		return a.Reason
	case a.Hint != "":
		return a.Hint
	}
	return ""
}

// actionButton draws the button of an action; read Clicked() on the result.
// It is a kit button in every respect (focus ring from the keyboard, press
// scale, fade) with the colours of CallActionLook.
func actionButton(c *ui.Context, a ActionProps, height float32, grow, stacked, compact bool) ui.Element {
	env := theme.Of(c)
	cc := c
	if a.Key != nil {
		cc = c.Key(a.Key)
	}
	// The wrapper keeps the tooltip of a disabled action: a disabled element
	// takes neither hover nor focus.
	var btn ui.Element
	wrap := ui.Row(cc).Shrink(0).MinWidth(0)
	if grow {
		wrap = wrap.Grow(1).Shrink(1)
	}
	wrap.Children(func() {
		btn = ui.ButtonBase(c.Key("btn"))
		btn.Bind(a.Handle)
		st := stateOf(btn, a.Disabled)
		bg, fg, border := CallActionLook(env, st, a.On, a.OnTone)
		name := a.AccessLabel
		if name == "" {
			name = a.Label
		}
		btn = btn.Label(name).Grow(1).MinWidth(tokens.CallActionMinWidth).Padding(0, tokens.CallActionPadX).Gap(tokens.CallActionGap).Radius(tokens.Radius).
			FocusRing(false).Disabled(a.Disabled).Shrink(1)
		if stacked {
			// Icon over label, one line of 12 DIPs: four of them share a 480 DIP
			// card and two a 320 one without breaking words.
			btn = btn.Column().MinHeight(tokens.CallActionHeightStacked).Padding(tokens.CallActionPadStacked).Gap(tokens.CallGapTight).Justify(ui.Center)
		} else {
			btn = btn.Height(height)
		}
		btn = btn.
			Background(fade(btn, env, "bg", bg)).TextColor(fade(btn, env, "fg", fg)).
			Border(tokens.BorderWidth, fade(btn, env, "border", border))
		if a.Toggle {
			btn = btn.Role(ui.RoleToggleButton).Checked(a.On)
		}
		if !a.Disabled {
			btn = btn.Cursor(ui.CursorPointer)
		}
		if a.Disabled && a.Reason != "" {
			btn = btn.Description(a.Reason)
		} else if a.Hint != "" {
			btn = btn.Description(a.Hint)
		}
		if st.Focus {
			btn = supportOutline(btn, env, tokens.OutlineOffsetSupport) // the Focus token, off the box: 3:1 in every palette
		}
		if s := pressScale(btn, env, st.Pressed); s != 1 {
			btn = btn.Scale(s, s)
		}
		btn.Children(func() {
			if a.Icon != nil {
				ui.Icon(c, a.Icon).FontSize(tokens.ActionIconSize).Shrink(0)
			}
			if a.Label != "" {
				style := tokens.ButtonText
				label := a.Label
				if stacked {
					style = tokens.CallRowState
					if compact && a.ShortLabel != "" {
						label = a.ShortLabel
					}
				}
				t := Text(c, label, style).TextAlign(ui.Center).Shrink(1).MinWidth(0)
				if stacked {
					t = t.SingleLine()
				} else {
					t = t.MaxLines(2)
				}
			}
		})
	})
	if tip := a.tip(); tip != "" {
		Tooltip(c, wrap, TooltipProps{Text: tip})
	}
	return btn
}

// paneWidth is the width a component lays out for: the one the caller gave
// (the width of the pane it sits in), else the width its own root had in the
// previous frame, else the window's in the first frame. A component inside a
// SplitView pane must never size from the window.
func paneWidth(c *ui.Context, root ui.Element, given float32) float32 {
	if given > 0 {
		return given
	}
	if r := root.Bounds(); r.W > 0 {
		return r.W
	}
	w, _ := c.Size()
	return w
}
