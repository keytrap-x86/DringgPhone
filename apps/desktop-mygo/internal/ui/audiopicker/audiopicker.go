// Package audiopicker owns the shared audio device formatting, reload-coalescing state, and picker rendering
// used by both the Calls in-call audio controls and the Settings Audio pane.
//
// All methods of State run on the UI goroutine only. Blocking core work is delegated through pluggable runner
// callbacks whose done closures are invoked back on the UI goroutine.
package audiopicker

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// State is the view state of a pair of microphone and speaker pickers. The devices are read off the UI goroutine
// through a caller-provided runner and kept here.
type State struct {
	Data app.AudioData
	// Loaded reports whether Data was read at least once.
	Loaded bool

	// requests are numbered; the lane is serial so answers arrive in order, and one older than what is shown is dropped.
	sent, applied  uint64
	reading, again bool

	// reloads is the Snapshot.AudioReloads the lists were read for: the core bumps it whenever a reload (the engine
	// started, a hot-plug poll, or an AudioDevicesChanged report) altered what the model shows, so a device that
	// appears or disappears updates the pickers without any poll of the screen.
	reloads  uint64
	readOnce bool
	running  bool

	// generation invalidates in-flight callbacks across Reset (e.g. when the toolkit window closes to the tray).
	generation uint64

	// the value each Select shows (a choice just made stays until the core has answered) and the open flags of the
	// two lists, owned here so that a ringing call can shut them.
	mic, spk         string
	micBusy, spkBusy bool
	micOpen, spkOpen bool
}

// Invalidate asks for a read at the next Observe opportunity.
func (s *State) Invalidate() { s.readOnce = false }

// ClosePopups closes both the microphone and speaker picker popups.
func (s *State) ClosePopups() { s.micOpen, s.spkOpen = false, false }

// Reset releases all cached device state, pending flags, and open popups, and advances the generation so callbacks
// from in-flight jobs started before Reset are ignored.
func (s *State) Reset() {
	gen := s.generation + 1
	*s = State{generation: gen}
}

// Observe re-reads the audio device lists when they have not been read yet, when Snapshot.AudioReloads changed,
// or when the engine running state changed.
func (s *State) Observe(reloads uint64, running bool, read func(done func(app.AudioData, bool))) {
	if !s.readOnce || reloads != s.reloads || running != s.running {
		s.reloads, s.readOnce, s.running = reloads, true, running
		s.Read(read)
	}
}

// Request runs one audio operation via run and applies its answer unless Reset was called or a newer answer is
// already shown. When ok is false, then still runs (for the current generation) without updating Data or Loaded.
func (s *State) Request(run func(done func(app.AudioData, bool)), then func()) {
	s.sent++
	seq := s.sent
	gen := s.generation
	run(func(data app.AudioData, ok bool) {
		if gen != s.generation {
			return
		}
		if then != nil {
			then()
		}
		if !ok || seq < s.applied {
			return
		}
		s.applied = seq
		s.Data, s.Loaded = data, true
	})
}

// Read asks for the audio model as it is; a Read called while one runs is coalesced and asked once when it ends.
func (s *State) Read(run func(done func(app.AudioData, bool))) {
	if s.reading {
		s.again = true
		return
	}
	s.reading = true
	s.Request(run, func() {
		s.reading = false
		if s.again {
			s.again = false
			s.Read(run)
		}
	})
}

// InputPicker renders the labelled microphone Select widget backed by s.Data.InputChoices.
// While ringing is true its popup is shut (and cannot be opened) so the first press outside it reaches Answer or Decline.
func (s *State) InputPicker(c *ui.Context, loc i18n.Localizer, ringing bool, choose func(domain.Option[present.AudioDeviceKey], func(app.AudioData, bool))) {
	s.picker(c, loc, ringing, "mic", loc.T(i18n.Microphone), s.Data.InputChoices, s.Data.Preference.Input, &s.mic, &s.micBusy, &s.micOpen, choose)
}

// OutputPicker renders the labelled speaker Select widget backed by s.Data.OutputChoices.
// While ringing is true its popup is shut (and cannot be opened) so the first press outside it reaches Answer or Decline.
func (s *State) OutputPicker(c *ui.Context, loc i18n.Localizer, ringing bool, choose func(domain.Option[present.AudioDeviceKey], func(app.AudioData, bool))) {
	s.picker(c, loc, ringing, "speaker", loc.T(i18n.Speaker), s.Data.OutputChoices, s.Data.Preference.Output, &s.spk, &s.spkBusy, &s.spkOpen, choose)
}

// picker is a labelled Select of the entries of one direction. While a call rings its list is shut (and cannot be opened):
// a popup takes the first press that lands outside it to close itself, which would turn the first press on Answer or
// Decline into a no-op.
func (s *State) picker(c *ui.Context, loc i18n.Localizer, ringing bool, key, label string, choices []present.AudioChoice, saved domain.Option[present.AudioDeviceKey],
	value *string, busy, open *bool, choose func(domain.Option[present.AudioDeviceKey], func(app.AudioData, bool))) {
	if !*busy {
		*value = ChoiceValue(choices, saved)
	}
	if ringing {
		*open = false
	}
	gap := tokens.DialFieldGap
	if theme.Of(c).Compact {
		gap = tokens.CompactFormFieldGap
	}
	ui.Column(c.Key(key)).AlignItems(ui.Stretch).Gap(gap).Children(func() {
		kit.Text(c, label, tokens.FieldLabel)
		if kit.Select(c, kit.SelectProps{Key: "select", Value: value, Options: Options(loc, choices, *value), AccessLabel: label, Wrap: true, Open: open}).AlignSelf(ui.Stretch).Changed() {
			for _, ch := range choices {
				if ch.ID() == *value {
					*busy = true
					s.Request(func(done func(app.AudioData, bool)) { choose(ch.Key, done) }, func() { *busy = false })
					break
				}
			}
		}
	})
}

// ChoiceValue is the Value of the entry the preference selects (the system default when none).
func ChoiceValue(choices []present.AudioChoice, saved domain.Option[present.AudioDeviceKey]) string {
	if k, ok := saved.Get(); ok {
		for _, c := range choices {
			if c.Key == domain.Some(k) {
				return c.ID()
			}
		}
	}
	return "default"
}

// Options are the entries of a picker. A saved device that is not connected keeps its name as the label and its status
// ("(not connected)") as the Suffix, which the picker never cuts, so nothing of it is lost in a narrow window.
func Options(loc i18n.Localizer, choices []present.AudioChoice, selected string) []kit.SelectOption {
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
