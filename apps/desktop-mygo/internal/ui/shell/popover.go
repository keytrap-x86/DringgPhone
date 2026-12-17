package shell

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/realtime"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/vm"
)

// statusDialog is the panel the status chip opens: a kit.Popover anchored under the chip (non-modal: the page behind stays usable, Escape
// or a press outside closes it and the focus returns to the chip), or, in a window narrower than tokens.PopoverMinWindowWidth
// (kit.PopoverFits), a modal kit.Dialog: at 320 wide a popover would span 304 of the 320 DIPs with no room beside it, so the dialog's
// backdrop and focus trap serve better there. It lists the accounts with their registration state and notice (Edit, Try again),
// where the calls of each ring (this device, another one, with the choice) and the engine's state.
func (w *Window) statusDialog(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	width, _ := c.Size()
	if kit.PopoverFits(width) && w.chipEl.Valid() {
		w.statusPopover(c, env, loc)
		return
	}
	kit.ResetPopover(w.chipEl)
	w.statusNoRestore = false
	if !w.statusOpen {
		// a Dialog that is not open still has to be built once to notice its closing; Open is read by it
		_ = kit.Dialog(c, kit.DialogProps{Open: &w.statusOpen, Key: "status"})
		return
	}
	kit.Dialog(c, kit.DialogProps{
		Open: &w.statusOpen, Key: "status", Variant: kit.DialogGeneric, Title: uistr.T(loc, uistr.StatusTitle), CloseLabel: loc.T(i18n.Dismiss),
		Body: func() { w.statusBody(c, env, loc) },
	})
}

// statusPopover is the status panel as a popover under the chip, start-aligned (the chip sits at the start of the title bar; the
// popover moves into the window when it would leave it).
func (w *Window) statusPopover(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	noRestore := w.statusNoRestore
	kit.Popover(c, kit.PopoverProps{
		Open: &w.statusOpen, Key: "status-popover", Anchor: w.chipEl, AccessLabel: uistr.T(loc, uistr.StatusTitle),
		NoRestoreOnClose: noRestore,
		Body: func() {
			kit.Text(c, uistr.T(loc, uistr.StatusTitle), tokens.CardTitle).Role(ui.RoleHeading).Level(1)
			w.statusBody(c, env, loc)
		},
	})
	if !w.statusOpen {
		w.statusNoRestore = false
	}
}

// statusBody is the content of the status panel, in the popover and in the dialog: every current problem (vm.Issues: the last error,
// the engine, storage, TLS, the network; the failed accounts show in their own rows below with their actions), the accounts, and
// the engine's state. The band's "n more" leads here, so nothing it counted is missing.
func (w *Window) statusBody(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	accounts := vm.Accounts(loc, w.facts())
	engine := present.EngineStatusPresentation(loc, w.snap.State.Engine)
	var issues []vm.Band
	for _, b := range vm.Issues(loc, w.facts(), w.localErr) {
		if b.Kind != vm.BandRegistration {
			issues = append(issues, b)
		}
	}
	sp := vm.Space(env)
	ui.Column(c.Key("status-body")).AlignItems(ui.Stretch).Gap(sp.Gap).Children(func() {
		if len(issues) > 0 {
			ui.Column(c.Key("issues")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
				kit.Text(c, uistr.T(loc, uistr.StatusIssues), tokens.FieldLabel)
				for i, b := range issues {
					w.issueRow(c, env, loc, i, b)
				}
			})
			kit.Separator(c, kit.SeparatorProps{})
		}
		if len(accounts) == 0 {
			kit.Text(c, loc.T(i18n.NoAccountsYet), tokens.Body).TextColor(env.P.TextSecondary)
			if kit.Button(c, kit.ButtonProps{Key: "status-add", Label: loc.T(i18n.AddAccountEllipsis), Icon: kit.IconPlus, Variant: kit.VariantOutline}).Clicked() {
				w.statusNoRestore = true
				w.statusOpen = false
				w.OpenSettingsRequest(app.NavigationRequest{Kind: app.NavAddAccount})
			}
		}
		for _, a := range accounts {
			w.accountRow(c, env, loc, a)
		}
		kit.Separator(c, kit.SeparatorProps{})
		kit.Text(c, uistr.T(loc, uistr.StatusEngine, i18n.A("state", w.engineState(loc, engine))), tokens.FieldHelp).TextColor(env.P.TextSecondary)
	})
}

// engineState is the state word of the engine line ("ready", "starting…"): the line already names the engine.
func (w *Window) engineState(loc i18n.Localizer, _ present.StatePresentation) string {
	switch w.snap.State.Engine.Kind {
	case state.EngineRunning:
		return uistr.T(loc, uistr.EngineStateReady)
	case state.EngineStarting:
		return uistr.T(loc, uistr.EngineStateStarting)
	case state.EngineFailed:
		return uistr.T(loc, uistr.EngineStateFailed)
	}
	return uistr.T(loc, uistr.EngineStateStopped)
}

