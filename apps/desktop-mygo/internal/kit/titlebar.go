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
// Left to right: room for the native traffic lights (macOS only), Leading (a
// brand mark or title, decorative: it is part of the drag region), Status (the
// StatusChip, interactive), a drag region that takes the room left, Trailing
// (the right-hand actions: help, settings) and, on Windows and Linux, a rule
// and the three window controls drawn by the kit. Tab order is the same, so
// the window controls come last. The kit knows no brand and no string: the
// slots and every label come from the caller.
type TitleBarProps struct {
	// OS picks the chrome; the zero value is the host system. Tests pass it.
	OS OS
	// Label names the bar for assistive technology (a banner); optional.
	Label string
	// Leading, Status and Trailing build the slots; any may be nil. Leading is
	// a drag handle: put no control in it.
	Leading, Status, Trailing func()
	// Chrome is the native window the controls act on; nil makes them inert.
	Chrome Chrome
	// Controls are the names of the window controls (Windows and Linux).
	Controls WindowControlLabels
	// Maximized and FullScreen mirror the native window (refresh them from its
	// events); either turns the maximise control into "restore".
	Maximized, FullScreen bool
	// Busy disables the window controls (a caller-side operation in flight).
	Busy bool
	// OnError receives the error of a failed native window operation.
	OnError func(WindowAction, error)
	// Insets overrides c.TitleBar(): the room MyGo reports for the traffic
	// lights, zero in a headless window and in full screen. Tests inject it.
	Insets *ui.TitleBar
	Key    any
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
	left, right := TitleBarLeftPad(os, insets, p.FullScreen), float32(0)
	if os == Darwin {
		right = tokens.TitleBarMacPadRight
	}
	e := ui.Row(cc).Height(tokens.TitlebarHeight).MinHeight(tokens.TitlebarHeight).Shrink(0).AlignSelf(ui.Stretch).
		AlignItems(ui.Center).Gap(tokens.TitleBarContentGap).Padding(0, right, 0, left).
		Background(env.P.Surface).TextColor(env.P.Text).
		BorderWidth(0, 0, tokens.BorderWidth, 0).BorderColor(env.P.Border)
	if p.Label != "" {
		e = e.Role(ui.RoleBanner).Label(p.Label)
	}
	if !c.WindowActive() {
		e = e.Opacity(tokens.TitleBarInactiveAlpha)
	}
	busy := ui.Local(e, "window-busy", func() bool { return false })
	return e.Children(func() {
		// Leading: the lockup, part of the drag region (a double click zooms the window).
		ui.Row(c.Key("leading")).AlignSelf(ui.Stretch).AlignItems(ui.Center).Gap(tokens.TitleBarContentGap).
			MinWidth(0).Shrink(1).DragWindow().Children(func() {
			if p.Leading != nil {
				p.Leading()
			}
		})
		if p.Status != nil {
			p.Status()
		}
		ui.Box(c.Key("drag")).Grow(1).MinWidth(tokens.TitleBarDragMinWidth).AlignSelf(ui.Stretch).DragWindow()
		if p.Trailing != nil {
			ui.Row(c.Key("trailing")).Shrink(0).AlignItems(ui.Center).Gap(2).Children(p.Trailing)
		}
		if os != Darwin {
			ui.Box(c.Key("divider")).Size(tokens.TitleBarDividerW, tokens.TitleBarDividerH).Shrink(0).Background(env.P.Border).AccessHidden(true)
			windowControls(c, env, os, p, busy)
		}
	})
}

// windowControls draws minimise, maximise or restore, and close
// (docs/ui-spec.md 2.1): Windows three 46x31 buttons, Linux 32x28 with a gap
// of 2 and 6 of padding. The close button hovers the danger solid with white.
// While one operation runs a second is ignored and the three are disabled (the
// `changing` guard of the sibling product's bar).
func windowControls(c *ui.Context, env theme.Env, os OS, p TitleBarProps, busy *bool) {
	restored := p.Maximized || p.FullScreen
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
		button := func(key, label string, icon *ui.SVG, size float32, danger bool) bool {
			return BarButton(c, BarButtonProps{Key: key, AccessLabel: label, Tooltip: label, Icon: icon, IconSize: size,
				Width: w, Height: h, Danger: danger, DefaultCursor: true, Disabled: p.Busy || *busy}).Clicked()
		}
		if button("min", p.Controls.Minimize, IconMinus, tokens.WindowControlMinIcon, false) && p.Chrome != nil {
			runWindowAction(busy, p, ActionMinimize, p.Chrome.Minimize)
		}
		if button("max", maxLabel, maxIcon, maxSize, false) && p.Chrome != nil {
			runWindowAction(busy, p, ActionResize, func() error {
				if p.FullScreen {
					return p.Chrome.ToggleFullScreen()
				}
				return p.Chrome.ToggleMaximize()
			})
		}
		if button("close", p.Controls.Close, IconX, tokens.WindowControlCloseIcon, true) && p.Chrome != nil {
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
