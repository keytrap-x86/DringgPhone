package settings

import (
	"strconv"
	"time"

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

// audioPoll is how often the pane asks the core for the devices again while it is on screen: the core also tells when the list
// changed (AudioDevicesRevision), this is the safety net for a hardware change it did not report.
const audioPoll = 3 * time.Second

// audio is the view state of the Audio pane. The devices are read on the SLOW lane (never on the UI goroutine) and kept here.
type audio struct {
	data   app.AudioData
	loaded bool

	// requests are numbered; the lane is serial so answers arrive in order, and one older than what is shown is dropped.
	sent, applied uint64
	reading       bool
	again         bool

	rev     uint64
	revSet  bool
	running bool

	// pickers: the value each Select shows; a choice the user just made stays until the core has answered.
	mic, spk         string
	micBusy, spkBusy bool

	next    time.Time
	nextSet bool
}

// invalidate asks for a read at the next opportunity (the pane just appeared).
func (a *audio) invalidate() { a.revSet, a.nextSet = false, false }

// visible reports whether the Audio pane is on screen now.
func (d *Dest) audioVisible() bool {
	return d.current && d.told == domain.Some(present.SettingsPaneAudio)
}

// observeAudio re-reads the devices when the core says they changed or the engine started, while the pane is shown.
func (d *Dest) observeAudio(f shell.Frame) {
	a := &d.aud
	if !d.audioVisible() {
		return
	}
	s := f.Snap.State
	running := s.Engine.Kind == state.EngineRunning
	if !a.revSet || s.AudioDevicesRevision != a.rev || running != a.running {
		a.rev, a.revSet, a.running = s.AudioDevicesRevision, true, running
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

func selectOptions(choices []present.AudioChoice, selected string) []kit.SelectOption {
	opts := make([]kit.SelectOption, len(choices))
	for i, ch := range choices {
		// a device that is not connected cannot be chosen, but the saved one stays listed (and selected)
		opts[i] = kit.SelectOption{Value: ch.ID(), Label: ch.Title, Disabled: !ch.Connected && ch.ID() != selected}
	}
	return opts
}

func (d *Dest) audioPane(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	a := &d.aud
	d.observeAudio(f)
	// the safety net: while the pane is on screen the devices are read now and then
	if d.audioVisible() {
		now := c.Now()
		if !a.nextSet || !now.Before(a.next) {
			a.next, a.nextSet = now.Add(audioPoll), true
			d.readAudio()
		}
		c.After(a.next.Sub(now))
	}
	d.scroll(c, f, "audio-scroll", func(inner float32) {
		d.header(c, env, loc, f, present.SettingsPaneAudio.Title(loc))
		if !a.loaded || f.Snap.State.Engine.Kind != state.EngineRunning {
			status(c, env, loc.T(i18n.AudioDevicesAppear))
			return
		}
		section(c, "devices", tr(loc, kDevices), func() {
			d.picker(c, env, loc, "mic", loc.T(i18n.Microphone), a.data.InputChoices, a.data.Preference.Input, &a.mic, &a.micBusy,
				func(k domain.Option[present.AudioDeviceKey], then func()) {
					d.request(func(done func(app.AudioData)) { d.core.AudioSelectInput(k, done) }, then)
				})
			d.picker(c, env, loc, "speaker", loc.T(i18n.Speaker), a.data.OutputChoices, a.data.Preference.Output, &a.spk, &a.spkBusy,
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
		if f.Snap.OS.CustomRingtone {
			help(c, env, tr(loc, kRingtoneNote))
		}
	})
}

// picker is a labelled Select of the entries of one direction.
func (d *Dest) picker(c *ui.Context, env theme.Env, loc i18n.Localizer, key, label string, choices []present.AudioChoice, saved domain.Option[present.AudioDeviceKey],
	value *string, busy *bool, choose func(domain.Option[present.AudioDeviceKey], func())) {
	if !*busy {
		*value = choiceValue(choices, saved)
	}
	ui.Column(c.Key(key)).AlignItems(ui.Stretch).Gap(tokens.DialFieldGap).Children(func() {
		kit.Text(c, label, tokens.FieldLabel)
		if kit.Select(c, kit.SelectProps{Key: "select", Value: value, Options: selectOptions(choices, *value), AccessLabel: label}).AlignSelf(ui.Stretch).Changed() {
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
