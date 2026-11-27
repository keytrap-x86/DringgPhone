package dgcore

import (
	"runtime"
	"unsafe"
)

// Audio device API. Device ids are indices into the core's cached list, valid only until the next
// EventAudioDevicesChged. With NullAudio every function works (the list is the system's real list) but no
// sound device is ever opened.

func audioDeviceFrom(d *cAudioDevice) AudioDevice {
	return AudioDevice{ID: d.ID, InputChannels: d.InputChannels, OutputChannels: d.OutputChannels,
		IsDefaultInput: d.IsDefaultInput != 0, IsDefaultOutput: d.IsDefaultOutput != 0,
		Name: fixedString(d.Name[:]), Driver: fixedString(d.Driver[:])}
}

// AudioDeviceCount is the number of devices in the core's cached list.
func (e *Engine) AudioDeviceCount() (int, error) {
	var n uint32
	if err := e.with("dg_audio_device_count", func(p uintptr) int32 { return api.audioDeviceCount(p, &n) }); err != nil {
		return 0, err
	}
	return int(n), nil
}

// AudioDeviceGet reads device index with the legacy name field (truncated to 127 bytes). ErrNotFound when
// out of range. AudioDevices uses the full name instead.
func (e *Engine) AudioDeviceGet(index int) (AudioDevice, error) {
	if index < 0 || int64(index) > 1<<32-1 {
		return AudioDevice{}, argError("dg_audio_device_get", "index out of range")
	}
	d := cAudioDevice{StructSize: uint32(unsafe.Sizeof(cAudioDevice{}))}
	if err := e.with("dg_audio_device_get", func(p uintptr) int32 { return api.audioDeviceGet(p, uint32(index), &d) }); err != nil {
		return AudioDevice{}, err
	}
	return audioDeviceFrom(&d), nil
}

// AudioDeviceGetFull reads device index with its complete UTF-8 name (metadata and name come from the
// same cached device). The name buffer starts at 256 bytes and grows when the core answers ErrLimit with
// the required size; at most 4 attempts (hot-plug can change the size between them).
func (e *Engine) AudioDeviceGetFull(index int) (AudioDevice, error) {
	return readFullDevice(index, func(d *cAudioDevice, name []byte, required *uint32) error {
		const op = "dg_audio_device_get_full"
		idx := uint32(index)
		err := e.with(op, func(p uintptr) int32 {
			return api.audioDeviceGetFull(p, idx, d, &name[0], uint32(len(name)), required)
		})
		runtime.KeepAlive(name)
		return err
	})
}

// readFullDevice is the retry logic of AudioDeviceGetFull with the core call injected (unit-tested).
func readFullDevice(index int, read func(d *cAudioDevice, name []byte, required *uint32) error) (AudioDevice, error) {
	if index < 0 || int64(index) > 1<<32-1 {
		return AudioDevice{}, argError("dg_audio_device_get_full", "index out of range")
	}
	name := make([]byte, 256)
	for i := 0; i < 4; i++ {
		d := cAudioDevice{StructSize: uint32(unsafe.Sizeof(cAudioDevice{}))}
		var required uint32
		err := read(&d, name, &required)
		if err == nil {
			dev := audioDeviceFrom(&d)
			dev.Name = fixedString(name)
			return dev, nil
		}
		if ce, ok := err.(*Error); ok && ce.Status == ErrLimit && int(required) > len(name) {
			name = make([]byte, required)
			continue
		}
		return AudioDevice{}, err
	}
	return AudioDevice{}, &Error{Op: "dg_audio_device_get_full", Status: ErrLimit, Message: "audio device name kept changing during enumeration"}
}

// AudioDevices lists the core's cached device list with full names. Tolerates the list shrinking while it
// is read: a NotFound mid-way ends the list. Enumeration never opens a microphone.
func (e *Engine) AudioDevices() ([]AudioDevice, error) {
	n, err := e.AudioDeviceCount()
	if err != nil {
		return nil, err
	}
	out := make([]AudioDevice, 0, min(n, 1024))
	for i := 0; i < n; i++ {
		d, err := e.AudioDeviceGetFull(i)
		if err != nil {
			if ce, ok := err.(*Error); ok && ce.Status == ErrNotFound {
				break
			}
			return out, err
		}
		out = append(out, d)
	}
	return out, nil
}

// AudioSetDevices selects capture and playback device together (DeviceDefault = follow the system default);
// both are validated first and on failure nothing changes. A capture id needs input channels, a playback id
// output channels (ErrInvalidArg otherwise, as for ids below -1); ids beyond the list are ErrNotFound.
func (e *Engine) AudioSetDevices(capture, playback int32) error {
	return e.with("dg_audio_set_devices", func(p uintptr) int32 { return api.audioSetDevices(p, capture, playback) })
}

// AudioGetDevices is the current selection: a device id, or DeviceDefault when following the default.
func (e *Engine) AudioGetDevices() (capture, playback int32, err error) {
	err = e.with("dg_audio_get_devices", func(p uintptr) int32 { return api.audioGetDevices(p, &capture, &playback) })
	return capture, playback, err
}

// RefreshAudioDevices re-enumerates; EventAudioDevicesChged follows when the list or the effective devices
// changed.
func (e *Engine) RefreshAudioDevices() error {
	return e.with("dg_audio_refresh_devices", func(p uintptr) int32 { return api.audioRefreshDevices(p) })
}

// AudioSessionSetActive tells the core whether the app's audio session is active. Only for an engine created
// with AudioSessionAppControlled (ErrInvalidState in automatic mode); with NullAudio it succeeds and does
// nothing.
func (e *Engine) AudioSessionSetActive(active bool) error {
	return e.with("dg_audio_session_set_active", func(p uintptr) int32 { return api.audioSessionSetActive(p, b2i(active)) })
}
