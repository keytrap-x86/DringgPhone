package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/realtime"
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
	// delWas: the question was open in the last frame; refocusDel: it closed without deleting, the Delete button of that account takes
	// the keyboard when it is built next (the screen's own focus, so no request outlives a button that is gone).
	delWas     bool
	refocusDel domain.UUID
	hasRefocus bool
	delBusy    bool
	// guardOpen is the "discard your changes?" question of a form with unsaved changes.
	guardOpen bool
	// pending is the request (add or edit another account) that arrived while a form with changes was open or being saved: it waits
	// for the answer of the guard (or the end of the save) and runs only if the form is discarded.
	pending func(shell.Frame)
	// opener is the control that opened the form; refocus is where the focus goes once the form is closed (consumed by the list).
	opener, refocus opener
	// removed is the notice that the account of the form was removed while it was open (dismissed by the user).
	removed string

	// err is the failure of a list action (enable, try again, delete), until dismissed.
	err domain.Option[domain.PresentableError]

	toggles  map[domain.UUID]*enableSwitch
	retrying map[domain.UUID]bool
	techOpen map[domain.UUID]bool
}

// opener names the control that opened an account form.
type opener struct {
	kind    openerKind
	profile domain.UUID
}

type openerKind uint8

const (
	openedByNone openerKind = iota
	openedByAdd
	openedByEdit
)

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

// presentable turns an error of the core into what is shown; it never contains typed text: every occurrence of a secret the caller
// passes (the password of the save that failed) is replaced by the redaction mark BEFORE the text is cut to its display length (a cut
// could leave a part of the secret that no longer matches). The empty secret is skipped (replacing "" would corrupt the text).
func presentable(loc i18n.Localizer, action i18n.Msg, err error, secrets ...domain.Secret) domain.PresentableError {
	hide := func(s string) string {
		for _, sec := range secrets {
			if t := sec.Reveal(); t != "" {
				s = strings.ReplaceAll(s, t, domain.RedactedText)
			}
		}
		return s
	}
	if p, ok := intents.Presentable(err); ok {
		return domain.NewPresentableError(present.Sanitize(hide(p.Title), 120), present.Sanitize(hide(p.Detail), 300))
	}
	return domain.NewPresentableError(domain.FailedTitle(loc, action), present.Sanitize(hide(err.Error()), 300))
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
			// the account is gone (deleted elsewhere): the form cannot be saved any more. It closes, and says why: a form that
			// vanishes without a word loses what the user typed without an explanation.
			d.acc.removed = present.Sanitize(fm.title, 120)
			d.dropForm()
			d.acc.refocus = opener{}
			d.runPending(f)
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
	d.showForm(fm, opener{kind: openedByAdd})
}

func (d *Dest) openEdit(f shell.Frame, profile domain.UUID) {
	for _, p := range f.Snap.State.Profiles {
		if p.ID() == profile {
			avail, why := tlsOf(f, d.svc.Loc())
			fm := newForm(present.EditingAccountForm(p.Settings, avail, why), domain.UUID{}, d.nextGen())
			fm.title = p.Settings.Title()
			park := d.core.ParkSettings(profile)
			fm.park.code, fm.park.slots, fm.park.initial = park.Template, park.Slots, park
			fm.pickup.code = d.core.PickupCode(profile)
			fm.pickup.initial = fm.pickup.code
			fm.pickup.alone = d.core.PickupAlone(profile)
			fm.pickup.initialAlone = fm.pickup.alone
			fm.pbxOpen = fm.park.code != "" || fm.park.slots != "" || fm.pickup.code != "" || fm.pickup.alone
			d.showForm(fm, opener{kind: openedByEdit, profile: profile})
			return
		}
	}
}

// requestForm is a request to open the form of an account or an empty one that comes from outside the list (the status popover, the
// Dial empty state). The form already open for the same thing stays as it is; a form with changes is never dropped without asking:
// the discard question comes first and the request waits for its answer (or for the end of a save in flight).
func (d *Dest) requestForm(f shell.Frame, r opener) {
	open := func(f shell.Frame) {
		if r.kind == openedByAdd {
			d.openNew(f)
		} else {
			d.openEdit(f, r.profile)
		}
	}
	fm := d.acc.form
	switch {
	case fm == nil:
		open(f)
	case r.kind == openedByAdd && fm.base.EditingID.IsNone(), r.kind == openedByEdit && fm.base.EditingID == domain.Some(r.profile):
		// that form is open already
	case fm.saving:
		d.acc.pending = open
	case fm.dirty():
		d.acc.pending, d.acc.guardOpen = open, true
	default:
		d.dropForm()
		open(f)
	}
}

