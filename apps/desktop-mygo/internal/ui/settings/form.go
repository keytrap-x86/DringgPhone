package settings

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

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
	touched      map[present.AccountField]bool
	attempted    bool
	advancedOpen bool
	pbxOpen      bool

	transportSel, srtpSel int

	saving bool
	err    domain.Option[domain.PresentableError]

	// title is the name of the account being edited (for the notice that says it was removed).
	title string
	// retype is the persistent "the password must be typed again" state. It is set whenever a password the user typed is dropped
	// (a save that was sent, leaving the form, switching pane): the field is then empty although the user believes it is not, and
	// saving would silently create the account without a password or keep the old one. It blocks Save and submit, is shown on the
	// password field itself, survives every other edit, and ends only when the user types in the password field again, uses the
	// visible "keep the saved password" / "continue without a password" action, or the save succeeds (the form closes).
	retype bool
	// focus is the field the next frame gives the keyboard focus to, once ("" none): a field id of this file, or "save".
	focus string
	// park are the "Move calls between devices" fields (move.go).
	park parkFields
	// pickup is the "Call pickup code" field (pickup.go).
	pickup pickupField
}

// fieldPassword stands for the password field where an AccountField is expected: the form has no validation problem for it.
const fieldPassword present.AccountField = -1

func newForm(base present.AccountForm, id domain.UUID, gen int) *accountForm {
	pw := ""
	fm := &accountForm{base: base, id: id, gen: gen, pw: &pw, touched: map[present.AccountField]bool{},
		user: base.Username, host: base.Domain, display: base.DisplayName, auth: base.AuthUsername, proxy: base.OutboundProxy, expiry: base.Expiry}
	fm.base.Username, fm.base.Domain, fm.base.DisplayName, fm.base.AuthUsername, fm.base.OutboundProxy, fm.base.Expiry = "", "", "", "", "", ""
	fm.advancedOpen = base.Transport != domain.StoredUDP || base.Srtp != domain.StoredSrtpDisabled || base.AllowInsecureSRTP || fm.auth != "" || fm.proxy != "" || fm.expiry != ""
	fm.initial = fm.build()
	return fm
}

// Format prints a summary that holds no typed text.
func (fm accountForm) Format(s fmt.State, verb rune) {
	_, _ = fmt.Fprintf(s, "accountForm{editing: %t, saving: %t, password: %t, retype: %t}", fm.base.EditingID.IsSome(), fm.saving, *fm.pw != "", fm.retype)
}

// String and GoString are the same text.
func (fm accountForm) String() string   { return fmt.Sprint(fm) }
func (fm accountForm) GoString() string { return fmt.Sprint(fm) }

// build is the form as typed, WITHOUT the password: it runs every frame (validation, dirty) and must not wrap the typed password in
// a new Secret each time. submit adds the Secret once, when Save is pressed.
func (fm *accountForm) build() present.AccountForm {
	f := fm.base
	f.Username, f.Domain, f.DisplayName, f.AuthUsername, f.OutboundProxy, f.Expiry = fm.user, fm.host, fm.display, fm.auth, fm.proxy, fm.expiry
	return f
}

// dirty reports unsaved changes: a typed password and a password that had to be dropped are changes too.
func (fm *accountForm) dirty() bool {
	return fm.retype || *fm.pw != "" || !fm.build().Equal(fm.initial) || fm.park.dirty() || fm.pickup.dirty()
}

// clearPassword drops the typed password from the form and, when there was one, records that it must be typed again. What this
// guarantees, and what it cannot: Go strings are immutable, so the bytes are not zeroed; the form's only reference to them is
// replaced by the empty string (the garbage collector frees them when nothing else holds them), no element shows them any more, and
// the field is empty on the next frame. Copies held elsewhere (the text control's own edit state until the next frame, the Secret the
// core is using for a save in flight) are not reachable from here.
func (fm *accountForm) clearPassword() {
	if *fm.pw != "" {
		*fm.pw = ""
		fm.retype = true
	}
}

