package settings

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// slowAfter is how long a save may take before the screen says the system may be waiting for the user (the credential store can
// show a dialog of its own).
const slowAfter = 2 * time.Second

// serverPlaceholder is an example of the server field, not a text to translate.
const serverPlaceholder = "sip.example.com[:port]"

// accountForm is the account form being edited: the choices and the identity in base (present.AccountForm), the text of the
// fields in strings the inputs edit in place, the typed password behind a pointer (so that a print of this struct shows an
// address, not text; Format below prints neither).
// formKey identifies the form being built, so that a new form starts with fresh inputs.
type formKey struct{ gen int }

type accountForm struct {
	// base holds the choices (transport, SRTP, opt-in, enabled) and the identity; its text fields and its password are empty
	// (build fills them in a copy).
	base present.AccountForm
	// initial is the form as it was opened, for "unsaved changes".
	initial present.AccountForm
	// id is the identity of a new account, fixed for this form so that a retry after a failed save cannot add a second one.
	id  domain.UUID
	gen int

	user, host, display, auth, proxy, expiry string
	pw                                       *string

	// touched are the fields the user changed: only those show a problem before a Save was refused.
	touched   map[present.AccountField]bool
	attempted bool
	optOpen   bool

	transportSel, srtpSel int

	saving  bool
	savedAt time.Time
	// emptied tells that a failed save cleared a password the user had typed.
	emptied bool
	err     domain.Option[domain.PresentableError]
}

func newForm(base present.AccountForm, id domain.UUID, gen int) *accountForm {
	pw := ""
	fm := &accountForm{base: base, id: id, gen: gen, pw: &pw, touched: map[present.AccountField]bool{},
		user: base.Username, host: base.Domain, display: base.DisplayName, auth: base.AuthUsername, proxy: base.OutboundProxy, expiry: base.Expiry}
	fm.base.Username, fm.base.Domain, fm.base.DisplayName, fm.base.AuthUsername, fm.base.OutboundProxy, fm.base.Expiry = "", "", "", "", "", ""
	fm.optOpen = fm.display != "" || fm.auth != "" || fm.proxy != "" || fm.expiry != ""
	fm.initial = fm.build()
	return fm
}

// Format prints a summary that holds no typed text.
func (fm accountForm) Format(s fmt.State, verb rune) {
	_, _ = fmt.Fprintf(s, "accountForm{editing: %t, saving: %t, password: %t}", fm.base.EditingID.IsSome(), fm.saving, *fm.pw != "")
}

// String and GoString are the same text.
func (fm accountForm) String() string   { return fmt.Sprint(fm) }
func (fm accountForm) GoString() string { return fmt.Sprint(fm) }

// build is the form as typed: the password wrapped in a Secret.
func (fm *accountForm) build() present.AccountForm {
	f := fm.base
	f.Username, f.Domain, f.DisplayName, f.AuthUsername, f.OutboundProxy, f.Expiry = fm.user, fm.host, fm.display, fm.auth, fm.proxy, fm.expiry
	f.Password = domain.NewSecret(*fm.pw)
	return f
}

// dirty reports unsaved changes.
func (fm *accountForm) dirty() bool { return !fm.build().Equal(fm.initial) }

// tlsOf is whether the engine can do TLS and, when it cannot, why.
func tlsOf(f shell.Frame, loc i18n.Localizer) (bool, domain.Option[string]) {
	return f.Snap.Meta.TLS.IsAvailable(), f.Snap.Meta.TLSUnavailableReason(loc)
}

// syncTLS keeps the TLS availability the form knows in step with the engine (it may start while the form is open).
func (fm *accountForm) syncTLS(f shell.Frame, loc i18n.Localizer) {
	avail, why := tlsOf(f, loc)
	fm.base.TLSAvailable, fm.base.TLSUnavailableReason = avail, why
	fm.initial.TLSAvailable, fm.initial.TLSUnavailableReason = avail, why
}

