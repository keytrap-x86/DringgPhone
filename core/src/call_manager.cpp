#include "call_manager.hpp"

#include "account_manager.hpp"
#include "engine.hpp"
#include "error.hpp"
#include "log.hpp"

#include <pjmedia/transport_srtp.h>
#include <pjsua2.hpp>

#include <algorithm>
#include <cctype>
#include <chrono>
#include <optional>
#include <string_view>
#include <utility>

namespace dringg {

namespace {

bool is_control(unsigned char c) { return c < 0x20 || c == 0x7f; }

bool starts_with_icase(std::string_view s, std::string_view prefix) {
    if (s.size() < prefix.size()) return false;
    for (std::size_t i = 0; i < prefix.size(); ++i) {
        if (std::tolower(static_cast<unsigned char>(s[i])) != prefix[i]) return false;
    }
    return true;
}

bool has_sip_scheme(std::string_view s) { return starts_with_icase(s, "sip:") || starts_with_icase(s, "sips:"); }

// RFC 3261 user part characters accepted for a bare destination.
bool is_bare_user_char(unsigned char c) {
    if (c < 0x80 && std::isalnum(c) != 0) return true;
    return std::string_view("-_.!~*'()+&=$,;?/").find(static_cast<char>(c)) != std::string_view::npos;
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
        return DG_OK;  // full syntax check by PJSIP's parser in make()
    }
    if (!std::all_of(d.begin(), d.end(), [](unsigned char c) { return is_bare_user_char(c); })) {
        return fail(DG_ERR_INVALID_ARG, "destination must be a sip:/sips: URI or a bare user part / number");
    }
    return DG_OK;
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

// ---- SipCall ------------------------------------------------------------------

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
          remote_uri_(std::move(remote_uri)) {}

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

    dg_status do_answer() {
        if (!unanswered_incoming()) return fail(DG_ERR_INVALID_STATE, "call is not an unanswered incoming call");
        pj::CallOpParam prm(true);
        prm.statusCode = PJSIP_SC_OK;
        answer(prm);
        return DG_OK;
    }

    dg_status do_set_hold(bool hold) {
        if (last_state_ != DG_CALL_ACTIVE) return fail(DG_ERR_INVALID_STATE, "call is not active");
        if (hold == local_hold_) return DG_OK;
        pj::CallOpParam prm(true);
        if (hold) {
            setHold(prm);
        } else {
            prm.opt.flag = PJSUA_CALL_UNHOLD;
            reinvite(prm);
        }
        local_hold_ = hold;
        return DG_OK;
    }

    // Only the capture -> call direction is affected; the flag is re-applied
    // on every media update (hold/resume, re-INVITE).
    dg_status do_set_mute(bool mute) {
        muted_ = mute;
        if (audio_idx_ >= 0 && media_flows(media_state_)) apply_mute(getAudioMedia(audio_idx_));
        return DG_OK;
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
            if (state) emit_state(*state, last_code_, ci.lastReason);
        });
    }

    void onCallMediaState(pj::OnCallMediaStateParam&) override {
        guard_callback("onCallMediaState", [&] { update_media(); });
    }

    // May run on a PJSIP media thread (RFC 4733 receive path, dispatched
    // inline because mainThreadOnly = false): only post to the engine thread.
    // id_ and engine_ are immutable after construction.
    void onDtmfDigit(pj::OnDtmfDigitParam& prm) override {
        if (prm.digit.empty()) return;
        const char digit = prm.digit[0];
        Engine* engine = &engine_;
        const dg_call_id id = id_;
        try {
            engine->post_task([engine, id, digit] {
                if (CallManager* calls = engine->calls()) calls->on_dtmf(id, digit);
            });
        } catch (...) {
            log::error("call " + std::to_string(id) + ": could not queue DTMF digit");
        }
    }

