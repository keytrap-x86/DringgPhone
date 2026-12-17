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
	"dringgphone/desktop/internal/ui/audiopicker"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// audio is the view state of the Audio pane. The devices are read on the SLOW lane (never on the UI goroutine) and kept here.
type audio struct {
	audiopicker.State
	// keyTones is the key tones switch while its choice is being saved.
	keyTones flag
	// autoRecord is the auto-record switch while its choice is being saved.
	autoRecord    flag
	recFolder     string
	recFolderInit bool
	recFolderBusy bool
}

// invalidate asks for a read at the next opportunity (the pane just appeared).
func (a *audio) invalidate() { a.Invalidate() }

// visible reports whether the Audio pane is on screen now.
func (d *Dest) audioVisible() bool {
	return d.current && d.told == domain.Some(present.SettingsPaneAudio)
}

// observeAudio re-reads the devices when the pane appeared, when the core says its audio model changed (Snapshot.AudioReloads)
// or when the engine started or stopped, while the pane is shown.
func (d *Dest) observeAudio(f shell.Frame) {
	if !d.audioVisible() {
		return
	}
	d.aud.Observe(f.Snap.AudioReloads, f.Snap.State.Engine.Kind == state.EngineRunning, func(done func(app.AudioData, bool)) {
		d.core.AudioRead(func(data app.AudioData) { done(data, true) })
	})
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
	rings := vm.Ringing(f.Snap.State, f.Snap.Handoff)
	section(c, "devices", tr(loc, kDevices), func() {
		a.InputPicker(c, loc, rings, func(k domain.Option[present.AudioDeviceKey], done func(app.AudioData, bool)) {
			d.core.AudioSelectInput(k, func(data app.AudioData) { done(data, true) })
		})
		a.OutputPicker(c, loc, rings, func(k domain.Option[present.AudioDeviceKey], done func(app.AudioData, bool)) {
			d.core.AudioSelectOutput(k, func(data app.AudioData) { done(data, true) })
		})
	})
	for i, n := range a.Data.Notices {
		kit.ErrorNotice(c, kit.NoticeProps{Key: "audio-notice-" + strconv.Itoa(i), Severity: kit.NoticeWarning, Message: n})
	}
	if e, ok := a.Data.Error.Get(); ok {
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
		if !a.Loaded || f.Snap.State.Engine.Kind != state.EngineRunning {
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
		fieldGap := tokens.DialFieldGap
		if env.Compact {
			fieldGap = tokens.CompactFormFieldGap
		}
		ui.Column(c.Key("recordings-folder")).AlignItems(ui.Stretch).Gap(fieldGap).Children(func() {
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
			ui.Row(c.Key("rec-folder-actions")).Wrap().Gap(fieldGap).Children(func() {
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
