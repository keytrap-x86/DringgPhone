package shell

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/vm"
)

// View is the root view of the main window. The first thing it does is the theme (every frame); it then drains what the hooks
// left, registers the shortcuts, and builds, from top to bottom: title bar, band, the incoming banner, the content (the split
// view: navigation, list, detail, with the call bar docked) and the dialogs.
func (w *Window) View(c *ui.Context) {
	env := w.themes.Apply(c)
	loc := w.loc
	w.ensureSnap()
	w.drain()
	width, _ := c.Size()
	w.surface = incomingSurface(w.snap.State)
	w.chipEl = ui.Element{} // set again by the title bar below, before the dialogs
	w.shortcuts(c, loc)
	w.autoDismiss(c)
	ui.Column(c).Fill().Background(env.P.Surface).TextColor(env.P.Text).ObserveInput(func(ev ui.InputEvent) { w.observeText(c, ev) }).Children(func() {
		w.titleBar(c, env, loc)
		w.bandArea(c, env, loc)
		if !w.surface {
			w.incomingBanner(c, env, loc, width)
		}
		w.content(c, env, loc, width)
	})
	w.dialogs(c, env, loc)
}

// incomingSurface: a call rings and no other call is live, so the full-surface card takes the content.
func incomingSurface(s *state.AppState) bool {
	live := s.LiveCalls()
	if len(live) == 0 {
		return false
	}
	for _, c := range live {
		if c.State != domain.CallIncoming {
			return false
		}
	}
	return true
}

// ---- title bar ----

func (w *Window) titleBar(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	chip := vm.ChipOf(loc, w.facts())
	mod := w.ModName()
	help := uistr.T(loc, uistr.ShortcutsOpen, i18n.A("shortcut", mod+"+/"))
	settings := loc.Tr(i18n.SettingsTooltip, i18n.A("shortcut", mod+"+,"))
	kit.TitleBar(c, kit.TitleBarProps{
		OS: w.os, Label: w.name, Wordmark: w.name, Chrome: w.chrome,
		Controls: kit.WindowControlLabels{
			Minimize: uistr.T(loc, uistr.WindowMinimize), Maximize: uistr.T(loc, uistr.WindowMaximize),
			Restore: uistr.T(loc, uistr.WindowRestore), Close: uistr.T(loc, uistr.WindowClose),
		},
		Leading: func() { kit.BrandBadge(c, tokens.TitleBarActionIcon+tokens.TitleBarContentGap) },
		Status: func(fit *kit.ChipFit) {
			r := kit.StatusChip(c, kit.StatusChipProps{Key: "chip", State: chip.State, Text: chip.Text, Detail: chip.Detail,
				AccessLabel: uistr.T(loc, uistr.ChipOpenLabel) + ": " + chip.Text, Chevron: true, Open: w.statusOpen, Fit: fit})
			w.chipEl = r.Element
			if r.Clicked() {
				w.statusOpen = !w.statusOpen
			}
		},
		Trailing: func() {
			if kit.BarButton(c, kit.BarButtonProps{Key: "help", AccessLabel: help, Tooltip: help, Icon: kit.IconCircleHelp,
				IconSize: tokens.TitleBarActionIcon, Width: tokens.TitleBarActionSize, Height: tokens.TitleBarActionSize}).Clicked() {
				w.shortcutsOpen = true
			}
			if kit.BarButton(c, kit.BarButtonProps{Key: "gear", AccessLabel: settings, Tooltip: settings, Icon: kit.IconSettings,
				IconSize: tokens.TitleBarActionIcon, Width: tokens.TitleBarActionSize, Height: tokens.TitleBarActionSize}).Clicked() {
				w.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings})
			}
		},
	})
}

func (w *Window) facts() vm.Facts {
	return vm.Facts{State: w.snap.State, Realtime: w.snap.Realtime, Meta: w.snap.Meta}
}

// ---- bands ----

// bandArea shows at most one band: the most urgent problem; the others are counted in it.
func (w *Window) bandArea(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	b, ok := vm.BandOf(loc, w.facts(), w.localErr)
	if !ok {
		return
	}
	p := kit.BandProps{Key: "band", Severity: b.Severity, Icon: b.Icon, Message: b.Message, Error: b.Detail, AccessLabel: b.Message}
	switch {
	case b.More > 0:
		p.ActionLabel = uistr.Tn(loc, uistr.BandMore, b.More)
	case b.Kind != vm.BandLastError:
		p.ActionLabel = uistr.T(loc, uistr.BandDetails)
	}
	if p.ActionLabel != "" {
		p.OnAction = func() { w.statusOpen = true }
	}
	if b.Dismissible {
		p.OnDismiss, p.DismissLabel = w.dismissError, loc.T(i18n.Dismiss)
	}
	kit.AnnouncementBand(c, p)
}

