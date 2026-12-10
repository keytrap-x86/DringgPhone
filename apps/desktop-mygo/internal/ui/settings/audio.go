package settings

import (
	"strconv"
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
)

// audio is the view state of the Audio pane. The devices are read on the SLOW lane (never on the UI goroutine) and kept here.
type audio struct {
	data   app.AudioData
	loaded bool
	// keyTones is the key tones switch while its choice is being saved.
	keyTones flag
	// autoRecord is the auto-record switch while its choice is being saved.
	autoRecord    flag
	recFolder     string
	recFolderInit bool
	recFolderBusy bool

	// requests are numbered; the lane is serial so answers arrive in order, and one older than what is shown is dropped.
	sent, applied uint64
	reading       bool
	again         bool

	// reloads is the Snapshot.AudioReloads the pane has read for: the core bumps it whenever a reload (the engine started, a
	// hot-plug poll or an AudioDevicesChanged report found a change) altered what the model shows, and the core's own hardware poll
	// runs while this pane is shown (SettingsPaneShown), so the pane never polls.
	reloads  uint64
	readOnce bool
	running  bool

	// pickers: the value each Select shows; a choice the user just made stays until the core has answered.
	mic, spk         string
	micBusy, spkBusy bool
	// micOpen and spkOpen are the open flags of the two lists (owned here so that a ringing call closes them: see picker).
	micOpen, spkOpen bool
}

// invalidate asks for a read at the next opportunity (the pane just appeared).
func (a *audio) invalidate() { a.readOnce = false }

// visible reports whether the Audio pane is on screen now.
func (d *Dest) audioVisible() bool {
	return d.current && d.told == domain.Some(present.SettingsPaneAudio)
}

// observeAudio re-reads the devices when the pane appeared, when the core says its audio model changed (Snapshot.AudioReloads)
// or when the engine started or stopped, while the pane is shown.
func (d *Dest) observeAudio(f shell.Frame) {
	a := &d.aud
	if !d.audioVisible() {
		return
	}
	running := f.Snap.State.Engine.Kind == state.EngineRunning
	if !a.readOnce || f.Snap.AudioReloads != a.reloads || running != a.running {
		a.reloads, a.readOnce, a.running = f.Snap.AudioReloads, true, running
		d.readAudio()
	}
}

// request runs one audio operation of the core and applies its answer unless a newer one is already shown.
func (d *Dest) request(run func(done func(app.AudioData)), then func()) {
	a := &d.aud
	a.sent++
	seq := a.sent
	run(func(data app.AudioData) {
		if then != nil {
			then()
		}
		if seq < a.applied {
			return
		}
		a.applied = seq
		a.data, a.loaded = data, true
	})
}

// readAudio asks the core for the model as it is; a read while one runs is asked again when it ends.
func (d *Dest) readAudio() {
	a := &d.aud
	if a.reading {
		a.again = true
		return
	}
	a.reading = true
	d.request(d.core.AudioRead, func() {
		a.reading = false
		if a.again {
			a.again = false
			d.readAudio()
		}
	})
}

// choiceValue is the Value of the entry the preference selects.
func choiceValue(choices []present.AudioChoice, saved domain.Option[present.AudioDeviceKey]) string {
	if k, ok := saved.Get(); ok {
		for _, c := range choices {
			if c.Key == domain.Some(k) {
				return c.ID()
			}
		}
	}
	return "default"
}

