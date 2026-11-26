package settings

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// accounts is the view state of the Accounts pane.
type accounts struct {
	// form is the account form being edited, nil while the list shows.
	form *accountForm

	// del is the account the delete confirmation asks about; delBusy while the deletion runs.
	del     domain.UUID
	delOpen bool
	delBusy bool
	// guardOpen is the "discard your changes?" question of a form with unsaved changes.
	guardOpen bool

	// err is the failure of a list action (enable, try again, delete), until dismissed.
	err domain.Option[domain.PresentableError]

	toggles  map[domain.UUID]*enableSwitch
	retrying map[domain.UUID]bool
}

// enableSwitch is the enable switch of one account.
type enableSwitch struct {
	on bool
	fl flag
}

func (a *accounts) toggle(id domain.UUID) *enableSwitch {
	if a.toggles == nil {
		a.toggles = map[domain.UUID]*enableSwitch{}
	}
	t := a.toggles[id]
	if t == nil {
		t = &enableSwitch{}
		a.toggles[id] = t
	}
	return t
}

// presentable turns an error of the core into what is shown; it never contains typed text.
func presentable(loc i18n.Localizer, action i18n.Msg, err error) domain.PresentableError {
	if p, ok := intents.Presentable(err); ok {
		return domain.NewPresentableError(present.Sanitize(p.Title, 120), present.Sanitize(p.Detail, 300))
	}
	return domain.NewPresentableError(domain.FailedTitle(loc, action), present.Sanitize(err.Error(), 300))
}

// observeAccounts follows the profiles: a form of an account that is gone closes, the TLS availability the form shows follows the
// engine, what is kept for an account that is gone is dropped.
func (d *Dest) observeAccounts(f shell.Frame) {
	profiles := map[domain.UUID]bool{}
	for _, p := range f.Snap.State.Profiles {
		profiles[p.ID()] = true
	}
	for id := range d.acc.toggles {
		if !profiles[id] {
			delete(d.acc.toggles, id)
		}
	}
	for id := range d.acc.retrying {
		if !profiles[id] {
			delete(d.acc.retrying, id)
		}
	}
	if fm := d.acc.form; fm != nil {
		if id, ok := fm.base.EditingID.Get(); ok && !profiles[id] && !fm.saving {
			d.dropForm()
		} else {
			fm.syncTLS(f, d.svc.Loc())
		}
	}
	if d.acc.delOpen && !profiles[d.acc.del] {
		d.acc.delOpen = false
	}
}

// ---- opening and closing the form ----

func (d *Dest) openNew(f shell.Frame) {
	fm := newForm(present.NewAccountForm(tlsOf(f, d.svc.Loc())), d.ids.NewUUID(), d.nextGen())
	d.showForm(fm)
}

func (d *Dest) openEdit(f shell.Frame, profile domain.UUID) {
	for _, p := range f.Snap.State.Profiles {
		if p.ID() == profile {
			avail, why := tlsOf(f, d.svc.Loc())
			d.showForm(newForm(present.EditingAccountForm(p.Settings, avail, why), domain.UUID{}, d.nextGen()))
			return
		}
	}
}

func (d *Dest) nextGen() int {
	d.formSeq++
	return d.formSeq
}

func (d *Dest) showForm(fm *accountForm) {
	d.dropForm()
	d.acc.delOpen, d.acc.guardOpen = false, false
	d.acc.form = fm
	d.paneSet = true
	d.inPane = true
}

// dropForm closes the form at once and empties the password buffer.
func (d *Dest) dropForm() {
	if fm := d.acc.form; fm != nil {
		*fm.pw = ""
	}
	d.acc.form, d.acc.guardOpen = nil, false
}

// closeForm closes the form; with guard, a form with unsaved changes asks first.
func (d *Dest) closeForm(guard bool) {
	fm := d.acc.form
	if fm == nil {
		return
	}
	if fm.saving {
		return // the answer of the core is still to come: closing now would lose a failure
	}
	if guard && fm.dirty() {
		d.acc.guardOpen = true
		return
	}
	d.dropForm()
}

// ---- the list ----

