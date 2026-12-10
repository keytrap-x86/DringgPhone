#include "call_manager.hpp"

#include "account_manager.hpp"
#include "audio_devices.hpp"
#include "engine.hpp"
#include "error.hpp"
#include "log.hpp"
#include "validate.hpp"

#include <pjmedia/transport_srtp.h>
#include <pjsua2.hpp>
// After pjsua2.hpp (needs pjsua.h): pjsua_get_var(), to replace PJSUA2's
// media-thread DTMF callback.
#include <pjsua-lib/pjsua_internal.h>

#include <algorithm>
#include <array>
#include <atomic>
#include <cctype>
#include <chrono>
#include <filesystem>
#include <optional>
#include <string_view>
#include <thread>
#include <utility>

#ifndef _WIN32
#include <sys/stat.h>
#endif

namespace dringg {

namespace {

// The current exception's text for a log line inside a catch handler of a
// noexcept function; "" if even that cannot be built (out of memory). Such
// handlers log through log::safe (no allocation): REVIEW-001 R20 residual.
std::string exception_text() noexcept {
    try {
        std::string message;
        map_exception(std::current_exception(), message);
        return message;
    } catch (...) {
        return std::string();
    }
}

bool is_control(unsigned char c) { return c < 0x20 || c == 0x7f; }

bool starts_with_icase(std::string_view s, std::string_view prefix) {
    if (s.size() < prefix.size()) return false;
    for (std::size_t i = 0; i < prefix.size(); ++i) {
        if (std::tolower(static_cast<unsigned char>(s[i])) != prefix[i]) return false;
    }
    return true;
}

bool has_sip_scheme(std::string_view s) { return starts_with_icase(s, "sip:") || starts_with_icase(s, "sips:"); }

// Characters accepted in a bare destination, which becomes the user part of
// "sip:<bare>@<account domain>[;transport=..]". RFC 3261 25.1:
//   user            = 1*( unreserved / escaped / user-unreserved )
//   unreserved      = alphanum / "-" / "_" / "." / "!" / "~" / "*" / "'" / "(" / ")"
//   user-unreserved = "&" / "=" / "+" / "$" / "," / ";" / "?" / "/"
// Accepted: unreserved plus "&=+$,". Rejected although the grammar allows
// them: ";", "?" and "/" -- the URI-parameter, header and path delimiters
// that other parsers (proxies, B2BUAs, logs) may split on, so a bare number
// could smuggle ";maddr=..", "?Route=.." etc. into the request URI -- and "%"
// escapes, so nothing decodes into a delimiter further down. A destination
// that needs any of them must be an explicit sip:/sips: URI (which may carry
// URI parameters, never headers: see validate_call_destination()).
bool is_bare_user_char(unsigned char c) {
    if (c < 0x80 && std::isalnum(c) != 0) return true;
    return std::string_view("-_.!~*'()&=+$,").find(static_cast<char>(c)) != std::string_view::npos;
}

bool is_dtmf_char(char c) {
    return (c >= '0' && c <= '9') || c == '*' || c == '#' || (c >= 'A' && c <= 'D') || (c >= 'a' && c <= 'd');
}

const char* transport_param(int32_t t) {
    switch (t) {
        case DG_TRANSPORT_TCP: return ";transport=tcp";
        case DG_TRANSPORT_TLS: return ";transport=tls";
        default: return "";
    }
}

dg_media_state map_media_status(pjsua_call_media_status s) {
    switch (s) {
        case PJSUA_CALL_MEDIA_ACTIVE: return DG_MEDIA_ACTIVE;
        case PJSUA_CALL_MEDIA_LOCAL_HOLD: return DG_MEDIA_LOCAL_HOLD;
        case PJSUA_CALL_MEDIA_REMOTE_HOLD: return DG_MEDIA_REMOTE_HOLD;
        case PJSUA_CALL_MEDIA_ERROR: return DG_MEDIA_ERROR;
        default: return DG_MEDIA_NONE;
    }
}

bool media_flows(dg_media_state s) { return s == DG_MEDIA_ACTIVE || s == DG_MEDIA_REMOTE_HOLD; }

uint32_t non_negative(int v) { return v > 0 ? static_cast<uint32_t>(v) : 0u; }

} // namespace

dg_status validate_call_destination(const char* destination) {
    if (!destination || !*destination) return fail(DG_ERR_INVALID_ARG, "destination is required");
    const std::string_view d(destination);
    if (d.size() > kMaxDestinationLength) return fail(DG_ERR_INVALID_ARG, "destination is longer than 255 bytes");
    for (unsigned char c : d) {
        if (is_control(c) || c == ' ' || c == '<' || c == '>' || c == '"') {
            return fail(DG_ERR_INVALID_ARG, "destination contains a control character, space, '<', '>' or '\"'");
        }
    }
    if (has_sip_scheme(d)) {
        const std::size_t colon = d.find(':');
        if (colon + 1 >= d.size()) return fail(DG_ERR_INVALID_ARG, "destination URI is empty after the scheme");
        // "?hname=hvalue" URI headers become real SIP headers in PJSIP (Route,
        // Replaces, ...): never accepted from a dial string. make() also checks
        // the parsed URI's header list (no other spelling may yield one).
        if (d.find('?') != std::string_view::npos) {
            return fail(DG_ERR_INVALID_ARG, "destination URI must not contain '?' (URI headers are not allowed)");
        }
        return DG_OK;  // full syntax check by PJSIP's parser in make()
    }
    if (!std::all_of(d.begin(), d.end(), [](unsigned char c) { return is_bare_user_char(c); })) {
        return fail(DG_ERR_INVALID_ARG,
                    "destination must be a sip:/sips: URI or a bare user part / number "
                    "(letters, digits and -_.!~*'()&=+$,)");
    }
    return DG_OK;
}

namespace {

// Parses the completed request URI with PJSIP's parser. False unless it is a
// sip:/sips: URI without any URI header.
bool parsed_uri_is_header_free(const std::string& uri) {
    pj_pool_t* pool = pjsua_pool_create("dg-uri", 512, 512);
    if (!pool) return false;
    std::string buf = uri;  // the parser wants a mutable buffer
    bool ok = false;
    pjsip_uri* parsed = pjsip_parse_uri(pool, buf.data(), buf.size(), 0);
    if (parsed && (PJSIP_URI_SCHEME_IS_SIP(parsed) || PJSIP_URI_SCHEME_IS_SIPS(parsed))) {
        const auto* sip = static_cast<const pjsip_sip_uri*>(pjsip_uri_get_uri(parsed));
        ok = pj_list_empty(&sip->header_param) != 0;
    }
    pj_pool_release(pool);
    return ok;
}

// dg_call_make's destination rules (also dg_call_transfer's), after
// validate_call_destination(): a bare user is completed with the account's
// domain and transport, and the result must parse as a sip:/sips: URI without
// URI headers.
} // namespace

dg_status complete_destination(const char* destination, const AccountRoute& route, std::string& uri) {
    uri = destination;
    if (!has_sip_scheme(uri)) uri = "sip:" + uri + "@" + route.domain + transport_param(route.transport);
    if (pjsua_verify_sip_url(uri.c_str()) != PJ_SUCCESS) {
        return fail(DG_ERR_INVALID_ARG, "destination is not a valid SIP URI");
    }
    if (!parsed_uri_is_header_free(uri)) {
        return fail(DG_ERR_INVALID_ARG, "destination URI must not carry URI headers");
    }
    return DG_OK;
}

namespace {

// ---- Received DTMF: media thread -> engine thread ------------------------------

struct DtmfSlot {
    std::atomic<dg_call_id> call{DG_INVALID_ID};  // live call bound to this PJSUA slot
    std::atomic<uint32_t> queued{0};              // digits posted, not yet run on the engine thread
    std::atomic<uint32_t> dropped{0};             // digits dropped because `queued` hit the cap
};

std::array<DtmfSlot, PJSUA_MAX_CALLS> g_dtmf_slots;
std::atomic<Engine*> g_dtmf_engine{nullptr};

DtmfSlot* dtmf_slot(int pjsua_call_id) {
    if (pjsua_call_id < 0 || static_cast<std::size_t>(pjsua_call_id) >= g_dtmf_slots.size()) return nullptr;
    return &g_dtmf_slots[static_cast<std::size_t>(pjsua_call_id)];
}

void release_queued(DtmfSlot& slot) noexcept {
    uint32_t n = slot.queued.load(std::memory_order_relaxed);
    while (n > 0 && !slot.queued.compare_exchange_weak(n, n - 1, std::memory_order_acq_rel)) {
    }
}

// Installed as pjsua_config.cb.on_dtmf_event in place of PJSUA2's
// Endpoint::on_dtmf_event. pjsua_aud.c dtmf_event_callback() calls it on the
// media thread without any lock. Only new digits (no duration updates): the
// digits PJSUA2 used to report through onDtmfDigit.
void on_media_dtmf_event(pjsua_call_id call_id, const pjsua_dtmf_event* event) {
    if (!event || (event->flags & PJMEDIA_STREAM_DTMF_IS_UPDATE) != 0) return;
    deliver_media_dtmf(call_id, static_cast<char>(event->digit));
}

} // namespace

bool DtmfLimiter::admit(Clock::time_point now) noexcept {
    if (last_ && now > *last_) {
        const double elapsed = std::chrono::duration<double>(now - *last_).count();
        tokens_ = std::min(kBurst, tokens_ + elapsed * kPerSecond);
    }
    if (!last_ || now > *last_) last_ = now;
    if (tokens_ >= 1.0) {
        tokens_ -= 1.0;
        return true;
    }
    ++dropped_;
    return false;
}

void deliver_media_dtmf(int pjsua_call_id, char digit) noexcept {
    DtmfSlot* slot = dtmf_slot(pjsua_call_id);
    if (!slot) return;
    const dg_call_id id = slot->call.load(std::memory_order_acquire);
    if (id == DG_INVALID_ID) return;
    // The Engine outlives every media thread: they stop in libDestroy(), which
    // runs on the engine thread before the Engine object goes away.
    Engine* engine = g_dtmf_engine.load(std::memory_order_acquire);
    if (!engine) return;
    if (slot->queued.fetch_add(1, std::memory_order_acq_rel) >= kMaxQueuedDtmf) {
        release_queued(*slot);
        slot->dropped.fetch_add(1, std::memory_order_relaxed);
        return;
    }
    try {
        // Plain values only: the task looks the call up by id on the engine thread.
        const bool posted = engine->post_task([engine, slot, id, digit] {
            release_queued(*slot);
            if (CallManager* calls = engine->calls()) calls->on_dtmf(id, digit);
        });
        if (!posted) release_queued(*slot);
    } catch (...) {
        release_queued(*slot);
        slot->dropped.fetch_add(1, std::memory_order_relaxed);
    }
}

dg_status validate_dtmf_digits(const char* digits) {
    if (!digits || !*digits) return fail(DG_ERR_INVALID_ARG, "digits is empty");
    const std::string_view d(digits);
    if (d.size() > kMaxDtmfDigits) return fail(DG_ERR_INVALID_ARG, "more than 32 DTMF digits");
    if (!std::all_of(d.begin(), d.end(), is_dtmf_char)) {
        return fail(DG_ERR_INVALID_ARG, "digits must match [0-9*#A-D]+");
    }
    return DG_OK;
}

namespace {

constexpr std::size_t kMaxRecordingPathLength = 511;       // fits dg_history_entry.recording_path[512]
constexpr std::uintmax_t kMinRecordingFreeBytes = 1024u * 1024u;  // 1 MiB minimum free disk space

bool ends_with_icase(std::string_view s, std::string_view suffix) {
    if (s.size() < suffix.size()) return false;
    const std::size_t offset = s.size() - suffix.size();
    for (std::size_t i = 0; i < suffix.size(); ++i) {
        if (std::tolower(static_cast<unsigned char>(s[offset + i])) != suffix[i]) return false;
    }
    return true;
}

} // namespace

dg_status validate_recording_path(const char* output_path) {
    if (!output_path || !*output_path) return fail(DG_ERR_INVALID_ARG, "recording output path is required");
    const std::string_view raw(output_path);
    if (raw.size() > kMaxRecordingPathLength) {
        return fail(DG_ERR_INVALID_ARG, "recording output path exceeds 511 bytes");
    }
    for (unsigned char c : raw) {
        if (is_control(c)) {
            return fail(DG_ERR_INVALID_ARG, "recording output path contains a control character");
        }
    }
    const std::filesystem::path p(raw);
    for (const auto& part : p) {
        if (part == "..") {
            return fail(DG_ERR_INVALID_ARG, "recording output path must not contain '..'");
        }
    }
    const std::string filename = p.filename().string();
    if (filename.size() <= 4 || !ends_with_icase(filename, ".wav")) {
        return fail(DG_ERR_INVALID_ARG, "recording output path must end with a non-empty .wav filename");
    }
    std::filesystem::path parent = p.parent_path();
    if (parent.empty()) parent = std::filesystem::path(".");
    std::error_code ec;
    if (!std::filesystem::is_directory(parent, ec) || ec) {
        return fail(DG_ERR_STORAGE, "recording parent directory does not exist");
    }
    const std::filesystem::space_info space = std::filesystem::space(parent, ec);
    if (ec) {
        return fail(DG_ERR_STORAGE, "cannot inspect free disk space for recording directory");
    }
    if (space.available < kMinRecordingFreeBytes) {
        return fail(DG_ERR_STORAGE, "insufficient disk space for call recording");
    }
    return DG_OK;
}

// ---- SipCall ------------------------------------------------------------------

// Bound on peer text (From/To header, reason phrase) in call events, in bytes incl. the NUL.
constexpr std::size_t kPeerTextCap = 1024;

// The remote party as the call events carry it ("Display" <sip:user@host>). The display name is
// peer text and some PBXes send it as ISO-8859-1/Windows-1252: validation::sanitize_text decodes
// it to UTF-8 here, once, so the apps, notifications and the call history (which sanitises the
// same string again, a no-op on UTF-8) all show the same name.
std::string sanitize_remote(std::string_view raw) { return validation::sanitize_text(raw, kPeerTextCap); }

class SipCall final : public pj::Call {
public:
    SipCall(Engine& engine, CallManager& manager, pj::Account& account, int pjsua_call_id, dg_call_id id,
            dg_account_id account_id, dg_call_direction direction, std::string remote_uri)
        : pj::Call(account, pjsua_call_id),
          engine_(engine),
          manager_(manager),
          id_(id),
          account_id_(account_id),
          direction_(direction),
          remote_uri_(std::move(remote_uri)) {
        if (pjsua_call_id != PJSUA_INVALID_ID) bind_slot(pjsua_call_id);
    }

