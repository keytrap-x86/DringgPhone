package kit

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// ButtonVariant is the look of a Button (ui-spec 4.1, button.svelte:10-17).
type ButtonVariant uint8

const (
	VariantDefault ButtonVariant = iota // cobalt fill (white in dark)
	// VariantDestructive is the shadcn delete confirmation: #c52c43, dimmed to
	// 60 % in dark like the original. Use it for the button that confirms a
	// deletion ("Delete the contact", "Clear the history"). It is NOT the
	// hang-up colour: a call action (Hang up, Decline) is VariantDanger, which
	// stays at full strength in both themes. Putting the two side by side would
	// read as two different intents.
	VariantDestructive
	VariantOutline   // surface fill, 1 DIP border
	VariantSecondary // muted fill
	VariantGhost     // transparent until hovered
	VariantLink      // accent text, underline on hover
	// VariantSuccess is the solid call colour (success-solid fill, on-success
	// text): the Call and Answer buttons (docs/ui-spec.md 4.1, 4.2).
	VariantSuccess
	// VariantDanger is the solid hang-up colour (danger-solid fill at full
	// strength in both themes, on-danger text) for the CALL actions: Hang up
	// and Decline. Unlike VariantDestructive, the delete confirmation, it is
	// not dimmed in dark. Do not use it to confirm a deletion.
	VariantDanger
)

// ButtonSize is the box of a Button (button.svelte:20-25).
type ButtonSize uint8

const (
	SizeDefault ButtonSize = iota // 36 high, 16 padding
	SizeSm                        // 32 high, 12 padding, gap 6
	SizeLg                        // 40 high, 24 padding
	SizeIcon                      // 36x36
	SizeIconSm                    // 32x32
	SizeIconLg                    // 40x40
	// SizeCall is the 56 high call button (docs/ui-spec.md 4: call and answer
	// 56), 24 DIPs of padding, 16 semibold text, 20 DIP icon. Rectangular like
	// every kit button (radius 4): the spec has no round call button.
	SizeCall
)

// ButtonProps describes one Button. The zero value (plus a Label) is the
// default variant at the default size.
type ButtonProps struct {
	// Label is the visible text. For an icon-only button leave it empty and set AccessLabel.
	Label string
	// AccessLabel names the button for screen readers; defaults to Label.
	AccessLabel string
	Variant     ButtonVariant
	Size        ButtonSize
	// Icon is drawn before the text, TrailingIcon after it, both 16 DIPs by
	// default (the "size-4" svg rule). With an icon the horizontal padding
	// is the "has-[>svg]" one.
	Icon, TrailingIcon *ui.SVG
	IconSize           float32
	// Busy shows a spinner (still under reduced motion): in the place of the
	// leading Icon when there is one (or no trailing icon), else in the place
	// of the trailing icon.
	Busy bool
	// SpinIcon turns the leading Icon while true (motion-safe:animate-spin of
	// the rotate icon of "Vérifier à nouveau"); it stays still under reduced
	// motion. Unlike Busy it keeps the icon.
	SpinIcon bool
	Disabled bool
	// Pressed, when set, makes the button a toggle button that reports
	// aria-pressed (the Pause / Suivre button of the log console, the mute
	// button of a call); nil is a plain button. While it is true the button
	// shows the on look of ButtonLook (State.On): the accent tint with an
	// accent border and text on the outline, secondary and ghost variants, a
	// darker fill on the solid ones.
	Pressed *bool
	// Key gives a stable identity when several buttons sit in the same place
	// of the tree (a loop, a list row).
	Key any

	// Overrides for screens whose CSS overrides the component. Zero keeps the
	// size's value.
	Height, MinWidth, PaddingX, Gap float32
	Text                            *tokens.TextStyle
	// SupportOutline adds the 2 DIP accent outline at offset 3 that
	// .support-theme puts on buttons on top of the ring (ui-spec 1.9 item 380).
	SupportOutline bool
	// StrongFocus draws, instead of the 50 % ring, the full-accent 2 DIP outline
	// kept 3 DIPs off the box that the solid call variants use: 3:1 or more
	// against the surface in every palette (the ring of a ghost, default or
	// secondary button is under 3:1 on a surface). The call components of the
	// kit set it on every button they draw.
	StrongFocus bool
	// Surface is the colour the button sits on when it is not the page surface (a raised card, a muted band): only a disabled
	// solid button reads it, to dim its fill over the right colour (DisabledSolidLookOn). Nil: the page surface.
	Surface *ui.Color
	// Wrap lets the label wrap onto several lines, centred: the button is as wide as its label up to the room its parent
	// gives it, and as high as the label needs, never less than the size's height (the longest French labels do not fit a
	// narrow window on one line). The default, one line at a fixed height, is unchanged. Icon-only sizes ignore it.
	Wrap bool
}