// reasons are what keeps Save disabled, in the order the form shows them: the validation problems, then the password to retype.
func (fm *accountForm) reasons(cur present.AccountForm, loc i18n.Localizer) []string {
	var out []string
	for _, p := range cur.Problems(loc) {
		out = append(out, p.Message)
	}
	if fm.retype {
		out = append(out, tr(loc, kRetypeReason))
	}
	if t := ParkProblemText(loc, fm.park.problem()); t != "" {
		out = append(out, t)
	}
	if t := PickupProblemText(loc, fm.pickup.problem()); t != "" {
		out = append(out, t)
	}
	return out
}

// firstInvalid is the id of the first field, in the order of the screen, that keeps Save from working ("" when none can take the
// focus: the transport and SRTP choices are not text fields).
func (fm *accountForm) firstInvalid(cur present.AccountForm, loc i18n.Localizer) string {
	for _, f := range []struct {
		id    string
		field present.AccountField
	}{{"display", present.FieldDisplayName}, {"user", present.FieldUsername}, {"host", present.FieldDomain}, {"password", fieldPassword},
		{"auth", present.FieldAuthUsername}, {"proxy", present.FieldOutboundProxy}, {"expiry", present.FieldExpiry}} {
		if f.field == fieldPassword {
			if fm.retype {
				return f.id
			}
			continue
		}
		if cur.Problem(loc, f.field).IsSome() {
			return f.id
		}
	}
	switch fm.park.problem() {
	case domain.ParkTemplateMissing, domain.ParkTemplateInvalid:
		return "park-code"
	case domain.ParkSlotsMissing, domain.ParkSlotsInvalid:
		return "park-slots"
	}
	if fm.pickup.problem() != domain.PickupOK {
		return "pickup-code"
	}
	return ""
}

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
	sp := vm.Space(env)
	d.scroll(c, f, "form-scroll", func(inner float32) {
		ui.Column(c.Key(formKey{fm.gen})).AlignItems(ui.Stretch).Gap(sp.Gap).Role(ui.RoleGroup).Label(title).Children(func() {
			kit.Text(c, title, tokens.PageTitle).SingleLine().Role(ui.RoleHeading).Level(1)
			d.formActions(c, env, loc, f, fm, cur)
			if e, ok := fm.err.Get(); ok {
				kit.ErrorNotice(c, kit.NoticeProps{Key: "form-error", Severity: kit.NoticeError, Title: e.Title, Message: e.Detail})
			}
			d.formIdentity(c, env, loc, fm, cur)
			d.formAdvancedSIP(c, env, loc, fm, cur)
			d.formPBXHandoff(c, env, loc, fm)
		})
	})
}

