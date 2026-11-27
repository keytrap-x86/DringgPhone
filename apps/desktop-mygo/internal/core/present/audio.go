package present

import (
	"strings"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
)

// Audio device choice: a saved preference (by name and driver, never by the core's index) mapped onto the core's
// current device list. Ported from `AudioPreference.swift` through Rust `presentation/audio.rs`.

// unitSeparator is U+001F, which cannot appear in a device name the core returns (control characters are repaired).
const unitSeparator = "\u001F"

// AudioDeviceKey is a device as the user chose it: by name and driver, never by the core's index (indices change
// on every refresh). Comparable.
type AudioDeviceKey struct {
	Name   string
	Driver string
}

// NewAudioDeviceKey builds a key.
func NewAudioDeviceKey(name, driver string) AudioDeviceKey {
	return AudioDeviceKey{Name: name, Driver: driver}
}

// AudioDeviceKeyOf is the key of a device of the core's list.
func AudioDeviceKeyOf(d domain.AudioDevice) AudioDeviceKey {
	return NewAudioDeviceKey(d.Name, d.Driver)
}

// Matches reports whether d is this device: exact, case-sensitive match of name and driver.
func (k AudioDeviceKey) Matches(d domain.AudioDevice) bool {
	return d.Name == k.Name && d.Driver == k.Driver
}

// encode is "driver<US>name".
func (k AudioDeviceKey) encode() string { return k.Driver + unitSeparator + k.Name }

// decodeAudioDeviceKey splits at the FIRST separator; an empty name (or no separator) is absent.
func decodeAudioDeviceKey(s string) domain.Option[AudioDeviceKey] {
	driver, name, ok := strings.Cut(s, unitSeparator)
	if !ok || name == "" {
		return domain.None[AudioDeviceKey]()
	}
	return domain.Some(NewAudioDeviceKey(name, driver))
}

// AudioPreference is the saved choice. Absent = "System default". A saved device that is currently absent is kept,
// so it is used again as soon as it is plugged back in. Comparable; the zero value is "System default" twice.
type AudioPreference struct {
	Input  domain.Option[AudioDeviceKey]
	Output domain.Option[AudioDeviceKey]
}

// Preference keys (before identity namespacing).
const (
	audioInputPrefKey  = "audioInput"
	audioOutputPrefKey = "audioOutput"
)

// LoadAudioPreference reads the preference. An unreadable value is "System default".
func LoadAudioPreference(prefs platform.Preferences, identity platform.AppIdentity) AudioPreference {
	read := func(k string) domain.Option[AudioDeviceKey] {
		s, ok := prefs.GetString(identity.PrefKey(k)).Get()
		if !ok {
			return domain.None[AudioDeviceKey]()
		}
		return decodeAudioDeviceKey(s)
	}
	return AudioPreference{Input: read(audioInputPrefKey), Output: read(audioOutputPrefKey)}
}

// Save writes the preference; "System default" removes the key, so a default preference stores nothing.
func (p AudioPreference) Save(prefs platform.Preferences, identity platform.AppIdentity) {
	for _, e := range [...]struct {
		k string
		v domain.Option[AudioDeviceKey]
	}{{audioInputPrefKey, p.Input}, {audioOutputPrefKey, p.Output}} {
		if key, ok := e.v.Get(); ok {
			prefs.SetString(identity.PrefKey(e.k), key.encode())
		} else {
			prefs.Remove(identity.PrefKey(e.k))
		}
	}
}

// SelectionPlan is what to ask the core for, given the saved preference and the current device list.
type SelectionPlan struct {
	Capture  domain.AudioDeviceSelection
	Playback domain.AudioDeviceSelection
	// MissingInput and MissingOutput are the saved devices that are not in the list now (the system default is used
	// meanwhile).
	MissingInput  domain.Option[AudioDeviceKey]
	MissingOutput domain.Option[AudioDeviceKey]
}