    ~SipCall() override {
        if (recorder_id_ != PJSUA_INVALID_ID) {
            finalize_recording(DG_RECORDING_STOPPED, std::nullopt, false);
        }
    }

    // The PJSUA slot this call was created for (incoming) or that makeCall()
    // allocated (outgoing). Unlike getId() it is never rewritten by
    // pj::Call::lookup(), so the slot sweep and reap() go by it.
    int own_slot() const { return own_slot_; }

    void bind_slot(int slot) {
        own_slot_ = slot;
        if (ended_) return;
        if (DtmfSlot* s = dtmf_slot(slot)) {
            s->dropped.store(0, std::memory_order_relaxed);
            s->call.store(id_, std::memory_order_release);
        }
    }

    // ENDED: digits still arriving for the slot are dropped on the media thread.
    void unbind_dtmf() noexcept {
        if (DtmfSlot* s = dtmf_slot(own_slot_)) {
            dg_call_id expected = id_;
            s->call.compare_exchange_strong(expected, DG_INVALID_ID, std::memory_order_acq_rel);
        }
        if (dtmf_dropped_ > 0) {
            log::info("call " + std::to_string(id_) + ": " + std::to_string(dtmf_dropped_) +
                      " received DTMF digits were dropped (flood limit)");
        }
    }

    // A slot sweep found our pj::Call addressing a foreign slot (Call::lookup()
    // rewrote it). Point it back at the own slot while that slot still carries
    // us; otherwise reap() does it right before deletion.
    void restore_slot() {
        if (own_slot_ == PJSUA_INVALID_ID || getId() == own_slot_) return;
        if (pjsua_call_get_user_data(own_slot_) == static_cast<pj::Call*>(this)) {
            pj::Call::lookup(own_slot_);  // sets id back: user data matches, no child call
        }
    }

    // reap(), own slot idle: make ~pj::Call touch the own slot only.
    void restore_slot_for_delete() {
        if (own_slot_ == PJSUA_INVALID_ID || getId() == PJSUA_INVALID_ID || getId() == own_slot_) return;
        pjsua_call_set_user_data(own_slot_, static_cast<pj::Call*>(this));
        pj::Call::lookup(own_slot_);
        pjsua_call_set_user_data(own_slot_, nullptr);
    }

    // Received DTMF admission (engine thread).
    bool admit_dtmf() {
        if (dtmf_limiter_.admit(DtmfLimiter::Clock::now())) return true;
        note_dtmf_dropped(1);
        return false;
    }

    void note_dtmf_dropped(uint64_t n) {
        if (n == 0) return;
        dtmf_dropped_ += n;
        if (!dtmf_flood_warned_) {
            dtmf_flood_warned_ = true;
            log::warn("call " + std::to_string(id_) + ": received DTMF flood, dropping digits (limit " +
                      std::to_string(static_cast<int>(DtmfLimiter::kPerSecond)) + "/s, burst " +
                      std::to_string(static_cast<int>(DtmfLimiter::kBurst)) + ")");
        }
    }

    dg_call_id id() const { return id_; }
    dg_account_id account_id() const { return account_id_; }
    dg_call_direction direction() const { return direction_; }
    dg_call_state state() const { return last_state_; }
    bool ended() const { return ended_; }
    bool unanswered_incoming() const { return direction_ == DG_DIR_INCOMING && last_state_ == DG_CALL_INCOMING; }

    // Outgoing: dg_call_make returned the id; DIALING first, then whatever
    // PJSUA reported synchronously inside makeCall().
    void announce_outgoing() {
        announced_ = true;
        std::vector<Event> pending = std::exchange(pending_, {});
        if (pending.empty() || pending.front().call_state != DG_CALL_DIALING) {
            engine_.post_event(state_event(DG_CALL_DIALING, 0, std::nullopt));
            if (pending.empty() && !ended_) last_state_ = DG_CALL_DIALING;
        }
        for (Event& ev : pending) engine_.post_event(std::move(ev));
    }