// formActions are Cancel and Save, at the top so that Save never scrolls away; the reason Save is disabled sits under them.
func (d *Dest) formActions(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, fm *accountForm, cur present.AccountForm) {
	sp := vm.Space(env)
	ui.Column(c.Key("actions")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
		ui.Row(c.Key("buttons")).AlignItems(ui.Center).Wrap().Gap(sp.GapSmall).Children(func() {
			if kit.Button(c, kit.ButtonProps{Key: "cancel", Label: loc.T(i18n.Cancel), Variant: kit.VariantOutline, Disabled: fm.saving}).Clicked() {
				d.closeForm(true)
			}
			label := loc.T(i18n.Save)
			if fm.saving {
				label = loc.T(i18n.Saving)
			}
			save := kit.Button(c, kit.ButtonProps{Key: "save", Label: label, Icon: kit.IconCheck, Busy: fm.saving, Disabled: fm.saving || !cur.CanSave() || fm.retype || fm.park.problem() != domain.ParkOK || fm.pickup.problem() != domain.PickupOK})
			save = kit.Probe(c, "form-save", save)
			if fm.focus == "save" {
				save.Focus()
				fm.focus = ""
			}
			if save.Clicked() {
				d.submit(c, loc)
			}
		})
		switch {
		case fm.saving:
			// a move waits for the save: say so, and let the user take it back
			if name, ok := d.svc.PendingMove(); ok && d.acc.pending != nil {
				ui.Row(c.Key("move-waits")).AlignItems(ui.Center).Wrap().Gap(sp.GapSmall).Children(func() {
					status(c, env, tr(loc, kSavingThen, i18n.A("destination", name)))
					if kit.Button(c, kit.ButtonProps{Key: "move-cancel", Label: loc.T(i18n.Cancel), AccessLabel: tr(loc, kCancelMove, i18n.A("destination", name)),
						Variant: kit.VariantGhost, Size: kit.SizeSm}).Clicked() {
						d.svc.CancelPendingMove()
					}
				})
			}
			// the core says when the credential store has not answered for a few seconds (Snapshot.SlowCall): the screen has no
			// timer of its own
			if sc := f.Snap.SlowCall; sc.Active && sc.Kind == app.SlowCallCredentialStore {
				status(c, env, tr(loc, kSavingSlow))
			}
		default:
			if r := fm.reasons(cur, loc); len(r) > 0 {
				status(c, env, tr(loc, kSaveHint, i18n.A("reason", reasonLine(loc, r))))
			}
		}
	})
}

// field is a labelled text field with the problem line under it. The problem is tied to the field (aria-errormessage), so assistive
// technology reads it with the field.
func (d *Dest) field(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *accountForm, cur present.AccountForm, id string,
	label string, required bool, value *string, placeholder string, af present.AccountField, p inputOpts) {
	problem, bad := fm.shown(cur, loc, af)
	if af == fieldPassword {
		problem, bad = tr(loc, kRetype), fm.retype
	}
	errMsg := ""
	if bad {
		errMsg = problem
	}
	in := kit.FormField(c, kit.FormFieldProps{
		Key:          id,
		Label:        label,
		Required:     required,
		RequiredText: tr(loc, kRequired),
		Error:        errMsg,
		Invalid:      bad,
		Control: func(accessLabel string, invalid bool) ui.Element {
			el := kit.Input(c, kit.InputProps{Key: "in", Value: value, Placeholder: placeholder, AccessLabel: accessLabel, Invalid: invalid, Disabled: fm.saving,
				Password: p.password, NoSuggestions: true, AutoFocus: p.focus, MaxLength: p.max})
			switch id {
			case "user":
				el = kit.Probe(c, "field-username", el)
			case "host":
				el = kit.Probe(c, "field-domain", el)
			case "password":
				el = kit.Probe(c, "field-password", el)
			}
			return el
		},
		AfterError: p.after,
	})
	if fm.focus == id {
		in.Focus()
		fm.focus = ""
	}
	if in.Changed() {
		fm.touched[af] = true
		fm.err = domain.None[domain.PresentableError]()
		if af == fieldPassword && *value != "" {
			fm.retype = false // typed again: the field is the user's own again
		}
	}
	if in.Submitted() {
		d.submit(c, loc)
	}
}

type inputOpts struct {
	password, focus bool
	max             int
	// after builds what follows the problem line (the action of the retype state).
	after func()
}

func (d *Dest) formIdentity(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *accountForm, cur present.AccountForm) {
	d.field(c, env, loc, fm, cur, "display", loc.T(i18n.DisplayName), false, &fm.display, loc.T(i18n.Optional), present.FieldDisplayName, inputOpts{})
	d.field(c, env, loc, fm, cur, "user", loc.T(i18n.UserName), true, &fm.user, loc.T(i18n.ExampleUsername), present.FieldUsername, inputOpts{focus: true})
	d.field(c, env, loc, fm, cur, "host", loc.T(i18n.ServerDomain), true, &fm.host, serverPlaceholder, present.FieldDomain, inputOpts{})
	// the password has no validation problem of the form: its only problem is the retype state. The action that ends that state
	// without typing is visible: keep the saved password (edit) or continue without one (new account).
	action := tr(loc, kNoPassword)
	if cur.HadPassword {
		action = tr(loc, kKeepSaved)
	}
	d.field(c, env, loc, fm, cur, "password", loc.T(i18n.Password), false, fm.pw, cur.PasswordPlaceholder(loc), fieldPassword, inputOpts{password: true,
		after: func() {
			if kit.Button(c, kit.ButtonProps{Key: "retype-skip", Label: action, Variant: kit.VariantLink, Size: kit.SizeSm, Disabled: fm.saving}).AlignSelf(ui.Start).Clicked() {
				fm.retype = false
			}
		}})
}