type buttonBox struct {
	height, width, padX, padXIcon, gap float32
}

// boxes per size (ui-spec 4.1). width 0 means "fit the content".
var boxes = [...]buttonBox{
	SizeDefault: {height: 36, padX: 16, padXIcon: 12, gap: 8},
	SizeSm:      {height: 32, padX: 12, padXIcon: 10, gap: 6},
	SizeLg:      {height: 40, padX: 24, padXIcon: 16, gap: 8},
	SizeIcon:    {height: 36, width: 36, gap: 8},
	SizeIconSm:  {height: 32, width: 32, gap: 8},
	SizeIconLg:  {height: 40, width: 40, gap: 8},
	SizeCall:    {height: tokens.ControlHeightLg, padX: 24, padXIcon: 20, gap: 10},
}

// Look is the colors a button shows in one state. Exported for tests of
// screens that want to assert what a variant draws.
type Look struct {
	Background  ui.Color // transparent when none
	Foreground  ui.Color
	Border      ui.Color // used when BorderWidth > 0
	BorderWidth float32
	Shadow      bool // shadow-xs under the box
	Underline   bool
	// Ring is the color of the focus ring: the Focus token at 70 % for the shadcn
	// ring of the regular variants, the full Focus token for the solid call and
	// destructive variants, which draw it as an outline 3 DIPs off the box
	// (supportOutline): their own color at 20 %–50 % was under 3:1 on the surface.
	Ring ui.Color
}

// ButtonLook returns what a variant draws in a state. It is a pure function of
// the theme and the state, so it can be tested without a window. Hover
// replaces the fill with the variant's own hover fill; focus changes the border
// to the ring color (focus-visible:border-ring).
func ButtonLook(env theme.Env, v ButtonVariant, s State) Look {
	p := env.P
	l := Look{Shadow: true, Ring: ringColor(env), Foreground: p.Text, Background: ui.Transparent}
	hover := s.Hovered && !s.Disabled
	switch v {
	case VariantDefault:
		l.Background, l.Foreground = p.Accent, p.OnAccent
		if hover {
			l.Background = p.Accent.Alpha(0.9)
		}
	case VariantDestructive:
		l.Background, l.Foreground = p.DangerSolid, p.OnDanger
		l.Ring = p.Focus // full-strength Focus outline with a gap, see solidFocusOutline
		if env.Dark {
			l.Background = p.DangerSolid.Alpha(0.6)
		}
		if hover {
			l.Background = p.DangerSolid.Alpha(0.9)
		}
	case VariantOutline:
		l.BorderWidth = tokens.BorderWidth
		l.Background, l.Border = p.Surface, p.Border
		if env.Dark {
			l.Background, l.Border = p.BorderStrong.Alpha(0.3), p.BorderStrong
		}
		if hover {
			l.Background, l.Foreground = p.AccentSoft, p.Accent
			if env.Dark {
				l.Background = p.BorderStrong.Alpha(0.5)
			}
		}
	case VariantSecondary:
		l.Background, l.Foreground = p.SurfaceMuted, p.TextSecondary
		if hover {
			l.Background = p.SurfaceMuted.Alpha(0.8)
		}
	case VariantGhost:
		l.Shadow = false
		if hover {
			l.Background, l.Foreground = p.AccentSoft, p.Accent
			if env.Dark {
				l.Background = p.AccentSoft.Alpha(0.5)
			}
		}
	case VariantLink:
		l.Shadow = false
		l.Foreground = p.Accent
		l.Underline = hover
	case VariantSuccess:
		l.Background, l.Foreground = p.SuccessSolid, p.OnSuccess
		l.Ring = p.Focus // full-strength Focus outline with a gap, see callOutline
		if hover {
			l.Background = p.SuccessSolid.Alpha(0.9)
		}
	case VariantDanger:
		l.Background, l.Foreground = p.DangerSolid, p.OnDanger
		l.Ring = p.Focus
		if hover {
			l.Background = p.DangerSolid.Alpha(0.9)
		}
	}
	if s.On {
		l = toggledOn(env, v, l, hover)
	}
	if s.Focus && !s.Disabled && l.BorderWidth > 0 {
		l.Border = p.Focus // focus-visible:border-ring applies only to bordered variants; borderless buttons rely on the 70 % ring
	}
	return l
}

