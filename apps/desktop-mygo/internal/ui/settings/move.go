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

// The account form's "Move calls between devices" group: the parking code (a template with {slot}) and the parking slots
// (first-last), per account, saved with the account through Core.SetParkSettings (they are preferences, not part of the
// core's saved account). Both empty (the default) keeps "Move to device" hidden for the account.

// Examples of the two fields: provider codes, not texts to translate.
const (
	parkCodeExample  = "8{slot}"
	parkSlotsExample = "701-720"
)

// park is the form's part: the typed values, those the form opened with, which were touched.
type parkFields struct {
	code, slots              string
	initial                  domain.ParkSettings
	codeTouched, slotTouched bool
}

func (p *parkFields) settings() domain.ParkSettings {
	return domain.ParkSettings{Template: p.code, Slots: p.slots}
}

func (p *parkFields) dirty() bool { return p.settings() != p.initial }

// ParkProblemText is the text of a problem of the parking settings ("" for none).
func ParkProblemText(loc i18n.Localizer, problem domain.ParkProblem) string {
	switch problem {
	case domain.ParkTemplateMissing:
		return loc.H(i18n.MoveSettingsCodeMissing)
	case domain.ParkSlotsMissing:
		return loc.H(i18n.MoveSettingsSlotsMissing)
	case domain.ParkTemplateInvalid:
		return loc.H(i18n.MoveSettingsCodeInvalid, i18n.A("slot", domain.ParkSlotToken))
	case domain.ParkSlotsInvalid:
		return loc.H(i18n.MoveSettingsSlotsInvalid)
	}
	return ""
}

// problem is the problem of the typed values (ParkOK when they can be saved, including both empty).
func (p *parkFields) problem() domain.ParkProblem {
	_, pr := p.settings().Check()
	if pr == domain.ParkNotConfigured {
		return domain.ParkOK
	}
	return pr
}

// formMove draws the group.
func (d *Dest) formMove(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *accountForm) {
	p := &fm.park
	problem := p.problem()
	sp := vm.Space(env)
	ui.Column(c.Key("move-group")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Role(ui.RoleGroup).Label(loc.H(i18n.MoveSettingsTitle)).Children(func() {
		kit.Text(c, loc.H(i18n.MoveSettingsTitle), tokens.FieldLabel).Role(ui.RoleHeading).Level(2)
		help(c, env, loc.H(i18n.MoveSettingsHelp))
		codeBad := (p.codeTouched || fm.attempted) && (problem == domain.ParkTemplateMissing || problem == domain.ParkTemplateInvalid)
		slotsBad := (p.slotTouched || fm.attempted) && (problem == domain.ParkSlotsMissing || problem == domain.ParkSlotsInvalid)
		d.parkField(c, env, loc, "park-code", loc.H(i18n.MoveSettingsCode), loc.H(i18n.MoveSettingsCodeHelp, i18n.A("slot", domain.ParkSlotToken)),
			&p.code, parkCodeExample, codeBad, ParkProblemText(loc, problem), fm.saving, &p.codeTouched, fm)
		d.parkField(c, env, loc, "park-slots", loc.H(i18n.MoveSettingsSlots), loc.H(i18n.MoveSettingsSlotsHelp),
			&p.slots, parkSlotsExample, slotsBad, ParkProblemText(loc, problem), fm.saving, &p.slotTouched, fm)
	})
}

func (d *Dest) parkField(c *ui.Context, env theme.Env, loc i18n.Localizer, id, label, hint string, value *string, placeholder string, bad bool, problem string, saving bool, touched *bool, fm *accountForm) {
	fieldGap := tokens.DialFieldGap
	if env.Compact {
		fieldGap = tokens.CompactFormFieldGap
	}
	ui.Column(c.Key(id)).AlignItems(ui.Stretch).Gap(fieldGap).Children(func() {
		kit.Text(c, label, tokens.FieldLabel)
		in := kit.Input(c, kit.InputProps{Key: "in", Value: value, Placeholder: placeholder, AccessLabel: label, Invalid: bad, Disabled: saving,
			NoSuggestions: true, MaxLength: 64})
		in.Description(hint)
		if fm.focus == id {
			in.Focus()
			fm.focus = ""
		}
		if in.Changed() {
			*touched = true
			fm.err = domain.None[domain.PresentableError]()
		}
		if in.Submitted() {
			d.submit(c, loc)
		}
		help(c, env, hint)
		if bad {
			in.ErrorMessage(failure(c, env, problem))
		}
	})
}