func (d *Dest) formTransport(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *accountForm, cur present.AccountForm) {
	all := domain.AllStoredTransports()
	opts := make([]kit.SegmentedOption, len(all))
	for i, t := range all {
		opts[i] = kit.SegmentedOption{Label: t.Label(), Disabled: !cur.IsTransportSelectable(t) || fm.saving}
	}
	sp := vm.Space(env)
	fieldGap := tokens.DialFieldGap
	if env.Compact {
		fieldGap = tokens.CompactFormFieldGap
	}
	problem, bad := fm.shown(cur, loc, present.FieldTransport)
	ui.Column(c.Key("transport")).AlignItems(ui.Stretch).Gap(fieldGap).Children(func() {
		kit.Text(c, loc.T(i18n.Transport), tokens.FieldLabel)
		if kit.Segmented(c, kit.SegmentedProps{Key: "transport", Options: opts, Selected: &fm.transportSel, AccessLabel: loc.T(i18n.Transport), Fill: true}).Changed {
			fm.base.Transport = all[fm.transportSel]
			fm.touched[present.FieldTransport] = true
			fm.err = domain.None[domain.PresentableError]()
		}
		sec := present.MakeSignallingSecurity(loc, cur.Transport)
		col, icon := env.P.Success, kit.IconLock
		if !sec.IsEncrypted {
			col, icon = env.P.Warning, kit.IconTriangleAlert
		}
		ui.Row(c.Key("security")).AlignItems(ui.Start).Gap(sp.GapSmall).Role(ui.RoleStatus).Label(sec.Text).Children(func() {
			ui.Icon(c, icon).FontSize(tokens.ListRowIconSize).Shrink(0).TextColor(col)
			kit.Text(c, sec.Text, tokens.FieldHelp).TextColor(col).Grow(1).MinWidth(0)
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
		if s == domain.StoredSrtpMandatory {
			opts[i].Probe = "srtp-mandatory"
		}
	}
	fieldGap := tokens.DialFieldGap
	if env.Compact {
		fieldGap = tokens.CompactFormFieldGap
	}
	problem, bad := fm.shown(cur, loc, present.FieldSrtp)
	ui.Column(c.Key("srtp")).AlignItems(ui.Stretch).Gap(fieldGap).Children(func() {
		kit.Text(c, loc.T(i18n.MediaEncryptionSrtp), tokens.FieldLabel)
		if kit.Segmented(c, kit.SegmentedProps{Key: "srtp", Options: opts, Selected: &fm.srtpSel, AccessLabel: loc.T(i18n.MediaEncryptionSrtp), Fill: true, Wrap: true}).Changed {
			fm.base.Srtp = all[fm.srtpSel]
			fm.touched[present.FieldSrtp] = true
			fm.err = domain.None[domain.PresentableError]()
		}
		var optin ui.Element
		if cur.SRTPNeedsInsecureOptIn() {
			allow := fm.base.AllowInsecureSRTP
			optin = kit.Probe(c, "srtp-optin", kit.Checkbox(c, kit.CheckboxProps{Key: "optin", Checked: &allow, Label: loc.T(i18n.AllowInsecureSrtp), Disabled: fm.saving, Invalid: bad}))
			if optin.Changed() {
				fm.base.AllowInsecureSRTP = allow
				fm.touched[present.FieldSrtp] = true
				fm.err = domain.None[domain.PresentableError]()
			}
			kit.ErrorNotice(c, kit.NoticeProps{Key: "srtp-warning", Severity: kit.NoticeWarning, Message: present.InsecureSRTPWarning(loc)})
		}
		if bad {
			errEl := failure(c, env, problem)
			if optin.Valid() {
				optin.ErrorMessage(errEl)
			}
		}
	})
}

func (d *Dest) formAdvancedSIP(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *accountForm, cur present.AccountForm) {
	if fm.hasAnyProblem(cur, loc, present.FieldTransport, present.FieldSrtp, present.FieldAuthUsername, present.FieldOutboundProxy, present.FieldExpiry) {
		fm.advancedOpen = true
	}
	sp := vm.Space(env)
	kit.Disclosure(c, kit.DisclosureProps{Key: "advanced-sip", Probe: "form-advanced-sip", Label: tr(loc, kAdvanced), Summary: tr(loc, kAdvancedSummary), Open: &fm.advancedOpen, Style: tokens.FieldLabel, Color: env.P.Text, Body: func() {
		ui.Column(c.Key("advanced-sip-fields")).AlignItems(ui.Stretch).Gap(sp.Gap).Padding(sp.GapSmall, 0, 0, 0).Children(func() {
			d.formTransport(c, env, loc, fm, cur)
			d.formSRTP(c, env, loc, fm, cur)
			d.field(c, env, loc, fm, cur, "auth", loc.T(i18n.AuthenticationName), false, &fm.auth, loc.T(i18n.OptionalDefaultsToUserName), present.FieldAuthUsername, inputOpts{})
			d.field(c, env, loc, fm, cur, "proxy", loc.T(i18n.OutboundProxy), false, &fm.proxy, loc.T(i18n.Optional), present.FieldOutboundProxy, inputOpts{})
			d.field(c, env, loc, fm, cur, "expiry", loc.T(i18n.RegistrationExpirySeconds), false, &fm.expiry, loc.T(i18n.Default), present.FieldExpiry, inputOpts{max: 6})
		})
	}})
}

func (d *Dest) formPBXHandoff(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *accountForm) {
	if fm.park.problem() != domain.ParkOK || fm.pickup.problem() != domain.PickupOK {
		fm.pbxOpen = true
	}
	sp := vm.Space(env)
	kit.Disclosure(c, kit.DisclosureProps{Key: "pbx-handoff", Probe: "form-pbx-handoff", Label: tr(loc, kPbxHandoff), Summary: tr(loc, kPbxHandoffSummary), Open: &fm.pbxOpen, Style: tokens.FieldLabel, Color: env.P.Text, Body: func() {
		ui.Column(c.Key("pbx-handoff-fields")).AlignItems(ui.Stretch).Gap(sp.Gap).Padding(sp.GapSmall, 0, 0, 0).Children(func() {
			d.formMove(c, env, loc, fm)
			d.formPickup(c, env, loc, fm)
		})
	}})
}

func (fm *accountForm) hasAnyProblem(cur present.AccountForm, loc i18n.Localizer, fields ...present.AccountField) bool {
	for _, f := range fields {
		if cur.Problem(loc, f).IsSome() {
			return true
		}
	}
	return false
}

// ---- saving ----

// submit saves the form: a form with problems, or one whose password must be typed again, reveals them, takes the focus to the first
// and does nothing else (Enter in any field comes here, so the rule is enforced here and not only by the disabled button);
// otherwise the settings and the password go to the core's SLOW lane, the password buffer is dropped at once, and the form stays
// (busy) until the core answers. The Secret is built here, once, and only the closure of the save holds it: it is what redacts the
// text of a failure, and goes away with the closure when the core has answered.
func (d *Dest) submit(c *ui.Context, loc i18n.Localizer) {
	fm := d.acc.form
	if fm == nil || fm.saving {
		return
	}
	cur := fm.build()
	if !cur.CanSave() || fm.retype || fm.park.problem() != domain.ParkOK || fm.pickup.problem() != domain.PickupOK {
		fm.attempted = true
		if fm.hasAnyProblem(cur, loc, present.FieldTransport, present.FieldSrtp, present.FieldAuthUsername, present.FieldOutboundProxy, present.FieldExpiry) {
			fm.advancedOpen = true
		}
		if fm.park.problem() != domain.ParkOK || fm.pickup.problem() != domain.PickupOK {
			fm.pbxOpen = true
		}
		fm.focus = fm.firstInvalid(cur, loc)
		return
	}
	sec := domain.NewSecret(*fm.pw)
	cur.Password = sec
	settings := cur.Settings(fm.id)
	password := domain.None[domain.Secret]()
	if !sec.IsEmpty() {
		password = domain.Some(sec)
	}
	fm.clearPassword() // the failure case needs it set: a retry must not go without the password the user typed
	fm.saving = true
	fm.err = domain.None[domain.PresentableError]()
	d.core.SaveAccount(settings, password, func(err error) {
		if d.acc.form != fm {
			// the form is gone (the account was deleted, another one was opened): a failure must still be seen
			if err != nil {
				d.svc.ShowError(intents.Error{PresentableError: presentable(loc, i18n.ActionSaveAccount, err, sec)})
			}
			return
		}
		fm.saving = false
		if err != nil {
			fm.err = domain.Some(presentable(loc, i18n.ActionSaveAccount, err, sec))
			fm.focus = "save"
			if fm.retype {
				fm.focus = "password"
			}
			if d.acc.pending != nil {
				d.acc.guardOpen = true // a request waited for this save: ask what to do with the form that failed
			}
			return
		}
		// Promote the form to Edit mode immediately once SaveAccount has succeeded, so a
		// follow-up park/pickup preference error never traps the user in "Add account" or
		// demands retyping a password that was already saved.
		fm.base.EditingID = domain.Some(settings.ID)
		if !sec.IsEmpty() {
			fm.base.HadPassword = true
		}
		fm.retype = false
		fm.initial = fm.build()
		// the pickup code, like the parking settings, is an app preference saved once the account is: the form closes when they are
		finish := func() {
			d.dropForm()
			d.runPending(d.svc.Frame())
		}
		saveAlone := func() {
			if fm.pickup.alone == fm.pickup.initialAlone {
				finish()
				return
			}
			fm.saving = true
			d.core.SetPickupAlone(settings.ID, fm.pickup.alone, func() {
				if d.acc.form == fm {
					finish()
				}
			})
		}
		savePickup := func() {
			if fm.pickup.code == fm.pickup.initial {
				saveAlone()
				return
			}
			fm.saving = true
			d.core.SetPickupCode(settings.ID, fm.pickup.code, func(problem domain.PickupProblem) {
				if d.acc.form != fm {
					return
				}
				if problem != domain.PickupOK {
					fm.saving = false
					fm.err = domain.Some(domain.NewPresentableError(loc.P(i18n.PickupSettingsLabel), PickupProblemText(loc, problem)))
					if d.acc.pending != nil {
						d.acc.guardOpen = true
					}
					return
				}
				saveAlone()
			})
		}
		if fm.park.dirty() {
			// the parking settings are the app's preferences, saved once the account is
			park := fm.park.settings()
			fm.saving = true
			d.core.SetParkSettings(settings.ID, park, func(problem domain.ParkProblem) {
				if d.acc.form != fm {
					return
				}
				if problem != domain.ParkOK {
					fm.saving = false
					fm.err = domain.Some(domain.NewPresentableError(loc.H(i18n.MoveSettingsTitle), ParkProblemText(loc, problem)))
					if d.acc.pending != nil {
						d.acc.guardOpen = true
					}
					return
				}
				savePickup()
			})
			return
		}
		savePickup()
	})
}