func (d *Dest) accountsPane(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	if d.acc.form != nil {
		d.formPane(c, env, loc, f)
		return
	}
	facts := vm.Facts{State: f.Snap.State, Realtime: f.Snap.Realtime, Meta: f.Snap.Meta}
	list := vm.Accounts(loc, facts)
	d.scroll(c, f, "accounts-scroll", func(inner float32) {
		d.header(c, env, loc, f, present.SettingsPaneAccounts.Title(loc))
		d.storageNotices(c, env, loc, f)
		if e, ok := d.acc.err.Get(); ok {
			kit.ErrorNotice(c, kit.NoticeProps{Key: "accounts-error", Severity: kit.NoticeError, Title: e.Title, Message: e.Detail,
				OnDismiss: func() { d.acc.err = domain.None[domain.PresentableError]() }, DismissLabel: loc.T(i18n.Dismiss)})
		}
		if len(list) == 0 {
			kit.EmptyState(c, kit.EmptyStateProps{Key: "accounts-empty", Icon: kit.IconUserRoundX, Title: uistr.T(loc, uistr.ChipNoAccount),
				Body: loc.T(i18n.AddSipAccountHint),
				Action: func() {
					if kit.Button(c, kit.ButtonProps{Key: "add", Label: loc.T(i18n.AddAccountEllipsis), Icon: kit.IconPlus}).Clicked() {
						d.openNew(f)
					}
				}})
		}
		for _, a := range list {
			d.accountCard(c, env, loc, f, a)
		}
		if len(list) > 0 {
			if kit.Button(c, kit.ButtonProps{Key: "add", Label: loc.T(i18n.AddAccountEllipsis), Icon: kit.IconPlus}).AlignSelf(ui.Start).Clicked() {
				d.openNew(f)
			}
		}
		if f.Snap.Realtime.Enrolled {
			help(c, env, loc.T(i18n.RealtimeAutomatic))
			if f.Snap.Realtime.Connected {
				help(c, env, loc.T(i18n.RealtimeConnected))
			} else {
				help(c, env, loc.T(i18n.RealtimeDisconnected))
			}
		}
	})
}

// storageNotices say where the accounts are kept when that is not the database: the issue the core found, or session-only.
func (d *Dest) storageNotices(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	m := f.Snap.Meta
	switch {
	case len(m.StorageIssues) > 0:
		iss := m.StorageIssues[0]
		kit.ErrorNotice(c, kit.NoticeProps{Key: "storage-issue", Severity: kit.NoticeWarning, Title: present.Sanitize(iss.Title, 120), Message: present.Sanitize(iss.Detail, 300)})
	case m.Persistence.IsUnavailable():
		kit.ErrorNotice(c, kit.NoticeProps{Key: "storage-unavailable", Severity: kit.NoticeWarning, Title: loc.T(i18n.DatabaseNotOpened),
			Message: loc.Tr(i18n.DatabaseNotOpenedDetail, i18n.A("reason", present.Sanitize(m.Persistence.Reason(), 200)))})
	case m.AccountStorageMode == store.StorageSessionOnly && f.Snap.State.Engine.Kind == state.EngineRunning:
		kit.ErrorNotice(c, kit.NoticeProps{Key: "storage-session", Severity: kit.NoticeInfo, Message: loc.T(i18n.NoDatabaseSessionOnly)})
	}
}

