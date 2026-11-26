package calls

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/wiring"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
)

// searchDelay is the debounce of the contact search of the transfer panel.
const searchDelay = tokens.MotionDuration

// transferPanel is the state of the open transfer panel: the sheet model of the core (destination, picked contact and number),
// the mode, the contact search and its answer, the inline error.
type transferPanel struct {
	call  domain.CallID
	model *intents.TransferSheetModel
	// mode: 0 blind, 1 supervised (attended).
	mode int
	// the contact search: the text typed, the text of the answer shown, the text asked, when the next ask may start
	search    string
	searchFor string
	asked     string
	due       time.Time
	results   []intents.TransferContact
	// err is the core's refusal, shown under the destination; busy: the request is under way.
	err  string
	busy bool
	hi   int
}

// openTransfer opens the panel for a call; the first field takes the focus.
func (d *Dest) openTransfer(f shell.Frame, loc i18n.Localizer, id domain.CallID) {
	call, ok := f.Snap.State.Calls[id]
	if !ok {
		return
	}
	name := present.Sanitize(present.RemotePartyName(loc, call.RemoteURI), present.RemoteNameLimit)
	d.transfer = &transferPanel{call: id, model: d.svc.NewTransferSheet(id, name), asked: "\x00", searchFor: "\x00", hi: -1}
}

func (d *Dest) closeTransfer() { d.transfer = nil }

// transferView draws the panel under (or, in the compact layout, instead of) the card.
func (d *Dest) transferView(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, width float32) {
	t := d.transfer
	d.contactQuery(c, t)
	s := f.Snap.State
	reason := t.model.DisabledReason(s)
	if t.mode == 1 && d.svc.Consultation().IsSome() {
		reason = domain.Some(loc.T(i18n.FinishConsultationFirst))
	}
	if t.busy && reason.IsNone() {
		reason = domain.Some(loc.T(i18n.Transferring))
	}
	confirm := loc.T(i18n.Transfer)
	if t.mode == 1 {
		confirm = loc.T(i18n.CallToConsult)
	}
	name := t.model.RemoteName
	submit := false
	p := kit.TransferPanelProps{
		Key: "transfer", Title: loc.Tr(i18n.TransferCallWith, i18n.A("name", name)), CloseLabel: loc.T(i18n.CancelTransfer),
		CancelLabel: loc.T(i18n.Cancel), ConfirmLabel: confirm, ConfirmDisabled: reason.IsSome(), DisabledReason: reason.UnwrapOr(""), Busy: t.busy,
		Error: t.err, ResultsLabel: loc.T(i18n.TabContacts), Width: width,
		Mode: func() {
			if kit.Segmented(c, kit.SegmentedProps{Key: "tmode", Selected: &t.mode, AccessLabel: loc.T(i18n.TransferMode), Fill: true,
				Options: []kit.SegmentedOption{{Label: loc.T(i18n.BlindTransfer)}, {Label: loc.T(i18n.SupervisedTransfer)}}}).Changed {
				t.err = ""
			}
		},
		Search: func() {
			r := kit.SearchField(c, kit.SearchFieldProps{Key: "tsearch", Value: &t.search, Placeholder: loc.T(i18n.ContactsSearch), AccessLabel: loc.T(i18n.ContactsSearch),
				ClearLabel: uistr.T(loc, uistr.TransferClearSearch), AutoFocus: true})
			if r.Changed {
				t.due = c.Now().Add(searchDelay)
			}
		},
		Results: func() { d.results(c, env, loc, t) },
		Destination: func() {
			r := kit.DialField(c, kit.DialFieldProps{Key: "tdest", Value: &t.model.Destination, Placeholder: loc.T(i18n.TransferDestination), AccessLabel: loc.T(i18n.TransferDestination),
				BackspaceLabel: loc.T(i18n.DeleteLastCharacter), Width: width, Invalid: t.err != "",
				Sanitise: func(old, new string) string {
					t.model.DestinationChanged(old, new)
					return t.model.Destination
				}})
			if r.Changed {
				t.err = ""
			}
			if r.Submit {
				submit = true
			}
		},
	}
	res := kit.TransferPanel(c, p)
	switch {
	case res.Close || res.Cancel:
		d.closeTransfer()
	case res.Confirm || submit:
		d.submitTransfer(f, loc)
	}
}

