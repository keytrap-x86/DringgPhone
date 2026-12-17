package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// Chrome is what the title bar asks of its native window. The four actions
// return the error of the platform call; the bar hands it to OnError. All
// methods run on the UI thread. NativeChrome wraps a *mygo.Window; tests use
// a fake.
type Chrome interface {
	Minimize() error
	ToggleMaximize() error
	ToggleFullScreen() error
	Close() error
	IsMaximized() bool
	IsFullScreen() bool
}

// WindowAction names a native window operation that can fail.
type WindowAction uint8

const (
	ActionMinimize WindowAction = iota
	ActionResize                // maximise, restore or leave full screen
	ActionClose
)

// WindowControlLabels are the accessible names and tooltips of the Windows and
// Linux window controls, already translated. All four are required there.
type WindowControlLabels struct {
	Minimize, Maximize, Restore, Close string
}

// TitleBarProps describes the integrated title bar (docs/ui-spec.md 2.1, 3.2, 8.2).
//
// The bar is 32 DIPs high on the surface colour with a 1 DIP bottom border.
// Left to right: room for the native traffic lights (macOS only), the lockup
// (Leading, the mark, and Wordmark, the name; both decorative: they are part
// of the drag region), Status (the StatusChip, interactive), a drag region that
// takes the room left, Trailing (the right-hand actions: help, settings) and,
// on Windows and Linux, a rule and the three window controls drawn by the kit.
// The kit knows no brand and no string: the slots and every label come from the
// caller.
//
// Narrow widths. The bar, not the caller, decides what gives way, from the room
// each part really has (the window width less what the other parts take):
//
//  1. the subtle version (if present) disappears first, whole, never cut;
//  2. the wordmark text disappears next, whole, never cut (the mark stays);
//  3. then the status chip's text truncates, while at least tokens.ChipMinText
//     of it shows;
//  4. then the chip collapses to its glyph (a 24 DIP square with the text as
//     its tooltip).
//
// The caller therefore passes the chip through Status, which receives the
// ChipFit to give to StatusChip (StatusChipProps.Fit), and passes the name as
// Wordmark; it does not switch by window width. The decision uses the width of
// the previous frame for what only the layout knows (the trailing actions), so
// the first frame after a change can be one frame late; the bar asks for that
// frame itself.
//
// Keyboard and assistive technology. Tab order is the slots in order. The
// window controls are NOT tab stops: the native window buttons are not (a
// user reaches them with the system's keys, Alt+Space or Alt+F4, and the
// bar must not put three stops in front of every screen's content). They
// stay in the accessibility tree, named and pressable, so a screen reader or a
// switch user finds and operates them; focus can still be given to them by
// assistive technology.
type TitleBarProps struct {
	// OS picks the chrome; the zero value is the host system. Tests pass it.
	OS OS
	// Label names the bar for assistive technology (a banner); optional.
	Label string
	// Leading builds the mark of the lockup; it always stays. It is a drag
	// handle: put no control in it. Wordmark is the name drawn after it
	// (tokens.TitleBarWordmark), and Version is an optional subtle version tag
	// drawn after the wordmark (tokens.TitlebarVersion, TextMuted). When room
	// is short, Version drops first, then Wordmark.
	Leading  func()
	Wordmark string
	Version  string
	// Status builds the status area: call StatusChip with Fit as its Fit. The
	// chip it draws is the only part of the bar that is a stop of Tab before
	// Trailing. Nil draws none.
	Status func(fit *ChipFit)
	// Trailing builds the right-hand actions (help, settings).
	Trailing func()
	// Chrome is the native window the controls act on; nil makes them inert.
	// When it is set the bar asks it, in every frame, whether the window is
	// maximised or in full screen (a double click on the drag area, Win+Up, a
	// snap or the green button of macOS change that without the bar's help):
	// the maximise control turns into "restore" and, on macOS, the room for the
	// traffic lights goes in full screen.
	Chrome Chrome
	// Controls are the names of the window controls (Windows and Linux).
	Controls WindowControlLabels
	// Maximized and FullScreen force the state (tests, or a window without a
	// Chrome); either turns the maximise control into "restore". With a Chrome
	// they are ORed with what it reports.
	Maximized, FullScreen bool
	// Busy disables the window controls while the caller runs an operation
	// that spans frames.
	Busy bool
	// OnError receives the error of a failed native window operation.
	OnError func(WindowAction, error)
	// Insets overrides c.TitleBar(): the room MyGo reports for the traffic
	// lights, zero in a headless window and in full screen. Tests inject it.
	Insets *ui.TitleBar
	// Width overrides the width the bar plans for. Zero (the default) is the
	// bar's own width: the window width, or, for a bar laid out narrower than
	// the window (beside a rail, in a split), the width it had in the previous
	// frame, so the narrow-width order follows the room the bar really has.
	Width float32
	Key   any
}

