package shell

import (
	"strconv"
	"strings"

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
	w.ensureSnap()
	env := w.themes.ApplyWith(c, w.snap.CompactMode)
	kit.BeginProbes(c, w.probes)
	loc := w.loc
	w.drain()
	width, height := c.Size()
	w.winH = height
	w.textFocus = c.FocusTakesText() // for observeText, whose callback runs outside a frame
	w.surface = incomingSurface(w.snap.State)
	w.chipEl = ui.Element{} // set again by the title bar below, before the dialogs
	w.cardBuilds = 0
	w.shortcuts(c, loc)
	w.autoDismiss(c)
	ui.Column(c).Fill().Background(env.P.Surface).TextColor(env.P.Text).ObserveInput(func(ev ui.InputEvent) { w.observeText(c, ev) }).Children(func() {
		w.titleBar(c, env, loc)
		w.bandArea(c, env, loc)
		if !w.surface && !w.hostsIncoming() {
			w.incomingBanner(c, env, loc, width)
		}
		if !w.hostsIncoming() {
			w.takeOver(c, env, loc, width)
		}
		w.content(c, env, loc, width)
	})
	w.dialogs(c, env, loc)
	w.cardBuildsLast = w.cardBuilds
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
	help := uistr.T(loc, uistr.ShortcutsOpen, i18n.A("shortcut", w.Caps(mod, "/")))
	settings := loc.Tr(i18n.SettingsTooltip, i18n.A("shortcut", w.Caps(mod, ",")))
	kit.TitleBar(c, kit.TitleBarProps{
		OS: w.os, Label: w.name, Wordmark: w.name, Version: w.version, Chrome: w.chrome,
		Controls: kit.WindowControlLabels{
			Minimize: uistr.T(loc, uistr.WindowMinimize), Maximize: uistr.T(loc, uistr.WindowMaximize),
			Restore: uistr.T(loc, uistr.WindowRestore), Close: uistr.T(loc, uistr.WindowClose),
		},
		Leading: func() { kit.BrandBadge(c, tokens.TitlebarBadgeSize) },
		Status: func(fit *kit.ChipFit) {
			r := kit.StatusChip(c, kit.StatusChipProps{Key: "chip", State: chip.State, Text: chip.Text, Detail: chip.Detail,
				AccessLabel: uistr.T(loc, uistr.ChipAccessLabel, i18n.A("state", chip.Text)), Chevron: true, Open: w.statusOpen, Fit: fit})
			w.chipEl = r.Element
			if r.Clicked() {
				w.toggleStatus()
			}
		},
		Trailing: func() {
			if kit.BarButton(c, kit.BarButtonProps{Key: "help", AccessLabel: help, Tooltip: help, Icon: kit.IconCircleHelp,
				IconSize: tokens.TitleBarActionIcon, Width: tokens.TitleBarActionSize, Height: tokens.TitleBarActionSize}).Clicked() {
				w.openShortcuts()
			}
			if kit.Probe(c, "open-settings", kit.BarButton(c, kit.BarButtonProps{Key: "gear", AccessLabel: settings, Tooltip: settings, Icon: kit.IconSettings,
				IconSize: tokens.TitleBarActionIcon, Width: tokens.TitleBarActionSize, Height: tokens.TitleBarActionSize})).Clicked() {
				w.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings})
			}
		},
	})
}

func formatTitleBarVersion(raw string) string {
	v := strings.TrimSpace(present.Sanitize(raw, 40))
	if v == "" {
		return ""
	}
	if strings.HasPrefix(v, "v") || strings.HasPrefix(v, "V") {
		return "v" + v[1:]
	}
	if v[0] >= '0' && v[0] <= '9' {
		return "v" + v
	}
	return v
}

func (w *Window) facts() vm.Facts {
	return vm.Facts{State: w.snap.State, Realtime: w.snap.Realtime, Meta: w.snap.Meta}
}

// ---- bands ----

