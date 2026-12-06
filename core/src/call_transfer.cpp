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

// The current exception's text for a log line; "" if even that cannot be
// built (out of memory). Never throws (REVIEW-001 R20 residual).
std::string exception_text() noexcept {
    try {
        std::string message;
        map_exception(std::current_exception(), message);
        return message;
    } catch (...) {
        return std::string();
    }
}

template <class Fn>
void guarded(const char* what, Fn&& fn) noexcept {
    try {
        fn();
    } catch (...) {
        const std::string message = exception_text();
        log::safe::error({"transfer: ", what, " failed: ", message});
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

// OUR REFER transactions (the original and PJSIP's authenticated re-sends; the
// only UAC transactions of the subscription). PJSIP calls this before its own
// handling (evsub.c mod_evsub_on_tsx_state), so on a 401/407 the record learns
// of the challenge before PJSIP re-sends or terminates the subscription.
void cb_tsx_state(pjsip_evsub* sub, pjsip_transaction* tsx, pjsip_event*) {
    if (!g_transfers || !tsx) return;
    if (tsx->role != PJSIP_ROLE_UAC || pjsip_method_cmp(&tsx->method, pjsip_get_refer_method()) != 0) return;
    if (tsx->state == PJSIP_TSX_STATE_CALLING) {
        guarded("REFER sent", [&] { g_transfers->on_refer_sent(sub, tsx->cseq); });
        return;
    }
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

// ---- NOTIFY binding module (REVIEW-002 S2, see the header) ------------------------

const pj_str_t kStrEvent = {const_cast<char*>("Event"), 5};
const pj_str_t kStrEventShort = {const_cast<char*>("o"), 1};

// Incoming requests, before the UA (dialog) layer: rejects a NOTIFY with
// "Event: refer" whose id does not belong to the live transfer subscription of
// its dialog, so PJSIP's subscription layer never sees (or adopts) it; removes
// the id of one that belongs (see the header: no subscription adopts an id).
pj_bool_t mod_on_rx_request(pjsip_rx_data* rdata) {
    if (!g_transfers || !rdata || !rdata->msg_info.msg) return PJ_FALSE;
    pjsip_msg* msg = rdata->msg_info.msg;
    if (msg->type != PJSIP_REQUEST_MSG || pjsip_method_cmp(&msg->line.req.method, pjsip_get_notify_method()) != 0) {
        return PJ_FALSE;
    }
    bool reject = false;
    guarded("NOTIFY binding", [&] {
        auto* event =
            static_cast<pjsip_event_hdr*>(pjsip_msg_find_hdr_by_names(msg, &kStrEvent, &kStrEventShort, nullptr));
        if (!event || !iequals(view(event->event_type), "refer")) return;
        if (!rdata->msg_info.cid || !rdata->msg_info.from || !rdata->msg_info.to) return;
        // In-dialog request from the peer: To tag = our tag, From tag = the peer's.
        switch (g_transfers->bind_notify(view(rdata->msg_info.cid->id), view(rdata->msg_info.to->tag),
                                         view(rdata->msg_info.from->tag), view(event->id_param))) {
        case CallTransfers::NotifyBinding::kNotOurs:
            break;
        case CallTransfers::NotifyBinding::kAccept:
            event->id_param.ptr = nullptr;
            event->id_param.slen = 0;
            break;
        case CallTransfers::NotifyBinding::kReject:
            reject = true;
            break;
        }
    });
    if (!reject) return PJ_FALSE;
    static const pj_str_t kReason = {const_cast<char*>("Subscription Does Not Exist"), 27};
    const pj_status_t st =
        pjsip_endpt_respond_stateless(pjsua_get_pjsip_endpt(), rdata, PJSIP_SC_CALL_TSX_DOES_NOT_EXIST, &kReason,
                                      nullptr, nullptr);
    if (st != PJ_SUCCESS) log::debug("transfer: answering a foreign NOTIFY failed: " + pj_error(st));
    return PJ_TRUE;  // consumed: never reaches the dialog / subscription layer
}

pjsip_module g_notify_module = {
    nullptr, nullptr,                                         // prev, next
    {const_cast<char*>("mod-dringg-xfer-notify"), 22},        // name
    -1,                                                       // id
    PJSIP_MOD_PRIORITY_UA_PROXY_LAYER - 1,                    // before the dialog layer
    nullptr, nullptr, nullptr, nullptr,                       // load, start, stop, unload
    &mod_on_rx_request,                                       // on_rx_request
    nullptr, nullptr, nullptr, nullptr,                       // on_rx_response, on_tx_*, on_tsx_state
};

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

std::optional<std::string> attended_transfer_uri(std::string_view target_uri, std::string_view call_id,
                                               std::string_view remote_tag, std::string_view local_tag) {
    if (target_uri.empty() || target_uri.size() > PJSIP_MAX_URL_SIZE || call_id.empty() ||
        remote_tag.empty() || local_tag.empty() || call_id.size() > 1024 || remote_tag.size() > 256 || local_tag.size() > 256) {
        return std::nullopt;
    }
    if (!target_uri.starts_with("sip:") && !target_uri.starts_with("sips:")) return std::nullopt;
    for (unsigned char c : target_uri) {
        if (is_ctl(c) || c == ' ' || c == '<' || c == '>' || c == '"' || c == '?') return std::nullopt;
    }
    for (const auto field : {call_id, remote_tag, local_tag}) {
        for (unsigned char c : field) {
            if (is_ctl(c) || c == ' ' || c == ';' || c == '=') return std::nullopt;
        }
    }
    std::string replaces = std::string(call_id) + ";to-tag=" + std::string(remote_tag) + ";from-tag=" + std::string(local_tag);
    std::string result = std::string(target_uri) + "?Require=replaces&Replaces=";
    constexpr char hex[] = "0123456789ABCDEF";
    for (unsigned char c : replaces) {
        if (is_ctl(c)) return std::nullopt;
        const bool unreserved = (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
                                (c >= '0' && c <= '9') || c == '-' || c == '.' || c == '_' || c == '~';
        if (unreserved) result += static_cast<char>(c);
        else {
            result += '%';
            result += hex[c >> 4];
            result += hex[c & 15];
        }
    }
    if (result.size() >= PJSIP_MAX_URL_SIZE * 2) return std::nullopt;
    return result;
}

// ---- CallTransfers ----------------------------------------------------------------

CallTransfers::CallTransfers(Engine& engine) : engine_(engine) {
    DG_ASSERT_ENGINE_THREAD();
    g_transfers = this;
    if (pjsip_endpoint* endpt = pjsua_get_pjsip_endpt()) {
        const pj_status_t st = pjsip_endpt_register_module(endpt, &g_notify_module);
        module_registered_ = st == PJ_SUCCESS;
        if (!module_registered_) {
            log::warn("transfer: NOTIFY binding module not registered (" + pj_error(st) +
                      "): a stale NOTIFY after a transfer retry may be misattributed");
        }
    }
}

CallTransfers::~CallTransfers() {
    terminate_all();
    if (module_registered_) {
        if (pjsip_endpoint* endpt = pjsua_get_pjsip_endpt()) pjsip_endpt_unregister_module(endpt, &g_notify_module);
        module_registered_ = false;
    }
    if (g_transfers == this) g_transfers = nullptr;
}

CallTransfers::NotifyBinding CallTransfers::bind_notify(std::string_view call_id, std::string_view local_tag,
                                                       std::string_view remote_tag, std::string_view event_id) const {
    for (const auto& [id, r] : records_) {
        if (!r.sub || r.call_ended) continue;
        if (r.dlg_call_id != call_id || r.dlg_local_tag != local_tag || r.dlg_remote_tag != remote_tag) continue;
        if (event_id.empty()) {
            if (r.idless_notify_ok) return NotifyBinding::kAccept;
            log::debug("call " + std::to_string(r.call) +
                       ": NOTIFY without Event id after an earlier REFER of this dialog rejected (481)");
            return NotifyBinding::kReject;
        }
        for (int cseq : r.refer_cseqs) {
            if (event_id == std::to_string(cseq)) return NotifyBinding::kAccept;
        }
        log::debug("call " + std::to_string(r.call) + ": NOTIFY for another REFER of this dialog rejected (481)");
        return NotifyBinding::kReject;
    }
    return NotifyBinding::kNotOurs;  // no live transfer subscription in this dialog: PJSIP decides
}

CallTransfers* CallTransfers::instance_for_test() { return g_transfers; }

void CallTransfers::insert_for_test(dg_call_id call, dg_account_id account, pjsip_evsub* key) {
    Record& r = records_[call];
    r = Record{};
    r.call = call;
    r.account = account;
    r.sub = key;
    r.state = DG_TRANSFER_REQUESTED;
    r.announced = true;
    r.deadline = Clock::now() + timing_.timeout;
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
    // it is answered 481: by the NOTIFY binding module when a newer transfer
    // subscription lives in the dialog (its id is not one of the new REFER's
    // CSeqs), otherwise by PJSIP (no subscription matches; a terminated id-less
    // one is skipped, evsub.c on_new_transaction).
    if (pjsip_evsub_terminate(sub, PJ_FALSE) != PJ_SUCCESS) {
        log::safe::warn({"transfer: terminating the subscription of call ", r.call, " failed"});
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
    // Validate dialog state before touching any existing transfer record.
    if (auto it = records_.find(call); it != records_.end()) {
        if (it->second.state == DG_TRANSFER_SUCCEEDED) {
            return fail(DG_ERR_INVALID_STATE, "the call was transferred already");
        }
        if (!is_final(it->second.state)) return fail(DG_ERR_INVALID_STATE, "a transfer of this call is in progress");
    }
    if (slot < 0 || static_cast<unsigned>(slot) >= pjsua_call_get_max_count()) {
        return fail(DG_ERR_INVALID_STATE, "call has no SIP dialog");
    }
    pjsip_inv_session* inv = pjsua_get_var()->calls[slot].inv;
    if (!inv || !inv->dlg || inv->state != PJSIP_INV_STATE_CONFIRMED) {
        return fail(DG_ERR_INVALID_STATE, "call dialog is not confirmed");
    }
    // RFC 3515 2.4.6: only the NOTIFYs of the first REFER of a dialog may omit
    // the Event id. An earlier REFER the peer did not definitively reject may
    // still produce id-less NOTIFYs, which must not be attributed to this one.
    bool idless_notify_ok = idless_forbidden_.count(call) == 0;
    if (auto it = records_.find(call); it != records_.end()) {
        idless_notify_ok = idless_notify_ok && it->second.idless_notify_ok && it->second.refer_rejected;
        if (!idless_notify_ok) idless_forbidden_.insert(call);
        drop_subscription(it->second);  // FAILED before: a new attempt replaces it
        records_.erase(it);
    }
    pjsip_dialog* dlg = inv->dlg;

    pjsip_evsub_user cb{};
    cb.on_evsub_state = &cb_evsub_state;
    cb.on_tsx_state = &cb_tsx_state;
    cb.on_rx_notify = &cb_rx_notify;
    cb.on_client_refresh = &cb_client_refresh;

    // Angle brackets keep URI parameters inside the URI. Only the attended
    // builder may add URI headers, with dialog identifiers percent-escaped.
    std::string refer_to = "<" + target_uri + ">";

    struct DlgLock {
        pjsip_dialog* d;
        explicit DlgLock(pjsip_dialog* p) : d(p) { pjsip_dlg_inc_lock(d); }
        ~DlgLock() { pjsip_dlg_dec_lock(d); }
    };

    pj_status_t st = PJ_SUCCESS;
    {
        DlgLock lock(dlg);
        pjsip_evsub* sub = nullptr;
        st = pjsip_xfer_create_uac(dlg, &cb, &sub);
        if (st != PJ_SUCCESS) {
            return fail(DG_ERR_SIP, "cannot create the REFER subscription: " + pj_error(st));
        }
        Record& r = records_[call];
        r = Record{};
        r.call = call;
        r.account = account;
        r.sub = sub;
        r.state = DG_TRANSFER_REQUESTED;  // reported below, once the REFER is out
        r.deadline = Clock::now() + timing_.timeout;
        r.idless_notify_ok = idless_notify_ok;
        r.dlg_call_id = std::string(view(dlg->call_id->id));
        r.dlg_local_tag = std::string(view(dlg->local.info->tag));
        r.dlg_remote_tag = std::string(view(dlg->remote.info->tag));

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
    }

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

dg_status CallTransfers::start_attended(dg_call_id call, dg_account_id account, int slot, dg_call_id consultation,
                                       int consultation_slot) {
    DG_ASSERT_ENGINE_THREAD();
    if (slot == consultation_slot || consultation_slot < 0 ||
        static_cast<unsigned>(consultation_slot) >= pjsua_call_get_max_count()) {
        return fail(DG_ERR_INVALID_STATE, "consultation has no SIP dialog");
    }
    if (const auto it = records_.find(consultation); it != records_.end() &&
        (!is_final(it->second.state) || it->second.state == DG_TRANSFER_SUCCEEDED)) {
        return fail(DG_ERR_INVALID_STATE, "consultation is already being transferred");
    }
    pjsip_inv_session* inv = pjsua_get_var()->calls[consultation_slot].inv;
    if (!inv || !inv->dlg || inv->state != PJSIP_INV_STATE_CONFIRMED) {
        return fail(DG_ERR_INVALID_STATE, "consultation dialog is not confirmed");
    }
    pjsip_dialog* dlg = inv->dlg;
    std::optional<std::string> destination;
    {
        struct DlgLock {
            pjsip_dialog* d;
            explicit DlgLock(pjsip_dialog* p) : d(p) { pjsip_dlg_inc_lock(d); }
            ~DlgLock() { pjsip_dlg_dec_lock(d); }
        } lock(dlg);
        char target[PJSIP_MAX_URL_SIZE];
        auto* uri = static_cast<pjsip_uri*>(pjsip_uri_get_uri(dlg->remote.info->uri));
        const int size = pjsip_uri_print(PJSIP_URI_IN_REQ_URI, uri, target, sizeof(target));
        if (size > 0) {
            destination = attended_transfer_uri(std::string_view(target, static_cast<std::size_t>(size)),
                                                view(dlg->call_id->id), view(dlg->remote.info->tag),
                                                view(dlg->local.info->tag));
        }
    }
    if (!destination) return fail(DG_ERR_INVALID_STATE, "consultation dialog cannot be used for transfer");
    return start(call, account, slot, *destination);
}

void CallTransfers::on_evsub_state(pjsip_evsub* sub, int evsub_state, const std::string& reason) {
    Record* r = find_sub(sub);
    if (!r || evsub_state != PJSIP_EVSUB_STATE_TERMINATED) return;
    r->sub = nullptr;  // PJSIP destroys it after this callback
    if (is_final(r->state)) return;
    if (r->auth_challenge != 0 && r->state == DG_TRANSFER_REQUESTED) {
        // PJSIP could not answer the challenge to our REFER (no matching
        // credentials, credentials rejected, sending failed): the challenge is
        // the REFER's final answer.
        r->refer_rejected = true;
        report(*r, DG_TRANSFER_FAILED, r->auth_challenge,
               r->auth_reason.empty() ? "REFER authentication failed" : r->auth_reason);
        return;
    }
    report(*r, DG_TRANSFER_FAILED, 0,
           "transfer subscription ended without a final status" + (reason.empty() ? "" : " (" + reason + ")"));
}

void CallTransfers::on_refer_sent(pjsip_evsub* sub, int cseq) {
    Record* r = find_sub(sub);
    if (!r) return;
    for (int c : r->refer_cseqs) {
        if (c == cseq) return;
    }
    if (r->refer_cseqs.size() >= kMaxReferCseqs) r->refer_cseqs.erase(r->refer_cseqs.begin());
    r->refer_cseqs.push_back(cseq);
}

void CallTransfers::on_refer_final(pjsip_evsub* sub, int code, const std::string& reason) {
    Record* r = find_sub(sub);
    if (!r) return;
    if (code == PJSIP_SC_UNAUTHORIZED || code == PJSIP_SC_PROXY_AUTHENTICATION_REQUIRED) {
        // Not an outcome (S1): PJSIP re-sends the REFER with credentials, or
        // terminates the subscription when it cannot (on_evsub_state).
        if (r->state == DG_TRANSFER_REQUESTED) {
            if (r->auth_challenge == 0) {
                log::info("call " + std::to_string(r->call) + ": REFER challenged (" + std::to_string(code) +
                          "), re-sent with credentials");
            }
            r->auth_challenge = code;
            r->auth_reason = reason;
        }
        return;
    }
    if (code >= 200 && code < 300) {
        r->auth_challenge = 0;
        if (r->state == DG_TRANSFER_REQUESTED) report(*r, DG_TRANSFER_ACCEPTED, code, reason);
    } else if (code >= 300) {
        // A peer's rejection means no subscription exists there; a timeout
        // (408, possibly generated locally) proves nothing.
        if (r->state == DG_TRANSFER_REQUESTED && code != PJSIP_SC_REQUEST_TIMEOUT) r->refer_rejected = true;
        report(*r, DG_TRANSFER_FAILED, code, reason.empty() ? "REFER rejected" : reason);
    }
}

void CallTransfers::on_notify(pjsip_evsub* sub, int code, const std::string& reason) {
    Record* r = find_sub(sub);
    if (!r) return;
    if (code < 200) {
        // S3: only a change of the 1xx status is news; repeats and anything
        // beyond the cap are logged at DEBUG only.
        if (is_final(r->state) || r->call_ended) return;
        if (code == r->last_progress_code || r->progress_events >= kMaxProgressEvents) {
            log::debug("call " + std::to_string(r->call) + ": transfer NOTIFY " + std::to_string(code) +
                       " not reported (repeat or progress limit)");
            return;
        }
        r->last_progress_code = code;
        ++r->progress_events;
        report(*r, DG_TRANSFER_PROGRESS, code, reason);
    } else if (code < 300) {
        report(*r, DG_TRANSFER_SUCCEEDED, code, reason);
    } else {
        report(*r, DG_TRANSFER_FAILED, code, reason);
    }
}

void CallTransfers::on_call_ended(dg_call_id call) {
    idless_forbidden_.erase(call);
    auto it = records_.find(call);
    if (it == records_.end() || it->second.call_ended) return;
    Record& r = it->second;
    if (r.state == DG_TRANSFER_REQUESTED) {
        // The REFER was never accepted: the transfer did not happen.
        report(r, DG_TRANSFER_FAILED, 0, "call ended before the transfer was accepted");
    } else if (r.state == DG_TRANSFER_ACCEPTED || r.state == DG_TRANSFER_PROGRESS) {
        // Accepted: the transferee proceeds on its own (RFC 3515); the outcome
        // is unknown, so nothing is reported -- the call simply ends.
        log::info("call " + std::to_string(call) + ": call ended after the transfer was accepted, outcome unknown");
    }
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
        // A FAILED record stays (without subscription) until the call ends: a
        // retry needs to know whether an earlier REFER may still send NOTIFYs.
        if (!r.sub && r.call_ended) {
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
    idless_forbidden_.clear();
}

} // namespace dringg