// TitleBarLeftPad is the padding on the left of the bar for an OS, given the
// insets MyGo reports. On macOS the native traffic lights occupy the left:
// the bar leaves their width plus tokens.TitleBarMacLightsGap, or a reserved
// width when MyGo reports none (a window not yet shown) and the window is not
// in full screen, where the lights hide. Elsewhere it is the plain 12.
func TitleBarLeftPad(os OS, insets ui.TitleBar, fullScreen bool) float32 {
	if os != Darwin || fullScreen {
		return tokens.TitlebarPaddingLeft
	}
	if insets.Left > 0 {
		return insets.Left + tokens.TitleBarMacLightsGap
	}
	return tokens.TitleBarMacLightsWidth + tokens.TitleBarMacLightsGap
}

// windowControlsWidth is the width of the window controls and of the rule that
// precedes them, 0 on macOS.
func windowControlsWidth(os OS) float32 {
	switch os {
	case Windows:
		return tokens.TitleBarDividerW + 3*tokens.WindowControlWinW
	case Linux:
		return tokens.TitleBarDividerW + 3*tokens.WindowControlLinuxW + 2*tokens.WindowControlLinuxGap + 2*tokens.WindowControlLinuxPadX
	}
	return 0
}

// barMeasure is what the bar remembers between frames: the widths that only a
// layout tells (the mark, the trailing actions), and the chip's room and
// natural width.
type barMeasure struct {
	mark, trailing, natural, bar float32
	fit                          ChipFit
	verShown, verInit            bool
}

// barPlan is what the bar decides for a frame.
type barPlan struct {
	showWordmark bool
	showVersion  bool
	chipAvail    float32 // 0: the bar has no chip
}

// planTitleBar decides what the bar shows. slots is the width left for the
// lockup and the chip once everything else, the minimum of the drag region and
// the gaps included, is counted; mark, word and ver are the widths of the mark,
// the wordmark and the version (each with its preceding gap); natural is the
// chip's width with its whole text (0 unknown), hasChip whether the bar has
// one. Pure; tested.
func planTitleBar(slots, mark, word, ver, natural float32, hasChip bool) barPlan {
	rest := slots - mark
	var pl barPlan
	switch {
	case word == 0:
	case !hasChip:
		pl.showWordmark = rest >= word
	case natural == 0:
		pl.showWordmark = true // not measured yet: the next frame decides
	default:
		pl.showWordmark = rest-word >= natural
	}
	if ver > 0 && (word == 0 || pl.showWordmark) {
		used := float32(0)
		if pl.showWordmark {
			used = word
		}
		switch {
		case !hasChip:
			pl.showVersion = rest-used >= ver
		case natural == 0:
			pl.showVersion = true
		default:
			pl.showVersion = rest-used-ver >= natural
		}
	}
	if hasChip {
		pl.chipAvail = rest
		if pl.showWordmark {
			pl.chipAvail -= word
		}
		if pl.showVersion {
			pl.chipAvail -= ver
		}
		if pl.chipAvail < 1 {
			pl.chipAvail = 1 // known and tiny: the glyph square
		}
	}
	return pl
}

