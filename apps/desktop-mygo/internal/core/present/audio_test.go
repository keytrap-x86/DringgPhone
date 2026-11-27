package present

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func dev(id int32, name, driver string, in, out int32, di, dOut bool) domain.AudioDevice {
	return domain.AudioDevice{ID: id, Name: name, Driver: driver, InputChannels: in, OutputChannels: out, IsDefaultInput: di, IsDefaultOutput: dOut}
}

func testDevices() []domain.AudioDevice {
	return []domain.AudioDevice{
		dev(0, "Built-in Mic", "WASAPI", 2, 0, true, false),
		dev(1, "Built-in Speakers", "WASAPI", 0, 2, false, true),
		dev(2, "USB Headset", "WASAPI", 1, 2, false, false),
	}
}

func keyOpt(name, driver string) domain.Option[AudioDeviceKey] {
	return domain.Some(NewAudioDeviceKey(name, driver))
}

func noKey() domain.Option[AudioDeviceKey] { return domain.None[AudioDeviceKey]() }

func choiceTitles(cs []AudioChoice) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.Title)
	}
	return out
}

// Rust: audio.rs::device_labels_keep_the_entire_name_in_choices_and_notices
// CORE-193
func TestDeviceLabelsKeepTheEntireNameInChoicesAndNotices(t *testing.T) {
	name := "Microphone – " + strings.Repeat("Écouteurs USB ", 30) + "périphérique distant"
	raw := name + "\u202E"
	devices := []domain.AudioDevice{dev(0, raw, "WMME", 1, 0, true, false)}
	choices := AudioChoices(en, devices, noKey(), true)
	eq(t, choices[1].Title, name)
	isTrue(t, strings.Contains(choices[0].Title, name))
	key := AudioDeviceKeyOf(devices[0])
	absent := AudioChoices(en, nil, domain.Some(key), true)
	isTrue(t, strings.Contains(absent[1].Title, name))
	plan := ResolveAudioSelection(AudioPreference{Input: domain.Some(key)}, nil)
	isTrue(t, strings.Contains(AudioSelectionNotices(en, plan)[0], name))
	isTrue(t, !strings.ContainsRune(absent[1].Title, '\u202E'))
}

// Rust: audio.rs::resolve_by_name_and_driver_not_index
// CORE-189 CORE-468
func TestResolveByNameAndDriverNotIndex(t *testing.T) {
	p := AudioPreference{Input: keyOpt("USB Headset", "WASAPI"), Output: keyOpt("USB Headset", "WASAPI")}
	plan := ResolveAudioSelection(p, testDevices())
	eq(t, plan.Capture, domain.DeviceSelection(2))
	eq(t, plan.Playback, domain.DeviceSelection(2))
	// The same device at another index after a refresh.
	d := testDevices()
	shuffled := []domain.AudioDevice{d[2], d[0]}
	shuffled[1].ID = 1
	for i := range shuffled {
		shuffled[i].ID = int32(i) + 5
	}
	eq(t, ResolveAudioSelection(p, shuffled).Capture, domain.DeviceSelection(5))
	// Another driver with the same name is a different device.
	other := AudioPreference{Input: keyOpt("USB Headset", "ALSA")}
	eq(t, ResolveAudioSelection(other, testDevices()).Capture, domain.SystemDefaultSelection())
	eq(t, ResolveAudioSelection(AudioPreference{}, testDevices()).Capture, domain.SystemDefaultSelection())
}

// Rust: audio.rs::missing_device_falls_back_to_default_with_notice
// CORE-190 CORE-196
func TestMissingDeviceFallsBackToDefaultWithNotice(t *testing.T) {
	p := AudioPreference{Input: keyOpt("Gone Mic", "WASAPI"), Output: keyOpt("Gone \u202ESpeaker", "WASAPI")}
	plan := ResolveAudioSelection(p, testDevices())
	eq(t, plan.Capture, domain.SystemDefaultSelection())
	eq(t, plan.Playback, domain.SystemDefaultSelection())
	n := AudioSelectionNotices(en, plan)
	eq(t, len(n), 2)
	isTrue(t, strings.Contains(n[0], "Gone Mic") && strings.Contains(n[0], "not connected"))
	isTrue(t, strings.Contains(n[1], "Gone Speaker") && !strings.ContainsRune(n[1], '\u202E'), "device names are untrusted")
	eq(t, len(AudioSelectionNotices(en, ResolveAudioSelection(AudioPreference{}, testDevices()))), 0)
}

// Rust: audio.rs::direction_is_respected
// CORE-188
func TestAudioDirectionIsRespected(t *testing.T) {
	speakerAsInput := AudioPreference{Input: keyOpt("Built-in Speakers", "WASAPI")}
	plan := ResolveAudioSelection(speakerAsInput, testDevices())
	eq(t, plan.Capture, domain.SystemDefaultSelection(), "an output-only device cannot be the microphone")
	isTrue(t, plan.MissingInput.IsSome())
}