// accountCard is one account: its title and address, the registration pill with its notice, where the calls ring, the enable
// switch, Edit and Delete.
func (d *Dest) accountCard(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, a vm.Account) {
	var profile state.AccountProfile
	for _, p := range f.Snap.State.Profiles {
		if p.ID() == a.Profile {
			profile = p
		}
	}
	address := present.Sanitize(profile.Settings.Username+"@"+profile.Settings.Domain, 160)
	kit.Card(c, kit.CardProps{Variant: kit.CardFlush, Label: loc.Tr(i18n.TitleCommaStatus, i18n.A("title", a.Title), i18n.A("status", a.Pill.Text)), Key: a.Profile}, func() {
		ui.Column(c.Key("in")).AlignItems(ui.Stretch).Padding(vm.Pad).Gap(vm.GapSmall).Children(func() {
			ui.Row(c.Key("head")).AlignItems(ui.Center).Wrap().Gap(vm.GapSmall).Children(func() {
				ui.Column(c.Key("names")).Grow(1).MinWidth(0).Children(func() {
					kit.Text(c, a.Title, tokens.CardTitle)
					if address != "@" && address != a.Title {
						help(c, env, address)
					}
				})
				kit.Badge(c, kit.BadgeProps{Key: "pill", Label: a.Pill.Text, Variant: a.PillVariant, Icon: a.PillIcon})
			})
			if det, ok := a.Pill.Detail.Get(); ok && det != "" && a.PillVariant == kit.BadgeDestructive {
				help(c, env, present.Sanitize(det, 200))
			}
			if n, ok := a.Notice.Get(); ok {
				d.registrationNotice(c, env, loc, a, n)
			}
			if r := a.Ring; r != nil {
				text := r.Text
				if r.Pending {
					text += " · " + loc.T(i18n.SwitchingDevices)
				}
				status(c, env, text)
				if r.Error != "" {
					failure(c, env, r.Error)
				}
			}
			d.accountActions(c, env, loc, f, a, profile)
		})
	})
}

func (d *Dest) registrationNotice(c *ui.Context, env theme.Env, loc i18n.Localizer, a vm.Account, n present.RegistrationNotice) {
	ui.Column(c.Key("notice")).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
		kit.Text(c, n.Text, tokens.InlineNotice).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
		for _, act := range n.Actions {
			// Edit is the row's own button below: the notice's would be the same control twice.
			if act != present.NoticeTryAgain {
				continue
			}
			busy := d.acc.retrying[a.Profile]
			if kit.Button(c, kit.ButtonProps{Key: "retry", Label: loc.T(i18n.TryAgain), AccessLabel: loc.Tr(i18n.TryAgainRegister, i18n.A("name", a.Title)),
				Variant: kit.VariantOutline, Size: kit.SizeSm, Busy: busy, Disabled: busy, Icon: kit.IconRefreshCw}).AlignSelf(ui.Start).Clicked() {
				d.retry(loc, a.Profile)
			}
		}
	})
}

// retry registers the account again (the enable intent: SLOW lane).
func (d *Dest) retry(loc i18n.Localizer, id domain.UUID) {
	if d.acc.retrying == nil {
		d.acc.retrying = map[domain.UUID]bool{}
	}
	if d.acc.retrying[id] {
		return
	}
	d.acc.retrying[id] = true
	d.core.SetAccountEnabled(true, id, func(err error) {
		delete(d.acc.retrying, id)
		if err != nil {
			d.acc.err = domain.Some(presentable(loc, i18n.ActionRegister, err))
		}
	})
}

func (d *Dest) accountActions(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, a vm.Account, p state.AccountProfile) {
	ui.Row(c.Key("actions")).AlignItems(ui.Center).Wrap().Gap(vm.GapSmall).Children(func() {
		sw := d.acc.toggle(a.Profile)
		on := sw.fl.value(p.Settings.Enabled)
		sw.on = on
		ui.Row(c.Key("enable")).AlignItems(ui.Center).Gap(vm.GapSmall).Grow(1).Children(func() {
			kit.Text(c, tr(loc, kEnabled), tokens.Body)
			if kit.Toggle(c, kit.ToggleProps{Key: "t", On: &sw.on, AccessLabel: tr(loc, kEnabled) + ": " + a.Title}).Changed() {
				sw.fl.set(sw.on)
				d.core.SetAccountEnabled(sw.on, a.Profile, func(err error) {
					sw.fl.done()
					if err != nil {
						d.acc.err = domain.Some(presentable(loc, i18n.ActionRegister, err))
					}
				})
			}
		})
		if kit.Button(c, kit.ButtonProps{Key: "edit", Label: loc.T(i18n.EditEllipsis), AccessLabel: loc.Tr(i18n.EditNamed, i18n.A("name", a.Title)),
			Variant: kit.VariantOutline, Size: kit.SizeSm, Icon: kit.IconPencil}).Clicked() {
			d.openEdit(f, a.Profile)
		}
		if kit.Button(c, kit.ButtonProps{Key: "delete", Label: loc.T(i18n.DeleteEllipsis), AccessLabel: loc.Tr(i18n.DeleteNamed, i18n.A("name", a.Title)),
			Variant: kit.VariantOutline, Size: kit.SizeSm, Icon: kit.IconTrash2}).Clicked() {
			d.acc.del, d.acc.delOpen = a.Profile, true
		}
	})
}