// toggledOn turns the look l of a variant into the look of a toggle button
// that is on (ButtonProps.Pressed true). The tint-based variants (outline,
// secondary, ghost) fill with the accent at tokens.ToggleOnAlpha over what
// they rest on, take the accent text and a 1 DIP accent border, so the state is
// told by more than a fill; the solid variants darken their fill by 10 %
// (their text only gains contrast). Hover adds a little to either.
func toggledOn(env theme.Env, v ButtonVariant, l Look, hover bool) Look {
	p := env.P
	switch v {
	case VariantOutline, VariantSecondary, VariantGhost, VariantLink:
		a := tokens.ToggleOnAlpha(env.Dark)
		if hover {
			a += tokens.ToggleOnHoverBoost
		}
		base := p.Surface // the on fill replaces the rest fill (the dark outline's 30 % one) rather than stacking on it
		if v == VariantSecondary {
			base = p.SurfaceMuted
		}
		if v != VariantLink {
			l.Background = p.Accent.Alpha(a).Over(base)
			l.BorderWidth, l.Border = tokens.BorderWidth, p.Accent
		}
		l.Foreground = p.Accent
	default:
		l.Background = tokens.ToggleOnShade.Alpha(tokens.ToggleOnDarken).Over(l.Background.Over(p.Surface))
	}
	return l
}

// DisabledSolidLook is the look of a DISABLED solid button (default, destructive, success, danger), or ok=false for the other
// variants, whose plain 50 % dim (MyGo's Disabled) is kept. The fill is the variant's fill dimmed to tokens.DisabledOpacity
// over the surface (exactly what the dim drew), so a disabled button never looks enabled; the label is the dimmed label moved
// away from that fill until it reaches tokens.DisabledSolidMinContrast, because the plain dim left the label under 3:1 in
// dark (the disabled Call and Transfer buttons). Button draws it with the dim switched off.
func DisabledSolidLook(env theme.Env, v ButtonVariant) (bg, fg ui.Color, ok bool) {
	return DisabledSolidLookOn(env, v, env.P.Surface)
}

type disabledSolidKey struct {
	dark, hc bool
	v        ButtonVariant
	surface  ui.Color
}

type disabledSolidVal struct {
	bg, fg ui.Color
}

var (
	disabledSolidMu    sync.RWMutex
	disabledSolidCache = map[disabledSolidKey]disabledSolidVal{}
)

