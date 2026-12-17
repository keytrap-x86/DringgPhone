// Package theme turns the shared design tokens into what a MyGo window draws:
// the light / dark / system choice of the user (ui-spec 2), the ui.Theme that
// MyGo's own widgets read, and an Env that every kit component takes.
//
// Frame flow, once per window frame, in the root view:
//
//	env := manager.Apply(c)   // resolve, SetTheme, return the Env
//
// Everything below the root gets the same Env with theme.Of(c) (no argument
// to pass down): after Apply, c.Theme().Dark is the resolved choice, so a
// component only needs the *ui.Context. Tests that build a component without
// a root can call theme.Of(c) too; it then follows the Tester's appearance.
//
// MyGo facts this relies on (verified by experiment): c.Theme() at the
// start of a frame follows the system (or the source set by SetSource) even
// when the previous frame called SetTheme, and ReduceMotion comes from
// c.Preferences().
package theme

import (
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/tokens"
)

// Env is what a component needs to draw itself: the resolved palette and the
// accessibility flags. It is a small value; pass it by value.
type Env struct {
	Dark bool
	P    *tokens.Palette
	// ReduceMotion mirrors the system setting (ui-spec 1.8): no transitions,
	// no press or dialog scale. Use Motion and PressScale instead of reading it.
	ReduceMotion bool
	// HighContrast mirrors the system setting (A-51): P is then the derived
	// high-contrast palette (tokens.ContrastPalette) and decorative textures
	// stay hidden, as the forced-colors rules of the original do.
	HighContrast bool
	// Compact mirrors the user's compact mode preference: tighter padding, gaps,
	// and row/card spacing while keeping controls readable and comfortable.
	Compact bool
}

// Of returns the Env of the frame being built.
func Of(c *ui.Context) Env {
	th := c.Theme()
	dark := th.Dark
	prefs := c.Preferences()
	p := tokens.PaletteFor(dark, prefs.HighContrast)
	compact := th.Spacing > 0 && th.Spacing < tokens.ThemeSpacingDefault
	return Env{Dark: dark, P: p, ReduceMotion: prefs.ReduceMotion, HighContrast: prefs.HighContrast, Compact: compact}
}

// ForPalette builds an Env without a context, for tests and previews.
func ForPalette(dark, reduceMotion bool) Env {
	p := &tokens.Light
	if dark {
		p = &tokens.Dark
	}
	return Env{Dark: dark, P: p, ReduceMotion: reduceMotion}
}

// Motion returns d, or 0 when the system asks for less motion. Pass the
// result to Element.Animate / ElementTransition; a zero duration there is
// "at once" only through the helpers of package kit, which also skip the
// animation itself (MyGo keeps animating colors under ReduceMotion).
func (e Env) Motion(d time.Duration) time.Duration {
	if e.ReduceMotion {
		return 0
	}
	return d
}

// PressScale returns the scale of a pressed control: tokens.MotionPressScale,
// or 1 under reduced motion (motion.css:62-77).
func (e Env) PressScale() float32 {
	if e.ReduceMotion {
		return 1
	}
	return tokens.MotionPressScale
}

// DialogScale returns the entry/exit scale of dialogs, 1 under reduced motion.
func (e Env) DialogScale() float32 {
	if e.ReduceMotion {
		return 1
	}
	return tokens.MotionDialogScale
}

// Build maps a palette onto MyGo's theme, so that widgets MyGo draws itself
// (text inputs, selects, scroll bars, selections, tooltips) carry Dringg's
// colors, radius and type. Components of package kit read tokens directly and
// use this only as the base.
//
// Mapping decisions:
//   - Surface is the face of MyGo's own controls (inputs): --ui-surface, hover
//     --ui-hover, pressed --ui-accent-soft. Border is --ui-border-strong,
//     which is what shadcn inputs use (--input); cards use tokens.Border
//     directly.
//   - The accent is the cobalt/white pair, inverted in dark (ui-spec 1.1).
//     AccentPressed equals AccentHover: Dringg presses with a scale, not a
//     color. InactiveAccent keeps the accent in every window.
//   - Selection is --ui-selection (contrast-verified text selection highlight).
//   - Focus ring: the Focus token (--ui-focus; the plain accent is white in dark), 2 DIPs, 2 outside (the select/support outline);
//     kit draws the 3 px shadcn ring and the -2 inset outline itself.
//   - Scroll bars: ui-spec 8.19 / app.css:14-23: 8 DIP bars, a 4 DIP pill
//     thumb, flush, colors from --ui-scrollbar-*.
func Build(dark bool, prefs ui.Preferences) *ui.Theme {
	return BuildWith(dark, prefs, false)
}

// BuildWith maps a palette and spacing density onto MyGo's theme.
func BuildWith(dark bool, prefs ui.Preferences, compact bool) *ui.Theme {
	p := tokens.PaletteFor(dark, prefs.HighContrast)
	t := *ui.LightTheme()
	if dark {
		t = *ui.DarkTheme()
	}
	t.Dark = dark
	t.Background = p.Surface
	t.Surface = p.Surface
	t.SurfaceHover = p.Hover
	t.SurfacePressed = p.AccentSoft
	t.Border = p.BorderStrong
	t.Text = p.Text
	t.TextMuted = p.TextMuted
	t.Accent = p.Accent
	t.AccentHover = p.AccentHover
	t.AccentPressed = p.AccentHover
	t.AccentText = p.OnAccent
	t.InactiveAccent = p.Accent
	t.Danger = p.Danger
	t.Warning = p.Warning
	t.Success = p.Success
	t.Selection = p.Selection
	t.Focus = p.Focus // the toolkit's default ring: the Focus token, never the plain accent (white in dark)
	t.FocusRingWidth = tokens.OutlineWidth
	t.FocusRingOffset = tokens.OutlineOffsetSelect
	t.Scrollbar = p.ScrollbarThumb
	t.ScrollbarWidth = 4
	t.ScrollbarStyle = ui.ScrollbarStyle{
		TrackWidth: 8, ThumbWidth: 4, Radius: 2, Flush: true, MinLength: 24,
		Track: p.ScrollbarTrack, Thumb: p.ScrollbarThumb,
		Hover: p.ScrollbarThumbHover, Active: p.ScrollbarThumbActive,
	}
	t.Radius = tokens.Radius
	t.Spacing = tokens.ThemeSpacingDefault
	if compact {
		t.Spacing = tokens.ThemeSpacingCompact
	}
	t.FontSize = 14
	if prefs.TextScale > 0 {
		t.FontSize = 14 * prefs.TextScale
	}
	t.Font = tokens.FontSans
	return &t
}