// TitleBar draws the integrated title bar and returns it.
func TitleBar(c *ui.Context, p TitleBarProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	os := p.OS.orCurrent()
	insets := c.TitleBar()
	if p.Insets != nil {
		insets = *p.Insets
	}
	maximized, fullScreen := p.Maximized, p.FullScreen
	if p.Chrome != nil {
		maximized = maximized || p.Chrome.IsMaximized()
		fullScreen = fullScreen || p.Chrome.IsFullScreen()
	}
	left, right := TitleBarLeftPad(os, insets, fullScreen), float32(0)
	if os == Darwin {
		right = tokens.TitleBarMacPadRight
	}
	barBG := env.P.Surface
	if env.Dark {
		barBG = env.P.SurfaceRaised
	}
	e := ui.Row(cc).MinHeight(tokens.TitlebarHeight).Shrink(0).AlignSelf(ui.Stretch).
		AlignItems(ui.Center).Gap(tokens.TitleBarContentGap).Padding(0, right, 0, left).
		Background(barBG).TextColor(env.P.Text).
		BorderWidth(0, 0, tokens.BorderWidth, 0).BorderColor(env.P.Border)
	if textScale(c) <= 1 {
		e = e.Height(tokens.TitlebarHeight)
	}
	if p.Label != "" {
		e = e.Role(ui.RoleBanner).Label(p.Label)
	}
	if !c.WindowActive() {
		e = e.Opacity(tokens.TitleBarInactiveAlpha)
	}
	busy := ui.Local(e, "window-busy", func() bool { return false })
	ms := ui.Local(e, "measure", func() barMeasure { return barMeasure{} })

	// The plan: from the room, what the wordmark and the chip show.
	barW := p.Width
	if barW <= 0 {
		w, _ := c.Size()
		barW = w
		// A bar narrower than the window (previous frame) plans for its own width.
		if own := e.Bounds().W; own > 0 && own < w-0.5 {
			barW = own
		}
	}
	children := 2 // leading, drag
	fixed := left + right + tokens.TitleBarDragMinWidth
	if p.Status != nil {
		children++
	}
	if p.Trailing != nil {
		children++
		fixed += ms.trailing
	}
	if os != Darwin {
		children += 2 // the rule and the controls
		fixed += windowControlsWidth(os)
	}
	slots := barW - fixed - float32(children-1)*tokens.TitleBarContentGap
	word := float32(0)
	if p.Wordmark != "" {
		word = measureLine(c, p.Wordmark, tokens.TitleBarWordmark)
		if p.Leading != nil {
			word += tokens.TitleBarLeadingGap
		}
	}
	ver := float32(0)
	if p.Version != "" {
		ver = measureLine(c, p.Version, tokens.TitlebarVersion)
		if p.Leading != nil || p.Wordmark != "" {
			ver += tokens.CallGapSmall
		}
	}
	usedNatural := ms.natural
	plan := planTitleBar(slots, ms.mark, word, ver, usedNatural, p.Status != nil)
	// Hysteresis on the subtle version tag prevents transient status-chip width
	// fluctuations from flickering it in and out near the threshold.
	if ver > 0 && ms.verInit && plan.showVersion != ms.verShown {
		const verHyst = 16
		used := float32(0)
		if plan.showWordmark {
			used = word
		}
		avail := slots - ms.mark - used - ver
		if ms.verShown && plan.showWordmark && p.Status != nil && usedNatural > 0 && avail >= usedNatural-verHyst {
			plan.showVersion = true
			plan.chipAvail = max(1, slots-ms.mark-used-ver)
		} else if !ms.verShown && p.Status != nil && usedNatural > 0 && avail < usedNatural+verHyst {
			plan.showVersion = false
			plan.chipAvail = max(1, slots-ms.mark-used)
		}
	}
	if ver > 0 && (p.Status == nil || usedNatural > 0) {
		ms.verShown, ms.verInit = plan.showVersion, true
	}
	ms.fit.avail = plan.chipAvail

	var markEl, trailingEl ui.Element
	e = e.Children(func() {
		// The lockup, part of the drag region (a double click zooms the window).
		ui.Row(c.Key("leading")).AlignSelf(ui.Stretch).AlignItems(ui.Center).Gap(tokens.TitleBarLeadingGap).
			MinWidth(0).Shrink(0).DragWindow().Children(func() {
			if p.Leading != nil {
				markEl = ui.Row(c.Key("mark")).Shrink(0).AlignItems(ui.Center).Children(p.Leading)
			}
			if plan.showWordmark || plan.showVersion {
				ui.Row(c.Key("brand-text")).AlignItems(ui.Center).Gap(tokens.CallGapSmall).Shrink(0).Children(func() {
					if plan.showWordmark {
						Text(c, p.Wordmark, tokens.TitleBarWordmark).SingleLine().Shrink(0)
					}
					if plan.showVersion {
						verColor := env.P.TextMuted
						if !c.WindowActive() {
							verColor = env.P.TextSecondary
						}
						Text(c, p.Version, tokens.TitlebarVersion).TextColor(verColor).SingleLine().Shrink(0).AccessHidden(true)
					}
				})
			}
		})
		if p.Status != nil {
			p.Status(&ms.fit)
		}
		ui.Box(c.Key("drag")).Grow(1).MinWidth(tokens.TitleBarDragMinWidth).AlignSelf(ui.Stretch).DragWindow()
		if p.Trailing != nil {
			trailingEl = ui.Row(c.Key("trailing")).Shrink(0).AlignItems(ui.Center).Gap(tokens.TitleBarTrailingGap).Children(p.Trailing)
		}
		if os != Darwin {
			ui.Box(c.Key("divider")).Size(tokens.TitleBarDividerW, tokens.TitleBarDividerH).Shrink(0).Background(env.P.Border).AccessHidden(true)
			windowControls(c, env, os, p, busy, maximized, fullScreen)
		}
	})
	// What only the layout knows is read back for the next frame; a change
	// asks for that frame, so a bar that has just appeared settles by itself.
	changed := false
	if markEl.ID() != 0 {
		if w := markEl.Bounds().W; w > 0 && abs32(w-ms.mark) > 0.5 {
			ms.mark, changed = w, true
		}
	} else if ms.mark != 0 {
		ms.mark, changed = 0, true
	}
	if trailingEl.ID() != 0 {
		if w := trailingEl.Bounds().W; w > 0 && abs32(w-ms.trailing) > 0.5 {
			ms.trailing, changed = w, true
		}
	}
	if own := e.Bounds().W; p.Width <= 0 && own > 0 && abs32(own-ms.bar) > 0.5 {
		// The bar's own width changed (the window was resized, or it sits beside a rail):
		// plan again from the new one.
		ms.bar, changed = own, true
	}
	if abs32(ms.fit.natural-usedNatural) > 0.5 {
		ms.natural, changed = ms.fit.natural, true
	}
	if changed {
		c.Invalidate()
	}
	return e
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// windowControls draws minimise, maximise or restore, and close
// (docs/ui-spec.md 2.1): Windows three 46x31 buttons, Linux 32x28 with a gap
// of 2 and 6 of padding. The close button hovers the danger solid with white.
// They are not tab stops (see TitleBarProps) and keep their names for
// assistive technology. On Windows the maximise control is marked with MyGo's
// MaximizeButton, so that Windows 11 shows its snap layouts over it as over the
// system's button; its click still goes through the Chrome like the others.
//
// The busy guard: a native call (Minimize, ToggleMaximize, Close) runs
// synchronously on the UI thread, and the platform may pump events inside it
// and so build the view again while it runs; busy makes that re-entrant
// build ignore a second click and disable the controls for the duration.
// It guarantees nothing across frames (the call has returned, and busy is
// false again, before the next frame is built): to keep the controls disabled
// while an operation that spans frames runs, the caller sets
// TitleBarProps.Busy.
func windowControls(c *ui.Context, env theme.Env, os OS, p TitleBarProps, busy *bool, maximized, fullScreen bool) {
	restored := maximized || fullScreen
	maxLabel, maxIcon, maxSize := p.Controls.Maximize, IconSquare, tokens.WindowControlMaxIcon
	if restored {
		maxLabel, maxIcon = p.Controls.Restore, IconCopy
	}
	w, h := tokens.WindowControlWinW, tokens.WindowControlWinH
	row := ui.Row(c.Key("controls")).Shrink(0).AlignItems(ui.Center)
	if os == Linux {
		w, h = tokens.WindowControlLinuxW, tokens.WindowControlLinuxH
		row = row.Gap(tokens.WindowControlLinuxGap).Padding(0, tokens.WindowControlLinuxPadX)
	}
	row.Height(h).Children(func() {
		button := func(key, label string, icon *ui.SVG, size float32, danger, snap bool) bool {
			return BarButton(c, BarButtonProps{Key: key, AccessLabel: label, Tooltip: label, Icon: icon, IconSize: size,
				Width: w, Height: h, Danger: danger, DefaultCursor: true, Disabled: p.Busy || *busy,
				SkipTab: true, MaximizeButton: snap && os == Windows}).Clicked()
		}
		if button("min", p.Controls.Minimize, IconMinus, tokens.WindowControlMinIcon, false, false) && p.Chrome != nil {
			runWindowAction(busy, p, ActionMinimize, p.Chrome.Minimize)
		}
		if button("max", maxLabel, maxIcon, maxSize, false, true) && p.Chrome != nil {
			runWindowAction(busy, p, ActionResize, func() error {
				if fullScreen {
					return p.Chrome.ToggleFullScreen()
				}
				return p.Chrome.ToggleMaximize()
			})
		}
		if button("close", p.Controls.Close, IconX, tokens.WindowControlCloseIcon, true, false) && p.Chrome != nil {
			runWindowAction(busy, p, ActionClose, p.Chrome.Close)
		}
	})
}

// runWindowAction runs one native operation under the busy guard and reports
// its error.
func runWindowAction(busy *bool, p TitleBarProps, a WindowAction, fn func() error) {
	if *busy {
		return
	}
	*busy = true
	defer func() { *busy = false }()
	if err := fn(); err != nil && p.OnError != nil {
		p.OnError(a, err)
	}
}
