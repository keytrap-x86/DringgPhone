package intents

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// AudioDeviceModel is what the audio picker shows and does. It reads the core's device list, applies the saved
// preference (by name and driver) at start and after every refresh, reloads when the core reports
// AudioDevicesChangedEvent, and asks the core to refresh when the OS reports a hardware change
// (platform.AudioHardwareSource). No sound is handled here.
//
// Not safe for concurrent use: the caller serialises (Rust's `&mut self`). EngineStarted, HardwareChanged, Reload,
// SelectInput and SelectOutput block on the engine.
type AudioDeviceModel struct {
	devices    []domain.AudioDevice
	capture    domain.AudioDeviceSelection
	playback   domain.AudioDeviceSelection
	preference present.AudioPreference
	notices    []string
	err        domain.Option[domain.PresentableError]
	started    bool
	policy     AudioPolicy
	loc        i18n.Localizer
}

// NewAudioDeviceModel builds the model with the saved preference (policy is the presentation::audio seam).
func NewAudioDeviceModel(store *Store, policy AudioPolicy) *AudioDeviceModel {
	return &AudioDeviceModel{
		capture:    domain.SystemDefaultSelection(),
		playback:   domain.SystemDefaultSelection(),
		preference: policy.LoadPreference(store.cfg.Prefs, store.cfg.Identity),
		policy:     policy,
		loc:        store.cfg.Loc,
	}
}

// Devices is the core's device list as last read.
func (m *AudioDeviceModel) Devices() []domain.AudioDevice { return m.devices }

// Capture is the core's selected capture device as last read.
func (m *AudioDeviceModel) Capture() domain.AudioDeviceSelection { return m.capture }

// Playback is the core's selected playback device as last read.
func (m *AudioDeviceModel) Playback() domain.AudioDeviceSelection { return m.playback }

// Preference is the saved choice.
func (m *AudioDeviceModel) Preference() present.AudioPreference { return m.preference }

// Notices are the saved devices that are currently absent (visible notice; the system default is in use).
func (m *AudioDeviceModel) Notices() []string { return m.notices }

// Error is the last selection error (not cleared by a reload).
func (m *AudioDeviceModel) Error() domain.Option[domain.PresentableError] { return m.err }

// DismissError clears the error.
func (m *AudioDeviceModel) DismissError() { m.err = domain.None[domain.PresentableError]() }

// InputChoices are the entries of the microphone picker.
func (m *AudioDeviceModel) InputChoices() []present.AudioChoice {
	return m.policy.Choices(m.loc, m.devices, m.preference.Input, true)
}

// OutputChoices are the entries of the speaker picker.
func (m *AudioDeviceModel) OutputChoices() []present.AudioChoice {
	return m.policy.Choices(m.loc, m.devices, m.preference.Output, false)
}

// EngineStarted: the engine exists: load devices and apply the saved choice. The caller then starts its hardware
// source and calls HardwareChanged from its callback. Idempotent.
func (m *AudioDeviceModel) EngineStarted(store *Store) {
	if m.started {
		return
	}
	m.started = true
	m.Reload(store, false)
}

// WillShutdown is called before the engine is shut down.
func (m *AudioDeviceModel) WillShutdown() { m.started = false }

// NeedsReload follows AppState.AudioDevicesRevision (the core emitted AudioDevicesChangedEvent).
func (m *AudioDeviceModel) NeedsReload(old, new *state.AppState) bool {
	return m.started && old.AudioDevicesRevision != new.AudioDevicesRevision
}

// HardwareChanged: the OS reported a hardware change: re-enumerate in the core, then reload.
func (m *AudioDeviceModel) HardwareChanged(store *Store) {
	if m.started {
		m.Reload(store, true)
	}
}

type audioSnapshot struct {
	devices  []domain.AudioDevice
	capture  domain.AudioDeviceSelection
	playback domain.AudioDeviceSelection
}

func readAudioSnapshot(store *Store) (audioSnapshot, error) {
	var snap audioSnapshot
	err := store.performResult(i18n.ActionReadAudioDevices, func(c engine.EngineClient) (err error) {
		if snap.devices, err = c.AudioDevices(); err != nil {
			return err
		}
		snap.capture, snap.playback, err = c.SelectedAudioDevices()
		return err
	})
	return snap, err
}

// Reload re-reads the device list (after asking the core to re-enumerate when refreshCore), re-applies the saved
// preference and publishes the result. An unreadable list leaves the model unchanged.
func (m *AudioDeviceModel) Reload(store *Store, refreshCore bool) {
	if refreshCore {
		_ = store.performResult(i18n.ActionRefreshAudioDevices, func(c engine.EngineClient) error { return c.RefreshAudioDevices() }) // best effort
	}
	snap, err := readAudioSnapshot(store)
	if err != nil {
		return
	}
	// The core clears a vanished selection to the system default; the saved preference decides what we want.
	plan := m.policy.Resolve(m.preference, snap.devices)
	if plan.Capture != snap.capture || plan.Playback != snap.playback {
		c, p := plan.Capture, plan.Playback
		err := store.performResult(i18n.ActionApplyAudioDevices, func(e engine.EngineClient) error { return e.SetAudioDevices(c, p) })
		if err == nil {
			if again, err2 := readAudioSnapshot(store); err2 == nil {
				snap = again
			}
		} else {
			m.err = domain.Some(mustPresentable(err))
		}
	}
	m.notices = m.policy.Notices(store.cfg.Loc, m.policy.Resolve(m.preference, snap.devices))
	m.devices = snap.devices
	m.capture = snap.capture
	m.playback = snap.playback
}

// SelectInput chooses the microphone (absent = system default).
func (m *AudioDeviceModel) SelectInput(store *Store, key domain.Option[present.AudioDeviceKey]) {
	m.selectPreference(store, present.AudioPreference{Input: key, Output: m.preference.Output})
}

// SelectOutput chooses the speaker (absent = system default).
func (m *AudioDeviceModel) SelectOutput(store *Store, key domain.Option[present.AudioDeviceKey]) {
	m.selectPreference(store, present.AudioPreference{Input: m.preference.Input, Output: key})
}

// selectPreference applies immediately (also mid-call; the core makes a brief gap) and saves only if the core accepted
// it.
func (m *AudioDeviceModel) selectPreference(store *Store, p present.AudioPreference) {
	m.err = domain.None[domain.PresentableError]()
	plan := m.policy.Resolve(p, m.devices)
	capture, playback := plan.Capture, plan.Playback
	err := store.performResult(i18n.ActionSelectAudioDevice, func(e engine.EngineClient) error { return e.SetAudioDevices(capture, playback) })
	if err == nil {
		m.policy.SavePreference(p, store.cfg.Prefs, store.cfg.Identity)
		m.preference = p
		m.Reload(store, false)
		return
	}
	m.err = domain.Some(mustPresentable(err))
	m.Reload(store, false) // the lists may have changed under us
}