// contactQuery runs the contact search on the SLOW lane once typing paused and keeps the answer of the text still typed.
func (d *Dest) contactQuery(c *ui.Context, t *transferPanel) {
	if t.search == t.searchFor || t.search == t.asked {
		return
	}
	if now := c.Now(); now.Before(t.due) {
		c.After(t.due.Sub(now))
		return
	}
	q := t.search
	t.asked = q
	var groups []intents.TransferContact
	d.svc.SlowJob(func(e *app.Env) {
		matches := e.Contacts.Search(q)
		groups = intents.GroupTransferContacts(matches, e.Contacts.Search(""), tokens.TransferMaxResult)
	}, func() {
		if d.transfer == t && t.search == q {
			t.results, t.searchFor = groups, q
		}
	})
}

// results are the people matching the search, and the numbers to choose from for a person that has several.
func (d *Dest) results(c *ui.Context, env theme.Env, loc i18n.Localizer, t *transferPanel) {
	rules := wiring.Rules{}
	pick := func(p intents.TransferContact) { t.model.SelectContact(p); t.err = "" }
	if len(t.results) == 0 && t.searchFor == t.search && t.search != "" {
		kit.Text(c, uistr.T(loc, uistr.TransferNoResults), tokens.FieldHelp).TextColor(env.P.TextSecondary)
		return
	}
	var chosen *intents.TransferContact = t.model.SelectedContact
	kit.ScrollArea(c, kit.ScrollProps{MaxHeight: tokens.TransferResultsMH, Label: loc.T(i18n.TabContacts)}, func() {
		ui.Column(c.Key("tresults")).AlignItems(ui.Stretch).Gap(tokens.TransferResultGap).Children(func() {
			for i, p := range t.results {
				detail := ""
				if p.NeedsNumberChoice() {
					detail = strings.TrimPrefix(loc.Tn(i18n.TransferContactNumbers, uint64(len(p.Numbers)), i18n.A("name", "")), " · ")
				} else {
					detail = intents.TransferNumberLabel(rules, p.Numbers[0])
				}
				if kit.TransferResultRow(c, kit.TransferResultProps{Key: p.ID, Name: present.Sanitize(p.Name, present.RemoteNameLimit), Detail: detail,
					AccessLabel: p.Label(loc, rules), Selected: chosen != nil && chosen.Equal(p)}) {
					pick(p)
				}
				_ = i
			}
		})
	})
	if chosen != nil && chosen.NeedsNumberChoice() {
		ui.Column(c.Key("tnumbers")).AlignItems(ui.Stretch).Gap(tokens.TransferResultGap).Children(func() {
			kit.Text(c, loc.T(i18n.TransferNumber), tokens.FieldLabel)
			for _, n := range chosen.Numbers {
				if kit.TransferResultRow(c, kit.TransferResultProps{Key: n.ID, Name: present.Sanitize(chosen.Name, present.RemoteNameLimit),
					Detail: intents.TransferNumberLabel(rules, n), Selected: t.model.SelectedNumber == domain.Some(n.ID)}) {
					t.model.SelectNumber(n.ID)
					t.err = ""
				}
			}
		})
	}
}

// submitTransfer asks the core to transfer: blind through Transfer, supervised through SupervisedBegin (the consultation call).
// The panel closes when the core accepted; its refusal stays under the destination.
func (d *Dest) submitTransfer(f shell.Frame, loc i18n.Localizer) {
	t := d.transfer
	if t == nil || t.busy || t.model.DisabledReason(f.Snap.State).IsSome() {
		return
	}
	if t.mode == 1 && d.svc.Consultation().IsSome() {
		return
	}
	t.busy, t.err = true, ""
	dest := present.Destination(t.model.Destination)
	done := func(err error) {
		t.busy = false
		if err != nil {
			t.err = refusal(loc, err)
			return
		}
		if d.transfer == t {
			d.closeTransfer()
		}
	}
	if t.mode == 1 {
		d.svc.SupervisedBegin(t.call, dest, done)
		return
	}
	d.svc.Transfer(t.call, dest, done)
}

// refusal is the text of an intent's error as the panel shows it.
func refusal(loc i18n.Localizer, err error) string {
	if p, ok := intents.Presentable(err); ok {
		if p.Detail != "" {
			return present.Sanitize(p.Detail, 300)
		}
		return present.Sanitize(p.Title, 300)
	}
	return present.Sanitize(err.Error(), 300)
}