    void set_push_token(const std::optional<std::string>& token) { push_token_ = token; }

    void announce_incoming() {
        announced_ = true;
        emit_state(DG_CALL_INCOMING, 0, std::nullopt);
    }

    // makeCall() failed: the id was never handed out, so no event at all.
    void discard() {
        ended_ = true;
        pending_.clear();
    }

    // PJSUA could not (or did not) report DISCONNECTED: end it on our side.
    void force_end(const std::string& reason) { emit_state(DG_CALL_ENDED, last_code_, reason); }

    // CORE-036 media guard: ENDED reports this status/reason instead of
    // PJSUA's (for a local BYE that is "200 OK").
    void set_end_reason(int32_t code, std::string reason) { end_reason_.emplace(code, std::move(reason)); }

    // The answered call takes the audio focus once the 200 is out (a failed
    // answer leaves the other calls alone).
    dg_status do_answer() {
        if (!unanswered_incoming()) return fail(DG_ERR_INVALID_STATE, "call is not an unanswered incoming call");
        pj::CallOpParam prm(true);
        prm.statusCode = PJSIP_SC_OK;
        answer(prm);
        if (ended_) return DG_OK;
        manager_.focus_on(*this);
        manager_.want_sound();
        return DG_OK;
    }

    // The skip test uses the negotiated media state, not the last request: a
    // hold/resume re-INVITE that is answered with 491/488/... leaves the media
    // (and PJSUA's own local_hold flag) as it was, so the next request must go
    // out again (REVIEW-001 R13).
    // Resume always takes the audio focus (CORE-032), also for a call whose
    // media is not on local hold (e.g. its automatic hold was rejected): then
    // no re-INVITE is sent for it, it is only linked to the sound device.
    dg_status do_set_hold(bool hold) {
        if (last_state_ != DG_CALL_ACTIVE) return fail(DG_ERR_INVALID_STATE, "call is not active");
        if (hold) {
            if (media_state_ == DG_MEDIA_LOCAL_HOLD) return DG_OK;
            pj::CallOpParam prm(true);
            setHold(prm);
            return DG_OK;
        }
        if (media_state_ == DG_MEDIA_LOCAL_HOLD) {
            pj::CallOpParam prm(true);
            prm.opt.flag = PJSUA_CALL_UNHOLD;
            reinvite(prm);  // throws: nothing changed, the focus stays where it is
            if (ended_) return DG_OK;
        }
        manager_.focus_on(*this);
        return DG_OK;
    }

    // Only the capture -> call direction is affected; the flag is re-applied
    // on every media update (hold/resume, re-INVITE) and focus change.
    dg_status do_set_mute(bool mute) {
        muted_ = mute;
        sync_device();
        return DG_OK;
    }

    // ---- Audio focus helpers (decisions are CallManager's) -------------------

    // Applies "focused && media flows" to the conference bridge: call ->
    // speaker and (unless muted) mic -> call, or neither. Also keeps an active
    // WAV recorder connected to the call port and (only when focused, flowing,
    // and unmuted) the local microphone.
    void sync_device() noexcept {
        const int port = conf_port();
        if (port == PJSUA_INVALID_ID) {
            speaker_port_ = mic_port_ = PJSUA_INVALID_ID;  // no port: nothing can be linked
            sync_recorder(PJSUA_INVALID_ID);
            return;
        }
        const bool want = !ended_ && manager_.has_focus(id_) && audio_idx_ >= 0 && media_flows(media_state_);
        link(port, kSoundDevicePort, want, speaker_port_);
        link(kSoundDevicePort, port, want && !muted_, mic_port_);
        sync_recorder(port);
    }

    bool is_recording() const noexcept { return recorder_id_ != PJSUA_INVALID_ID; }

    dg_status do_start_recording(const char* output_path) {
        if (ended_ || last_state_ != DG_CALL_ACTIVE) {
            return fail(DG_ERR_INVALID_STATE, "call is not active");
        }
        if (recorder_id_ != PJSUA_INVALID_ID) {
            return fail(DG_ERR_ALREADY_EXISTS, "call is already being recorded");
        }
        if (dg_status s = validate_recording_path(output_path); s != DG_OK) return s;

        std::string path(output_path);
        pj_str_t filename = pj_str(path.data());
        pjsua_recorder_id rec_id = PJSUA_INVALID_ID;
        const pj_status_t st = pjsua_recorder_create(&filename, 0, nullptr, 0, 0, &rec_id);
        if (st != PJ_SUCCESS || rec_id == PJSUA_INVALID_ID) {
            return fail(DG_ERR_MEDIA, "pjsua_recorder_create failed (" + std::to_string(st) + ")");
        }
        const pjsua_conf_port_id rec_port = pjsua_recorder_get_conf_port(rec_id);
        if (rec_port == PJSUA_INVALID_ID) {
            pjsua_recorder_destroy(rec_id);
            return fail(DG_ERR_MEDIA, "pjsua_recorder_get_conf_port failed");
        }
#ifndef _WIN32
        (void)::chmod(path.c_str(), 0600);
#endif
        recorder_id_ = rec_id;
        recorder_port_ = rec_port;
        recording_state_ = DG_RECORDING_ACTIVE;
        recording_path_ = std::move(path);
        recording_started_at_ = std::chrono::steady_clock::now();
        recording_duration_ms_ = 0;
        rec_call_port_ = PJSUA_INVALID_ID;
        rec_mic_linked_ = false;

        sync_device();

        Event ev;
        ev.type = DG_EVENT_CALL_RECORDING;
        ev.account_id = account_id_;
        ev.call_id = id_;
        ev.recording_state = DG_RECORDING_ACTIVE;
        ev.recording_duration_ms = 0;
        ev.recording_path = recording_path_;
        post(std::move(ev));
        log::info("call " + std::to_string(id_) + ": recording started");
        return DG_OK;
    }

    dg_status do_stop_recording() {
        if (recorder_id_ == PJSUA_INVALID_ID) {
            return fail(DG_ERR_INVALID_STATE, "call is not being recorded");
        }
        finalize_recording(DG_RECORDING_STOPPED, std::nullopt, true);
        return DG_OK;
    }

    dg_status do_get_recording_state(dg_recording_state& out_state, uint32_t& out_duration_ms) const {
        out_state = recording_state_;
        if (recording_state_ == DG_RECORDING_ACTIVE && recording_started_at_) {
            const auto ms = std::chrono::duration_cast<std::chrono::milliseconds>(
                std::chrono::steady_clock::now() - *recording_started_at_);
            out_duration_ms = ms.count() > 0 ? static_cast<uint32_t>(ms.count()) : 0u;
        } else {
            out_duration_ms = recording_duration_ms_;
        }
        return DG_OK;
    }

    // Disconnects bridge inputs, destroys the PJSIP WAV writer (flushing the RIFF
    // header), and optionally emits the terminal DG_EVENT_CALL_RECORDING event.
    // Idempotent and noexcept so it is safe from on_call_ending() and destroy_all().
    void finalize_recording(dg_recording_state terminal_state, const std::optional<std::string>& reason,
                            bool emit_event = true) noexcept {
        if (recorder_id_ == PJSUA_INVALID_ID) return;

        if (recording_started_at_) {
            const auto ms = std::chrono::duration_cast<std::chrono::milliseconds>(
                std::chrono::steady_clock::now() - *recording_started_at_);
            recording_duration_ms_ = ms.count() > 0 ? static_cast<uint32_t>(ms.count()) : 0u;
        }

        if (recorder_port_ != PJSUA_INVALID_ID) {
            if (rec_call_port_ != PJSUA_INVALID_ID && bridge_connected(rec_call_port_, recorder_port_)) {
                (void)pjsua_conf_disconnect(rec_call_port_, recorder_port_);
            }
            if (rec_mic_linked_ || bridge_connected(kSoundDevicePort, recorder_port_)) {
                (void)pjsua_conf_disconnect(kSoundDevicePort, recorder_port_);
            }
        }
        rec_call_port_ = PJSUA_INVALID_ID;
        rec_mic_linked_ = false;

        const pjsua_conf_port_id old_port = recorder_port_;
        const pj_status_t st = pjsua_recorder_destroy(recorder_id_);
        recorder_id_ = PJSUA_INVALID_ID;
        recorder_port_ = PJSUA_INVALID_ID;
        recording_started_at_.reset();

        if (st == PJ_SUCCESS && old_port != PJSUA_INVALID_ID) {
            // PJSIP 2.17 removes conference ports asynchronously on the bridge clock
            // tick (~20 ms) and only rewrites the WAV RIFF/data sizes in the port's
            // on_destroy callback. Wait briefly for the bridge tick to complete so
            // the file on disk is fully finalized before STOPPED is emitted.
            const auto deadline = std::chrono::steady_clock::now() + std::chrono::milliseconds(250);
            pjsua_conf_port_info info{};
            while (pjsua_conf_get_port_info(old_port, &info) == PJ_SUCCESS &&
                   std::chrono::steady_clock::now() < deadline) {
                std::this_thread::sleep_for(std::chrono::milliseconds(5));
            }
            // Allow one extra brief yield for file_on_destroy to close the descriptor.
            std::this_thread::sleep_for(std::chrono::milliseconds(10));
        }

        if (st != PJ_SUCCESS) {
            log::safe::warn({"call ", id_, ": pjsua_recorder_destroy failed (", static_cast<int>(st), ")"});
            terminal_state = DG_RECORDING_FAILED;
        }
        recording_state_ = terminal_state;

        if (!emit_event) return;
        try {
            Event ev;
            ev.type = DG_EVENT_CALL_RECORDING;
            ev.account_id = account_id_;
            ev.call_id = id_;
            ev.recording_state = terminal_state;
            ev.recording_duration_ms = recording_duration_ms_;
            if (!recording_path_.empty()) ev.recording_path = recording_path_;
            if (reason && !reason->empty()) ev.reason = *reason;
            post(std::move(ev));
        } catch (...) {
            const std::string message = exception_text();
            log::safe::error({"call ", id_, ": failed to emit terminal recording event: ", message});
        }
    }