// selectOptions are the entries of a picker. A saved device that is not connected keeps its name as the label and its status
// ("(not connected)") as the Suffix, which the picker never cuts, so nothing of it is lost in a narrow window.
func selectOptions(loc i18n.Localizer, choices []present.AudioChoice, selected string) []kit.SelectOption {
	opts := make([]kit.SelectOption, len(choices))
	for i, ch := range choices {
		// a device that is not connected cannot be chosen, but the saved one stays listed (and selected)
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

// microphoneNotice is UI-211: the OS privacy switch of the microphone is off (Windows, read by the core's probe). The notice says
// which switch and a button opens the system page that turns it on; nothing is shown while access is granted or unknown.
func (d *Dest) microphoneNotice(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	m := f.Snap.OS.Microphone
	if !m.Denied() {
		return
	}
	kit.ErrorNotice(c, kit.NoticeProps{Key: "microphone-access", Severity: kit.NoticeWarning, Title: m.Title(loc), Message: m.Detail(loc)})
	if uri := m.SettingsURI; uri != "" {
		if kit.Button(c, kit.ButtonProps{Key: "microphone-settings", Label: loc.T(i18n.OpenMicrophoneSettings), Variant: kit.VariantOutline, Wrap: true}).AlignSelf(ui.Start).Clicked() {
			c.OpenURL(uri) // the core's own settings page (ms-settings:), not a link from the network
		}
	}
}

// deviceSections are the two pickers, the device notices and the line about immediate changes (the devices are loaded and the engine runs).
func (d *Dest) deviceSections(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	a := &d.aud
	section(c, "devices", tr(loc, kDevices), func() {
		d.picker(c, env, loc, f, "mic", loc.T(i18n.Microphone), a.data.InputChoices, a.data.Preference.Input, &a.mic, &a.micBusy, &a.micOpen,
			func(k domain.Option[present.AudioDeviceKey], then func()) {
				d.request(func(done func(app.AudioData)) { d.core.AudioSelectInput(k, done) }, then)
			})
		d.picker(c, env, loc, f, "speaker", loc.T(i18n.Speaker), a.data.OutputChoices, a.data.Preference.Output, &a.spk, &a.spkBusy, &a.spkOpen,
			func(k domain.Option[present.AudioDeviceKey], then func()) {
				d.request(func(done func(app.AudioData)) { d.core.AudioSelectOutput(k, done) }, then)
			})
	})
	for i, n := range a.data.Notices {
		kit.ErrorNotice(c, kit.NoticeProps{Key: "audio-notice-" + strconv.Itoa(i), Severity: kit.NoticeWarning, Message: n})
	}
	if e, ok := a.data.Error.Get(); ok {
		kit.ErrorNotice(c, kit.NoticeProps{Key: "audio-error", Severity: kit.NoticeError, Title: present.Sanitize(e.Title, 120), Message: present.Sanitize(e.Detail, 300)})
	}
	help(c, env, loc.T(i18n.AudioChangeAppliesImmediately))
}

func (d *Dest) audioPane(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	a := &d.aud
	d.observeAudio(f)
	d.scroll(c, f, "audio-scroll", func(inner float32) {
		d.header(c, env, loc, f, present.SettingsPaneAudio.Title(loc))
		d.microphoneNotice(c, env, loc, f)
		if !a.loaded || f.Snap.State.Engine.Kind != state.EngineRunning {
			status(c, env, loc.T(i18n.AudioDevicesAppear))
		} else {
			d.deviceSections(c, env, loc, f)
		}
		// the ringtone does not depend on the SIP engine: it is shown whether or not the devices are
		d.ringtoneSection(c, env, loc, f)
		d.keyTonesSection(c, env, loc, f)
		d.recordingSection(c, env, loc, f)
	})
}

// picker is a labelled Select of the entries of one direction. While a call rings its list is shut (and cannot be opened): a popup
// takes the first press that lands outside it to close itself, which would turn the first press on Answer or Decline into a no-op.
func (d *Dest) picker(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, key, label string, choices []present.AudioChoice, saved domain.Option[present.AudioDeviceKey],
	value *string, busy, open *bool, choose func(domain.Option[present.AudioDeviceKey], func())) {
	if !*busy {
		*value = choiceValue(choices, saved)
	}
	if ringing(f) {
		*open = false
	}
	ui.Column(c.Key(key)).AlignItems(ui.Stretch).Gap(tokens.DialFieldGap).Children(func() {
		kit.Text(c, label, tokens.FieldLabel)
		if kit.Select(c, kit.SelectProps{Key: "select", Value: value, Options: selectOptions(loc, choices, *value), AccessLabel: label, Wrap: true, Open: open}).AlignSelf(ui.Stretch).Changed() {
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

// keyTonesSection is the switch of the dial key tones (a short tone for each key while a number is dialled, from the pad or the
// keyboard). Like the ringtone it does not depend on the SIP engine, and it is absent when the app plays no sound of its own
// (Snapshot.OS.KeyTones: null audio, no system integration).
func (d *Dest) keyTonesSection(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	if !f.Snap.OS.KeyTones {
		return
	}
	section(c, "key-tones", tr(loc, kKeyTones), func() {
		on := d.aud.keyTones.value(f.Snap.KeyTones)
		if toggleRow(c, "key-tones-on", tr(loc, kKeyTonesToggle), &on, false) {
			d.aud.keyTones.set(on)
			d.core.SetKeyTones(on, func() { d.aud.keyTones.done() })
		}
		help(c, env, tr(loc, kKeyTonesNote))
	})
}

// recordingSection configures local WAV call recording: automatic recording on answer and the output folder.
func (d *Dest) recordingSection(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	a := &d.aud
	if !a.recFolderInit {
		a.recFolder = f.Snap.RecordingFolder
		a.recFolderInit = true
	}
	section(c, "call-recording", tr(loc, kCallRecording), func() {
		on := a.autoRecord.value(f.Snap.AutoRecord)
		if toggleRow(c, "auto-record-on", tr(loc, kAutoRecordToggle), &on, false) {
			a.autoRecord.set(on)
			d.core.SetAutoRecord(on, func() { a.autoRecord.done() })
		}
		help(c, env, tr(loc, kAutoRecordNote))
		ui.Column(c.Key("recordings-folder")).AlignItems(ui.Stretch).Gap(tokens.DialFieldGap).Children(func() {
			label := tr(loc, kRecordingsFolder)
			kit.Text(c, label, tokens.FieldLabel)
			inp := kit.Input(c, kit.InputProps{
				Key:         "rec-folder-input",
				Value:       &a.recFolder,
				Placeholder: f.Snap.DefaultRecordingFolder,
				AccessLabel: label,
				Disabled:    a.recFolderBusy,
			}).AlignSelf(ui.Stretch)
			dirty := strings.TrimSpace(a.recFolder) != strings.TrimSpace(f.Snap.RecordingFolder)
			save := func() {
				a.recFolderBusy = true
				dir := strings.TrimSpace(a.recFolder)
				a.recFolder = dir
				d.core.SetRecordingFolder(dir, func() { a.recFolderBusy = false })
			}
			if inp.Submitted() && dirty && !a.recFolderBusy {
				save()
			}
			ui.Row(c.Key("rec-folder-actions")).Wrap().Gap(tokens.DialFieldGap).Children(func() {
				if kit.Button(c, kit.ButtonProps{
					Key:      "rec-folder-save",
					Label:    tr(loc, kRecordingsFolderSave),
					Variant:  kit.VariantOutline,
					Size:     kit.SizeSm,
					Disabled: !dirty || a.recFolderBusy,
					Busy:     a.recFolderBusy,
				}).Clicked() && dirty && !a.recFolderBusy {
					save()
				}
				if f.Snap.RecordingFolder != "" || strings.TrimSpace(a.recFolder) != "" {
					if kit.Button(c, kit.ButtonProps{
						Key:      "rec-folder-reset",
						Label:    tr(loc, kRecordingsFolderReset),
						Variant:  kit.VariantGhost,
						Size:     kit.SizeSm,
						Disabled: a.recFolderBusy,
					}).Clicked() && !a.recFolderBusy {
						a.recFolder = ""
						a.recFolderBusy = true
						d.core.SetRecordingFolder("", func() { a.recFolderBusy = false })
					}
				}
			})
			if f.Snap.DefaultRecordingFolder != "" {
				help(c, env, tr(loc, kRecordingsFolderNote, i18n.A("path", f.Snap.DefaultRecordingFolder)))
			}
		})
	})
}