// Rust: audio.rs::choices_list_default_first_and_strikes_missing
// CORE-191 CORE-192 CORE-470
func TestChoicesListDefaultFirstAndStrikesMissing(t *testing.T) {
	c := AudioChoices(en, testDevices(), noKey(), true)
	eqSlice(t, choiceTitles(c), []string{"System default (Built-in Mic)", "Built-in Mic", "USB Headset"}) // only input-capable devices
	isTrue(t, c[0].Key.IsNone() && c[0].Connected)
	o := AudioChoices(en, testDevices(), noKey(), false)
	eq(t, o[0].Title, "System default (Built-in Speakers)")
	gone := NewAudioDeviceKey("Gone", "WASAPI")
	withMissing := AudioChoices(en, testDevices(), domain.Some(gone), true)
	last := withMissing[len(withMissing)-1]
	eq(t, last.Title, "Gone (not connected)")
	eq(t, last.Connected, false)
	eq(t, last.Key, domain.Some(gone))
	eq(t, AudioChoices(en, nil, noKey(), true)[0].Title, "System default")
	eq(t, c[0].ID(), "default")
	isTrue(t, c[1].ID() != c[2].ID())
}

// Rust: audio.rs::preference_persistence_uses_identity_derived_keys
// CORE-186 CORE-187 CORE-472
func TestAudioPreferencePersistenceUsesIdentityDerivedKeys(t *testing.T) {
	m := platform.NewInMemoryPreferences()
	devID := platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev"))
	eq(t, LoadAudioPreference(m, devID), AudioPreference{})
	p := AudioPreference{Input: keyOpt("Mic: one", "WASAPI")}
	p.Save(m, devID)
	eq(t, LoadAudioPreference(m, devID), p)
	eq(t, LoadAudioPreference(m, platform.ProductionIdentity()), AudioPreference{}, "other ids do not share it")
	AudioPreference{}.Save(m, devID)
	eq(t, LoadAudioPreference(m, devID), AudioPreference{})
	isTrue(t, m.IsEmpty(), "system default stores nothing")
	m.SetString(devID.PrefKey("audioInput"), "garbage-without-separator")
	isTrue(t, LoadAudioPreference(m, devID).Input.IsNone(), "unreadable value = system default")
}

// new (no Rust test): CORE-185 the stored encoding is "driver<US>name"; decode splits at the FIRST separator,
// accepts an empty driver and rejects an empty name.
// CORE-472 CORE-186
func TestAudioDeviceKeyEncoding(t *testing.T) {
	m := platform.NewInMemoryPreferences()
	id := platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev"))
	AudioPreference{Input: keyOpt("Mic", "WASAPI"), Output: keyOpt("Spk", "")}.Save(m, id)
	eq(t, optStr(m.GetString(id.PrefKey("audioInput"))), "Some(WASAPI\u001FMic)")
	eq(t, optStr(m.GetString(id.PrefKey("audioOutput"))), "Some(\u001FSpk)")
	p := LoadAudioPreference(m, id)
	eq(t, p.Output, keyOpt("Spk", ""), "empty driver accepted")
	m.SetString(id.PrefKey("audioInput"), "WASAPI\u001F")
	isTrue(t, LoadAudioPreference(m, id).Input.IsNone(), "empty name rejected")
	m.SetString(id.PrefKey("audioInput"), "d\u001Fa\u001Fb")
	eq(t, LoadAudioPreference(m, id).Input, keyOpt("a\u001Fb", "d"), "split at the first separator")
}

// new (no Rust test): CORE-184 matching is exact and case-sensitive; CORE-188 the first usable match wins; CORE-194 a
// saved device present only in the other direction is appended as not connected.
// CORE-468
func TestAudioResolveFirstMatchAndOtherDirection(t *testing.T) {
	isTrue(t, !NewAudioDeviceKey("usb headset", "WASAPI").Matches(testDevices()[2]), "case-sensitive")
	dup := []domain.AudioDevice{dev(3, "X", "A", 0, 2, false, false), dev(4, "X", "A", 1, 0, false, false), dev(5, "X", "A", 1, 0, false, false)}
	eq(t, ResolveAudioSelection(AudioPreference{Input: keyOpt("X", "A")}, dup).Capture, domain.DeviceSelection(4))
	c := AudioChoices(en, testDevices(), keyOpt("Built-in Speakers", "WASAPI"), true)
	last := c[len(c)-1]
	eq(t, last.Title, "Built-in Speakers (not connected)")
	isTrue(t, !last.Connected)
}