// bandArea shows at most two bands: the last error of an intent first (the user did something and it failed; it is dismissible) and
// the most urgent status problem after it, or the problem alone. The last band counts the problems that are not shown ("n more",
// each failed account one) and opens the status panel, which lists all of them (vm.Issues).
func (w *Window) bandArea(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	bands := vm.Bands(loc, w.facts(), w.localErr)
	for i, b := range bands {
		p := kit.BandProps{Key: "band" + string(rune('0'+i)), Severity: b.Severity, Icon: b.Icon, Message: b.Message, Error: b.Detail, AccessLabel: b.Message}
		switch {
		case b.More > 0:
			p.ActionLabel = uistr.Tn(loc, uistr.BandMore, b.More)
		case b.Kind != vm.BandLastError:
			p.ActionLabel = uistr.T(loc, uistr.BandDetails)
		}
		if p.ActionLabel != "" {
			p.OnAction = w.openStatus
		}
		if b.Dismissible {
			p.OnDismiss, p.DismissLabel = w.dismissError, loc.T(i18n.Dismiss)
		}
		kit.AnnouncementBand(c, p)
	}
}

// ---- incoming ----

// incomingBanner is the pinned 80 DIP banner of the first ringing call while another call is live, and under it the count of the
// other ringing calls (a press opens Calls, where each has its row). A press on the banner's body opens Calls too.
func (w *Window) incomingBanner(c *ui.Context, env theme.Env, loc i18n.Localizer, width float32) {
	b, ok := present.IncomingBanner(loc, w.snap.State, intents.AccountTitleIn).Get()
	if !ok {
		return
	}
	w.incomingCard(c, loc, b, kit.IncomingBanner, width, formPlain)
	w.moreRinging(c, env, loc, b.Call, true)
}

// moreRinging says how many OTHER calls ring besides the one the card shows. On the banner it is a button to the Calls
// destination (every ringing call has its row there); on the surface, where the rows are below, a plain line.
func (w *Window) moreRinging(c *ui.Context, env theme.Env, loc i18n.Localizer, shown domain.CallID, button bool) {
	n := vm.OtherRinging(w.snap.State, shown)
	if n == 0 {
		return
	}
	sp := vm.Space(env)
	text := uistr.Tn(loc, uistr.IncomingOthers, n)
	ui.Row(c.Key("more-ringing")).AlignSelf(ui.Stretch).AlignItems(ui.Center).Padding(sp.GapSmall, sp.Pad).Background(env.P.CallRingingSoft).Children(func() {
		if !button {
			kit.Text(c, text, tokens.CallState).TextColor(env.P.CallRinging).Role(ui.RoleStatus)
			return
		}
		if kit.Button(c, kit.ButtonProps{Key: "more-ringing-open", Label: text, AccessLabel: text + ", " + uistr.T(loc, uistr.IncomingOthersOpen),
			Icon: kit.IconPhoneIncoming, Variant: kit.VariantGhost, Size: kit.SizeSm}).Clicked() {
			w.Go(DestCalls)
		}
	})
}

// hostedPopupMin is the window width from which the quit dialog hosts the popup form of the incoming card.
const hostedPopupMin = 400

// cardForm is how a card is drawn besides the plain banner and surface.
type cardForm uint8

const (
	formPlain cardForm = iota
	// formHosted: inside the quit confirmation (the page behind does not draw it), so a press on its body opens nothing.
	formHosted
	// formShort: the banner form without its address, above a body that writes the caller in full (surfaceShort).
	formShort
)