// DisabledSolidLookOn is DisabledSolidLook for a button that sits on surface (a card, a dialog body, a muted band) instead of the
// page surface: the fill is the variant's fill dimmed over THAT colour, and the label reaches the ratio against that fill.
func DisabledSolidLookOn(env theme.Env, v ButtonVariant, surface ui.Color) (bg, fg ui.Color, ok bool) {
	switch v {
	case VariantDefault, VariantDestructive, VariantSuccess, VariantDanger:
	default:
		return ui.Transparent, ui.Transparent, false
	}
	key := disabledSolidKey{dark: env.Dark, hc: env.HighContrast, v: v, surface: surface}
	disabledSolidMu.RLock()
	cached, found := disabledSolidCache[key]
	disabledSolidMu.RUnlock()
	if found {
		return cached.bg, cached.fg, true
	}
	l := ButtonLook(env, v, State{})
	a := tokens.DisabledOpacity
	bg = l.Background.Over(surface).Alpha(a).Over(surface)
	fg = l.Foreground.Over(l.Background.Over(surface)).Alpha(a).Over(surface) // the label of the dimmed button, as MyGo drew it
	need := float64(tokens.DisabledSolidMinContrast)
	if contrastRatio(fg, bg) < need {
		// A label that has to move goes to a NEUTRAL grey first (the dimmed dark-blue on-accent label of the dark primary button
		// moved to a darker blue on grey, which read as blue on grey), then toward black or white until it reaches the ratio.
		fg = neutralOf(fg)
	}
	fg = ensureContrast(fg, bg, need)
	disabledSolidMu.Lock()
	if len(disabledSolidCache) < 128 {
		disabledSolidCache[key] = disabledSolidVal{bg: bg, fg: fg}
	}
	disabledSolidMu.Unlock()
	return bg, fg, true
}

// neutralOf is the grey of the same relative luminance as c.
func neutralOf(c ui.Color) ui.Color {
	l := luminance(c)
	var v float64
	if l <= 0.0031308 {
		v = 12.92 * l
	} else {
		v = 1.055*math.Pow(l, 1/2.4) - 0.055
	}
	g := uint8(math.Round(max(0, min(1, v)) * 255))
	return ui.RGB(g, g, g)
}

// luminance is the WCAG relative luminance of an opaque color.
func luminance(c ui.Color) float64 {
	f := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
}

// contrastRatio is the WCAG contrast ratio of two opaque colors.
func contrastRatio(a, b ui.Color) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// ensureContrast returns fg, or the color on the way from fg to white or black (whichever has the better ratio against bg)
// that first reaches min against bg; the extreme itself when none does.
func ensureContrast(fg, bg ui.Color, min float64) ui.Color {
	if contrastRatio(fg, bg) >= min {
		return fg
	}
	end := ui.RGB(255, 255, 255)
	if contrastRatio(ui.RGB(0, 0, 0), bg) > contrastRatio(end, bg) {
		end = ui.RGB(0, 0, 0)
	}
	for i := 1; i <= 50; i++ {
		c := fg.Mix(end, float32(i)/50)
		if contrastRatio(c, bg) >= min {
			return c
		}
	}
	return end
}

// callVariant reports the solid call variants (Success, Danger).
func callVariant(v ButtonVariant) bool { return v == VariantSuccess || v == VariantDanger }

// solidFocusOutline reports variants whose solid danger/success fill uses the
// full-strength Focus outline at a 3 DIP offset instead of the shadcn ring.
func solidFocusOutline(v ButtonVariant) bool { return callVariant(v) || v == VariantDestructive }

