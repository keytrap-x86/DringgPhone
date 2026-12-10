package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// ringtoneNameMax is the longest ringtone name shown (characters); the text wraps and never widens the pane.
const ringtoneNameMax = 60

// ringtoneState is the view state of the Ringtone section. The ringtone itself is Snapshot.Ringtone; this is only what is in flight
// and the last failure.
type ringtoneState struct {
	// req numbers the requests (a choice, a reset) and is bumped when Settings is left: an answer that carries an older number
	// is dropped, so a late answer never changes what is shown.
	req uint64
	// picking: the file dialog is open (cleared by its own answer, whatever its number).
	picking bool
	// busy: an import or a reset runs on the core; resetting tells which.
	busy, resetting bool
	// err is the text of the last failure (0 and !failed: none).
	err    key
	failed bool
}

// forget drops what a visit left in flight (Settings was left).
func (r *ringtoneState) forget() {
	r.req++
	r.busy, r.resetting, r.failed = false, false, false
}

func (r *ringtoneState) fail(k key) { r.err, r.failed = k, true }

// ringtoneFormats is the list of accepted formats for a text: the core's extensions, upper case.
func ringtoneFormats() string {
	up := make([]string, len(app.RingtoneExtensions))
	for i, e := range app.RingtoneExtensions {
		up[i] = strings.ToUpper(e)
	}
	return strings.Join(up, ", ")
}

// ringtoneSection is the incoming-call ringtone: which one plays, a button to choose a file and one to go back to the default. It
// does not depend on the SIP engine, and it is absent when the app has no ringtone player of its own (Snapshot.OS.CustomRingtone).
func (d *Dest) ringtoneSection(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	if !f.Snap.OS.CustomRingtone {
		return
	}
	r := &d.rt
	rt := f.Snap.Ringtone
	name := present.Sanitize(rt.Name, ringtoneNameMax)
	configured := rt.Custom || rt.Fallback
	rings := vm.Ringing(f.Snap.State, f.Snap.Handoff)
	section(c, "ringtone", tr(loc, kRingtone), func() {
		if rt.Custom {
			status(c, env, tr(loc, kRingCustom, i18n.A("name", name)))
		} else {
			status(c, env, tr(loc, kRingDefault))
		}
		if rt.Fallback {
			kit.ErrorNotice(c, kit.NoticeProps{Key: "ringtone-fallback", Severity: kit.NoticeWarning, Title: tr(loc, kRingFallbackTitle),
				Message: tr(loc, kRingFallback, i18n.A("name", name))})
		}
		if r.failed {
			kit.ErrorNotice(c, kit.NoticeProps{Key: "ringtone-error", Severity: kit.NoticeError, Title: tr(loc, kRingErrTitle),
				Message:   tr(loc, r.err, i18n.A("formats", ringtoneFormats())),
				OnDismiss: func() { r.failed = false }, DismissLabel: loc.T(i18n.Dismiss)})
		}
		canChoose := !r.busy && !r.picking && !rings
		if kit.Button(c, kit.ButtonProps{Key: "ringtone-choose", Label: tr(loc, kRingChoose), Variant: kit.VariantOutline, Wrap: true,
			Disabled: !canChoose, Busy: r.busy && !r.resetting}).AlignSelf(ui.Start).Clicked() && canChoose {
			d.chooseRingtone(loc)
		}
		if configured {
			canReset := !r.busy
			if kit.Button(c, kit.ButtonProps{Key: "ringtone-reset", Label: tr(loc, kRingReset), Variant: kit.VariantGhost, Wrap: true,
				Disabled: !canReset, Busy: r.busy && r.resetting}).AlignSelf(ui.Start).Clicked() && canReset {
				d.resetRingtone()
			}
		}
		if rings {
			status(c, env, tr(loc, kRingWhileRinging))
		}
		help(c, env, tr(loc, kRingHelp, i18n.A("formats", ringtoneFormats())))
		help(c, env, tr(loc, kRingtoneNote))
	})
}

// chooseRingtone opens the file dialog; the file it returns is imported on the core's lane.
func (d *Dest) chooseRingtone(loc i18n.Localizer) {
	r := &d.rt
	r.picking = true
	r.req++
	id := r.req
	d.filePicker.Open(tr(loc, kRingPickTitle), tr(loc, kRingFilter), app.RingtoneExtensions, func(path string, err error) {
		r.picking = false
		if id != r.req {
			return // Settings was left, or another request was made, while the dialog was open
		}
		if err != nil {
			r.fail(kRingErrDialog)
			return
		}
		if path == "" {
			return // cancelled: nothing changes
		}
		r.failed, r.busy, r.resetting = false, true, false
		d.core.ImportRingtone(path, func(res app.RingtoneResult) {
			if id != r.req {
				return
			}
			r.busy = false
			switch res {
			case app.RingtoneOK:
			case app.RingtoneUnreadable:
				r.fail(kRingErrUnreadable)
			case app.RingtoneTooLarge:
				r.fail(kRingErrTooLarge)
			case app.RingtoneUnsupported:
				r.fail(kRingErrUnsupported)
			default:
				r.fail(kRingErrSave)
			}
		})
	})
}

// resetRingtone goes back to the built-in ringtone.
func (d *Dest) resetRingtone() {
	r := &d.rt
	r.req++
	id := r.req
	r.failed, r.busy, r.resetting = false, true, true
	d.core.ResetRingtone(func() {
		if id != r.req {
			return
		}
		r.busy, r.resetting = false, false
	})
}