// incomingCard draws a ringing call's card and sends Answer or Decline: only on the kit's guarded press, with the call's id.
func (w *Window) incomingCard(c *ui.Context, loc i18n.Localizer, b present.IncomingBannerPresentation, v kit.IncomingVariant, width float32, form cardForm) {
	w.cardBuilds++
	p := vm.IncomingProps(loc, b, v, w.Rearm(b.Call))
	p.Key, p.Width = v, width
	switch form {
	case formHosted:
		// in the quit dialog the card is the popup form (name on two lines, labelled buttons side by side), whose address would be cut at
		// its end: the whole address is drawn under it instead (callerBlock); the accessible name already carries it
		p.Variant, p.Key, p.Address, p.NoOpen = kit.IncomingPopup, "hosted", "", true
		if ww, _ := c.Size(); ww < hostedPopupMin {
			// the popup's two labelled buttons need about 330 DIPs: narrower, the banner's icon buttons, with no text of their own (cut
			// to "Appel…" and "Bob…" in a dialog this narrow): the caller is written whole under the card (callerBlock)
			p.Variant, p.NoText = kit.IncomingBanner, true
		}
	case formShort:
		p.Key, p.Address = "short", ""
	}
	// TakeFocus: the card takes the focus (once, the frame after the focus is on something that takes no text) so that a key held
	// or typed when the call arrives lands on nothing: not on the Hang up of the active call. A text field keeps the focus while
	// the user is typing in it. MyGo reports FocusTakesText false for a window without the keyboard: a call that rings in the
	// background therefore takes the focus too, which is the safe side (the card's own stop does nothing).
	p.TakeFocus = !c.FocusTakesText()
	p.Latch = &w.latch
	r := kit.IncomingCallCard(c, p)
	if v == kit.IncomingSurface && form == formPlain && r.Rect.H > 0 {
		w.surfNeed = surfaceNeed{call: b.Call, width: width, h: r.Rect.H}
	}
	switch {
	case r.Answer:
		w.Answer(b.Call)
	case r.Decline:
		w.HangUp(b.Call)
	case r.Open && form != formHosted:
		w.Go(DestCalls)
	}
}

// surfaceNeed is the height the full incoming card of a call took the last time it was drawn, at that width.
type surfaceNeed struct {
	call  domain.CallID
	width float32
	h     float32
}

// surfaceView is the content while only incoming calls are live: the card of the first one, filling the pane, and the others as
// rows with Answer and Decline underneath (UI-091). When the card (measured in the previous frame) is taller than the pane, or
// other calls ring too in a compact pane, the short form takes its place: the buttons first, pinned at the top, the caller written in
// full under them in a body that scrolls.
func (w *Window) surfaceView(c *ui.Context, env theme.Env, loc i18n.Localizer, f Frame) {
	b, ok := present.IncomingBanner(loc, w.snap.State, intents.AccountTitleIn).Get()
	if !ok || w.hostsIncoming() {
		return
	}
	rows := present.RowsBelowIncomingBanner(loc, w.snap.State)
	if w.surfaceTooTall(b.Call, f) || (f.Compact() && len(rows) > 0) {
		w.surfaceShort(c, env, loc, f, b, rows)
		return
	}
	ui.Column(c.Key("surface")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		w.incomingCard(c, loc, b, kit.IncomingSurface, f.Width, formPlain)
		w.moreRinging(c, env, loc, b.Call, false)
		if len(rows) == 0 {
			return
		}
		sp := vm.Space(env)
		ui.Column(c.Key("surface-rows")).AlignItems(ui.Stretch).Padding(sp.Pad).Gap(sp.GapSmall).Children(func() {
			for _, r := range rows {
				w.CallRow(c, env, f, r, RowOptions{Key: r.ID, Width: f.Width - 2*sp.Pad})
			}
		})
	})
}

// surfaceTooTall: the full card of this call, as measured the last time it was drawn at this width, does not fit the pane.
func (w *Window) surfaceTooTall(call domain.CallID, f Frame) bool {
	n := w.surfNeed
	return n.h > 0 && n.call == call && n.width == f.Width && f.Height > 0 && n.h > f.Height+1
}