// ---- incoming ----

// incomingBanner is the pinned 80 DIP banner of the first ringing call while another call is live.
func (w *Window) incomingBanner(c *ui.Context, env theme.Env, loc i18n.Localizer, width float32) {
	b, ok := present.IncomingBanner(loc, w.snap.State, intents.AccountTitleIn).Get()
	if !ok {
		return
	}
	w.incomingCard(c, loc, b, kit.IncomingBanner, width)
}

// incomingCard draws a ringing call's card and sends Answer or Decline: only on the kit's guarded press, with the call's id.
func (w *Window) incomingCard(c *ui.Context, loc i18n.Localizer, b present.IncomingBannerPresentation, v kit.IncomingVariant, width float32) {
	p := vm.IncomingProps(loc, b, v, w.Rearm(b.Call))
	p.Key, p.Width = v, width
	// TakeFocus: the card takes the focus (once, the frame after the focus is on something that takes no text) so that a key held
	// or typed when the call arrives lands on nothing: not on the Hang up of the active call. A text field keeps the focus while
	// the user is typing in it. MyGo reports FocusTakesText false for a window without the keyboard: a call that rings in the
	// background therefore takes the focus too, which is the safe side (the card's own stop does nothing).
	p.TakeFocus = !c.FocusTakesText()
	r := kit.IncomingCallCard(c, p)
	switch {
	case r.Answer:
		w.Answer(b.Call)
	case r.Decline:
		w.HangUp(b.Call)
	case r.Open:
		w.Go(DestCalls)
	}
}

// surfaceView is the content while only incoming calls are live: the card of the first one, filling the pane, and the others as
// rows with Answer and Decline underneath (UI-091).
func (w *Window) surfaceView(c *ui.Context, env theme.Env, loc i18n.Localizer, f Frame) {
	b, ok := present.IncomingBanner(loc, w.snap.State, intents.AccountTitleIn).Get()
	if !ok {
		return
	}
	ui.Column(c.Key("surface")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		w.incomingCard(c, loc, b, kit.IncomingSurface, f.Width)
		rows := present.RowsBelowIncomingBanner(loc, w.snap.State)
		if len(rows) == 0 {
			return
		}
		ui.Column(c.Key("surface-rows")).AlignItems(ui.Stretch).Padding(vm.Pad).Gap(vm.GapSmall).Children(func() {
			for _, r := range rows {
				w.CallRow(c, env, f, r, RowOptions{Key: r.ID, Width: f.Width - 2*vm.Pad})
			}
		})
	})
}

// ---- content ----

func (w *Window) content(c *ui.Context, env theme.Env, loc i18n.Localizer, width float32) {
	dest := w.dests[w.cur]
	bar, hasBar := w.callBar(loc)
	ui.Column(c.Key("content")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		res := kit.SplitView(c, kit.SplitViewProps{
			Key: "split", Mode: &w.mode, ShowDetail: dest.ShowsDetail() && !w.surface,
			Nav: func(l kit.SplitLayout) {
				if l.Mode == kit.ModeCompact && hasBar {
					ui.Column(c.Key("dock")).AlignItems(ui.Stretch).Shrink(0).Children(func() {
						w.drawCallBar(c, bar, l.Width)
						w.nav(c, loc, l)
					})
					return
				}
				w.nav(c, loc, l)
			},
			List: func(l kit.SplitLayout) {
				w.layout = l
				f := w.paneFrame(l, l.ListWidth)
				if w.surface && l.Mode == kit.ModeCompact {
					w.surfaceView(c, env, loc, f)
					return
				}
				dest.List(c, env, loc, f)
			},
			Detail: func(l kit.SplitLayout) {
				w.layout = l
				f := w.paneFrame(l, l.DetailWidth)
				if w.surface {
					w.surfaceView(c, env, loc, f)
					return
				}
				dest.Detail(c, env, loc, f)
			},
		})
		w.layout = res.Layout
		if hasBar && res.Layout.Mode != kit.ModeCompact {
			w.drawCallBar(c, bar, res.Layout.Width)
		}
	})
}

func (w *Window) paneFrame(l kit.SplitLayout, width float32) Frame {
	return Frame{Snap: &w.snap, Now: w.clock(), Layout: l, Width: width, Svc: w}
}

// ---- navigation ----