    // An ACTIVE call with flowing media loses the focus: local hold
    // (re-INVITE sendonly). On failure the call stays ACTIVE without the
    // sound device; the next dg_call_set_hold sends a new request.
    void auto_hold() noexcept {
        hold_when_confirmed_ = false;
        if (ended_ || last_state_ != DG_CALL_ACTIVE || !media_flows(media_state_)) return;
        try {
            pj::CallOpParam prm(true);
            setHold(prm);
            log::safe::info({"call ", id_, ": put on hold automatically (audio focus moved)"});
        } catch (...) {
            const std::string message = exception_text();
            log::safe::warn({"call ", id_,
                             ": automatic hold failed, the call stays active without the sound device: ", message});
        }
    }

    void set_hold_when_confirmed() { hold_when_confirmed_ = true; }
    bool hold_when_confirmed() const { return hold_when_confirmed_; }
    void mark_focus_claimed() { focus_claimed_ = true; }

    // Bridge links as reported by the conference bridge now.
    bool device_link(CallManager::DeviceLink& out) const {
        const int port = conf_port();
        if (port == PJSUA_INVALID_ID) return false;
        out.to_speaker = bridge_connected(port, kSoundDevicePort);
        out.from_mic = bridge_connected(kSoundDevicePort, port);
        return true;
    }

    dg_status do_send_dtmf(const char* digits) {
        if (audio_idx_ < 0 || media_state_ != DG_MEDIA_ACTIVE) return fail(DG_ERR_INVALID_STATE, "call media is not active");
        pj::CallSendDtmfParam prm;
        prm.method = PJSUA_DTMF_METHOD_RFC2833;
        prm.digits = digits;
        std::transform(prm.digits.begin(), prm.digits.end(), prm.digits.begin(),
                       [](unsigned char c) { return static_cast<char>(std::toupper(c)); });
        sendDtmf(prm);
        return DG_OK;
    }

    // Blind transfer (CORE-030): ACTIVE calls only, held or not; the call is
    // not held automatically (see dg_call_transfer in dringg.h).
    dg_status do_transfer(CallTransfers& transfers, const std::string& uri) {
        if (ended_ || last_state_ != DG_CALL_ACTIVE) return fail(DG_ERR_INVALID_STATE, "call is not active");
        if (own_slot_ == PJSUA_INVALID_ID || pjsua_call_get_user_data(own_slot_) != static_cast<pj::Call*>(this)) {
            return fail(DG_ERR_INVALID_STATE, "call has no SIP dialog");
        }
        return transfers.start(id_, account_id_, own_slot_, uri);
    }

    dg_status do_transfer_attended(CallTransfers& transfers, const SipCall& consultation) {
        if (ended_ || last_state_ != DG_CALL_ACTIVE || consultation.ended_ || consultation.last_state_ != DG_CALL_ACTIVE) {
            return fail(DG_ERR_INVALID_STATE, "both transfer calls must be active");
        }
        const SipCall* participants[] = {this, &consultation};
        for (const SipCall* call : participants) {
            if (call->own_slot_ == PJSUA_INVALID_ID ||
                pjsua_call_get_user_data(call->own_slot_) != static_cast<const pj::Call*>(call)) {
                return fail(DG_ERR_INVALID_STATE, "transfer call has no SIP dialog");
            }
        }
        return transfers.start_attended(id_, account_id_, own_slot_, consultation.id_, consultation.own_slot_);
    }

    dg_status do_get_stats(dg_call_stats& out) {
        if (audio_idx_ < 0 || media_state_ == DG_MEDIA_NONE || media_state_ == DG_MEDIA_ERROR || !hasMedia()) {
            return fail(DG_ERR_INVALID_STATE, "call has no media yet");
        }
        const pj::StreamStat st = getStreamStat(static_cast<unsigned>(audio_idx_));
        out.rx_packets = st.rtcp.rxStat.pkt;
        out.tx_packets = st.rtcp.txStat.pkt;
        out.rx_lost = st.rtcp.rxStat.loss;
        out.rx_jitter_usec = st.rtcp.rxStat.jitterUsec.n > 0 ? non_negative(st.rtcp.rxStat.jitterUsec.mean) : 0;
        out.rtt_usec = st.rtcp.rttUsec.n > 0 ? non_negative(st.rtcp.rttUsec.mean) : 0;
        if (active_since_) {
            const auto ms = std::chrono::duration_cast<std::chrono::milliseconds>(
                std::chrono::steady_clock::now() - *active_since_);
            out.duration_ms = static_cast<uint32_t>(ms.count());
        }
        return DG_OK;
    }

    // Bridge signal levels of the call's conference port. The bridge reports
    // the frame's mean absolute sample, mu-law companded (conference.c:
    // linear2ulaw(level) ^ 0xff), so the value is logarithmic and tops out at
    // 127, not 255: 127 maps to 1.0.
    // "rx" is the signal from the port to the bridge = the remote party;
    // "tx" is the signal from the bridge to the port = what we send them.
    dg_status do_get_audio_level(float& remote, float& local) const {
        remote = 0.0f;
        local = 0.0f;
        if (ended_ || media_state_ != DG_MEDIA_ACTIVE) return DG_OK;
        const int port = conf_port();
        if (port == PJSUA_INVALID_ID) return DG_OK;
        constexpr unsigned kMaxSignalLevel = 127;
        unsigned tx = 0;
        unsigned rx = 0;
        if (pjsua_conf_get_signal_level(static_cast<pjsua_conf_port_id>(port), &tx, &rx) != PJ_SUCCESS) return DG_OK;
        remote = static_cast<float>(rx > kMaxSignalLevel ? kMaxSignalLevel : rx) / static_cast<float>(kMaxSignalLevel);
        local = static_cast<float>(tx > kMaxSignalLevel ? kMaxSignalLevel : tx) / static_cast<float>(kMaxSignalLevel);
        return DG_OK;
    }

    // ---- PJSUA2 callbacks (engine thread unless noted) ----------------------

    void onCallState(pj::OnCallStateParam&) override {
        guard_callback("onCallState", [&] {
            const pj::CallInfo ci = getInfo();
            last_code_ = static_cast<int32_t>(ci.lastStatusCode);
            std::optional<dg_call_state> state;
            switch (ci.state) {
                case PJSIP_INV_STATE_CALLING: state = DG_CALL_DIALING; break;
                case PJSIP_INV_STATE_INCOMING: state = DG_CALL_INCOMING; break;
                case PJSIP_INV_STATE_EARLY:
                    state = direction_ == DG_DIR_OUTGOING ? DG_CALL_RINGING : DG_CALL_INCOMING;
                    break;
                case PJSIP_INV_STATE_CONNECTING: state = DG_CALL_CONNECTING; break;
                case PJSIP_INV_STATE_CONFIRMED: state = DG_CALL_ACTIVE; break;
                case PJSIP_INV_STATE_DISCONNECTED: state = DG_CALL_ENDED; break;
                default: break;  // NULL: nothing to report
            }
            if (state) {
                const bool was_active = last_state_ == DG_CALL_ACTIVE;
                emit_state(*state, last_code_, ci.lastReason);
                if (*state == DG_CALL_ACTIVE && !was_active && !ended_) manager_.on_confirmed(*this);
            }
        });
    }

    void onCallMediaState(pj::OnCallMediaStateParam&) override {
        guard_callback("onCallMediaState", [&] { update_media(); });
    }

    // Received DTMF does not come through here: CallManager replaces PJSUA's
    // on_dtmf_event (see deliver_media_dtmf()), so PJSUA2 never reaches this
    // object from a media thread.

    // In-dialog REFER from the peer (REVIEW-001 R1). PJSUA's default answers
    // 202 and then dials the Refer-To URI itself with this object as the new
    // call's user data. The transferee role is not implemented (CORE-030 is the
    // transferor role only, without PJSUA's xfer code; an implementation must
    // give the new call its own object), so every REFER is declined:
    // pjsua_call.c on_call_transferred()
    // sends any code >= 300 as the final REFER response via pjsip_dlg_respond()
    // and returns before creating a subscription or calling
    // pjsua_call_make_call(), and Endpoint::on_call_transfer_request2() only
    // looks at newCall for codes < 300.
    void onCallTransferRequest(pj::OnCallTransferRequestParam& prm) override {
        prm.statusCode = PJSIP_SC_DECLINE;  // 603
        prm.newCall = nullptr;
        log::warn("call " + std::to_string(id_) + ": REFER declined (603), call transfer is not supported");
    }