// surfaceShort is the incoming surface of a pane too short for the full card: Decline and Answer (the banner form of the card,
// without its address, which would be cut) pinned above a scrolling body with the caller's name and the WHOLE address, the account,
// the count of the other ringing calls and their rows.
func (w *Window) surfaceShort(c *ui.Context, env theme.Env, loc i18n.Localizer, f Frame, b present.IncomingBannerPresentation, rows []present.CallRowPresentation) {
	ui.Column(c.Key("surface-short")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		w.incomingCard(c, loc, b, kit.IncomingBanner, f.Width, formShort)
		sp := vm.Space(env)
		kit.ScrollArea(c, kit.ScrollProps{}, func() {
			ui.Column(c.Key("short-body")).AlignItems(ui.Stretch).Padding(sp.Pad).Gap(sp.GapSmall).Children(func() {
				w.callerBlock(c, env, b, true, true)
				w.moreRinging(c, env, loc, b.Call, false)
				for _, r := range rows {
					w.CallRow(c, env, f, r, RowOptions{Key: r.ID, Width: f.Width - 2*sp.Pad})
				}
			})
		}).Grow(1).MinHeight(0)
	})
}

// callerBlock writes who is calling in full where the card had to cut it: the name (two lines at most, when the card's own is cut)
// and the whole address wrapped on up to three lines: the domain is what tells a caller from a look-alike.
func (w *Window) callerBlock(c *ui.Context, env theme.Env, b present.IncomingBannerPresentation, name, account bool) {
	if name && !account {
		// the hosted card without text: the label that says it is a ringing call comes with the name
		kit.Text(c, w.loc.T(i18n.IncomingCall), tokens.CallState).TextColor(env.P.CallRinging).TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0).AccessHidden(true)
	}
	if name {
		kit.Text(c, b.Caller, tokens.CallerName).TextAlign(ui.Center).MaxLines(2).AlignSelf(ui.Stretch).MinWidth(0).AccessHidden(true)
	}
	if addr := vm.AddressLine(b.URI, b.Caller); addr != "" {
		kit.Text(c, addr, tokens.CallerNumber).TextColor(env.P.TextSecondary).MaxLines(3).TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0).AccessHidden(true)
	}
	if a, ok := b.Account.Get(); ok && account {
		kit.Text(c, w.loc.Tr(i18n.ToAccount, i18n.A("account", a)), tokens.CallCaption).TextColor(env.P.TextSecondary).TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0).AccessHidden(true)
	}
}

// ---- content ----