func (w *Window) nav(c *ui.Context, loc i18n.Localizer, l kit.SplitLayout) {
	items := vm.NavItems(loc, w.snap.State)
	// Settings has no nav item (the gear of the title bar opens it): while it is the current destination no item looks chosen.
	// Any other destination is on the bar and is the chosen item.
	w.navSel = 0
	inBar := false
	for i, d := range NavDests {
		if d == w.cur {
			w.navSel, inBar = i, true
		}
	}
	r := kit.NavBar(c, kit.NavBarProps{Key: "nav", Items: items, Selected: &w.navSel, NoSelection: !inBar, Variant: l.NavVariant(), WindowWidth: l.Width,
		AccessLabel: uistr.T(loc, uistr.NavLabel)})
	pressed := r.Pressed
	if pressed < 0 && r.Changed {
		pressed = w.navSel // the arrows, Home and End move the choice of the tab list: the destination follows it
	}
	if pressed >= 0 && pressed < len(NavDests) {
		w.Go(NavDests[pressed])
	}
}

// ---- call bar ----

type callBarVM struct {
	vm.Bar
}

// callBar is the docked bar of the live call: shown on every destination but Calls, and not while the incoming surface fills the
// content.
func (w *Window) callBar(loc i18n.Localizer) (callBarVM, bool) {
	if w.cur == DestCalls || w.surface {
		return callBarVM{}, false
	}
	call, n, ok := vm.BarCall(w.snap.State)
	if !ok {
		return callBarVM{}, false
	}
	mute, _, _, _ := w.Hints()
	return callBarVM{vm.BarProps(loc, w.snap.State, call, n, w.clock(), vm.Hints{Mute: mute})}, true
}

func (w *Window) drawCallBar(c *ui.Context, b callBarVM, width float32) {
	p := b.Props
	p.Key, p.Width, p.Rearm = "callbar", width, w.Rearm(b.Call)
	r := kit.CallBar(c, p)
	switch {
	case r.HangUp:
		w.HangUp(b.Call)
	case r.Mute:
		w.ToggleMute(b.Call)
	case r.Open:
		w.Go(DestCalls)
	}
}

// ---- ended calls ----

// autoDismiss dismisses the ended calls the core says collapse on their own (an ordinary end, after
// present.EndedCollapseSeconds); failures, missed calls and unread transfer messages stay until the user dismisses them.
func (w *Window) autoDismiss(c *ui.Context) {
	now := w.clock()
	for _, call := range w.snap.State.CallList() {
		if call.State != domain.CallEnded || w.dismissing[call.ID] {
			continue
		}
		if cs, ok := w.snap.Consultation.Get(); ok && cs.Call == call.ID {
			continue // the consultation panel still needs this call: Return is how the user leaves it
		}
		pres := present.MakeCallCardPresentation(w.loc, call, domain.None[string]())
		secs, ok := pres.AutoDismissAfterSecs.Get()
		if !ok {
			continue
		}
		seen, known := w.endedSeen[call.ID]
		if !known {
			seen = now
			if t, ok := call.EndTime.Get(); ok {
				seen = t
			}
			w.endedSeen[call.ID] = seen
		}
		due := seen.PlusSecs(secs)
		if now.Millis() >= due.Millis() {
			w.dismissing[call.ID] = true
			w.DismissCall(call.ID)
			continue
		}
		c.After(msDuration(due.Millis() - now.Millis()))
	}
}

// ---- dialogs ----

func (w *Window) dialogs(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	w.quitDialog(c, loc)
	w.statusDialog(c, env, loc)
	w.shortcutDialog(c, loc)
}

// quitDialog is the confirmation of a quit while calls are live, from Snapshot.QuitPending: Cancel is the default.
func (w *Window) quitDialog(c *ui.Context, loc i18n.Localizer) {
	live := w.snap.QuitLive
	msg, button := present.QuitConfirmation(loc, live)
	cancel := func() {
		w.quitOpen = false
		w.core.CancelQuit()
	}
	r := kit.Dialog(c, kit.DialogProps{
		Open: &w.quitOpen, Key: "quit", Variant: kit.DialogSmall, Title: msg, Description: uistr.T(loc, uistr.QuitCancelHint),
		Body: func() {
			// stacked, full width: the label of the confirming button must never be cut at a narrow window
			ui.Column(c.Key("quit-buttons")).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
				if kit.Button(c, kit.ButtonProps{Key: "quit-cancel", Label: loc.T(i18n.Cancel), Variant: kit.VariantOutline, StrongFocus: true}).AutoFocus().Clicked() {
					cancel()
				}
				if kit.Button(c, kit.ButtonProps{Key: "quit-confirm", Label: button, Variant: kit.VariantDanger}).Clicked() {
					w.quitOpen = false
					w.core.ConfirmPendingQuit()
				}
			})
		},
	})
	if r.Closed != kit.CloseNone {
		cancel()
	}
}