    // INVITE with Replaces aimed at this call (REVIEW-001 R2). PJSUA's default
    // (200) answers the new INVITE automatically, shares this object with it
    // and hangs this call up. pjsua_call.c on_incoming_call(): a st_code >= 300
    // is sent as the final response to the new INVITE and the function returns
    // before user data is copied or the INVITE session is created. prm.reason is
    // deliberately left at its 2-character default: PJSUA then uses the
    // standard status text, whereas a longer reason would be passed to PJSUA as
    // a pointer into PJSUA2's temporary parameter object.
    void onCallReplaceRequest(pj::OnCallReplaceRequestParam& prm) override {
        prm.statusCode = PJSIP_SC_DECLINE;  // 603
        prm.newCall = nullptr;
        log::warn("call " + std::to_string(id_) + ": INVITE with Replaces declined (603), not supported");
    }

private:
    template <class Fn>
    void guard_callback(const char* what, Fn&& fn) noexcept {
        try {
            fn();
        } catch (...) {
            const std::string message = exception_text();
            log::safe::error({what, " failed for call ", id_, ": ", message});
        }
    }

    Event state_event(dg_call_state state, int32_t code, const std::optional<std::string>& reason) const {
        Event ev;
        ev.type = DG_EVENT_CALL_STATE;
        ev.account_id = account_id_;
        ev.call_id = id_;
        ev.call_state = state;
        ev.direction = direction_;
        ev.remote_uri = remote_uri_;
        ev.sip_status = code;
        if (reason && !reason->empty()) {
            // Peer text (SIP reason phrase): same encoding rules as the remote name (CP1252 fallback).
            std::string clean = validation::sanitize_text(*reason, kPeerTextCap);
            if (!clean.empty()) ev.reason = std::move(clean);
        }
        ev.push_token = push_token_;
        return ev;
    }

    void post(Event ev) {
        if (announced_) {
            engine_.post_event(std::move(ev));
        } else {
            pending_.push_back(std::move(ev));
        }
    }

    // Emits DG_EVENT_CALL_STATE unless it repeats the previous state. ENDED is
    // terminal: exactly once, then the id is retired.
    void emit_state(dg_call_state state, int32_t code, const std::optional<std::string>& reason) {
        if (ended_ || state == last_state_) return;
        last_state_ = state;
        if (state == DG_CALL_ACTIVE && !active_since_) active_since_ = std::chrono::steady_clock::now();
        if (state == DG_CALL_ENDED) manager_.on_call_ending(id_);  // transfer FAILED goes first
        if (state == DG_CALL_ENDED && end_reason_) {
            post(state_event(state, end_reason_->first, end_reason_->second));
        } else {
            post(state_event(state, code, reason));
        }
        if (state == DG_CALL_ENDED) {
            ended_ = true;
            manager_.retire(id_);  // moves ownership to the graveyard; `this` stays valid
        }
    }

    void update_media() {
        if (ended_) return;
        const pj::CallInfo ci = getInfo();
        int idx = -1;
        for (std::size_t i = 0; i < ci.media.size(); ++i) {
            if (ci.media[i].type == PJMEDIA_TYPE_AUDIO) {
                idx = static_cast<int>(i);
                break;
            }
        }
        const dg_media_state state = idx >= 0 ? map_media_status(ci.media[static_cast<std::size_t>(idx)].status)
                                              : DG_MEDIA_NONE;
        audio_idx_ = idx;
        media_state_ = state;
        // Conference bridge: call <-> sound device port. The call's port may be
        // re-created on media updates, so the links (and mute) are re-applied
        // each time -- only for the focused call. An outgoing call takes the
        // focus when its media first flows (early media included, CORE-032).
        if (direction_ == DG_DIR_OUTGOING && !focus_claimed_ && idx >= 0 && media_flows(state)) {
            focus_claimed_ = true;
            manager_.focus_on(*this);  // ends with sync_device() for this call
        } else {
            sync_device();
        }
        int32_t srtp = 0;
        std::string codec;
        if (idx >= 0 && state != DG_MEDIA_NONE && state != DG_MEDIA_ERROR) {
            srtp = srtp_active(static_cast<unsigned>(idx));
            codec = codec_name(static_cast<unsigned>(idx));
        }
        if (media_reported_ && state == last_media_.state && srtp == last_media_.srtp && codec == last_media_.codec) {
            return;
        }
        media_reported_ = true;
        last_media_ = {state, srtp, codec};
        Event ev;
        ev.type = DG_EVENT_CALL_MEDIA;
        ev.call_id = id_;
        ev.media_state = state;
        ev.srtp_active = srtp;
        if (!codec.empty()) ev.codec = codec;
        post(std::move(ev));
    }

    // The call's conference port (first audio stream), PJSUA_INVALID_ID if none.
    int conf_port() const {
        const int slot = getId();
        if (slot < 0 || static_cast<unsigned>(slot) >= pjsua_call_get_max_count()) return PJSUA_INVALID_ID;
        return pjsua_call_get_conf_port(slot);
    }

    static bool bridge_connected(int src, int sink) {
        pjsua_conf_port_info info;
        if (pjsua_conf_get_port_info(src, &info) != PJ_SUCCESS) return false;
        for (unsigned i = 0; i < info.listener_cnt; ++i) {
            if (info.listeners[i] == sink) return true;
        }
        return false;
    }

    // One bridge link src -> sink towards `want`. The bridge applies connect
    // and disconnect on its next clock tick, so its own report can lag behind
    // requests queued moments ago; `booked` (the call port this link was
    // last connected for) covers that window: connect unless both agree that
    // the link exists, disconnect if either says it might.
    void link(int src, int sink, bool want, int& booked) noexcept {
        const int port = src == kSoundDevicePort ? sink : src;
        const bool reported = bridge_connected(src, sink);
        const bool ours = booked == port;
        pj_status_t st = PJ_SUCCESS;
        if (want && !(ours && reported)) {
            st = pjsua_conf_connect(src, sink);
            booked = port;
        } else if (!want && (ours || reported)) {
            st = pjsua_conf_disconnect(src, sink);
            booked = PJSUA_INVALID_ID;
        } else if (want) {
            booked = port;
        }
        if (st != PJ_SUCCESS) {
            log::warn("call " + std::to_string(id_) + ": conference bridge " + (want ? "connect " : "disconnect ") +
                      std::to_string(src) + "->" + std::to_string(sink) + " failed (" + std::to_string(st) + ")");
        }
    }

    // Maintains call_port -> recorder_port_ and (when focused, flowing, and
    // unmuted) kSoundDevicePort -> recorder_port_ across hold, resume, mute,
    // focus changes, and REINIT_MEDIA port re-creation.
    void sync_recorder(int port) noexcept {
        if (recorder_port_ == PJSUA_INVALID_ID) return;
        const bool call_flows = !ended_ && port != PJSUA_INVALID_ID && audio_idx_ >= 0 && media_flows(media_state_);
        const bool want_call = call_flows;
        const bool want_mic = call_flows && manager_.has_focus(id_) && !muted_;

        if (rec_call_port_ != PJSUA_INVALID_ID && rec_call_port_ != port) {
            if (bridge_connected(rec_call_port_, recorder_port_)) {
                (void)pjsua_conf_disconnect(rec_call_port_, recorder_port_);
            }
            rec_call_port_ = PJSUA_INVALID_ID;
        }
        if (want_call) {
            const bool reported = bridge_connected(port, recorder_port_);
            if (!(rec_call_port_ == port && reported)) {
                const pj_status_t st = pjsua_conf_connect(port, recorder_port_);
                if (st != PJ_SUCCESS) {
                    log::safe::warn({"call ", id_, ": recorder bridge connect ", port, "->", recorder_port_,
                                     " failed (", static_cast<int>(st), ")"});
                }
            }
            rec_call_port_ = port;
        } else if (rec_call_port_ != PJSUA_INVALID_ID) {
            if (bridge_connected(rec_call_port_, recorder_port_)) {
                (void)pjsua_conf_disconnect(rec_call_port_, recorder_port_);
            }
            rec_call_port_ = PJSUA_INVALID_ID;
        }

        const bool mic_reported = bridge_connected(kSoundDevicePort, recorder_port_);
        if (want_mic && !(rec_mic_linked_ && mic_reported)) {
            const pj_status_t st = pjsua_conf_connect(kSoundDevicePort, recorder_port_);
            if (st != PJ_SUCCESS) {
                log::safe::warn({"call ", id_, ": recorder bridge connect mic->", recorder_port_, " failed (",
                                 static_cast<int>(st), ")"});
            }
            rec_mic_linked_ = true;
        } else if (!want_mic && (rec_mic_linked_ || mic_reported)) {
            if (mic_reported) {
                (void)pjsua_conf_disconnect(kSoundDevicePort, recorder_port_);
            }
            rec_mic_linked_ = false;
        }
    }