func (w *Window) content(c *ui.Context, env theme.Env, loc i18n.Localizer, width float32) {
	dest := w.dests[w.cur]
	bar, hasBar := w.callBar(loc)
	col := ui.Column(c.Key("content")).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
	if h := col.Bounds().H; h > 0 {
		w.contentH = h
	}
	col.Children(func() {
		w.toneLine(c, env, loc)
		w.heldNoticeLine(c, env, loc)
		w.handoffNotice(c, env, loc)
		if w.fullWidth(c, env, loc, dest, width) {
			if hasBar {
				w.drawCallBar(c, bar, width)
			}
			return
		}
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

// fullWidth builds a destination that asked for the whole content area (FullWidther) beside the navigation, in the medium and wide
// layouts, and reports whether it did. The mode keeps its hysteresis (w.mode is updated here as SplitView would).
func (w *Window) fullWidth(c *ui.Context, env theme.Env, loc i18n.Localizer, dest Destination, width float32) bool {
	fw, ok := dest.(FullWidther)
	if !ok || w.surface {
		return false
	}
	mode := kit.ModeFor(width, w.mode)
	if mode == kit.ModeCompact || !fw.FullWidth(w.paneFrame(w.layout, w.layout.DetailWidth)) {
		return false
	}
	w.mode = mode
	nav, _, _ := kit.SplitWidthsCompact(width, mode, env.Compact)
	l := kit.SplitLayout{Mode: mode, Width: width, NavWidth: nav, DetailWidth: width - nav}
	w.layout = l
	ui.Row(c.Key("full")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		w.nav(c, loc, l)
		ui.Column(c.Key("full-detail")).Grow(1).Shrink(1).MinWidth(0).MinHeight(0).Clip().Children(func() {
			dest.Detail(c, env, loc, w.paneFrame(l, l.DetailWidth))
		})
	})
	return true
}

func (w *Window) paneFrame(l kit.SplitLayout, width float32) Frame {
	return Frame{Snap: &w.snap, Now: w.clock(), Layout: l, Width: width, Height: w.paneHeight(l), Svc: w}
}

// toneLine is the brief confirmation of a tone sent by a bare digit while the focus was on a control that takes no text: the keypad
// of the Calls and Dial destinations flashes the key; a line at the top of the content, on every destination, says what was sent.
func (w *Window) toneLine(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	if w.tone == "" {
		return
	}
	if w.toneAt.IsZero() {
		w.toneAt = c.Now()
	}
	if left := tokens.CopiedConfirmation - c.Now().Sub(w.toneAt); left > 0 {
		c.After(left)
		sp := vm.Space(env)
		ui.Row(c.Key("tone-line")).AlignSelf(ui.Stretch).Justify(ui.Center).Padding(sp.GapSmall, sp.Pad).Background(env.P.Surface).Children(func() {
			kit.Text(c, uistr.T(loc, uistr.ToneSent, i18n.A("tone", w.tone)), tokens.FieldHelp).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
		})
		return
	}
	w.tone = ""
}

// heldNoticeLine is the short notice that a move was not made because a call rings ("Finish or decline the call first."): the move
// is dropped, the user asks again when the call is done. It goes away by itself (tokens.MoveNoticeDuration), and with the call's end.
func (w *Window) heldNoticeLine(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	if !w.noticeHeld {
		return
	}
	if w.noticeAt.IsZero() {
		w.noticeAt = c.Now()
	}
	if left := tokens.MoveNoticeDuration - c.Now().Sub(w.noticeAt); left > 0 {
		c.After(left)
		sp := vm.Space(env)
		ui.Row(c.Key("held-notice")).AlignSelf(ui.Stretch).Justify(ui.Center).Padding(sp.GapSmall, sp.Pad).Background(env.P.CallRingingSoft).Children(func() {
			kit.Text(c, uistr.T(loc, uistr.MoveHeldCall), tokens.FieldHelp).TextColor(env.P.Text).Role(ui.RoleStatus).TextAlign(ui.Center)
		})
		return
	}
	w.noticeHeld = false
}

// ---- navigation ----

func (w *Window) nav(c *ui.Context, loc i18n.Localizer, l kit.SplitLayout) {
	items := vm.NavItems(loc, w.snap.State)
	items[0].Probe = "nav-dial"
	// a destination may put a count on its own item (Badger); the shell's own badges (live calls, missed calls) stay as they are
	for i, d := range NavDests {
		if b, ok := w.dests[d].(Badger); ok && items[i].Badge == 0 && !items[i].Ringing {
			if n, label := b.Badge(&w.snap); n > 0 {
				items[i].Badge = n
				if label != "" {
					items[i].AccessLabel = label
				}
			}
		}
	}
	// Settings has no nav item (the gear of the title bar opens it): while it is the current destination no item looks chosen.
	// Any other destination is on the bar and is the chosen item.
	// Dial and Calls share the phone item.
	var inBar bool
	w.navSel, inBar = NavIndex(w.cur)
	r := kit.NavBar(c, kit.NavBarProps{Key: "nav", Items: items, Selected: &w.navSel, NoSelection: !inBar, Variant: l.NavVariant(), WindowWidth: l.Width,
		AccessLabel: uistr.T(loc, uistr.NavLabel)})
	pressed := r.Pressed
	if pressed < 0 && r.Changed {
		pressed = w.navSel // the arrows, Home and End move the choice of the tab list: the destination follows it
	}
	if pressed >= 0 && pressed < len(NavDests) {
		w.Go(w.navTarget(NavDests[pressed]))
	}
}

// navTarget is the destination an item of the navigation leads to: its own, and for the phone item the calls or the dialler
// (phoneDest).
func (w *Window) navTarget(d DestID) DestID {
	if d == DestDial {
		return w.phoneDest()
	}
	return d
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
	p.HangUpProbe = "hang-up-" + strconv.FormatUint(uint64(b.Call), 10)
	p.Key, p.Width, p.Rearm, p.Latch = "callbar", width, w.Rearm(b.Call), &w.latch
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
	w.quitDialog(c, env, loc)
	w.statusDialog(c, env, loc)
	w.shortcutDialog(c, loc)
}
