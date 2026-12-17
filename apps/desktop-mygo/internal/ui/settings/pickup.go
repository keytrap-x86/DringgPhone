package settings

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/vm"
)

// The account form's "Call pickup code" field: the prefix the provider wants dialled before a colleague's extension to answer
// their ringing call (for example "**"), per account, saved with the account through Core.SetPickupCode (a preference, like the
// parking settings). Empty (the default) keeps the "Pick up" action of the contact list hidden for the account.

// pickupCodeExample is an example of the provider's code, not a text to translate.
const pickupCodeExample = "**"

// pickupField is the form's part: the typed code, the one the form opened with, whether it was touched.
type pickupField struct {
	code, initial string
	touched       bool
	// alone: the code is dialled alone, without the extension (a group pickup code); initialAlone is what the form opened with.
	alone, initialAlone bool
}

func (p *pickupField) dirty() bool { return p.code != p.initial || p.alone != p.initialAlone }

// problem is the problem of the typed code (PickupOK when it can be saved, including empty).
func (p *pickupField) problem() domain.PickupProblem {
	_, pr := domain.CheckPickupCode(p.code)
	if pr == domain.PickupNotConfigured {
		return domain.PickupOK
	}
	return pr
}

// PickupProblemText is the text of a problem of the pickup code ("" for none).
func PickupProblemText(loc i18n.Localizer, problem domain.PickupProblem) string {
	if problem == domain.PickupInvalid {
		return loc.P(i18n.PickupSettingsInvalid)
	}
	return ""
}

// formPickup draws the field with its one line of help.
func (d *Dest) formPickup(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *accountForm) {
	p := &fm.pickup
	bad := (p.touched || fm.attempted) && p.problem() != domain.PickupOK
	label, hint := loc.P(i18n.PickupSettingsLabel), loc.P(i18n.PickupSettingsHelp)
	sp := vm.Space(env)
	fieldGap := tokens.DialFieldGap
	if env.Compact {
		fieldGap = tokens.CompactFormFieldGap
	}
	ui.Column(c.Key("pickup-group")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Role(ui.RoleGroup).Label(label).Children(func() {
		ui.Column(c.Key("pickup-code")).AlignItems(ui.Stretch).Gap(fieldGap).Children(func() {
			kit.Text(c, label, tokens.FieldLabel)
			in := kit.Input(c, kit.InputProps{Key: "in", Value: &p.code, Placeholder: pickupCodeExample, AccessLabel: label, Invalid: bad, Disabled: fm.saving,
				NoSuggestions: true, MaxLength: 16})
			in.Description(hint)
			if fm.focus == "pickup-code" {
				in.Focus()
				fm.focus = ""
			}
			if in.Changed() {
				p.touched = true
				fm.err = domain.None[domain.PresentableError]()
			}
			if in.Submitted() {
				d.submit(c, loc)
			}
			help(c, env, hint)
			if bad {
				in.ErrorMessage(failure(c, env, PickupProblemText(loc, p.problem())))
			}
		})
		// what is dialled: the code then the extension (the default), or the code alone
		if toggleRow(c, "pickup-alone", loc.P(i18n.PickupSettingsAlone), &p.alone, fm.saving) {
			fm.err = domain.None[domain.PresentableError]()
		}
		help(c, env, loc.P(i18n.PickupSettingsAloneHelp))
	})
}