// ResolveAudioSelection maps the preference onto the device list (Rust `audio::resolve`). A saved device must match
// by name AND driver and be usable for its direction (input channels for the microphone, output channels for the
// speaker); otherwise the system default is selected and the device is reported missing.
func ResolveAudioSelection(p AudioPreference, devices []domain.AudioDevice) SelectionPlan {
	pick := func(key domain.Option[AudioDeviceKey], usable func(domain.AudioDevice) bool) (domain.AudioDeviceSelection, domain.Option[AudioDeviceKey]) {
		k, ok := key.Get()
		if !ok {
			return domain.SystemDefaultSelection(), domain.None[AudioDeviceKey]()
		}
		for _, d := range devices {
			if usable(d) && k.Matches(d) {
				return domain.DeviceSelection(d.ID), domain.None[AudioDeviceKey]()
			}
		}
		return domain.SystemDefaultSelection(), domain.Some(k)
	}
	ci, mi := pick(p.Input, func(d domain.AudioDevice) bool { return d.InputChannels > 0 })
	po, mo := pick(p.Output, func(d domain.AudioDevice) bool { return d.OutputChannels > 0 })
	return SelectionPlan{Capture: ci, Playback: po, MissingInput: mi, MissingOutput: mo}
}

// AudioSelectionNotices are the visible notices for saved devices that are absent (input first). Device names are
// untrusted: sanitised, never truncated.
func AudioSelectionNotices(loc i18n.Localizer, plan SelectionPlan) []string {
	n := []string{}
	if k, ok := plan.MissingInput.Get(); ok {
		n = append(n, loc.Tr(i18n.MicrophoneNotConnected, i18n.A("name", SanitizeDeviceName(k.Name))))
	}
	if k, ok := plan.MissingOutput.Get(); ok {
		n = append(n, loc.Tr(i18n.SpeakerNotConnected, i18n.A("name", SanitizeDeviceName(k.Name))))
	}
	return n
}

// AudioChoice is one entry of a picker.
type AudioChoice struct {
	// Key is absent for "System default".
	Key   domain.Option[AudioDeviceKey]
	Title string
	// Connected is false for a saved device that is not connected now (shown struck-through with a hint).
	Connected bool
}

// ID is "default" for the system default, otherwise the encoding of the key ("driver<US>name").
func (c AudioChoice) ID() string {
	if k, ok := c.Key.Get(); ok {
		return k.encode()
	}
	return "default"
}

// AudioChoices lists "System default (current name)" first, then the connected devices of the direction, then the
// saved-but-absent device.
func AudioChoices(loc i18n.Localizer, devices []domain.AudioDevice, saved domain.Option[AudioDeviceKey], input bool) []AudioChoice {
	var usable []domain.AudioDevice
	for _, d := range devices {
		if (input && d.InputChannels > 0) || (!input && d.OutputChannels > 0) {
			usable = append(usable, d)
		}
	}
	first := loc.T(i18n.SystemDefault)
	for _, d := range usable {
		if (input && d.IsDefaultInput) || (!input && d.IsDefaultOutput) {
			first = loc.Tr(i18n.SystemDefaultNamed, i18n.A("name", SanitizeDeviceName(d.Name)))
			break
		}
	}
	out := []AudioChoice{{Key: domain.None[AudioDeviceKey](), Title: first, Connected: true}}
	for _, d := range usable {
		out = append(out, AudioChoice{Key: domain.Some(AudioDeviceKeyOf(d)), Title: SanitizeDeviceName(d.Name), Connected: true})
	}
	if s, ok := saved.Get(); ok {
		found := false
		for _, d := range usable {
			if s.Matches(d) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, AudioChoice{
				Key:       domain.Some(s),
				Title:     loc.Tr(i18n.DeviceNotConnected, i18n.A("name", SanitizeDeviceName(s.Name))),
				Connected: false,
			})
		}
	}
	return out
}
