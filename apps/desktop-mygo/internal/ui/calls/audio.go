package calls

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/audiopicker"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// callAudio is the state of the inline audio devices of the call surface (UI-273): the button that shows them and the two pickers. The
// devices are read on the SLOW lane (never on the UI goroutine) and kept here; the pickers are the ones of Settings > Audio over the same
// model, so a change made here is the change made there.
type callAudio struct {
	open bool
	audiopicker.State
}

// audioOffered reports whether a call is live, which is when the devices are offered (Rust: the toggle exists while the model has live
// calls).
func audioOffered(f shell.Frame) bool { return len(f.Snap.State.LiveCalls()) > 0 }

// observeAudio keeps the lists current while they are shown and puts the section away when the last call is over.
func (d *Dest) observeAudio(f shell.Frame) {
	a := &d.aud
	if !audioOffered(f) {
		a.open = false
		a.Invalidate()
		a.ClosePopups()
		return
	}
	if !a.open {
		return
	}
	a.Observe(f.Snap.AudioReloads, f.Snap.State.Engine.Kind == state.EngineRunning, d.slowAudio(nil))
}

// slowAudio returns an audiopicker runner that executes op on the SLOW lane with the audio model and delivers a copy of the model.
func (d *Dest) slowAudio(op func(e *app.Env)) func(done func(app.AudioData, bool)) {
	return func(done func(app.AudioData, bool)) {
		var data app.AudioData
		var ok bool
		d.svc.SlowJob(func(e *app.Env) {
			if e.Audio == nil {
				return
			}
			if op != nil {
				op(e)
			}
			data, ok = audioCopy(e), true
		}, func() {
			done(data, ok)
		})
	}
}

// audioCopy is a copy of the audio-device model (what the core's AudioRead hands the Audio pane).
func audioCopy(e *app.Env) app.AudioData {
	return app.AudioData{InputChoices: e.Audio.InputChoices(), OutputChoices: e.Audio.OutputChoices(), Preference: e.Audio.Preference(),
		Notices: slices.Clone(e.Audio.Notices()), Error: e.Audio.Error(), Devices: slices.Clone(e.Audio.Devices())}
}

// audioSection is the "Audio devices" button of a live call and, when it is pressed, the microphone and speaker pickers under it.
func (d *Dest) audioSection(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	if !audioOffered(f) {
		return
	}
	a := &d.aud
	ui.Column(c.Key("call-audio")).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
		on := a.open
		if kit.Button(c, kit.ButtonProps{Key: "toggle", Label: loc.T(i18n.CallAudioDevices), Icon: kit.IconVolume2, Variant: kit.VariantOutline, Size: kit.SizeSm,
			Pressed: &on}).AlignSelf(ui.Start).Clicked() {
			a.open = !a.open
			if a.open { // shown: read the lists as they are now
				a.Invalidate()
				a.Observe(f.Snap.AudioReloads, f.Snap.State.Engine.Kind == state.EngineRunning, d.slowAudio(nil))
			} else {
				a.ClosePopups()
			}
		}
		if !a.open {
			return
		}
		if !a.Loaded || f.Snap.State.Engine.Kind != state.EngineRunning {
			kit.Text(c, loc.T(i18n.AudioDevicesAppear), tokens.FieldHelp).TextColor(env.P.TextSecondary)
			return
		}
		rings := ringing(f)
		a.InputPicker(c, loc, rings, func(k domain.Option[present.AudioDeviceKey], done func(app.AudioData, bool)) {
			d.slowAudio(func(e *app.Env) { e.Audio.SelectInput(e.Store, k) })(done)
		})
		a.OutputPicker(c, loc, rings, func(k domain.Option[present.AudioDeviceKey], done func(app.AudioData, bool)) {
			d.slowAudio(func(e *app.Env) { e.Audio.SelectOutput(e.Store, k) })(done)
		})
		if e, ok := a.Data.Error.Get(); ok {
			kit.ErrorNotice(c, kit.NoticeProps{Key: "audio-error", Severity: kit.NoticeError, Title: present.Sanitize(e.Title, 120), Message: present.Sanitize(e.Detail, 300)})
		}
	})
}

// ringing reports whether a call or incoming handoff rings in the frame's state.
func ringing(f shell.Frame) bool {
	if len(vm.HandoffRinging(f.Snap.Handoff)) > 0 {
		return true
	}
	for _, c := range f.Snap.State.LiveCalls() {
		if c.State == domain.CallIncoming {
			return true
		}
	}
	return false
}