    // PJSUA2 2.17's MediaTransportInfo/StreamInfo do not expose SRTP state
    // (StreamInfo::proto stays RTP/AVP when optional SDES-SRTP is negotiated),
    // so read the transport's SRTP specific info through the PJSUA C API.
    int32_t srtp_active(unsigned med_idx) const {
        pjmedia_transport_info tp_info;
        pjmedia_transport_info_init(&tp_info);
        if (pjsua_call_get_med_transport_info(getId(), med_idx, &tp_info) != PJ_SUCCESS) return 0;
        const auto* srtp = static_cast<const pjmedia_srtp_info*>(
            pjmedia_transport_info_get_spc_info(&tp_info, PJMEDIA_TRANSPORT_TYPE_SRTP));
        return srtp && srtp->active ? 1 : 0;
    }

    // "opus/48000/2", "PCMU/8000".
    std::string codec_name(unsigned med_idx) const {
        try {
            const pj::StreamInfo si = getStreamInfo(med_idx);
            std::string name = si.codecName;
            if (name.empty()) return name;
            if (si.codecClockRate) name += "/" + std::to_string(si.codecClockRate);
            if (si.audCodecParam.info.channelCnt > 1) name += "/" + std::to_string(si.audCodecParam.info.channelCnt);
            return name;
        } catch (const pj::Error& e) {
            log::debug("call " + std::to_string(id_) + ": no stream info for codec name: " + e.reason);
            return {};
        }
    }

    struct MediaReport {
        dg_media_state state = DG_MEDIA_NONE;
        int32_t srtp = 0;
        std::string codec;
    };

    Engine& engine_;
    CallManager& manager_;
    const dg_call_id id_;
    const dg_account_id account_id_;
    const dg_call_direction direction_;
    const std::string remote_uri_;
    std::optional<std::string> push_token_;  // PUSH-002: X-Dringg-Call-Token of the INVITE

    dg_call_state last_state_ = DG_CALL_IDLE;
    int32_t last_code_ = 0;
    std::optional<std::pair<int32_t, std::string>> end_reason_;  // set_end_reason()
    bool announced_ = false;
    bool ended_ = false;
    std::vector<Event> pending_;  // events produced before the id was handed out
    std::optional<std::chrono::steady_clock::time_point> active_since_;

    int audio_idx_ = -1;
    dg_media_state media_state_ = DG_MEDIA_NONE;
    bool media_reported_ = false;
    MediaReport last_media_;
    bool muted_ = false;

    // Sound device port in the conference bridge (slot 0, also with the null
    // audio device; what AudDevManager's playback/capture media address).
    static constexpr int kSoundDevicePort = 0;
    int speaker_port_ = PJSUA_INVALID_ID;  // call port linked call -> speaker
    int mic_port_ = PJSUA_INVALID_ID;      // call port linked mic -> call
    bool focus_claimed_ = false;           // outgoing: media-start / answer claim done
    bool hold_when_confirmed_ = false;     // incoming: lost the focus before its ACK

    int own_slot_ = PJSUA_INVALID_ID;
    DtmfLimiter dtmf_limiter_;
    uint64_t dtmf_dropped_ = 0;
    bool dtmf_flood_warned_ = false;

