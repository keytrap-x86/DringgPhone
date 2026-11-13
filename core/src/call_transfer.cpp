#include "call_transfer.hpp"

#include "engine.hpp"
#include "error.hpp"
#include "log.hpp"

#include <pjsip-simple/evsub.h>
#include <pjsip-ua/sip_xfer.h>
#include <pjsua-lib/pjsua.h>
// pjsua_get_var(): the INVITE dialog of a PJSUA call slot.
#include <pjsua-lib/pjsua_internal.h>

#include <cctype>
#include <utility>

namespace dringg {

namespace {

bool is_ctl(unsigned char c) { return c < 0x20 || c == 0x7f; }

bool iequals(std::string_view a, std::string_view b) {
    if (a.size() != b.size()) return false;
    for (std::size_t i = 0; i < a.size(); ++i) {
        if (std::tolower(static_cast<unsigned char>(a[i])) != std::tolower(static_cast<unsigned char>(b[i]))) {
            return false;
        }
    }
    return true;
}

// Peer-supplied text for an event: printable ASCII only, bounded.
std::string sanitize_reason(std::string_view s) {
    std::string out;
    for (unsigned char c : s) {
        if (out.size() >= kMaxSipfragReason) break;
        out += (c >= 0x20 && c < 0x7f) ? static_cast<char>(c) : '?';
    }
    return out;
}

std::string_view view(const pj_str_t& s) {
    if (!s.ptr || s.slen <= 0) return {};
    return {s.ptr, static_cast<std::size_t>(s.slen)};
}

std::string pj_error(pj_status_t st) {
    char buf[PJ_ERR_MSG_SIZE];
    const pj_str_t s = pj_strerror(st, buf, sizeof(buf));
    return std::string(view(s));
}

// ---- PJSIP evsub callbacks (engine thread: the only thread polling PJSIP) ------

CallTransfers* g_transfers = nullptr;

template <class Fn>
void guarded(const char* what, Fn&& fn) noexcept {
    try {
        fn();
    } catch (...) {
        std::string message;
        map_exception(std::current_exception(), message);
        log::error(std::string("transfer: ") + what + " failed: " + message);
    }
}

void cb_evsub_state(pjsip_evsub* sub, pjsip_event*) {
    if (!g_transfers) return;
    guarded("subscription state", [&] {
        const pjsip_evsub_state st = pjsip_evsub_get_state(sub);
        std::string reason;
        if (st == PJSIP_EVSUB_STATE_TERMINATED) {
            if (const pj_str_t* r = pjsip_evsub_get_termination_reason(sub)) reason = sanitize_reason(view(*r));
        }
        g_transfers->on_evsub_state(sub, static_cast<int>(st), reason);
    });
}

// Final response to OUR REFER (the only UAC transaction of the subscription).
void cb_tsx_state(pjsip_evsub* sub, pjsip_transaction* tsx, pjsip_event*) {
    if (!g_transfers || !tsx) return;
    if (tsx->role != PJSIP_ROLE_UAC || pjsip_method_cmp(&tsx->method, pjsip_get_refer_method()) != 0) return;
    if (tsx->status_code < 200) return;
    if (tsx->state != PJSIP_TSX_STATE_COMPLETED && tsx->state != PJSIP_TSX_STATE_TERMINATED) return;
    guarded("REFER response", [&] {
        g_transfers->on_refer_final(sub, tsx->status_code, sanitize_reason(view(tsx->status_text)));
    });
}

// Every NOTIFY of the subscription. The response stays 200 (see the header):
// a body that is not a well-formed message/sipfrag is ignored.
void cb_rx_notify(pjsip_evsub* sub, pjsip_rx_data* rdata, int*, pj_str_t**, pjsip_hdr*, pjsip_msg_body**) {
    if (!g_transfers || !rdata || !rdata->msg_info.msg) return;
    guarded("NOTIFY", [&] {
        const pjsip_msg_body* body = rdata->msg_info.msg->body;
        if (!body || !body->data || body->len == 0) {
            log::warn("transfer: NOTIFY without a body ignored");
            return;
        }
        if (!is_sipfrag_content_type(view(body->content_type.type), view(body->content_type.subtype))) {
            log::warn("transfer: NOTIFY with a body other than message/sipfrag ignored");
            return;
        }
        const std::optional<SipfragStatus> status =
            parse_sipfrag_status(std::string_view(static_cast<const char*>(body->data), body->len));
        if (!status) {
            log::warn("transfer: NOTIFY with a malformed message/sipfrag body ignored");
            return;
        }
        g_transfers->on_notify(sub, status->code, status->reason);
    });
}

// Expiry of the subscription announced by a NOTIFY: PJSIP's default would send
// a refreshing REFER. Never refreshed; the transfer timeout (tick()) bounds it.
void cb_client_refresh(pjsip_evsub*) { log::debug("transfer: subscription refresh skipped"); }

} // namespace

std::optional<SipfragStatus> parse_sipfrag_status(std::string_view body) {
    if (body.empty() || body.size() > kMaxSipfragBytes) return std::nullopt;
    std::string_view line = body.substr(0, body.find_first_of("\r\n"));
    for (unsigned char c : line) {
        if (is_ctl(c)) return std::nullopt;  // NUL, TAB, ... in the status line
    }
    constexpr std::string_view kVersion = "SIP/2.0 ";
    if (line.size() < kVersion.size() + 3 || !iequals(line.substr(0, kVersion.size()), kVersion)) return std::nullopt;
    line.remove_prefix(kVersion.size());
    int code = 0;
    for (std::size_t i = 0; i < 3; ++i) {
        const char c = line[i];
        if (c < '0' || c > '9') return std::nullopt;
        code = code * 10 + (c - '0');
    }
    if (code < 100 || code > 699) return std::nullopt;
    line.remove_prefix(3);
    SipfragStatus out;
    out.code = code;
    if (!line.empty()) {
        if (line.front() != ' ') return std::nullopt;  // "SIP/2.0 2000", "SIP/2.0 200x"
        out.reason = sanitize_reason(line.substr(1));
    }
    return out;
}

bool is_sipfrag_content_type(std::string_view type, std::string_view subtype) {
    return iequals(type, "message") && iequals(subtype, "sipfrag");
}

// ---- CallTransfers ----------------------------------------------------------------

CallTransfers::CallTransfers(Engine& engine) : engine_(engine) {
    DG_ASSERT_ENGINE_THREAD();
    g_transfers = this;
}

CallTransfers::~CallTransfers() {
    terminate_all();
    if (g_transfers == this) g_transfers = nullptr;
}

CallTransfers::Record* CallTransfers::find_sub(pjsip_evsub* sub) {
    if (!sub) return nullptr;
    for (auto& [id, r] : records_) {
        if (r.sub == sub) return &r;
    }
    return nullptr;
}

void CallTransfers::drop_subscription(Record& r) noexcept {
    pjsip_evsub* sub = std::exchange(r.sub, nullptr);
    if (!sub) return;
    // No callback reaches us any more (notify = false); PJSIP destroys the
    // subscription now or when its last transaction ends. A later NOTIFY for
    // it is answered 481 by PJSIP.
    if (pjsip_evsub_terminate(sub, PJ_FALSE) != PJ_SUCCESS) {
        log::warn("transfer: terminating the subscription of call " + std::to_string(r.call) + " failed");
    }
}

void CallTransfers::report(Record& r, dg_transfer_state state, int32_t sip_status, const std::string& reason) {
    if (r.call_ended) return;
    const bool repeat_progress = state == DG_TRANSFER_PROGRESS && r.state == DG_TRANSFER_PROGRESS;
    if (is_final(r.state) || (state <= r.state && !repeat_progress)) return;
    r.state = state;
    if (state == DG_TRANSFER_SUCCEEDED) r.hangup_at = Clock::now() + timing_.hangup_grace;
    Event ev;
    ev.type = DG_EVENT_CALL_TRANSFER;
    ev.account_id = r.account;
    ev.call_id = r.call;
    ev.sip_status = sip_status;
    ev.transfer_state = state;
    if (!reason.empty()) ev.reason = reason;
    log::info("call " + std::to_string(r.call) + ": transfer state " + std::to_string(static_cast<int>(state)) +
              " (" + std::to_string(sip_status) + (reason.empty() ? "" : " " + reason) + ")");
    if (r.announced) {
        engine_.post_event(std::move(ev));
    } else {
        r.pending.push_back(std::move(ev));
    }
}

dg_status CallTransfers::start(dg_call_id call, dg_account_id account, int slot, const std::string& target_uri) {
    DG_ASSERT_ENGINE_THREAD();
    if (auto it = records_.find(call); it != records_.end()) {
        if (it->second.state == DG_TRANSFER_SUCCEEDED) {
            return fail(DG_ERR_INVALID_STATE, "the call was transferred already");
        }
        if (!is_final(it->second.state)) return fail(DG_ERR_INVALID_STATE, "a transfer of this call is in progress");
        drop_subscription(it->second);  // FAILED before: a new attempt replaces it
        records_.erase(it);
    }
    if (slot < 0 || static_cast<unsigned>(slot) >= pjsua_call_get_max_count()) {
        return fail(DG_ERR_INVALID_STATE, "call has no SIP dialog");
    }
    pjsip_inv_session* inv = pjsua_get_var()->calls[slot].inv;
    if (!inv || !inv->dlg || inv->state != PJSIP_INV_STATE_CONFIRMED) {
        return fail(DG_ERR_INVALID_STATE, "call dialog is not confirmed");
    }
    pjsip_dialog* dlg = inv->dlg;

    pjsip_evsub_user cb{};
    cb.on_evsub_state = &cb_evsub_state;
    cb.on_tsx_state = &cb_tsx_state;
    cb.on_rx_notify = &cb_rx_notify;
    cb.on_client_refresh = &cb_client_refresh;

    pjsip_dlg_inc_lock(dlg);
    pjsip_evsub* sub = nullptr;
    pj_status_t st = pjsip_xfer_create_uac(dlg, &cb, &sub);
    if (st != PJ_SUCCESS) {
        pjsip_dlg_dec_lock(dlg);
        return fail(DG_ERR_SIP, "cannot create the REFER subscription: " + pj_error(st));
    }
    Record& r = records_[call];
    r = Record{};
    r.call = call;
    r.account = account;
    r.sub = sub;
    r.state = DG_TRANSFER_REQUESTED;  // reported below, once the REFER is out
    r.deadline = Clock::now() + timing_.timeout;

    // Angle brackets: URI parameters stay URI parameters (not Refer-To header
    // parameters). The URI holds no '<', '>', '"', '?' or whitespace (validated).
    std::string refer_to = "<" + target_uri + ">";
    const pj_str_t dest = {refer_to.data(), static_cast<pj_ssize_t>(refer_to.size())};
    pjsip_tx_data* tdata = nullptr;
    st = pjsip_xfer_initiate(sub, &dest, &tdata);
    if (st == PJ_SUCCESS) {
        // RFC 3892 Referred-By, as PJSUA sends it: our identity in this dialog.
        static const pj_str_t kReferredBy = {const_cast<char*>("Referred-By"), 11};
        auto* hdr = pjsip_generic_string_hdr_create(tdata->pool, &kReferredBy, &dlg->local.info_str);
        if (hdr) pjsip_msg_add_hdr(tdata->msg, reinterpret_cast<pjsip_hdr*>(hdr));
        st = pjsip_xfer_send_request(sub, tdata);  // consumes tdata
    }
    pjsip_dlg_dec_lock(dlg);

    auto it = records_.find(call);
    if (st != PJ_SUCCESS) {
        if (it != records_.end()) {
            drop_subscription(it->second);
            records_.erase(it);
        }
        return fail(DG_ERR_SIP, "sending REFER failed: " + pj_error(st));
    }
    if (it == records_.end()) return fail(DG_ERR_INTERNAL, "transfer record vanished");
    Record& rec = it->second;
    rec.announced = true;
    Event requested;
    requested.type = DG_EVENT_CALL_TRANSFER;
    requested.account_id = account;
    requested.call_id = call;
    requested.transfer_state = DG_TRANSFER_REQUESTED;
    engine_.post_event(std::move(requested));
    for (Event& ev : std::exchange(rec.pending, {})) engine_.post_event(std::move(ev));
    log::info("call " + std::to_string(call) + ": transfer requested (REFER sent)");
    return DG_OK;
}

void CallTransfers::on_evsub_state(pjsip_evsub* sub, int evsub_state, const std::string& reason) {
    Record* r = find_sub(sub);
    if (!r || evsub_state != PJSIP_EVSUB_STATE_TERMINATED) return;
    r->sub = nullptr;  // PJSIP destroys it after this callback
    if (!is_final(r->state)) {
        report(*r, DG_TRANSFER_FAILED, 0,
               "transfer subscription ended without a final status" + (reason.empty() ? "" : " (" + reason + ")"));
    }
}

void CallTransfers::on_refer_final(pjsip_evsub* sub, int code, const std::string& reason) {
    Record* r = find_sub(sub);
    if (!r) return;
    if (code >= 200 && code < 300) {
        if (r->state == DG_TRANSFER_REQUESTED) report(*r, DG_TRANSFER_ACCEPTED, code, reason);
    } else if (code >= 300) {
        report(*r, DG_TRANSFER_FAILED, code, reason.empty() ? "REFER rejected" : reason);
    }
}

void CallTransfers::on_notify(pjsip_evsub* sub, int code, const std::string& reason) {
    Record* r = find_sub(sub);
    if (!r) return;
    if (code < 200) {
        report(*r, DG_TRANSFER_PROGRESS, code, reason);
    } else if (code < 300) {
        report(*r, DG_TRANSFER_SUCCEEDED, code, reason);
    } else {
        report(*r, DG_TRANSFER_FAILED, code, reason);
    }
}

void CallTransfers::on_call_ended(dg_call_id call) {
    auto it = records_.find(call);
    if (it == records_.end() || it->second.call_ended) return;
    Record& r = it->second;
    if (!is_final(r.state)) report(r, DG_TRANSFER_FAILED, 0, "call ended before the transfer completed");
    r.call_ended = true;
    r.hangup_at.reset();
}

std::vector<dg_call_id> CallTransfers::tick(Clock::time_point now) {
    std::vector<dg_call_id> hangups;
    for (auto it = records_.begin(); it != records_.end();) {
        Record& r = it->second;
        if (!r.call_ended && !is_final(r.state) && now >= r.deadline) {
            const long long ms = timing_.timeout.count();
            const std::string limit = ms % 1000 == 0 ? std::to_string(ms / 1000) + " s" : std::to_string(ms) + " ms";
            report(r, DG_TRANSFER_FAILED, 0, "no final transfer status within " + limit);
        }
        if (r.sub && (r.call_ended || is_final(r.state))) drop_subscription(r);
        if (r.state == DG_TRANSFER_SUCCEEDED && !r.call_ended && r.hangup_at && now >= *r.hangup_at) {
            r.hangup_at.reset();
            hangups.push_back(r.call);
        }
        if (!r.sub && (r.call_ended || r.state == DG_TRANSFER_FAILED)) {
            it = records_.erase(it);
        } else {
            ++it;
        }
    }
    return hangups;
}

void CallTransfers::terminate_all() noexcept {
    for (auto& [id, r] : records_) drop_subscription(r);
    records_.clear();
}

} // namespace dringg