private:
    template <class Fn>
    void guard_callback(const char* what, Fn&& fn) noexcept {
        try {
            fn();
        } catch (...) {
            std::string message;
            map_exception(std::current_exception(), message);
            log::error(std::string(what) + " failed for call " + std::to_string(id_) + ": " + message);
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
        if (reason && !reason->empty()) ev.reason = reason;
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
        post(state_event(state, code, reason));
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
        if (media_flows(state)) {
            // Conference bridge: call <-> sound device port (slot 0, also with
            // the null audio device). The call's port is re-created on media
            // updates, so connections (and mute) are re-applied each time.
            pj::AudioMedia call_media = getAudioMedia(idx);
            call_media.startTransmit(engine_.endpoint().audDevManager().getPlaybackDevMedia());
            apply_mute(call_media);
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

    void apply_mute(const pj::AudioMedia& call_media) {
        pj::AudioMedia& capture = engine_.endpoint().audDevManager().getCaptureDevMedia();
        const pj::ConfPortInfo info = capture.getPortInfo();
        const bool connected = std::find(info.listeners.begin(), info.listeners.end(), call_media.getPortId()) !=
                               info.listeners.end();
        if (muted_ && connected) {
            capture.stopTransmit(call_media);
        } else if (!muted_ && !connected) {
            capture.startTransmit(call_media);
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

    dg_call_state last_state_ = DG_CALL_IDLE;
    int32_t last_code_ = 0;
    bool announced_ = false;
    bool ended_ = false;
    std::vector<Event> pending_;  // events produced before the id was handed out
    std::optional<std::chrono::steady_clock::time_point> active_since_;

    int audio_idx_ = -1;
    dg_media_state media_state_ = DG_MEDIA_NONE;
    bool media_reported_ = false;
    MediaReport last_media_;
    bool muted_ = false;
    bool local_hold_ = false;
};

// ---- CallManager ----------------------------------------------------------------

CallManager::CallManager(Engine& engine) : engine_(engine) {
    DG_ASSERT_ENGINE_THREAD();
    engine_.accounts().set_incoming_call_handler(
        [this](dg_account_id account, int pjsua_call_id) { on_incoming(account, pjsua_call_id); });
    engine_.accounts().set_removal_handler([this](dg_account_id account) { on_account_removed(account); });
}

CallManager::~CallManager() {
    destroy_all();
    engine_.accounts().set_incoming_call_handler(nullptr);
    engine_.accounts().set_removal_handler(nullptr);
}

SipCall* CallManager::find(dg_call_id id) {
    auto it = live_.find(id);
    return it == live_.end() ? nullptr : it->second.get();
}

dg_status CallManager::make(dg_account_id account, const char* destination, dg_call_id& out_id) {
    DG_ASSERT_ENGINE_THREAD();
    out_id = DG_INVALID_ID;
    reap();
    if (dg_status s = validate_call_destination(destination); s != DG_OK) return s;
    pj::Account* acc = engine_.accounts().find(account);
    const AccountRoute* route = engine_.accounts().route(account);
    if (!acc || !route) return fail(DG_ERR_NOT_FOUND, "unknown account id " + std::to_string(account));

    std::string uri = destination;
    if (!has_sip_scheme(uri)) uri = "sip:" + uri + "@" + route->domain + transport_param(route->transport);
    if (pjsua_verify_sip_url(uri.c_str()) != PJ_SUCCESS) {
        return fail(DG_ERR_INVALID_ARG, "destination is not a valid SIP URI");
    }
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
    out_id = id;
    call.announce_outgoing();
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

void CallManager::on_incoming(dg_account_id account, int pjsua_call_id) {
    DG_ASSERT_ENGINE_THREAD();
    reap();
    pj::Account* acc = engine_.accounts().find(account);
    if (!acc || live_.size() >= kMaxCalls) {
        log::info("incoming call rejected (486): " + std::string(acc ? "call limit reached" : "unknown account"));
        if (pjsua_call_hangup(pjsua_call_id, PJSIP_SC_BUSY_HERE, nullptr, nullptr) != PJ_SUCCESS) {
            log::warn("rejecting incoming call slot " + std::to_string(pjsua_call_id) + " failed");
        }
        return;
    }
    pjsua_call_info info;
    std::string remote_uri;
    if (pjsua_call_get_info(pjsua_call_id, &info) == PJ_SUCCESS) {
        remote_uri.assign(info.remote_info.ptr, static_cast<std::size_t>(info.remote_info.slen));
    }
    const dg_call_id id = next_id_++;
    auto owned = std::make_unique<SipCall>(engine_, *this, *acc, pjsua_call_id, id, account, DG_DIR_INCOMING,
                                           std::move(remote_uri));
    SipCall& call = *owned;
    live_.emplace(id, std::move(owned));
    call.announce_incoming();
    log::info("incoming call " + std::to_string(id) + " on account " + std::to_string(account));
    try {
        pj::CallOpParam prm;
        prm.statusCode = PJSIP_SC_RINGING;
        call.answer(prm);
    } catch (...) {
        std::string message;
        map_exception(std::current_exception(), message);
        log::warn("call " + std::to_string(id) + ": sending 180 Ringing failed: " + message);
        terminate(call, PJSIP_SC_INTERNAL_SERVER_ERROR);
    }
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
    if (!find(id)) return;  // ENDED already queued: nothing may follow it
    Event ev;
    ev.type = DG_EVENT_DTMF;
    ev.call_id = id;
    ev.dtmf_digit = digit;
    engine_.post_event(std::move(ev));
}

void CallManager::retire(dg_call_id id) {
    auto it = live_.find(id);
    if (it == live_.end()) return;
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
        std::string message;
        map_exception(std::current_exception(), message);
        log::warn("call " + std::to_string(id) + ": hangup failed, ending it locally: " + message);
    }
    if (call.ended()) return;
    try {
        call.force_end("ended locally");
    } catch (...) {
        std::string message;
        map_exception(std::current_exception(), message);
        log::error("call " + std::to_string(id) + ": could not queue ENDED: " + message);
        retire(id);
    }
}

void CallManager::reap() noexcept {
    for (auto it = graveyard_.begin(); it != graveyard_.end();) {
        const int slot = (*it)->getId();
        const bool idle = slot == PJSUA_INVALID_ID ||
                          (pjsua_call_get_user_data(slot) == nullptr && !pjsua_call_is_active(slot));
        if (idle) {
            it = graveyard_.erase(it);  // ~pj::Call: slot is idle, nothing else is touched
        } else {
            ++it;
        }
    }
}

void CallManager::hangup_all() noexcept {
    std::vector<SipCall*> calls;
    for (auto& [id, call] : live_) calls.push_back(call.get());
    for (SipCall* call : calls) terminate(*call, call->unanswered_incoming() ? PJSIP_SC_DECLINE : 0);
}

void CallManager::destroy_all() noexcept {
    hangup_all();
    while (!live_.empty()) retire(live_.begin()->first);  // only if ENDED could not be queued
    graveyard_.clear();  // shutdown: every call was hung up; slots are left to libDestroy
}

} // namespace dringg