// shown is the problem of a field the screen shows now: after a refused Save, or once the field was touched. The transport problem
// is always shown (the form of a TLS account opened while TLS is unavailable must say why it cannot be saved).
func (fm *accountForm) shown(cur present.AccountForm, loc i18n.Localizer, field present.AccountField) (string, bool) {
	if !fm.attempted && !fm.touched[field] && field != present.FieldTransport {
		return "", false
	}
	p, ok := cur.Problem(loc, field).Get()
	return p, ok
}

// ---- view ----

func (d *Dest) formPane(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	fm := d.acc.form
	fm.syncTLS(f, loc)
	cur := fm.build()
	fm.transportSel, fm.srtpSel = int(cur.Transport), int(cur.Srtp)
	title := loc.T(i18n.AddAccount)
	if cur.EditingID.IsSome() {
		title = loc.T(i18n.EditAccount)
	}
	d.scroll(c, f, "form-scroll", func(inner float32) {
		ui.Column(c.Key(formKey{fm.gen})).AlignItems(ui.Stretch).Gap(vm.Gap).Role(ui.RoleGroup).Label(title).Children(func() {
			kit.Text(c, title, tokens.PageTitle).SingleLine().Role(ui.RoleHeading).Level(1)
			d.formActions(c, env, loc, fm, cur)
			if e, ok := fm.err.Get(); ok {
				msg := e.Detail
				if fm.emptied {
					msg += " " + tr(loc, kPasswordCleared)
				}
				kit.ErrorNotice(c, kit.NoticeProps{Key: "form-error", Severity: kit.NoticeError, Title: e.Title, Message: msg})
			}
			d.formIdentity(c, env, loc, fm, cur)
			d.formTransport(c, env, loc, fm, cur)
			d.formSRTP(c, env, loc, fm, cur)
			d.formOptional(c, env, loc, fm, cur)
		})
	})
}

// formActions are Cancel and Save, at the top so that Save never scrolls away; the reason Save is disabled sits under them.
func (d *Dest) formActions(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *accountForm, cur present.AccountForm) {
	ui.Column(c.Key("actions")).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
		ui.Row(c.Key("buttons")).AlignItems(ui.Center).Wrap().Gap(vm.GapSmall).Children(func() {
			if kit.Button(c, kit.ButtonProps{Key: "cancel", Label: loc.T(i18n.Cancel), Variant: kit.VariantOutline, Disabled: fm.saving}).Clicked() {
				d.closeForm(true)
			}
			label := loc.T(i18n.Save)
			if fm.saving {
				label = loc.T(i18n.Saving)
			}
			if kit.Button(c, kit.ButtonProps{Key: "save", Label: label, Icon: kit.IconCheck, Busy: fm.saving, Disabled: fm.saving || !cur.CanSave()}).Clicked() {
				d.submit(c, loc)
			}
		})
		switch {
		case fm.saving:
			if el := c.Now().Sub(fm.savedAt); el >= slowAfter {
				status(c, env, tr(loc, kSavingSlow))
			} else {
				c.After(slowAfter - el)
			}
		case !cur.CanSave():
			if r, ok := cur.SaveBlockedReason(loc).Get(); ok {
				status(c, env, tr(loc, kSaveHint, i18n.A("reason", r)))
			}
		}
	})
}

// field is a labelled text field with the problem line under it.
func (d *Dest) field(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *accountForm, cur present.AccountForm, id string,
	label string, required bool, value *string, placeholder string, af present.AccountField, p inputOpts) {
	problem, bad := fm.shown(cur, loc, af)
	ui.Column(c.Key(id)).AlignItems(ui.Stretch).Gap(tokens.DialFieldGap).Children(func() {
		text := label
		if required {
			text += " *"
		}
		kit.Text(c, text, tokens.FieldLabel)
		in := kit.Input(c, kit.InputProps{Key: "in", Value: value, Placeholder: placeholder, AccessLabel: label, Invalid: bad, Disabled: fm.saving,
			Password: p.password, NoSuggestions: true, AutoFocus: p.focus, MaxLength: p.max})
		if in.Changed() {
			fm.touched[af] = true
			fm.err = domain.None[domain.PresentableError]()
		}
		if in.Submitted() {
			d.submit(c, loc)
		}
		if bad {
			failure(c, env, problem)
		}
	})
}