// issueRow is one problem of the panel: its icon, its message and detail, and Dismiss for the last error.
func (w *Window) issueRow(c *ui.Context, env theme.Env, loc i18n.Localizer, i int, b vm.Band) {
	col := env.P.Warning
	if b.Severity == kit.BandDanger {
		col = env.P.Danger
	}
	sp := vm.Space(env)
	ui.Row(c.Key(i)).AlignItems(ui.Start).Gap(sp.GapSmall).Children(func() {
		ui.Icon(c, b.Icon).FontSize(tokens.StateIconSize).Shrink(0).TextColor(col).AccessHidden(true)
		ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			kit.Text(c, b.Message, tokens.Body).Role(ui.RoleStatus)
			if b.Detail != "" {
				kit.Text(c, b.Detail, tokens.FieldHelp).TextColor(env.P.TextSecondary)
			}
		})
		if b.Dismissible && kit.Button(c, kit.ButtonProps{Key: "dismiss", Label: loc.T(i18n.Dismiss), Variant: kit.VariantOutline, Size: kit.SizeSm}).Clicked() {
			w.dismissError()
		}
	})
}

func (w *Window) accountRow(c *ui.Context, env theme.Env, loc i18n.Localizer, a vm.Account) {
	sp := vm.Space(env)
	ui.Column(c.Key(a.Profile)).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
		ui.Row(c.Key("head")).AlignItems(ui.Center).Gap(sp.GapSmall).Children(func() {
			kit.Text(c, a.Title, tokens.CardTitle).Grow(1).MinWidth(0)
			kit.Badge(c, kit.BadgeProps{Label: a.Pill.Text, Variant: a.PillVariant, Icon: a.PillIcon})
		})
		if n, ok := a.Notice.Get(); ok {
			kit.Text(c, n.Text, tokens.InlineNotice).TextColor(env.P.TextSecondary)
			if tech, ok := n.TechnicalDetail.Get(); ok && tech != "" {
				open := w.techOpen[a.Profile]
				kit.Disclosure(c, kit.DisclosureProps{
					Key:   "tech-" + a.Profile.String(),
					Label: loc.S(i18n.TechnicalDetails),
					Open:  &open,
					Body: func() {
						kit.Text(c, present.Sanitize(tech, 200), tokens.FieldHelp).TextColor(env.P.TextSecondary)
					},
				})
				if open != w.techOpen[a.Profile] {
					if w.techOpen == nil {
						w.techOpen = map[domain.UUID]bool{}
					}
					w.techOpen[a.Profile] = open
				}
			}
			ui.Row(c.Key("notice")).Wrap().Gap(sp.GapSmall).Children(func() {
				for _, act := range n.Actions {
					switch act {
					case present.NoticeEdit:
						if kit.Button(c, kit.ButtonProps{Key: "edit", Label: loc.T(i18n.EditEllipsis), AccessLabel: loc.Tr(i18n.EditAccountNamed, i18n.A("name", a.Title)),
							Variant: kit.VariantOutline, Size: kit.SizeSm}).Clicked() {
							w.statusNoRestore = true
							w.statusOpen = false
							var nav present.Navigation
							w.OpenSettings(nav.EditAccount(a.Profile))
						}
					case present.NoticeTryAgain:
						busy := w.retrying[a.Profile]
						if kit.Button(c, kit.ButtonProps{Key: "retry", Label: loc.T(i18n.TryAgain), AccessLabel: loc.Tr(i18n.TryAgainRegister, i18n.A("name", a.Title)),
							Variant: kit.VariantOutline, Size: kit.SizeSm, Disabled: busy, Busy: busy}).Clicked() && !busy {
							w.retryRegistration(a.Profile)
						}
					}
				}
			})
		}
		if a.Ring != nil {
			w.ringBlock(c, env, loc, a)
		}
	})
}

// retryRegistration asks the core to register the account again (SLOW lane); a failure is shown in the error band.
func (w *Window) retryRegistration(profile domain.UUID) {
	if w.retrying[profile] {
		return
	}
	w.retrying[profile] = true
	w.core.RetryRegistration(profile, func(err error) {
		delete(w.retrying, profile)
		w.ShowError(err)
	})
}

// ringBlock says where the calls of an account ring and offers the choice (UI-081..084).
func (w *Window) ringBlock(c *ui.Context, env theme.Env, loc i18n.Localizer, a vm.Account) {
	r := a.Ring
	sp := vm.Space(env)
	ui.Column(c.Key("ring")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
		text := r.Text
		if r.Pending {
			text += " · " + loc.T(i18n.SwitchingDevices)
		}
		kit.Text(c, text, tokens.FieldHelp).TextColor(env.P.TextSecondary)
		if r.Error != "" {
			kit.Text(c, r.Error, tokens.FieldError).TextColor(env.P.Danger)
		}
		ui.Row(c.Key("ring-actions")).Wrap().Gap(sp.GapSmall).Children(func() {
			if r.CanReceiveHere {
				if kit.Button(c, kit.ButtonProps{Key: "here", Label: loc.T(i18n.ReceiveCallsHere), Variant: kit.VariantOutline, Size: kit.SizeSm}).Clicked() {
					w.selectRealtime(a.Profile, realtime.ThisDevice)
				}
			}
			if r.CanAutomatic {
				if kit.Button(c, kit.ButtonProps{Key: "auto", Label: loc.T(i18n.AutomaticSelection), Variant: kit.VariantGhost, Size: kit.SizeSm}).Clicked() {
					w.selectRealtime(a.Profile, realtime.Automatic)
				}
			}
		})
	})
}

// selectRealtime chooses where the calls of an account ring (SLOW lane); the result shows in the next snapshots (Selection).
func (w *Window) selectRealtime(local domain.UUID, mode realtime.SelectionMode) {
	w.core.RealtimeSelect(local, mode, func(_ realtime.View, err error) {
		if err != nil {
			w.ShowError(err)
		}
	})
}
