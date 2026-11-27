package domain

import "strconv"

// AudioDeviceSelection is the choice of audio device for capture or playback: follow the system default
// (re-evaluated on refresh), or a device id from the core's list (valid only until the next device-list change).
// The zero value is the system default. Comparable.
type AudioDeviceSelection struct {
	isDevice bool
	id       int32
}

// SystemDefaultSelection follows the system default.
func SystemDefaultSelection() AudioDeviceSelection { return AudioDeviceSelection{} }

// DeviceSelection selects the device with this id.
func DeviceSelection(id int32) AudioDeviceSelection {
	return AudioDeviceSelection{isDevice: true, id: id}
}

// IsSystemDefault reports whether the system default is selected.
func (s AudioDeviceSelection) IsSystemDefault() bool { return !s.isDevice }

// Device returns the selected device id and whether a device (not the default) is selected.
func (s AudioDeviceSelection) Device() (int32, bool) { return s.id, s.isDevice }

// String is the name of the value ("Unknown(n)" for a raw value this app does not know).
func (s AudioDeviceSelection) String() string {
	if !s.isDevice {
		return "SystemDefault"
	}
	return "Device(" + strconv.Itoa(int(s.id)) + ")"
}

// AudioDevice is an audio device of the core's cached list.
type AudioDevice struct {
	// ID is the index into the list; stable only until the next AudioDevicesChangedEvent.
	ID   int32
	Name string
	// Driver is the backend name, e.g. "CoreAudio", "WASAPI", "ALSA".
	Driver          string
	InputChannels   int32
	OutputChannels  int32
	IsDefaultInput  bool
	IsDefaultOutput bool
}

// CallStatistics are the RTP counters of a live call.
type CallStatistics struct {
	DurationMs           uint32
	RxPackets            uint64
	TxPackets            uint64
	RxLost               uint64
	RxJitterMicroseconds uint32
	RttMicroseconds      uint32
}
