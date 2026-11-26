package shell

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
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
	kit.Popover(c, kit.PopoverProps{
		Open: &w.statusOpen, Key: "status-popover", Anchor: w.chipEl, AccessLabel: uistr.T(loc, uistr.StatusTitle),
		Body: func() {
			kit.Text(c, uistr.T(loc, uistr.StatusTitle), tokens.CardTitle).Role(ui.RoleHeading).Level(1)
			w.statusBody(c, env, loc)
		},
	})
}

// statusBody is the content of the status panel, in the popover and in the dialog.
func (w *Window) statusBody(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	accounts := vm.Accounts(loc, w.facts())
	engine := present.EngineStatusPresentation(loc, w.snap.State.Engine)
	ui.Column(c.Key("status-body")).AlignItems(ui.Stretch).Gap(vm.Gap).Children(func() {
		if len(accounts) == 0 {
			kit.Text(c, loc.T(i18n.NoAccountsYet), tokens.Body).TextColor(env.P.TextSecondary)
			if kit.Button(c, kit.ButtonProps{Key: "status-add", Label: loc.T(i18n.AddAccountEllipsis), Icon: kit.IconPlus, Variant: kit.VariantOutline}).Clicked() {
				w.statusOpen = false
				w.OpenSettings(newAddAccountRequest())
			}
		}
		for _, a := range accounts {
			w.accountRow(c, env, loc, a)
		}
		kit.Separator(c, kit.SeparatorProps{})
		kit.Text(c, uistr.T(loc, uistr.StatusEngine, i18n.A("state", engine.Text)), tokens.FieldHelp).TextColor(env.P.TextSecondary)
	})
}

func newAddAccountRequest() present.NavigationRequest {
	var n present.Navigation
	return n.RequestAddAccount()
}

func (w *Window) accountRow(c *ui.Context, env theme.Env, loc i18n.Localizer, a vm.Account) {
	ui.Column(c.Key(a.Profile)).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
		ui.Row(c.Key("head")).AlignItems(ui.Center).Gap(vm.GapSmall).Children(func() {
			kit.Text(c, a.Title, tokens.CardTitle).Grow(1).MinWidth(0)
			kit.Badge(c, kit.BadgeProps{Label: a.Pill.Text, Variant: a.PillVariant, Icon: a.PillIcon})
		})
		if n, ok := a.Notice.Get(); ok {
			kit.Text(c, n.Text, tokens.InlineNotice).TextColor(env.P.TextSecondary)
			ui.Row(c.Key("notice")).Wrap().Gap(vm.GapSmall).Children(func() {
				for _, act := range n.Actions {
					switch act {
					case present.NoticeEdit:
						if kit.Button(c, kit.ButtonProps{Key: "edit", Label: loc.T(i18n.EditEllipsis), AccessLabel: loc.Tr(i18n.EditAccountNamed, i18n.A("name", a.Title)),
							Variant: kit.VariantOutline, Size: kit.SizeSm}).Clicked() {
							w.statusOpen = false
							var nav present.Navigation
							w.OpenSettings(nav.EditAccount(a.Profile))
						}
					case present.NoticeTryAgain:
						if kit.Button(c, kit.ButtonProps{Key: "retry", Label: loc.T(i18n.TryAgain), AccessLabel: loc.Tr(i18n.TryAgainRegister, i18n.A("name", a.Title)),
							Variant: kit.VariantOutline, Size: kit.SizeSm}).Clicked() {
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
	w.core.RetryRegistration(profile, func(err error) { w.ShowError(err) })
}

// ringBlock says where the calls of an account ring and offers the choice (UI-081..084).
func (w *Window) ringBlock(c *ui.Context, env theme.Env, loc i18n.Localizer, a vm.Account) {
	r := a.Ring
	ui.Column(c.Key("ring")).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
		text := r.Text
		if r.Pending {
			text += " · " + loc.T(i18n.SwitchingDevices)
		}
		kit.Text(c, text, tokens.FieldHelp).TextColor(env.P.TextSecondary)
		if r.Error != "" {
			kit.Text(c, r.Error, tokens.FieldError).TextColor(env.P.Danger)
		}
		ui.Row(c.Key("ring-actions")).Wrap().Gap(vm.GapSmall).Children(func() {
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