    // Local WAV recorder (engine-thread confined).
    pjsua_recorder_id recorder_id_ = PJSUA_INVALID_ID;
    pjsua_conf_port_id recorder_port_ = PJSUA_INVALID_ID;
    dg_recording_state recording_state_ = DG_RECORDING_NONE;
    std::string recording_path_;
    std::optional<std::chrono::steady_clock::time_point> recording_started_at_;
    uint32_t recording_duration_ms_ = 0;
    int rec_call_port_ = PJSUA_INVALID_ID;
    bool rec_mic_linked_ = false;
};

// ---- CallManager ----------------------------------------------------------------

CallManager::CallManager(Engine& engine) : engine_(engine), transfers_(engine) {
    DG_ASSERT_ENGINE_THREAD();
    engine_.accounts().set_incoming_call_handler(
        [this](dg_account_id account, int pjsua_call_id, const std::optional<std::string>& push_token) {
            on_incoming(account, pjsua_call_id, push_token);
        });
    engine_.accounts().set_removal_handler([this](dg_account_id account) { on_account_removed(account); });

    // Received DTMF (R15): no call exists yet, so no stream and no media
    // thread reads the callback pointer while it changes. Streams created
    // later install pjsua_aud.c's dtmf_event_callback because on_dtmf_event is
    // non-NULL, and that function reads the pointer on every digit.
    for (DtmfSlot& s : g_dtmf_slots) {
        s.call.store(DG_INVALID_ID, std::memory_order_relaxed);
        s.queued.store(0, std::memory_order_relaxed);
        s.dropped.store(0, std::memory_order_relaxed);
    }
    g_dtmf_engine.store(&engine_, std::memory_order_release);
    pjsua_get_var()->ua_cfg.cb.on_dtmf_event = &on_media_dtmf_event;
}

CallManager::~CallManager() {
    destroy_all();
    engine_.accounts().set_incoming_call_handler(nullptr);
    engine_.accounts().set_removal_handler(nullptr);
    // The callback stays installed (PJSUA2's would reach freed objects); with
    // no engine registered it drops everything until the next engine.
    for (DtmfSlot& s : g_dtmf_slots) s.call.store(DG_INVALID_ID, std::memory_order_release);
    g_dtmf_engine.store(nullptr, std::memory_order_release);
}

SipCall* CallManager::find(dg_call_id id) const {
    auto it = live_.find(id);
    return it == live_.end() ? nullptr : it->second.get();
}

bool CallManager::end_with_reason(int pjsua_call_id, int32_t sip_status, const std::string& reason) noexcept {
    DG_ASSERT_ENGINE_THREAD();
    if (pjsua_call_id < 0 || pjsua_call_id >= static_cast<int>(pjsua_call_get_max_count())) return false;
    SipCall* call = owner_of(pjsua_call_get_user_data(pjsua_call_id));
    if (!call || call->ended() || call->own_slot() != pjsua_call_id) return false;
    try {
        call->set_end_reason(sip_status, reason);
    } catch (...) {
        return false;
    }
    terminate(*call, 0);  // BYE; ENDED carries sip_status / reason
    return true;
}

SipCall* CallManager::owner_of(const void* user_data) const {
    if (!user_data) return nullptr;
    for (const auto& [id, call] : live_) {
        if (static_cast<const pj::Call*>(call.get()) == user_data) return call.get();
    }
    for (const auto& call : graveyard_) {
        if (static_cast<const pj::Call*>(call.get()) == user_data) return call.get();
    }
    return nullptr;
}

int CallManager::own_slot(dg_call_id id) const {
    DG_ASSERT_ENGINE_THREAD();
    const SipCall* call = find(id);
    return call ? call->own_slot() : PJSUA_INVALID_ID;
}

int CallManager::pj_slot(dg_call_id id) const {
    DG_ASSERT_ENGINE_THREAD();
    const SipCall* call = find(id);
    return call ? call->getId() : PJSUA_INVALID_ID;
}

dg_status CallManager::make(dg_account_id account, const char* destination, dg_call_id& out_id) {
    DG_ASSERT_ENGINE_THREAD();
    out_id = DG_INVALID_ID;
    reap();
    if (dg_status s = validate_call_destination(destination); s != DG_OK) return s;
    pj::Account* acc = engine_.accounts().find(account);
    const AccountRoute* route = engine_.accounts().route(account);
    if (!acc || !route) return fail(DG_ERR_NOT_FOUND, "unknown account id " + std::to_string(account));

    std::string uri;
    if (dg_status s = complete_destination(destination, *route, uri); s != DG_OK) return s;
    if (live_.size() >= kMaxCalls) return fail(DG_ERR_LIMIT, "maximum number of calls reached");

    const dg_call_id id = next_id_++;
    auto owned = std::make_unique<SipCall>(engine_, *this, *acc, PJSUA_INVALID_ID, id, account, DG_DIR_OUTGOING, uri);
    SipCall& call = *owned;
    live_.emplace(id, std::move(owned));
    try {
        pj::CallOpParam prm(true);
        call.makeCall(uri, prm);
    } catch (...) {
        call.discard();
        retire(id);
        try {
            throw;
        } catch (const pj::Error& e) {
            if (e.status == PJ_ETOOMANY) return fail(DG_ERR_LIMIT, "maximum number of calls reached (PJSUA)");
            throw;
        }
    }
    call.bind_slot(call.getId());  // slot allocated synchronously by pjsua_call_make_call()
    out_id = id;
    call.announce_outgoing();
    want_sound();  // CORE-038: opened off the engine thread; the call does not wait for it
    log::info("call " + std::to_string(id) + " placed on account " + std::to_string(account));
    return DG_OK;
}

dg_status CallManager::answer(dg_call_id id) {
    DG_ASSERT_ENGINE_THREAD();
    SipCall* call = find(id);
    if (!call) return fail(DG_ERR_NOT_FOUND, "unknown call id " + std::to_string(id));
    return call->do_answer();
}

dg_status CallManager::hangup(dg_call_id id, int32_t sip_status) {
    DG_ASSERT_ENGINE_THREAD();
    if (sip_status != 0 && (sip_status < 300 || sip_status > 699)) {
        return fail(DG_ERR_INVALID_ARG, "sip_status must be 0 or 300..699");
    }
    SipCall* call = find(id);
    if (!call) return fail(DG_ERR_NOT_FOUND, "unknown call id " + std::to_string(id));
    // Unanswered incoming: reject with the given code (default 603 Decline).
    // Otherwise PJSUA's normal clearing: CANCEL before, BYE after the answer.
    const int code = call->unanswered_incoming() ? (sip_status ? sip_status : PJSIP_SC_DECLINE) : 0;
    terminate(*call, code);
    return DG_OK;
}

dg_status CallManager::set_hold(dg_call_id id, bool hold) {
    DG_ASSERT_ENGINE_THREAD();
    SipCall* call = find(id);
    if (!call) return fail(DG_ERR_NOT_FOUND, "unknown call id " + std::to_string(id));
    return call->do_set_hold(hold);
}

dg_status CallManager::set_mute(dg_call_id id, bool mute) {
    DG_ASSERT_ENGINE_THREAD();
    SipCall* call = find(id);
    if (!call) return fail(DG_ERR_NOT_FOUND, "unknown call id " + std::to_string(id));
    return call->do_set_mute(mute);
}

dg_status CallManager::send_dtmf(dg_call_id id, const char* digits) {
    DG_ASSERT_ENGINE_THREAD();
    if (dg_status s = validate_dtmf_digits(digits); s != DG_OK) return s;
    SipCall* call = find(id);
    if (!call) return fail(DG_ERR_NOT_FOUND, "unknown call id " + std::to_string(id));
    return call->do_send_dtmf(digits);
}

dg_status CallManager::get_stats(dg_call_id id, dg_call_stats& out) {
    DG_ASSERT_ENGINE_THREAD();
    SipCall* call = find(id);
    if (!call) return fail(DG_ERR_NOT_FOUND, "unknown call id " + std::to_string(id));
    return call->do_get_stats(out);
}

dg_status CallManager::get_audio_level(dg_call_id id, float& remote, float& local) {
    DG_ASSERT_ENGINE_THREAD();
    SipCall* call = find(id);
    if (!call) return fail(DG_ERR_NOT_FOUND, "unknown call id " + std::to_string(id));
    return call->do_get_audio_level(remote, local);
}

dg_status CallManager::start_recording(dg_call_id id, const char* output_path) {
    DG_ASSERT_ENGINE_THREAD();
    SipCall* call = find(id);
    if (!call) return fail(DG_ERR_NOT_FOUND, "unknown call id " + std::to_string(id));
    return call->do_start_recording(output_path);
}

dg_status CallManager::stop_recording(dg_call_id id) {
    DG_ASSERT_ENGINE_THREAD();
    SipCall* call = find(id);
    if (!call) return fail(DG_ERR_NOT_FOUND, "unknown call id " + std::to_string(id));
    return call->do_stop_recording();
}

dg_status CallManager::get_recording_state(dg_call_id id, dg_recording_state& out_state, uint32_t& out_duration_ms) {
    DG_ASSERT_ENGINE_THREAD();
    SipCall* call = find(id);
    if (!call) return fail(DG_ERR_NOT_FOUND, "unknown call id " + std::to_string(id));
    return call->do_get_recording_state(out_state, out_duration_ms);
}

dg_status CallManager::transfer(dg_call_id id, const char* destination) {
    DG_ASSERT_ENGINE_THREAD();
    if (dg_status s = validate_call_destination(destination); s != DG_OK) return s;
    SipCall* call = find(id);
    if (!call) return fail(DG_ERR_NOT_FOUND, "unknown call id " + std::to_string(id));
    const AccountRoute* route = engine_.accounts().route(call->account_id());
    if (!route) return fail(DG_ERR_INVALID_STATE, "the call's account is gone");
    std::string uri;
    if (dg_status s = complete_destination(destination, *route, uri); s != DG_OK) return s;
    return call->do_transfer(transfers_, uri);
}

dg_status CallManager::transfer_attended(dg_call_id id, dg_call_id consultation_id) {
    DG_ASSERT_ENGINE_THREAD();
    if (id == consultation_id) return fail(DG_ERR_INVALID_ARG, "transfer requires two distinct calls");
    SipCall* call = find(id);
    SipCall* consultation = find(consultation_id);
    if (!call || !consultation) return fail(DG_ERR_NOT_FOUND, "unknown transfer call id");
    if (call->account_id() != consultation->account_id()) {
        return fail(DG_ERR_INVALID_ARG, "transfer calls must belong to the same account");
    }
    return call->do_transfer_attended(transfers_, *consultation);
}

void CallManager::set_transfer_timing(const CallTransfers::Timing& timing) {
    DG_ASSERT_ENGINE_THREAD();
    transfers_.set_timing(timing);
}

void CallManager::on_call_ending(dg_call_id id) noexcept {
    if (SipCall* call = find(id); call && call->is_recording()) {
        call->finalize_recording(DG_RECORDING_STOPPED, std::nullopt, true);
    }
    try {
        transfers_.on_call_ended(id);
    } catch (...) {
        const std::string message = exception_text();
        log::safe::error({"call ", id, ": reporting the pending transfer failed: ", message});
    }
}

void CallManager::poll_transfers() noexcept {
    if (in_incoming_ > 0) {
        // Contract of CallTransfers::tick(): never inside a PJSIP callback (S10).
        ++transfer_ticks_in_callback_;
        return;
    }
    if (transfers_.empty()) return;
    std::vector<dg_call_id> hangups;
    try {
        hangups = transfers_.tick(CallTransfers::Clock::now());
    } catch (...) {
        const std::string message = exception_text();
        log::safe::error({"transfer housekeeping failed: ", message});
    }
    for (dg_call_id id : hangups) {
        SipCall* call = find(id);
        if (!call || call->ended()) continue;
        log::safe::info({"call ", id, ": transferred, the peer did not hang up: ending our leg"});
        terminate(*call, 0);
    }
}

void CallManager::on_incoming(dg_account_id account, int pjsua_call_id, const std::optional<std::string>& push_token) {
    DG_ASSERT_ENGINE_THREAD();
    // Runs inside PJSUA's on_incoming_call (PJSUA and dialog locks held): only
    // the graveyard is collected here, so slots of ended calls are free again.
    // Transfer housekeeping, the slot sweep and the sound device stay with the
    // after-poll reap() (REVIEW-002 S10).
    struct Depth {
        int& d;
        explicit Depth(int& v) : d(v) { ++d; }
        ~Depth() { --d; }
    } depth(in_incoming_);
    collect_graveyard();
    pj::Account* acc = engine_.accounts().find(account);
    if (!acc || live_.size() >= kMaxCalls) {
        log::info("incoming call rejected (486): " + std::string(acc ? "call limit reached" : "unknown account"));
        if (acc) {
            engine_.accounts().reject_incoming(*acc, pjsua_call_id);
        } else {
            // Defer past PJSUA2's on_incoming_call cleanup of incoming_data.
            engine_.post_task([pjsua_call_id] {
                if (pjsua_call_is_active(pjsua_call_id) &&
                    pjsua_call_hangup(pjsua_call_id, PJSIP_SC_BUSY_HERE, nullptr, nullptr) != PJ_SUCCESS) {
                    log::warn("rejecting incoming call slot " + std::to_string(pjsua_call_id) + " failed");
                }
            });
        }
        return;
    }
    pjsua_call_info info;
    std::string remote_uri;
    if (pjsua_call_get_info(pjsua_call_id, &info) == PJ_SUCCESS) {
        remote_uri = sanitize_remote(std::string_view(info.remote_info.ptr, static_cast<std::size_t>(info.remote_info.slen)));
    }
    const dg_call_id id = next_id_++;
    auto owned = std::make_unique<SipCall>(engine_, *this, *acc, pjsua_call_id, id, account, DG_DIR_INCOMING,
                                           std::move(remote_uri));
    SipCall& call = *owned;
    live_.emplace(id, std::move(owned));
    call.set_push_token(push_token);  // PUSH-002: carried by every CALL_STATE event of the call
    call.announce_incoming();
    log::info("incoming call " + std::to_string(id) + " on account " + std::to_string(account) +
              (push_token ? " (push call token ..." + push_token->substr(push_token->size() - 6) + ")" : ""));
    try {
        pj::CallOpParam prm;
        prm.statusCode = PJSIP_SC_RINGING;
        call.answer(prm);
    } catch (...) {
        std::string message;
        map_exception(std::current_exception(), message);
        log::warn("call " + std::to_string(id) + ": sending 180 Ringing failed: " + message);
        // Defer hangup past PJSUA2's on_incoming_call incoming_data cleanup.
        engine_.post_task([this, id] {
            if (SipCall* c = find(id); c && !c->ended()) terminate(*c, PJSIP_SC_INTERNAL_SERVER_ERROR);
        });
    }
}

bool CallManager::has_calls(dg_account_id account) const {
    DG_ASSERT_ENGINE_THREAD();
    for (const auto& [id, call] : live_) {
        if (call->account_id() == account) return true;
    }
    return false;
}

void CallManager::on_account_removed(dg_account_id account) noexcept {
    std::vector<SipCall*> calls;
    for (auto& [id, call] : live_) {
        if (call->account_id() == account) calls.push_back(call.get());
    }
    for (SipCall* call : calls) terminate(*call, call->unanswered_incoming() ? PJSIP_SC_DECLINE : 0);
    reap();  // not inside a PJSUA2 callback: delete them before their pj::Account goes
}

void CallManager::on_dtmf(dg_call_id id, char digit) {
    DG_ASSERT_ENGINE_THREAD();
    SipCall* call = find(id);
    if (!call) return;  // ENDED already queued: nothing may follow it
    if (!call->admit_dtmf()) return;  // flood (R14): bounded event rate per call
    Event ev;
    ev.type = DG_EVENT_DTMF;
    ev.call_id = id;
    ev.dtmf_digit = digit;
    engine_.post_event(std::move(ev));
}

// ---- Audio focus (CORE-032): the only place that moves it ----------------------

void CallManager::focus_on(SipCall& call) noexcept {
    focus_ = call.id();
    // Pointers first: a hold request may end a call synchronously (retire()
    // edits live_); retired objects stay valid until reap().
    std::vector<SipCall*> others;
    for (auto& [id, other] : live_) {
        if (other.get() != &call) others.push_back(other.get());
    }
    for (SipCall* other : others) {
        other->sync_device();  // off the device before the new call takes it
        if (other->ended()) continue;
        if (other->state() == DG_CALL_ACTIVE) {
            other->auto_hold();
        } else if (other->state() == DG_CALL_CONNECTING && other->direction() == DG_DIR_INCOMING) {
            other->set_hold_when_confirmed();  // no re-INVITE before the ACK
        }
    }
    call.sync_device();
}

void CallManager::on_confirmed(SipCall& call) noexcept {
    if (call.direction() == DG_DIR_OUTGOING) {
        call.mark_focus_claimed();  // later media updates never claim it again
        if (!has_focus(call.id())) focus_on(call);
    } else if (call.hold_when_confirmed() && !has_focus(call.id())) {
        call.auto_hold();
    }
}

dg_call_id CallManager::focused() const {
    DG_ASSERT_ENGINE_THREAD();
    return focus_;
}

bool CallManager::device_link(dg_call_id id, DeviceLink& out) const {
    DG_ASSERT_ENGINE_THREAD();
    const SipCall* call = find(id);
    return call && call->device_link(out);
}

void CallManager::retire(dg_call_id id) {
    auto it = live_.find(id);
    if (it == live_.end()) return;
    if (focus_ == id) focus_ = DG_INVALID_ID;  // no other call is resumed automatically
    it->second->unbind_dtmf();
    graveyard_.push_back(std::move(it->second));
    live_.erase(it);
}

void CallManager::terminate(SipCall& call, int sip_status) noexcept {
    const dg_call_id id = call.id();
    try {
        pj::CallOpParam prm;
        prm.statusCode = static_cast<pjsip_status_code>(sip_status);
        call.hangup(prm);  // PJSUA reports DISCONNECTED synchronously -> ENDED
    } catch (...) {
        const std::string message = exception_text();
        log::safe::warn({"call ", id, ": hangup failed, ending it locally: ", message});
    }
    if (call.ended()) return;
    try {
        call.force_end("ended locally");
    } catch (...) {
        const std::string message = exception_text();
        log::safe::error({"call ", id, ": could not queue ENDED: ", message});
        try {
            retire(id);  // graveyard growth can fail only when out of memory
        } catch (...) {
        }
    }
}

void CallManager::sweep_slots() noexcept {
    if (live_.empty() && graveyard_.empty()) return;
    // (a) Slots carrying one of our calls that are not its own slot: a call
    // PJSUA created on our behalf (REFER / Replaces path PJSUA does not let us
    // veto, e.g. while the target call is already hanging up). Detach first so
    // no PJSUA2 callback reaches our object through that slot, then hang up.
    const unsigned max_slots = pjsua_call_get_max_count();
    for (unsigned i = 0; i < max_slots; ++i) {
        const int slot = static_cast<int>(i);
        SipCall* owner = owner_of(pjsua_call_get_user_data(slot));
        if (!owner || owner->own_slot() == PJSUA_INVALID_ID || owner->own_slot() == slot) continue;
        log::safe::warn({"PJSUA call slot ", slot, " carries call ", owner->id(), " (own slot ", owner->own_slot(),
                         "): detaching and hanging it up"});
        pjsua_call_set_user_data(slot, nullptr);
        if (pjsua_call_hangup(slot, PJSIP_SC_DECLINE, nullptr, nullptr) != PJ_SUCCESS) {
            log::safe::warn({"hanging up foreign call slot ", slot, " failed"});
        }
        try {
            owner->restore_slot();
        } catch (...) {
            log::safe::warn({"call ", owner->id(), ": could not restore its call slot"});
        }
    }

    // (b) Live calls whose own slot no longer carries them: PJSUA ended and
    // reset the slot without onCallState (async media-init failure, R19).
    // At most kMaxCalls entries: a fixed array, no allocation.
    SipCall* orphans[kMaxCalls + 1] = {};
    std::size_t orphan_count = 0;
    for (auto& [id, call] : live_) {
        const int slot = call->own_slot();
        if (slot == PJSUA_INVALID_ID || call->ended()) continue;
        if (pjsua_call_get_user_data(slot) != static_cast<pj::Call*>(call.get()) && orphan_count < std::size(orphans)) {
            orphans[orphan_count++] = call.get();
        }
    }
    for (std::size_t i = 0; i < orphan_count; ++i) {
        SipCall* call = orphans[i];
        const dg_call_id id = call->id();
        log::safe::warn({"call ", id, ": the SIP stack released its slot without a final state, ending it"});
        try {
            call->force_end("call ended by the SIP stack");
        } catch (...) {
            log::safe::error({"call ", id, ": could not queue ENDED"});
            try {
                retire(id);
            } catch (...) {
            }
        }
    }

    // Received DTMF digits dropped on the media thread (queue cap, R14).
    for (auto& [id, call] : live_) {
        if (DtmfSlot* s = dtmf_slot(call->own_slot())) {
            const uint32_t n = s->dropped.exchange(0, std::memory_order_relaxed);
            if (n > 0) {
                try {
                    call->note_dtmf_dropped(n);
                } catch (...) {
                }
            }
        }
    }
}

void CallManager::want_sound() noexcept {
    try {
        if (AudioDevices* audio = engine_.audio_devices()) audio->want_sound();
    } catch (...) {
        const std::string message = exception_text();
        log::safe::warn({"audio: could not request the sound device: ", message});
    }
}

void CallManager::reap() noexcept {
    sweep_slots();
    poll_transfers();
    if (AudioDevices* audio = engine_.audio_devices()) audio->tick(!live_.empty());
    collect_graveyard();
}

void CallManager::collect_graveyard() noexcept {
    for (auto it = graveyard_.begin(); it != graveyard_.end();) {
        SipCall& call = **it;
        const int slot = call.own_slot() != PJSUA_INVALID_ID ? call.own_slot() : call.getId();
        const bool idle = slot == PJSUA_INVALID_ID ||
                          (pjsua_call_get_user_data(slot) == nullptr && !pjsua_call_is_active(slot));
        if (!idle) {
            ++it;
            continue;
        }
        try {
            call.restore_slot_for_delete();
        } catch (...) {
            log::safe::warn({"call ", call.id(), ": could not restore its call slot before deletion"});
        }
        it = graveyard_.erase(it);  // ~pj::Call: own slot is idle, nothing else is touched
    }
}

void CallManager::hangup_all() noexcept {
    std::vector<SipCall*> calls;
    for (auto& [id, call] : live_) calls.push_back(call.get());
    for (SipCall* call : calls) terminate(*call, call->unanswered_incoming() ? PJSIP_SC_DECLINE : 0);
}

void CallManager::end_unanswered_incoming_for_network_change() noexcept {
    DG_ASSERT_ENGINE_THREAD();
    // PJSIP deliberately keeps an unanswered UAS INVITE alive after a transport error. Once we explicitly close
    // its TCP/TLS connection, that dialog can miss the caller's CANCEL indefinitely. Send a temporary failure on
    // the old connection and retire its core id exactly once before starting registration/confirmed-call recovery.
    SipCall* ringing[kMaxCalls] = {};
    std::size_t count = 0;
    for (auto& [id, call] : live_) {
        if (call->unanswered_incoming() && count < std::size(ringing)) ringing[count++] = call.get();
    }
    for (std::size_t index = 0; index < count; ++index) {
        try {
            ringing[index]->set_end_reason(PJSIP_SC_SERVICE_UNAVAILABLE, "incoming call interrupted by network change");
        } catch (...) {
            // Failure to allocate a diagnostic must not prevent terminal state cleanup.
        }
        terminate(*ringing[index], PJSIP_SC_SERVICE_UNAVAILABLE);
    }
}

void CallManager::destroy_all() noexcept {
    hangup_all();
    for (auto& [id, call] : live_) {
        if (call->is_recording()) call->finalize_recording(DG_RECORDING_STOPPED, std::nullopt, true);
    }
    while (!live_.empty()) retire(live_.begin()->first);  // only if ENDED could not be queued
    for (auto& call : graveyard_) {
        if (call->is_recording()) call->finalize_recording(DG_RECORDING_STOPPED, std::nullopt, false);
    }
    transfers_.terminate_all();  // before libDestroy: no REFER subscription outlives the engine
    graveyard_.clear();  // shutdown: every call was hung up; slots are left to libDestroy
}

} // namespace dringg