// runPending runs the request that waited for the form to go.
func (d *Dest) runPending(f shell.Frame) {
	if p := d.acc.pending; p != nil {
		d.acc.pending = nil
		p(f)
	}
}

func (d *Dest) nextGen() int {
	d.formSeq++
	return d.formSeq
}

func (d *Dest) showForm(fm *accountForm, by opener) {
	d.dropForm()
	d.acc.delOpen, d.acc.guardOpen = false, false
	d.acc.form, d.acc.opener, d.acc.refocus = fm, by, opener{}
	d.acc.removed = ""
	d.paneSet = true
	d.inPane = true
}

// dropForm closes the form at once and drops the password buffer (see clearPassword for what that guarantees); the focus goes back
// to the control that opened it.
func (d *Dest) dropForm() {
	if fm := d.acc.form; fm != nil {
		*fm.pw = ""
		d.acc.refocus = d.acc.opener
	}
	d.acc.form, d.acc.guardOpen = nil, false
}

// leaveForm is what happens to a form that stays while its pane is not shown (another pane, Settings left): the password is dropped
// and must be typed again, the rest is kept.
func (d *Dest) leaveForm() {
	if fm := d.acc.form; fm != nil && !fm.saving {
		fm.clearPassword()
	}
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
	// where the focus goes now that the form is closed: the Edit button of its account, else Add account (once)
	rf := d.acc.refocus
	d.acc.refocus = opener{}
	found := false
	for _, a := range list {
		found = found || (rf.kind == openedByEdit && rf.profile == a.Profile)
	}
	focusAdd := rf.kind == openedByAdd || (rf.kind == openedByEdit && !found)
	d.scroll(c, f, "accounts-scroll", func(inner float32) {
		d.header(c, env, loc, f, present.SettingsPaneAccounts.Title(loc))
		d.storageNotices(c, env, loc, f)
		if d.acc.removed != "" {
			kit.ErrorNotice(c, kit.NoticeProps{Key: "removed", Severity: kit.NoticeWarning, Message: tr(loc, kRemoved, i18n.A("name", d.acc.removed)),
				OnDismiss: func() { d.acc.removed = "" }, DismissLabel: loc.T(i18n.Dismiss)})
		}
		if e, ok := d.acc.err.Get(); ok {
			kit.ErrorNotice(c, kit.NoticeProps{Key: "accounts-error", Severity: kit.NoticeError, Title: e.Title, Message: e.Detail,
				OnDismiss: func() { d.acc.err = domain.None[domain.PresentableError]() }, DismissLabel: loc.T(i18n.Dismiss)})
		}
		if len(list) == 0 {
			kit.EmptyState(c, kit.EmptyStateProps{Key: "accounts-empty", Icon: kit.IconUserRoundX, Title: uistr.T(loc, uistr.ChipNoAccount),
				Body: loc.T(i18n.AddSipAccountHint),
				Action: func() {
					add := kit.Button(c, kit.ButtonProps{Key: "add", Label: loc.T(i18n.AddAccountEllipsis), Icon: kit.IconPlus})
					add = kit.Probe(c, "add-account", add)
					if focusAdd {
						add.Focus()
					}
					if add.Clicked() {
						d.openNew(f)
					}
				}})
		}
		for index, a := range list {
			d.accountCard(c, env, loc, f, a, rf.kind == openedByEdit && rf.profile == a.Profile)
			if index == 0 {
				kit.AliasProbe(c, "account-delete-0", "account-delete-"+a.Profile.String())
			}
		}
		if len(list) > 0 {
			add := kit.Button(c, kit.ButtonProps{Key: "add", Label: loc.T(i18n.AddAccountEllipsis), Icon: kit.IconPlus}).AlignSelf(ui.Start)
			add = kit.Probe(c, "add-account", add)
			if focusAdd {
				add.Focus()
			}
			if add.Clicked() {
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
func (d *Dest) accountCard(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, a vm.Account, focusEdit bool) {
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
			// where the calls ring, always: the master device, "this device", none, or unknown while the link is down (as the Rust list)
			help(c, env, masterCaption(loc, f.Snap.Realtime, a.Profile))
			if r := a.Ring; r != nil {
				text := r.Text
				// "Calls ring here" repeats the caption above when it already says "(this device)": it stays only when it adds
				// something (the device is being switched, or the switch failed)
				if text == loc.T(i18n.CallsRingHere) && masterIsThisDevice(f.Snap.Realtime, a.Profile) {
					text = ""
				}
				if r.Pending {
					if text != "" {
						text += " · "
					}
					text += loc.T(i18n.SwitchingDevices)
				}
				if text != "" {
					status(c, env, text)
				}
				if r.Error != "" {
					failure(c, env, r.Error)
				}
			}
			d.accountActions(c, env, loc, f, a, profile, focusEdit)
		})
	})
}

func (d *Dest) registrationNotice(c *ui.Context, env theme.Env, loc i18n.Localizer, a vm.Account, n present.RegistrationNotice) {
	ui.Column(c.Key("notice")).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
		kit.Text(c, n.Text, tokens.InlineNotice).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
		if tech, ok := n.TechnicalDetail.Get(); ok && tech != "" {
			open := d.acc.techOpen[a.Profile]
			icon := kit.IconChevronRight
			if open {
				icon = kit.IconChevronDown
			}
			if kit.Button(c, kit.ButtonProps{
				Key:     "tech-details",
				Label:   loc.S(i18n.TechnicalDetails),
				Variant: kit.VariantGhost,
				Size:    kit.SizeSm,
				Icon:    icon,
			}).AlignSelf(ui.Start).Clicked() {
				if d.acc.techOpen == nil {
					d.acc.techOpen = map[domain.UUID]bool{}
				}
				d.acc.techOpen[a.Profile] = !open
			}
			if open {
				help(c, env, present.Sanitize(tech, 200))
			}
		}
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

func (d *Dest) accountActions(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, a vm.Account, p state.AccountProfile, focusEdit bool) {
	ui.Row(c.Key("actions")).AlignItems(ui.Center).Wrap().Gap(vm.GapSmall).Children(func() {
		sw := d.acc.toggle(a.Profile)
		on := sw.fl.value(p.Settings.Enabled)
		sw.on = on
		ui.Row(c.Key("enable")).AlignItems(ui.Center).Gap(vm.GapSmall).Grow(1).Children(func() {
			kit.Text(c, tr(loc, kEnabled), tokens.Body)
			if kit.Toggle(c, kit.ToggleProps{Key: "t", On: &sw.on, AccessLabel: tr(loc, kEnableNamed, i18n.A("title", a.Title))}).Changed() {
				sw.fl.set(sw.on)
				d.core.SetAccountEnabled(sw.on, a.Profile, func(err error) {
					sw.fl.done()
					if err != nil {
						d.acc.err = domain.Some(presentable(loc, i18n.ActionRegister, err))
					}
				})
			}
		})
		edit := kit.Button(c, kit.ButtonProps{Key: "edit", Label: loc.T(i18n.EditEllipsis), AccessLabel: loc.Tr(i18n.EditNamed, i18n.A("name", a.Title)),
			Variant: kit.VariantOutline, Size: kit.SizeSm, Icon: kit.IconPencil})
		if focusEdit {
			edit.Focus()
		}
		if edit.Clicked() {
			d.openEdit(f, a.Profile)
		}
		del := kit.Button(c, kit.ButtonProps{Key: "delete", Label: loc.T(i18n.DeleteEllipsis), AccessLabel: loc.Tr(i18n.DeleteNamed, i18n.A("name", a.Title)),
			Variant: kit.VariantDestructive, Size: kit.SizeSm, Icon: kit.IconTrash2})
		del = kit.Probe(c, "account-delete-"+a.Profile.String(), del)
		if d.acc.hasRefocus && d.acc.refocusDel == a.Profile {
			d.acc.hasRefocus = false
			del.Focus()
		}
		if del.Clicked() && !vm.Ringing(f.Snap.State, f.Snap.Handoff) { // a ringing call's card is never covered
			d.acc.del, d.acc.delOpen = a.Profile, true
		}
	})
}

// ---- confirmations ----

// dialogs builds the confirmations after the content they cover (a Dialog that is not open is built once to notice its closing).
func (d *Dest) dialogs(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	d.deleteDialog(c, loc, f)
	d.guardDialog(c, loc, f)
}

func (d *Dest) deleteDialog(c *ui.Context, loc i18n.Localizer, f shell.Frame) {
	// No Opener: after a confirmed delete the Delete button is gone with its account, and MyGo returns the keyboard to the button
	// that had it when the question is cancelled.
	if !d.acc.delOpen {
		_ = kit.Dialog(c, kit.DialogProps{Open: &d.acc.delOpen, Key: "delete"})
		if d.acc.delWas && !d.acc.delBusy {
			d.acc.refocusDel, d.acc.hasRefocus = d.acc.del, true
		}
		d.acc.delWas = false
		return
	}
	d.acc.delWas = true
	name := ""
	for _, p := range f.Snap.State.Profiles {
		if p.ID() == d.acc.del {
			name = present.Sanitize(p.Settings.Title(), 120)
		}
	}
	r := kit.Dialog(c, kit.DialogProps{
		Open: &d.acc.delOpen, Key: "delete", Variant: kit.DialogSmall, Title: loc.Tr(i18n.DeleteNamedQuestion, i18n.A("name", name)),
		Description: loc.Tr(i18n.DeleteAccountConfirm, i18n.A("name", name)),
		Actions: func() {
			if kit.Button(c, kit.ButtonProps{Key: "delete-cancel", Label: loc.T(i18n.Cancel), Variant: kit.VariantOutline, StrongFocus: true, Disabled: d.acc.delBusy}).AutoFocus().Clicked() {
				d.acc.delOpen = false
			}
			if kit.Probe(c, "confirm-delete", kit.Button(c, kit.ButtonProps{Key: "delete-confirm", Label: loc.T(i18n.Delete), AccessLabel: loc.Tr(i18n.DeleteNamed, i18n.A("name", name)),
				Variant: kit.VariantDestructive, Busy: d.acc.delBusy, Disabled: d.acc.delBusy})).Clicked() {
				d.confirmDelete(loc)
			}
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

func (d *Dest) guardDialog(c *ui.Context, loc i18n.Localizer, f shell.Frame) {
	// while a call rings the question is held back (its card is never covered); it shows when the call is answered or over.
	// No Opener: the screen moves the focus itself when the question closes (dropForm hands it to the control that opened the form,
	// Keep editing leaves it where MyGo restores it).
	open := d.acc.guardOpen && !vm.Ringing(f.Snap.State, f.Snap.Handoff)
	r := kit.Dialog(c, kit.DialogProps{
		Open: &open, Key: "guard", Variant: kit.DialogSmall, Title: tr(loc, kDiscardTitle), Description: tr(loc, kDiscardBody),
		Actions: func() {
			if kit.Button(c, kit.ButtonProps{Key: "guard-keep", Label: tr(loc, kDiscardKeep), Variant: kit.VariantOutline, StrongFocus: true}).AutoFocus().Clicked() {
				d.acc.guardOpen, d.acc.pending = false, nil
			}
			if kit.Button(c, kit.ButtonProps{Key: "guard-discard", Label: tr(loc, kDiscardConfirm), Variant: kit.VariantDestructive}).Clicked() {
				d.dropForm()
				d.runPending(f)
			}
		},
	})
	if r.Closed != kit.CloseNone && d.acc.guardOpen && !vm.Ringing(f.Snap.State, f.Snap.Handoff) {
		d.acc.guardOpen, d.acc.pending = false, nil
	}
}

// masterCaption is "Master device: {name}": the device that receives the calls of the account, as the Rust list says it. Unknown
// while the realtime link is down; "No device available" when it is up and no device is chosen; "{name} (this device)" for this one.
func masterCaption(loc i18n.Localizer, rt realtime.View, profile domain.UUID) string {
	name := loc.T(i18n.Unknown)
	if rt.Connected {
		name = loc.T(i18n.MasterNone)
		if m, ok := masterOf(rt, profile); ok {
			name = present.SanitizeDeviceName(m.Name)
			if own, has := rt.InstallationID.Get(); has && own == m.InstallationID {
				name = loc.Tr(i18n.MasterThisDevice, i18n.A("name", name))
			}
		}
	}
	return loc.Tr(i18n.MasterDevice, i18n.A("name", name))
}

// masterIsThisDevice reports whether the master caption of the account names this device.
func masterIsThisDevice(rt realtime.View, profile domain.UUID) bool {
	if !rt.Connected {
		return false
	}
	m, ok := masterOf(rt, profile)
	if !ok {
		return false
	}
	own, has := rt.InstallationID.Get()
	return has && own == m.InstallationID
}

// masterOf is the master of the hosted account linked to the local account, when the observation names one.
func masterOf(rt realtime.View, profile domain.UUID) (realtime.Master, bool) {
	o, ok := rt.Observation.Get()
	if !ok {
		return realtime.Master{}, false
	}
	for _, l := range rt.Links {
		if l.ClientAccountID != profile.String() {
			continue
		}
		for _, a := range o.Accounts {
			if a.AccountID == l.ID {
				return a.Master.Get()
			}
		}
	}
	return realtime.Master{}, false
}
