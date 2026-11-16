#include "audio_devices.hpp"

#include "audio_open.hpp"

#include "engine.hpp"
#include "error.hpp"
#include "log.hpp"

#include <pjsua2.hpp>

#if defined(_WIN32)
#include <windows.h>
#include <limits>

// Pinned Windows PJSIP extension (scripts/patch-pjsip-wmme.ps1). Its lookup
// uses the same factory/local device mapping as the stream that will be opened.
extern "C" const char* dringg_pjmedia_aud_full_name(pjmedia_aud_dev_index id);
#endif

namespace dringg {

namespace audio {

namespace {

constexpr char kReplacement[] = "\xEF\xBF\xBD";  // U+FFFD

// Length of the valid UTF-8 sequence at s[i], 0 when invalid.
size_t valid_sequence(std::string_view s, size_t i) {
    const auto b = [&](size_t k) { return static_cast<unsigned char>(s[k]); };
    const auto cont = [&](size_t k) { return k < s.size() && (b(k) & 0xC0) == 0x80; };
    const unsigned char c = b(i);
    if (c < 0x80) return 1;
    if (c >= 0xC2 && c <= 0xDF) return cont(i + 1) ? 2 : 0;
    if (c >= 0xE0 && c <= 0xEF) {
        if (!cont(i + 1) || !cont(i + 2)) return 0;
        const unsigned char c1 = b(i + 1);
        if (c == 0xE0 && c1 < 0xA0) return 0;  // overlong
        if (c == 0xED && c1 > 0x9F) return 0;  // surrogates
        return 3;
    }
    if (c >= 0xF0 && c <= 0xF4) {
        if (!cont(i + 1) || !cont(i + 2) || !cont(i + 3)) return 0;
        const unsigned char c1 = b(i + 1);
        if (c == 0xF0 && c1 < 0x90) return 0;  // overlong
        if (c == 0xF4 && c1 > 0x8F) return 0;  // > U+10FFFF
        return 4;
    }
    return 0;
}

bool serves(const AudioDeviceEntry& e, bool capture) {
    return capture ? e.input_channels > 0 : e.output_channels > 0;
}

} // namespace

#if defined(_WIN32)
std::string wmme_name_utf8(std::string_view name, unsigned code_page) {
    // PJSIP's WMME backend returns CP_ACP, including in Unicode builds
    // (PJ_NATIVE_TO_STRING uses CP_ACP). Decode before UTF-8 sanitising.
    if (name.empty()) return {};
    if (name.size() > static_cast<size_t>((std::numeric_limits<int>::max)())) return std::string(name);
    const int size = static_cast<int>(name.size());
    const int wide_size = MultiByteToWideChar(code_page, 0, name.data(), size, nullptr, 0);
    if (wide_size <= 0) return std::string(name);
    std::wstring wide(static_cast<size_t>(wide_size), L'\0');
    if (MultiByteToWideChar(code_page, 0, name.data(), size, wide.data(), wide_size) != wide_size)
        return std::string(name);
    const int utf8_size = WideCharToMultiByte(CP_UTF8, 0, wide.data(), wide_size, nullptr, 0, nullptr, nullptr);
    if (utf8_size <= 0) return std::string(name);
    std::string utf8(static_cast<size_t>(utf8_size), '\0');
    if (WideCharToMultiByte(CP_UTF8, 0, wide.data(), wide_size, utf8.data(), utf8_size, nullptr, nullptr) != utf8_size)
        return std::string(name);
    return utf8;
}
#endif

std::string sanitize_utf8(std::string_view in, size_t capacity) {
    std::string out;
    if (capacity == 0) return out;
    const size_t limit = capacity - 1;
    for (size_t i = 0; i < in.size();) {
        const size_t n = valid_sequence(in, i);
        std::string_view piece;
        size_t advance = 1;
        if (n == 0) {
            piece = std::string_view(kReplacement, 3);
        } else if (n == 1 && (static_cast<unsigned char>(in[i]) < 0x20 || in[i] == 0x7F)) {
            piece = " ";
        } else {
            piece = in.substr(i, n);
            advance = n;
        }
        if (out.size() + piece.size() > limit) break;  // never split a code point
        out.append(piece);
        i += advance;
    }
    return out;
}

std::optional<AudioDeviceKey> key_of(const AudioDeviceList& list, int32_t id) {
    if (id < 0 || static_cast<size_t>(id) >= list.size()) return std::nullopt;
    const AudioDeviceEntry& e = list[static_cast<size_t>(id)];
    AudioDeviceKey key{e.name, e.driver, 0};
    for (int32_t i = 0; i < id; ++i) {
        const AudioDeviceEntry& o = list[static_cast<size_t>(i)];
        if (o.name == e.name && o.driver == e.driver) ++key.ordinal;
    }
    return key;
}

int32_t find_by_key(const AudioDeviceList& list, const AudioDeviceKey& key, bool capture) {
    unsigned seen = 0;
    for (const AudioDeviceEntry& e : list) {
        if (e.name != key.name || e.driver != key.driver) continue;
        if (seen++ != key.ordinal) continue;
        return serves(e, capture) ? e.id : -1;
    }
    return -1;
}

int32_t default_id(const AudioDeviceList& list, bool capture) {
    for (const AudioDeviceEntry& e : list) {
        if (capture ? e.default_input : e.default_output) return e.id;
    }
    return -1;
}

Reconciled reconcile(const AudioDeviceList& list, const AudioSelection& capture, const AudioSelection& playback) {
    Reconciled r;
    const auto resolve = [&](const AudioSelection& sel, bool is_capture, AudioSelection& out_sel, int32_t& out_id,
                             bool& fell_back) {
        out_sel = sel;
        out_id = sel ? find_by_key(list, *sel, is_capture) : -1;
        if (sel && out_id < 0) {
            fell_back = true;
            out_sel.reset();
        }
        if (!out_sel) out_id = default_id(list, is_capture);
    };
    resolve(capture, true, r.capture, r.capture_id, r.capture_fell_back);
    resolve(playback, false, r.playback, r.playback_id, r.playback_fell_back);
    return r;
}

} // namespace audio

AudioDevices::AudioDevices(Engine& engine)
    : engine_(engine), null_audio_(engine.config().null_audio), app_controlled_(engine.config().app_controlled_audio) {
    list_ = enumerate();
    if (!null_audio_) sound_ = std::make_unique<SoundDevice>(engine_, app_controlled_);
    const audio::Reconciled r = audio::reconcile(list_, std::nullopt, std::nullopt);
    apply(r.capture_id, r.playback_id);
    log::info("audio: " + std::to_string(list_.size()) + " device(s)" + (null_audio_ ? ", null audio" : "") +
              (app_controlled_ ? ", app-controlled audio session" : ""));
}

AudioDevices::~AudioDevices() { shutdown(); }

void AudioDevices::want_sound() {
    DG_ASSERT_ENGINE_THREAD();
    if (sound_) sound_->request_open();
}

dg_status AudioDevices::set_session_active(bool active) {
    DG_ASSERT_ENGINE_THREAD();
    if (!app_controlled_) {
        return fail(DG_ERR_INVALID_STATE,
                    "dg_audio_session_set_active needs audio_session_mode = DG_AUDIO_SESSION_APP_CONTROLLED");
    }
    if (sound_) sound_->set_session_active(active);  // null_audio: nothing is ever opened
    return DG_OK;
}

void AudioDevices::tick(bool calls_live) noexcept {
    if (!sound_) return;
    sound_->tick(calls_live);
    if (refresh_pending_ && !sound_->busy()) {
        try {
            refresh();
        } catch (...) {
            std::string message;
            map_exception(std::current_exception(), message);
            log::warn("audio: deferred device refresh failed: " + message);
            refresh_pending_ = false;
        }
    }
}

bool AudioDevices::shutdown() noexcept { return sound_ ? sound_->shutdown() : true; }

AudioDeviceList AudioDevices::enumerate() const {
    pj::AudDevManager& mgr = engine_.endpoint().audDevManager();
    AudioDeviceList out;
    const pj::AudioDevInfoVector2 infos = mgr.enumDev2();
    out.reserve(infos.size());
    for (size_t i = 0; i < infos.size(); ++i) {
        AudioDeviceEntry e;
        e.id = static_cast<int32_t>(i);  // PJSIP's global index; enumDev2 returns them in order
        e.name = infos[i].name;
        e.driver = infos[i].driver;
#if defined(_WIN32)
        if (e.driver == "WMME") {
            e.name = audio::wmme_name_utf8(e.name);
            if (const char* full_name = dringg_pjmedia_aud_full_name(e.id); full_name && full_name[0])
                e.name = full_name;
        }
#endif
        e.input_channels = static_cast<int32_t>(infos[i].inputCount);
        e.output_channels = static_cast<int32_t>(infos[i].outputCount);
        out.push_back(std::move(e));
    }
    // PJSIP's own resolution of its "default" ids is what it opens for -1/-2.
    const auto flag = [&](int pj_default, bool capture) {
        try {
            const int id = mgr.getDevInfo(pj_default).id;
            if (id < 0 || static_cast<size_t>(id) >= out.size()) return;
            AudioDeviceEntry& e = out[static_cast<size_t>(id)];
            if (capture && e.input_channels > 0) e.default_input = true;
            if (!capture && e.output_channels > 0) e.default_output = true;
        } catch (const pj::Error&) {
            // no default device for this direction
        }
    };
    flag(PJMEDIA_AUD_DEFAULT_CAPTURE_DEV, true);
    flag(PJMEDIA_AUD_DEFAULT_PLAYBACK_DEV, false);
    return out;
}

void AudioDevices::apply(int32_t capture_id, int32_t playback_id) {
    if (!sound_) return;  // null audio: PJSUA keeps the null device
    if (applied_ && capture_id == applied_capture_ && playback_id == applied_playback_) return;
    // PJSUA itself never gets these ids (it would open the device on the
    // engine thread, under its lock): the SoundDevice opens them on its
    // worker. An open device is reopened there (brief gap); the calls'
    // conference connections (bridge port 0) stay.
    sound_->set_devices(capture_id, playback_id);
    applied_ = true;
    applied_capture_ = capture_id;
    applied_playback_ = playback_id;
}

dg_status AudioDevices::set_devices(int32_t capture_id, int32_t playback_id) {
    DG_ASSERT_ENGINE_THREAD();
    const auto check = [&](int32_t id, bool capture, const char* what) -> dg_status {
        if (id == DG_AUDIO_DEVICE_DEFAULT) return DG_OK;
        if (id < DG_AUDIO_DEVICE_DEFAULT) return fail(DG_ERR_INVALID_ARG, std::string(what) + " id is invalid");
        if (static_cast<size_t>(id) >= list_.size()) {
            return fail(DG_ERR_NOT_FOUND, std::string(what) + " device not found");
        }
        const AudioDeviceEntry& e = list_[static_cast<size_t>(id)];
        if (!(capture ? e.input_channels > 0 : e.output_channels > 0)) {
            return fail(DG_ERR_INVALID_ARG, std::string("device cannot be used for ") + what);
        }
        return DG_OK;
    };
    if (dg_status s = check(capture_id, true, "capture"); s != DG_OK) return s;
    if (dg_status s = check(playback_id, false, "playback"); s != DG_OK) return s;

    const AudioSelection cap = capture_id >= 0 ? audio::key_of(list_, capture_id) : std::nullopt;
    const AudioSelection play = playback_id >= 0 ? audio::key_of(list_, playback_id) : std::nullopt;
    const audio::Reconciled r = audio::reconcile(list_, cap, play);
    apply(r.capture_id, r.playback_id);  // a reopen's outcome arrives as DG_EVENT_AUDIO_STATE
    capture_ = cap;
    playback_ = play;
    return DG_OK;
}

void AudioDevices::get_devices(int32_t& capture_id, int32_t& playback_id) const {
    capture_id = capture_ ? audio::find_by_key(list_, *capture_, true) : DG_AUDIO_DEVICE_DEFAULT;
    playback_id = playback_ ? audio::find_by_key(list_, *playback_, false) : DG_AUDIO_DEVICE_DEFAULT;
}

bool AudioDevices::refresh() {
    DG_ASSERT_ENGINE_THREAD();
    if (sound_ && sound_->busy()) {
        // pjmedia_aud_dev_refresh() rebuilds the factories' device lists that
        // the worker's open is reading right now.
        if (!refresh_pending_) log::debug("audio: device refresh deferred until the sound device open returns");
        refresh_pending_ = true;
        return false;
    }
    refresh_pending_ = false;
    engine_.endpoint().audDevManager().refreshDevs();
    AudioDeviceList fresh = enumerate();
    const bool changed = fresh != list_;
    list_ = std::move(fresh);
    const audio::Reconciled r = audio::reconcile(list_, capture_, playback_);
    if (r.capture_fell_back || r.playback_fell_back) {
        log::info("audio: a selected device is gone, falling back to the default");
    }
    capture_ = r.capture;
    playback_ = r.playback;
    apply(r.capture_id, r.playback_id);
    if (changed) {
        Event ev;
        ev.type = DG_EVENT_AUDIO_DEVICES_CHANGED;
        engine_.post_event(std::move(ev));
    }
    return changed;
}

} // namespace dringg