// ---- confirmations ----

// dialogs builds the confirmations after the content they cover (a Dialog that is not open is built once to notice its closing).
func (d *Dest) dialogs(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	d.deleteDialog(c, loc, f)
	d.guardDialog(c, loc)
}

func (d *Dest) deleteDialog(c *ui.Context, loc i18n.Localizer, f shell.Frame) {
	if !d.acc.delOpen {
		_ = kit.Dialog(c, kit.DialogProps{Open: &d.acc.delOpen, Key: "delete"})
		return
	}
	name := ""
	for _, p := range f.Snap.State.Profiles {
		if p.ID() == d.acc.del {
			name = present.Sanitize(p.Settings.Title(), 120)
		}
	}
	r := kit.Dialog(c, kit.DialogProps{
		Open: &d.acc.delOpen, Key: "delete", Variant: kit.DialogSmall, Title: loc.Tr(i18n.DeleteNamedQuestion, i18n.A("name", name)),
		Description: loc.Tr(i18n.DeleteAccountConfirm, i18n.A("name", name)),
		Body: func() {
			ui.Column(c.Key("delete-buttons")).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
				if kit.Button(c, kit.ButtonProps{Key: "delete-cancel", Label: loc.T(i18n.Cancel), Variant: kit.VariantOutline, StrongFocus: true, Disabled: d.acc.delBusy}).AutoFocus().Clicked() {
					d.acc.delOpen = false
				}
				if kit.Button(c, kit.ButtonProps{Key: "delete-confirm", Label: loc.T(i18n.Delete), AccessLabel: loc.Tr(i18n.DeleteNamed, i18n.A("name", name)),
					Variant: kit.VariantDanger, Busy: d.acc.delBusy, Disabled: d.acc.delBusy}).Clicked() {
					d.confirmDelete(loc)
				}
			})
		},
	})
	if r.Closed != kit.CloseNone {
		d.acc.delOpen = false
	}
}

// confirmDelete deletes the account (the database row, the engine account and the saved password) on the SLOW lane.
func (d *Dest) confirmDelete(loc i18n.Localizer) {
	if d.acc.delBusy {
		return
	}
	id := d.acc.del
	d.acc.delBusy = true
	d.core.DeleteAccount(id, func(err error) {
		d.acc.delBusy, d.acc.delOpen = false, false
		if err != nil {
			d.acc.err = domain.Some(presentable(loc, i18n.ActionDeleteAccount, err))
			return
		}
		if fm := d.acc.form; fm != nil && fm.base.EditingID == domain.Some(id) {
			d.dropForm()
		}
	})
}

func (d *Dest) guardDialog(c *ui.Context, loc i18n.Localizer) {
	if !d.acc.guardOpen {
		_ = kit.Dialog(c, kit.DialogProps{Open: &d.acc.guardOpen, Key: "guard"})
		return
	}
	r := kit.Dialog(c, kit.DialogProps{
		Open: &d.acc.guardOpen, Key: "guard", Variant: kit.DialogSmall, Title: tr(loc, kDiscardTitle), Description: tr(loc, kDiscardBody),
		Body: func() {
			ui.Column(c.Key("guard-buttons")).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
				if kit.Button(c, kit.ButtonProps{Key: "guard-keep", Label: tr(loc, kDiscardKeep), Variant: kit.VariantOutline, StrongFocus: true}).AutoFocus().Clicked() {
					d.acc.guardOpen = false
				}
				if kit.Button(c, kit.ButtonProps{Key: "guard-discard", Label: tr(loc, kDiscardConfirm), Variant: kit.VariantDanger}).Clicked() {
					d.dropForm()
				}
			})
		},
	})
	if r.Closed != kit.CloseNone {
		d.acc.guardOpen = false
	}
}