type inputOpts struct {
	password, focus bool
	max             int
}

func (d *Dest) formIdentity(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *accountForm, cur present.AccountForm) {
	d.field(c, env, loc, fm, cur, "user", loc.T(i18n.UserName), true, &fm.user, loc.T(i18n.ExampleUsername), present.FieldUsername, inputOpts{focus: true})
	d.field(c, env, loc, fm, cur, "host", loc.T(i18n.ServerDomain), true, &fm.host, serverPlaceholder, present.FieldDomain, inputOpts{})
	// the password has no field of the form to be problematic: its rules are the placeholder's (saved or optional)
	d.field(c, env, loc, fm, cur, "password", loc.T(i18n.Password), false, fm.pw, cur.PasswordPlaceholder(loc), -1, inputOpts{password: true})
}

func (d *Dest) formTransport(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *accountForm, cur present.AccountForm) {
	all := domain.AllStoredTransports()
	opts := make([]kit.SegmentedOption, len(all))
	for i, t := range all {
		opts[i] = kit.SegmentedOption{Label: t.Label(), Disabled: !cur.IsTransportSelectable(t) || fm.saving}
	}
	problem, bad := fm.shown(cur, loc, present.FieldTransport)
	ui.Column(c.Key("transport")).AlignItems(ui.Stretch).Gap(tokens.DialFieldGap).Children(func() {
		kit.Text(c, loc.T(i18n.Transport), tokens.FieldLabel)
		if kit.Segmented(c, kit.SegmentedProps{Key: "transport", Options: opts, Selected: &fm.transportSel, AccessLabel: loc.T(i18n.Transport), Fill: true}).Changed {
			fm.base.Transport = all[fm.transportSel]
			fm.touched[present.FieldTransport] = true
			fm.err = domain.None[domain.PresentableError]()
		}
		sec := present.MakeSignallingSecurity(loc, cur.Transport)
		ui.Row(c.Key("security")).AlignItems(ui.Start).Gap(vm.GapSmall).Children(func() {
			icon := kit.IconLockKeyhole
			if !sec.IsEncrypted {
				icon = kit.IconLock
			}
			ui.Icon(c, icon).FontSize(tokens.ListRowIconSize).Shrink(0).TextColor(env.P.TextMuted)
			help(c, env, sec.Text).Grow(1).MinWidth(0)
		})
		switch {
		case bad:
			failure(c, env, problem)
		case !cur.TLSAvailable:
			status(c, env, cur.TLSUnavailableExplanation(loc))
		}
	})
}

func (d *Dest) formSRTP(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *accountForm, cur present.AccountForm) {
	all := domain.AllStoredSrtp()
	opts := make([]kit.SegmentedOption, len(all))
	for i, s := range all {
		opts[i] = kit.SegmentedOption{Label: s.Label(loc), Disabled: fm.saving}
	}
	problem, bad := fm.shown(cur, loc, present.FieldSrtp)
	ui.Column(c.Key("srtp")).AlignItems(ui.Stretch).Gap(tokens.DialFieldGap).Children(func() {
		kit.Text(c, loc.T(i18n.MediaEncryptionSrtp), tokens.FieldLabel)
		if kit.Segmented(c, kit.SegmentedProps{Key: "srtp", Options: opts, Selected: &fm.srtpSel, AccessLabel: loc.T(i18n.MediaEncryptionSrtp), Fill: true}).Changed {
			fm.base.Srtp = all[fm.srtpSel]
			fm.touched[present.FieldSrtp] = true
			fm.err = domain.None[domain.PresentableError]()
		}
		if cur.SRTPNeedsInsecureOptIn() {
			allow := fm.base.AllowInsecureSRTP
			if kit.Checkbox(c, kit.CheckboxProps{Key: "optin", Checked: &allow, Label: loc.T(i18n.AllowInsecureSrtp), Disabled: fm.saving, Invalid: bad}).Changed() {
				fm.base.AllowInsecureSRTP = allow
				fm.touched[present.FieldSrtp] = true
				fm.err = domain.None[domain.PresentableError]()
			}
			kit.ErrorNotice(c, kit.NoticeProps{Key: "srtp-warning", Severity: kit.NoticeWarning, Message: present.InsecureSRTPWarning(loc)})
		}
		if bad {
			failure(c, env, problem)
		}
	})
}

