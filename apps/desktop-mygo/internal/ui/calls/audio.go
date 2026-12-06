package calls

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// callAudio is the state of the inline audio devices of the call surface (UI-273): the button that shows them and the two pickers. The
// devices are read on the SLOW lane (never on the UI goroutine) and kept here; the pickers are the ones of Settings > Audio over the same
// model, so a change made here is the change made there.
type callAudio struct {
	open bool
	data app.AudioData
	// loaded says data was read at least once.
	loaded bool

	// requests are numbered; the lane is serial so the answers arrive in order, and one older than what is shown is dropped.
	sent, applied  uint64
	reading, again bool

	// reloads is the Snapshot.AudioReloads the lists were read for: the core bumps it when a reload (the engine started, a hot-plug
	// poll, an AudioDevicesChanged report) altered what the model shows, so a device that appears or goes during the call updates the
	// pickers without any poll of this screen.
	reloads  uint64
	readOnce bool
	running  bool

	// the value each Select shows (a choice just made stays until the core has answered) and the open flags of the two lists, owned
	// here so that a ringing call can shut them (see picker).
	mic, spk         string
	micBusy, spkBusy bool
	micOpen, spkOpen bool
}

// audioOffered reports whether a call is live, which is when the devices are offered (Rust: the toggle exists while the model has live
// calls).
func audioOffered(f shell.Frame) bool { return len(f.Snap.State.LiveCalls()) > 0 }

// observeAudio keeps the lists current while they are shown and puts the section away when the last call is over.
func (d *Dest) observeAudio(f shell.Frame) {
	a := &d.aud
	if !audioOffered(f) {
		a.open, a.readOnce, a.micOpen, a.spkOpen = false, false, false, false
		return
	}
	if !a.open {
		return
	}
	running := f.Snap.State.Engine.Kind == state.EngineRunning
	if !a.readOnce || f.Snap.AudioReloads != a.reloads || running != a.running {
		a.reloads, a.readOnce, a.running = f.Snap.AudioReloads, true, running
		d.readAudio()
	}
}

// audioRequest runs one audio operation of the core (on the SLOW lane, with the model that lane owns) and applies its answer unless a
// newer one is already shown.
func (d *Dest) audioRequest(op func(e *app.Env), then func()) {
	a := &d.aud
	a.sent++
	seq := a.sent
	generation := d.audioGeneration
	var data app.AudioData
	var ok bool
	d.svc.SlowJob(func(e *app.Env) {
		if e.Audio == nil {
			return
		}
		op(e)
		data, ok = audioCopy(e), true
	}, func() {
		if generation != d.audioGeneration {
			return
		}
		if then != nil {
			then()
		}
		if !ok || seq < a.applied {
			return
		}
		a.applied = seq
		a.data, a.loaded = data, true
	})
}

// audioCopy is a copy of the audio-device model (what the core's AudioRead hands the Audio pane).
func audioCopy(e *app.Env) app.AudioData {
	return app.AudioData{InputChoices: e.Audio.InputChoices(), OutputChoices: e.Audio.OutputChoices(), Preference: e.Audio.Preference(),
		Notices: slices.Clone(e.Audio.Notices()), Error: e.Audio.Error(), Devices: slices.Clone(e.Audio.Devices())}
}

