// Audio device model: enumeration, selection by (name, driver), refresh.
// The pure helpers (namespace audio) have no PJSIP dependency and are unit
// tested with fake device lists. The AudioDevices class is engine-thread
// confined (threading-model.md rule 1).
#pragma once

#include <dringg/dringg.h>

#include <cstddef>
#include <memory>
#include <optional>
#include <string>
#include <string_view>
#include <vector>

namespace dringg {

class Engine;

struct AudioDeviceEntry {
    int32_t id = 0;      // index into the list
    std::string name;    // full UTF-8 MMDevice name for WMME, PJSIP name otherwise; sanitized on copy-out
    std::string driver;
    int32_t input_channels = 0;
    int32_t output_channels = 0;
    bool default_input = false;
    bool default_output = false;
    bool operator==(const AudioDeviceEntry&) const = default;
};
using AudioDeviceList = std::vector<AudioDeviceEntry>;

// Identity of a selected device across refreshes. `ordinal` tells apart
// several devices with the same name and driver (n-th occurrence in the list).
struct AudioDeviceKey {
    std::string name;
    std::string driver;
    unsigned ordinal = 0;
    bool operator==(const AudioDeviceKey&) const = default;
};
using AudioSelection = std::optional<AudioDeviceKey>;  // nullopt = follow the system default

namespace audio {

#if defined(_WIN32)
// PJSIP WMME names use the Windows ANSI code page, not UTF-8. The default
// code page 0 is CP_ACP; an explicit page makes conversion tests locale-independent.
// On conversion failure the original bytes are left for sanitize_utf8 to repair.
std::string wmme_name_utf8(std::string_view name, unsigned code_page = 0);
#endif

// Valid UTF-8 of at most capacity-1 bytes: invalid bytes (and overlong forms,
// surrogates, > U+10FFFF) become U+FFFD, control characters become a space, and
// the cut never splits a code point. capacity 0 yields "".
std::string sanitize_utf8(std::string_view in, size_t capacity);

// Key of the device `id` in `list`; nullopt when id is out of range.
std::optional<AudioDeviceKey> key_of(const AudioDeviceList& list, int32_t id);
// The device matching `key` that can serve the direction, or -1.
int32_t find_by_key(const AudioDeviceList& list, const AudioDeviceKey& key, bool capture);
// The system default for the direction as flagged in the list, or -1.
int32_t default_id(const AudioDeviceList& list, bool capture);

struct Reconciled {
    AudioSelection capture;     // selection after the refresh (cleared when the device vanished)
    AudioSelection playback;
    int32_t capture_id = -1;    // effective concrete ids (-1: no device for that direction)
    int32_t playback_id = -1;
    bool capture_fell_back = false;
    bool playback_fell_back = false;
};
// Re-resolves a selection against a (new) list. A selected device that is gone
// falls back to the default and the selection is cleared.
Reconciled reconcile(const AudioDeviceList& list, const AudioSelection& capture, const AudioSelection& playback);

} // namespace audio

class SoundDevice;

class AudioDevices {
public:
    // Engine thread, after libStart. Enumerates; with a real sound device (not
    // null_audio) also starts the SoundDevice (audio_open.hpp) that opens the
    // device off the engine thread when a call needs it.
    explicit AudioDevices(Engine& engine);
    ~AudioDevices();
    AudioDevices(const AudioDevices&) = delete;
    AudioDevices& operator=(const AudioDevices&) = delete;

    uint32_t count() const { return static_cast<uint32_t>(list_.size()); }
    const AudioDeviceList& list() const { return list_; }

    // See dringg.h. Validate -> apply -> remember; nothing changes on failure.
    dg_status set_devices(int32_t capture_id, int32_t playback_id);
    // Selected ids, DG_AUDIO_DEVICE_DEFAULT when following the default.
    void get_devices(int32_t& capture_id, int32_t& playback_id) const;
    // Re-enumerates, re-resolves, re-applies when the effective devices moved,
    // posts DG_EVENT_AUDIO_DEVICES_CHANGED when the list changed. True if changed.
    // Deferred (false) while the SoundDevice worker is opening a device: PJMEDIA's
    // device list must not change under it; tick() runs it afterwards.
    bool refresh();

    // ---- Sound device (CORE-038); no-ops with null_audio ----
    // A call needs the sound device (dg_call_make, dg_call_answer).
    void want_sound();
    // dg_audio_session_set_active (CORE-039). DG_ERR_INVALID_STATE unless the
    // engine runs with DG_AUDIO_SESSION_APP_CONTROLLED; with null_audio the
    // value is only remembered.
    dg_status set_session_active(bool active);
    // Every engine poll slice (CallManager::reap): worker results, idle close,
    // deferred refresh. Never throws.
    void tick(bool calls_live) noexcept;
    // Engine shutdown before libDestroy; false if a blocked open had to be
    // abandoned (see SoundDevice::shutdown). Idempotent.
    bool shutdown() noexcept;

private:
    AudioDeviceList enumerate() const;
    // Concrete ids -> the SoundDevice (no-op for null_audio or when already applied).
    void apply(int32_t capture_id, int32_t playback_id);

    Engine& engine_;
    const bool null_audio_;
    const bool app_controlled_;     // DG_AUDIO_SESSION_APP_CONTROLLED
    AudioDeviceList list_;
    AudioSelection capture_;
    AudioSelection playback_;
    int32_t applied_capture_ = -1;   // ids the SoundDevice currently holds from us
    int32_t applied_playback_ = -1;
    bool applied_ = false;
    std::unique_ptr<SoundDevice> sound_;  // nullptr with null_audio
    bool refresh_pending_ = false;
};

} // namespace dringg