func (d *Dest) formOptional(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *accountForm, cur present.AccountForm) {
	if _, bad := fm.shownAny(cur, loc, present.FieldDisplayName, present.FieldAuthUsername, present.FieldOutboundProxy, present.FieldExpiry); bad {
		fm.optOpen = true
	}
	kit.Disclosure(c, kit.DisclosureProps{Key: "optional", Label: loc.T(i18n.Optional), Open: &fm.optOpen, Style: tokens.FieldLabel, Color: env.P.Text, Body: func() {
		ui.Column(c.Key("optional-fields")).AlignItems(ui.Stretch).Gap(vm.Gap).Padding(vm.GapSmall, 0, 0, 0).Children(func() {
			d.field(c, env, loc, fm, cur, "display", loc.T(i18n.DisplayName), false, &fm.display, loc.T(i18n.Optional), present.FieldDisplayName, inputOpts{})
			d.field(c, env, loc, fm, cur, "auth", loc.T(i18n.AuthenticationName), false, &fm.auth, loc.T(i18n.OptionalDefaultsToUserName), present.FieldAuthUsername, inputOpts{})
			d.field(c, env, loc, fm, cur, "proxy", loc.T(i18n.OutboundProxy), false, &fm.proxy, loc.T(i18n.Optional), present.FieldOutboundProxy, inputOpts{})
			d.field(c, env, loc, fm, cur, "expiry", loc.T(i18n.RegistrationExpirySeconds), false, &fm.expiry, loc.T(i18n.Default), present.FieldExpiry, inputOpts{max: 6})
		})
	}})
}

func (fm *accountForm) shownAny(cur present.AccountForm, loc i18n.Localizer, fields ...present.AccountField) (string, bool) {
	for _, f := range fields {
		if p, ok := fm.shown(cur, loc, f); ok {
			return p, true
		}
	}
	return "", false
}

// ---- saving ----

// submit saves the form: a form with problems reveals them and does nothing else; otherwise the settings and the password go to
// the core's SLOW lane, the password buffer is emptied at once, and the form stays (busy) until the core answers.
func (d *Dest) submit(c *ui.Context, loc i18n.Localizer) {
	fm := d.acc.form
	if fm == nil || fm.saving {
		return
	}
	cur := fm.build()
	if !cur.CanSave() {
		fm.attempted = true
		return
	}
	settings := cur.Settings(fm.id)
	password := domain.None[domain.Secret]()
	if !cur.Password.IsEmpty() {
		password = domain.Some(cur.Password)
	}
	fm.emptied = !cur.Password.IsEmpty()
	*fm.pw = ""
	fm.saving, fm.savedAt = true, c.Now()
	fm.err = domain.None[domain.PresentableError]()
	d.core.SaveAccount(settings, password, func(err error) {
		if d.acc.form != fm {
			// the form is gone (the account was deleted, another one was opened): a failure must still be seen
			if err != nil {
				d.svc.ShowError(err)
			}
			return
		}
		fm.saving = false
		if err != nil {
			fm.err = domain.Some(presentable(loc, i18n.ActionSaveAccount, err))
			return
		}
		d.dropForm()
	})
}