// readAudio asks for the model as it is; a read while one runs is asked again when it ends.
func (d *Dest) readAudio() {
	a := &d.aud
	if a.reading {
		a.again = true
		return
	}
	a.reading = true
	d.audioRequest(func(*app.Env) {}, func() {
		a.reading = false
		if a.again {
			a.again = false
			d.readAudio()
		}
	})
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
				a.reloads, a.readOnce, a.running = f.Snap.AudioReloads, true, f.Snap.State.Engine.Kind == state.EngineRunning
				d.readAudio()
			} else {
				a.micOpen, a.spkOpen = false, false
			}
		}
		if !a.open {
			return
		}
		if !a.loaded || f.Snap.State.Engine.Kind != state.EngineRunning {
			kit.Text(c, loc.T(i18n.AudioDevicesAppear), tokens.FieldHelp).TextColor(env.P.TextSecondary)
			return
		}
		d.picker(c, loc, f, "mic", loc.T(i18n.Microphone), a.data.InputChoices, a.data.Preference.Input, &a.mic, &a.micBusy, &a.micOpen,
			func(k domain.Option[present.AudioDeviceKey], then func()) {
				d.audioRequest(func(e *app.Env) { e.Audio.SelectInput(e.Store, k) }, then)
			})
		d.picker(c, loc, f, "speaker", loc.T(i18n.Speaker), a.data.OutputChoices, a.data.Preference.Output, &a.spk, &a.spkBusy, &a.spkOpen,
			func(k domain.Option[present.AudioDeviceKey], then func()) {
				d.audioRequest(func(e *app.Env) { e.Audio.SelectOutput(e.Store, k) }, then)
			})
		if e, ok := a.data.Error.Get(); ok {
			kit.ErrorNotice(c, kit.NoticeProps{Key: "audio-error", Severity: kit.NoticeError, Title: present.Sanitize(e.Title, 120), Message: present.Sanitize(e.Detail, 300)})
		}
	})
}

// picker is a labelled Select of the entries of one direction (the Settings pane's, UI-203). While a call rings its list is shut (and
// cannot be opened): a popup takes the first press that lands outside it to close itself, which would turn the first press on Answer or
// Decline into a no-op.
func (d *Dest) picker(c *ui.Context, loc i18n.Localizer, f shell.Frame, key, label string, choices []present.AudioChoice, saved domain.Option[present.AudioDeviceKey],
	value *string, busy, open *bool, choose func(domain.Option[present.AudioDeviceKey], func())) {
	if !*busy {
		*value = audioChoiceValue(choices, saved)
	}
	if ringing(f) {
		*open = false
	}
	ui.Column(c.Key(key)).AlignItems(ui.Stretch).Gap(tokens.DialFieldGap).Children(func() {
		kit.Text(c, label, tokens.FieldLabel)
		if kit.Select(c, kit.SelectProps{Key: "select", Value: value, Options: audioOptions(loc, choices, *value), AccessLabel: label, Wrap: true, Open: open}).AlignSelf(ui.Stretch).Changed() {
			for _, ch := range choices {
				if ch.ID() == *value {
					*busy = true
					choose(ch.Key, func() { *busy = false })
					break
				}
			}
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

// audioChoiceValue is the Value of the entry the preference selects (the system default when none).
func audioChoiceValue(choices []present.AudioChoice, saved domain.Option[present.AudioDeviceKey]) string {
	if k, ok := saved.Get(); ok {
		for _, c := range choices {
			if c.Key == domain.Some(k) {
				return c.ID()
			}
		}
	}
	return "default"
}

// audioOptions are the entries of a picker. A saved device that is not connected keeps its name as the label and its status
// ("(not connected)") as the Suffix, which the picker never cuts, so nothing of it is lost in a narrow window.
func audioOptions(loc i18n.Localizer, choices []present.AudioChoice, selected string) []kit.SelectOption {
	opts := make([]kit.SelectOption, len(choices))
	for i, ch := range choices {
		o := kit.SelectOption{Value: ch.ID(), Label: ch.Title, Disabled: !ch.Connected && ch.ID() != selected}
		if k, ok := ch.Key.Get(); ok && !ch.Connected {
			name := present.SanitizeDeviceName(k.Name)
			if suffix := strings.TrimSpace(loc.Tr(i18n.DeviceNotConnected, i18n.A("name", ""))); suffix != "" && ch.Title == loc.Tr(i18n.DeviceNotConnected, i18n.A("name", name)) {
				o.Label, o.Suffix = name, suffix
			}
		}
		opts[i] = o
	}
	return opts
}