// Button draws a shadcn-style button. Read the result with Clicked():
//
//	if kit.Button(c, kit.ButtonProps{Label: tr("Se connecter")}).Clicked() { ... }
//
// A disabled button reports no clicks, takes no focus and shows at half
// opacity. It presses to a scale of 0.985 unless the system asks for less
// motion.
func Button(c *ui.Context, p ButtonProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	e := ui.ButtonBase(cc)
	st := stateOf(e, p.Disabled)
	st.On = p.Pressed != nil && *p.Pressed
	look := ButtonLook(env, p.Variant, st)
	box := boxes[p.Size]
	if p.Height > 0 {
		box.height = p.Height
	}
	if p.Gap > 0 {
		box.gap = p.Gap
	}
	hasIcon := p.Icon != nil || p.TrailingIcon != nil || p.Busy
	padX := box.padX
	if hasIcon {
		padX = box.padXIcon
	}
	if p.PaddingX > 0 {
		padX = p.PaddingX
	}
	style := tokens.ButtonText
	if p.Size == SizeCall {
		style = tokens.CallButtonText
	}
	if p.Text != nil {
		style = *p.Text
	}

	name := p.AccessLabel
	if name == "" {
		name = p.Label
	}
	wrap := p.Wrap && box.width == 0
	e = e.Label(name).Radius(tokens.Radius).Gap(box.gap).Padding(0, padX).Shrink(0).FocusRing(false).Disabled(p.Disabled)
	if wrap {
		// a wrapping label: the box grows with its lines and never exceeds the room its parent gives it
		e = e.MinHeight(box.height).Padding(tokens.ButtonWrapPadY, padX).MaxWidthPercent(100).Shrink(1).MinWidth(0).
			AlignItems(ui.Center).Justify(ui.Center)
	} else {
		e = e.Height(box.height)
	}
	if p.Pressed != nil {
		e = e.Role(ui.RoleToggleButton).Checked(*p.Pressed)
	}
	if box.width > 0 {
		e = e.Width(box.width).Padding(0)
	}
	if p.MinWidth > 0 {
		e = e.MinWidth(p.MinWidth)
	}
	if !p.Disabled {
		e = e.Cursor(ui.CursorPointer)
	}

	if p.Disabled {
		// a disabled solid keeps its label readable: its own dimmed fill and label, the plain dim off (DisabledSolidLook)
		surface := env.P.Surface
		if p.Surface != nil {
			surface = *p.Surface
		}
		if dbg, dfg, ok := DisabledSolidLookOn(env, p.Variant, surface); ok {
			e = e.DimDisabled(false)
			look.Background, look.Foreground, look.Shadow = dbg, dfg, false
		}
	}
	bg := fade(e, env, "bg", look.Background)
	fg := fade(e, env, "fg", look.Foreground)
	e = e.Background(bg).TextColor(fg)
	if look.BorderWidth > 0 {
		e = e.Border(look.BorderWidth, fade(e, env, "border", look.Border))
	}
	if look.Shadow {
		e = e.Shadow(tokens.ShadowXS.X, tokens.ShadowXS.Y, tokens.ShadowXS.Blur, tokens.ShadowXS.Spread, tokens.ShadowXS.Resolve(env.P))
	}
	if solidFocusOutline(p.Variant) || p.StrongFocus {
		// A solid fill hides a ring made of its own color: the outline is the
		// Focus token at full strength with a 3 DIP gap of surface, 3:1 or more on
		// the surface in every palette and never merging with the fill.
		if st.Focus {
			e = supportOutline(e, env, tokens.OutlineOffsetSupport)
		}
	} else {
		e = focusRing(e, st.Focus, look.Ring)
		if p.SupportOutline && st.Focus {
			e = supportOutline(e, env, tokens.OutlineOffsetSupport)
		}
	}
	if s := pressScale(e, env, st.Pressed); s != 1 {
		e = e.Scale(s, s)
	}

	return e.Children(func() {
		iconSize := p.IconSize
		if iconSize == 0 {
			iconSize = 16
			if p.Size == SizeCall {
				iconSize = 20
			}
		}
		if p.Busy && (p.Icon != nil || p.TrailingIcon == nil) {
			Spinner(c, iconSize)
		} else if p.Icon != nil {
			ic := ui.Icon(c, p.Icon).FontSize(iconSize).Shrink(0)
			if p.SpinIcon && !env.ReduceMotion {
				ic.Rotate(ic.Loop("spin", time.Second, ui.Linear) * 360)
			}
		}
		if p.Label != "" {
			var t ui.Element
			if wrap {
				t = Text(c, p.Label, style).TextAlign(ui.Center).Shrink(1).MinWidth(0)
			} else {
				t = Text(c, p.Label, style).SingleLine().Shrink(0)
			}
			if look.Underline {
				t = t.Underline().UnderlineOffset(4)
			}
		}
		if p.Busy && p.Icon == nil && p.TrailingIcon != nil {
			Spinner(c, iconSize)
		} else if p.TrailingIcon != nil {
			ui.Icon(c, p.TrailingIcon).FontSize(iconSize).Shrink(0)
		}
	})
}
