// dringg-cli: line-oriented JSON harness over the public C ABI (dringg.h only).
#include <dringg/dringg.h>

#include <algorithm>
#include <cerrno>
#include <cstddef>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <iostream>
#include <map>
#include <mutex>
#include <optional>
#include <sstream>
#include <string>
#include <thread>
#include <chrono>
#include <vector>

namespace {

std::mutex g_out_mutex;
std::mutex g_err_mutex;

std::string jstr(const char* s) {
    std::string out = "\"";
    if (s) {
        for (const unsigned char* p = reinterpret_cast<const unsigned char*>(s); *p; ++p) {
            switch (*p) {
                case '"': out += "\\\""; break;
                case '\\': out += "\\\\"; break;
                case '\n': out += "\\n"; break;
                case '\r': out += "\\r"; break;
                case '\t': out += "\\t"; break;
                case '\b': out += "\\b"; break;
                case '\f': out += "\\f"; break;
                default:
                    if (*p < 0x20 || *p == 0x7f) {
                        char buf[8];
                        std::snprintf(buf, sizeof buf, "\\u%04x", *p);
                        out += buf;
                    } else {
                        out += static_cast<char>(*p);  // UTF-8 passes through
                    }
            }
        }
    }
    out += '"';
    return out;
}
std::string jstr(const std::string& s) { return jstr(s.c_str()); }

void emit_line(const std::string& line) {
    std::lock_guard<std::mutex> lk(g_out_mutex);
    std::fwrite(line.data(), 1, line.size(), stdout);
    std::fputc('\n', stdout);
    std::fflush(stdout);
}

const char* reg_name(dg_reg_state s) {
    switch (s) {
        case DG_REG_NONE: return "none";
        case DG_REG_IN_PROGRESS: return "in_progress";
        case DG_REG_REGISTERED: return "registered";
        case DG_REG_FAILED: return "failed";
    }
    return "unknown";
}
const char* call_name(dg_call_state s) {
    switch (s) {
        case DG_CALL_IDLE: return "idle";
        case DG_CALL_DIALING: return "dialing";
        case DG_CALL_INCOMING: return "incoming";
        case DG_CALL_RINGING: return "ringing";
        case DG_CALL_CONNECTING: return "connecting";
        case DG_CALL_ACTIVE: return "active";
        case DG_CALL_ENDED: return "ended";
    }
    return "unknown";
}
const char* media_name(dg_media_state s) {
    switch (s) {
        case DG_MEDIA_NONE: return "none";
        case DG_MEDIA_ACTIVE: return "active";
        case DG_MEDIA_LOCAL_HOLD: return "local_hold";
        case DG_MEDIA_REMOTE_HOLD: return "remote_hold";
        case DG_MEDIA_ERROR: return "error";
    }
    return "unknown";
}

const char* transfer_name(int32_t s) {
    switch (s) {
        case DG_TRANSFER_NONE: return "none";
        case DG_TRANSFER_REQUESTED: return "requested";
        case DG_TRANSFER_ACCEPTED: return "accepted";
        case DG_TRANSFER_PROGRESS: return "progress";
        case DG_TRANSFER_SUCCEEDED: return "succeeded";
        case DG_TRANSFER_FAILED: return "failed";
    }
    return "unknown";
}

const char* audio_name(int32_t s) {
    switch (s) {
        case DG_AUDIO_STATE_NONE: return "none";
        case DG_AUDIO_STATE_OPENING: return "opening";
        case DG_AUDIO_STATE_OPEN: return "open";
        case DG_AUDIO_STATE_FAILED: return "failed";
        case DG_AUDIO_STATE_CLOSED: return "closed";
        case DG_AUDIO_STATE_WAITING_FOR_SESSION: return "waiting_for_session";
    }
    return "unknown";
}

// Copies everything into a local string before any I/O; never calls the engine.
void DG_CALL on_event(const dg_event* e, void*) {
    std::string j = "{\"type\":\"event\",\"event\":";
    switch (e->type) {
        case DG_EVENT_REG_STATE:
            j += "\"reg_state\",\"account_id\":" + std::to_string(e->account_id) +
                 ",\"reg_state\":\"" + reg_name(e->reg_state) + "\",\"sip_status\":" +
                 std::to_string(e->sip_status) + ",\"reason\":" + jstr(e->reason);
            break;
        case DG_EVENT_CALL_STATE:
            j += "\"call_state\",\"account_id\":" + std::to_string(e->account_id) +
                 ",\"call_id\":" + std::to_string(e->call_id) + ",\"call_state\":\"" +
                 call_name(e->call_state) + "\",\"direction\":\"" +
                 (e->direction == DG_DIR_INCOMING ? "incoming" : "outgoing") +
                 "\",\"remote_uri\":" + jstr(e->remote_uri) + ",\"sip_status\":" +
                 std::to_string(e->sip_status) + ",\"reason\":" + jstr(e->reason);
            // PUSH-002: the gateway's call token (X-Dringg-Call-Token), only from a core that has the field.
            if (e->struct_size >= offsetof(dg_event, push_token) + sizeof(e->push_token) && e->push_token) {
                j += ",\"push_token\":" + jstr(e->push_token);
            }
            break;
        case DG_EVENT_CALL_MEDIA:
            j += "\"call_media\",\"call_id\":" + std::to_string(e->call_id) + ",\"media_state\":\"" +
                 media_name(e->media_state) + "\",\"srtp_active\":" + (e->srtp_active ? "true" : "false") +
                 ",\"codec\":" + jstr(e->codec);
            break;
        case DG_EVENT_DTMF:
            j += "\"dtmf\",\"call_id\":" + std::to_string(e->call_id) + ",\"digit\":" +
                 jstr(std::string(1, e->dtmf_digit));
            break;
        case DG_EVENT_AUDIO_DEVICES_CHANGED:
            j += "\"audio_devices_changed\"";
            break;
        case DG_EVENT_HISTORY_CHANGED:
            j += "\"history_changed\"";
            break;
        case DG_EVENT_CALL_TRANSFER: {
            // transfer_state is an appended field: read it only if the core's struct has it.
            const bool has_state = e->struct_size >= offsetof(dg_event, transfer_state) + sizeof(e->transfer_state);
            j += "\"call_transfer\",\"account_id\":" + std::to_string(e->account_id) +
                 ",\"call_id\":" + std::to_string(e->call_id) + ",\"transfer_state\":\"" +
                 transfer_name(has_state ? e->transfer_state : DG_TRANSFER_NONE) + "\",\"sip_status\":" +
                 std::to_string(e->sip_status) + ",\"reason\":" + jstr(e->reason);
            break;
        }
        case DG_EVENT_PRESENCE: {
            // presence_id/presence_state are appended fields: read them only if the core's struct has them.
            const bool has = e->struct_size >= offsetof(dg_event, presence_state) + sizeof(e->presence_state);
            static const char* const kPresence[] = {"unknown", "available", "busy", "away", "offline", "ringing", "in_call"};
            constexpr int kPresenceCount = static_cast<int>(sizeof(kPresence) / sizeof(kPresence[0]));
            const int st = has ? e->presence_state : 0;
            j += "\"presence\",\"account_id\":" + std::to_string(e->account_id) +
                 ",\"presence_id\":" + std::to_string(has ? e->presence_id : 0) + ",\"presence_state\":\"" +
                 (st >= 0 && st < kPresenceCount ? kPresence[st] : "unknown") + "\",\"remote_uri\":" + jstr(e->remote_uri) +
                 ",\"sip_status\":" + std::to_string(e->sip_status) + ",\"reason\":" + jstr(e->reason);
            break;
        }
        case DG_EVENT_AUDIO_STATE: {
            // audio_state is an appended field: read it only if the core's struct has it.
            const bool has_state = e->struct_size >= offsetof(dg_event, audio_state) + sizeof(e->audio_state);
            j += "\"audio_state\",\"audio_state\":\"" +
                 std::string(audio_name(has_state ? e->audio_state : DG_AUDIO_STATE_NONE)) + "\",\"reason\":" +
                 jstr(e->reason);
            break;
        }
        default:
            j += "\"unknown\",\"type_code\":" + std::to_string(static_cast<int>(e->type));
    }
    j += "}";
    emit_line(j);
}

void DG_CALL on_log(dg_log_level level, const char* msg, void*) {
    std::lock_guard<std::mutex> lk(g_err_mutex);
    std::fprintf(stderr, "[dg:%d] %s\n", static_cast<int>(level), msg ? msg : "");
    std::fflush(stderr);
}

std::optional<long long> parse_int(const std::string& s, long long lo, long long hi) {
    if (s.empty()) return std::nullopt;
    char* end = nullptr;
    errno = 0;
    long long v = std::strtoll(s.c_str(), &end, 10);
    if (errno != 0 || *end != '\0' || v < lo || v > hi) return std::nullopt;
    return v;
}

struct Result {
    int code = 0;  // dg_status or -1 for CLI_ERROR
    bool cli_error = false;
    std::string error;
    std::string extra;  // pre-formatted ,"k":v fragments
};

// dg_status_string() returns human text ("not found"), so map the symbolic names here.
const char* status_name(int c) {
    switch (c) {
        case DG_OK: return "DG_OK";
        case DG_ERR_INVALID_ARG: return "DG_ERR_INVALID_ARG";
        case DG_ERR_INVALID_STATE: return "DG_ERR_INVALID_STATE";
        case DG_ERR_NOT_FOUND: return "DG_ERR_NOT_FOUND";
        case DG_ERR_ALREADY_EXISTS: return "DG_ERR_ALREADY_EXISTS";
        case DG_ERR_ABI_MISMATCH: return "DG_ERR_ABI_MISMATCH";
        case DG_ERR_SIP: return "DG_ERR_SIP";
        case DG_ERR_MEDIA: return "DG_ERR_MEDIA";
        case DG_ERR_STORAGE: return "DG_ERR_STORAGE";
        case DG_ERR_LIMIT: return "DG_ERR_LIMIT";
        case DG_ERR_INTERNAL: return "DG_ERR_INTERNAL";
    }
    return "DG_ERR_UNKNOWN";
}

Result cli_err(std::string msg) {
    Result r;
    r.code = -1;
    r.cli_error = true;
    r.error = std::move(msg);
    return r;
}
Result from_status(dg_status s) {
    Result r;
    r.code = static_cast<int>(s);
    if (s != DG_OK) r.error = dg_last_error_message();
    return r;
}

dg_engine* g_engine = nullptr;

// ---- persistence commands (saved accounts, call history) ---------------------------

const char* transport_name(int32_t t) { return t == DG_TRANSPORT_TCP ? "tcp" : t == DG_TRANSPORT_TLS ? "tls" : "udp"; }
const char* srtp_name(int32_t s) { return s == DG_SRTP_OPTIONAL ? "optional" : s == DG_SRTP_MANDATORY ? "mandatory" : "disabled"; }

std::string saved_account_json(const dg_saved_account& a) {
    return "{\"uuid\":" + jstr(a.uuid) + ",\"display_name\":" + jstr(a.display_name) + ",\"username\":" +
           jstr(a.username) + ",\"domain\":" + jstr(a.domain) + ",\"auth_username\":" + jstr(a.auth_username) +
           ",\"outbound_proxy\":" + jstr(a.outbound_proxy) + ",\"transport\":\"" + transport_name(a.transport) +
           "\",\"srtp\":\"" + srtp_name(a.srtp) + "\",\"srtp_insecure\":" +
           (a.srtp_allow_insecure_signaling ? "true" : "false") + ",\"expiry\":" + std::to_string(a.reg_expiry_sec) +
           ",\"enabled\":" + (a.enabled ? "true" : "false") + ",\"sort_order\":" + std::to_string(a.sort_order) +
           ",\"created_at\":" + std::to_string(a.created_at) + ",\"updated_at\":" + std::to_string(a.updated_at) + "}";
}

std::string history_json(const dg_history_entry& e) {
    return "{\"id\":" + std::to_string(e.id) + ",\"direction\":\"" +
           (e.direction == DG_DIR_INCOMING ? "incoming" : "outgoing") + "\",\"remote_uri\":" + jstr(e.remote_uri) +
           ",\"remote_display\":" + jstr(e.remote_display) + ",\"account_uuid\":" + jstr(e.account_uuid) +
           ",\"account_label\":" + jstr(e.account_label) + ",\"started_at\":" + std::to_string(e.started_at) +
           ",\"answered_at\":" + std::to_string(e.answered_at) + ",\"ended_at\":" + std::to_string(e.ended_at) +
           ",\"duration_ms\":" + std::to_string(e.duration_ms) + ",\"end_sip_status\":" +
           std::to_string(e.end_sip_status) + ",\"end_reason\":" + jstr(e.end_reason) + ",\"answered\":" +
           (e.answered ? "true" : "false") + ",\"missed\":" + (e.missed ? "true" : "false") + ",\"srtp\":" +
           (e.srtp ? "true" : "false") + ",\"codec\":" + jstr(e.codec) + "}";
}

// Copies `value` into a fixed ABI array; false if it does not fit with its NUL.
template <size_t N>
bool put_text(char (&dst)[N], const std::string& value) {
    if (value.size() >= N) return false;
    std::memcpy(dst, value.c_str(), value.size() + 1);
    return true;
}

Result cmd_saved_account_put(const std::vector<std::string>& t) {
    std::map<std::string, std::string> kv;
    for (size_t i = 1; i < t.size(); ++i) {
        auto eq = t[i].find('=');
        if (eq == std::string::npos || eq == 0) return cli_err("expected key=value, got '" + t[i] + "'");
        kv[t[i].substr(0, eq)] = t[i].substr(eq + 1);
    }
    static const char* known[] = {"uuid", "user", "domain", "auth", "display", "proxy", "transport",
                                  "srtp", "srtp-insecure", "expiry", "enabled", "sort"};
    for (auto& [k, v] : kv) {
        bool ok = false;
        for (auto* n : known) ok = ok || k == n;
        if (!ok) return cli_err("unknown option '" + k + "'");
    }
    if (!kv.count("user") || !kv.count("domain")) return cli_err("saved-account-put requires user= and domain=");

    dg_saved_account a{};
    a.struct_size = sizeof a;
    a.enabled = 1;
    const std::pair<const char*, bool> texts[] = {
        {"uuid", put_text(a.uuid, kv.count("uuid") ? kv["uuid"] : "")},
        {"user", put_text(a.username, kv["user"])},
        {"domain", put_text(a.domain, kv["domain"])},
        {"auth", put_text(a.auth_username, kv.count("auth") ? kv["auth"] : "")},
        {"display", put_text(a.display_name, kv.count("display") ? kv["display"] : "")},
        {"proxy", put_text(a.outbound_proxy, kv.count("proxy") ? kv["proxy"] : "")},
    };
    for (auto& [name, fits] : texts) {
        if (!fits) return cli_err(std::string(name) + " is too long for a saved account field");
    }
    if (kv.count("transport")) {
        auto& s = kv["transport"];
        if (s == "udp") a.transport = DG_TRANSPORT_UDP;
        else if (s == "tcp") a.transport = DG_TRANSPORT_TCP;
        else if (s == "tls") a.transport = DG_TRANSPORT_TLS;
        else return cli_err("transport must be udp|tcp|tls");
    }
    if (kv.count("srtp")) {
        auto& s = kv["srtp"];
        if (s == "disabled") a.srtp = DG_SRTP_DISABLED;
        else if (s == "optional") a.srtp = DG_SRTP_OPTIONAL;
        else if (s == "mandatory") a.srtp = DG_SRTP_MANDATORY;
        else return cli_err("srtp must be disabled|optional|mandatory");
    }
    if (kv.count("srtp-insecure")) {
        auto& s = kv["srtp-insecure"];
        if (s != "0" && s != "1") return cli_err("srtp-insecure must be 0 or 1");
        a.srtp_allow_insecure_signaling = s == "1";
    }
    if (kv.count("enabled")) {
        auto& s = kv["enabled"];
        if (s != "0" && s != "1") return cli_err("enabled must be 0 or 1");
        a.enabled = s == "1";
    }
    if (kv.count("expiry")) {
        auto v = parse_int(kv["expiry"], 0, UINT32_MAX);
        if (!v) return cli_err("expiry must be a non-negative integer");
        a.reg_expiry_sec = static_cast<uint32_t>(*v);
    }
    if (kv.count("sort")) {
        auto v = parse_int(kv["sort"], INT32_MIN, INT32_MAX);
        if (!v) return cli_err("sort must be an integer");
        a.sort_order = static_cast<int32_t>(*v);
    }
    char uuid[DG_UUID_SIZE] = {};
    dg_status s = dg_saved_account_put(g_engine, &a, uuid);
    Result r = from_status(s);
    if (s == DG_OK) r.extra = ",\"uuid\":" + jstr(uuid);
    return r;
}

Result cmd_saved_accounts() {
    uint32_t count = 0;
    dg_status s = dg_saved_account_count(g_engine, &count);
    std::string arr = "[";
    for (uint32_t i = 0; s == DG_OK && i < count; ++i) {
        dg_saved_account a{};
        a.struct_size = sizeof a;
        s = dg_saved_account_get(g_engine, i, &a);
        if (s != DG_OK) break;
        if (i) arr += ',';
        arr += saved_account_json(a);
    }
    arr += "]";
    Result r = from_status(s);
    if (s == DG_OK) r.extra = ",\"count\":" + std::to_string(count) + ",\"accounts\":" + arr;
    return r;
}

// One page of at most kHistoryPage entries, newest first, starting at `offset`.
constexpr uint32_t kHistoryPage = 20;

Result cmd_history(uint32_t offset) {
    uint32_t count = 0;
    dg_status s = dg_history_count(g_engine, &count);
    std::string arr = "[";
    uint32_t returned = 0;
    for (uint32_t i = offset; s == DG_OK && i < count && returned < kHistoryPage; ++i, ++returned) {
        dg_history_entry e{};
        e.struct_size = sizeof e;
        s = dg_history_get(g_engine, i, &e);
        if (s != DG_OK) break;
        if (returned) arr += ',';
        arr += history_json(e);
    }
    arr += "]";
    Result r = from_status(s);
    if (s == DG_OK) {
        r.extra = ",\"count\":" + std::to_string(count) + ",\"offset\":" + std::to_string(offset) +
                  ",\"entries\":" + arr;
    }
    return r;
}

std::optional<int32_t> id_arg(const std::vector<std::string>& t, size_t i) {
    if (i >= t.size()) return std::nullopt;
    auto v = parse_int(t[i], 0, INT32_MAX);
    if (!v) return std::nullopt;
    return static_cast<int32_t>(*v);
}

Result cmd_account_add(const std::vector<std::string>& t) {
    std::map<std::string, std::string> kv;
    for (size_t i = 1; i < t.size(); ++i) {
        auto eq = t[i].find('=');
        if (eq == std::string::npos || eq == 0) return cli_err("expected key=value, got '" + t[i] + "'");
        kv[t[i].substr(0, eq)] = t[i].substr(eq + 1);
    }
    static const char* known[] = {"user", "domain", "auth", "display", "proxy", "transport",
                                  "srtp", "srtp-insecure", "expiry", "register", "password-env", "uuid",
                                  "pn-provider", "pn-param", "pn-prid"};
    for (auto& [k, v] : kv) {
        bool ok = false;
        for (auto* n : known) ok = ok || k == n;
        if (!ok) return cli_err("unknown option '" + k + "'");
    }
    if (!kv.count("user") || !kv.count("domain")) return cli_err("account-add requires user= and domain=");

    dg_account_config c{};
    c.struct_size = sizeof c;
    c.username = kv["user"].c_str();
    c.domain = kv["domain"].c_str();
    if (kv.count("auth")) c.auth_username = kv["auth"].c_str();
    if (kv.count("display")) c.display_name = kv["display"].c_str();
    if (kv.count("proxy")) c.outbound_proxy = kv["proxy"].c_str();
    if (kv.count("uuid")) c.uuid = kv["uuid"].c_str();  // links call history rows to saved settings
    // PUSH-002: RFC 8599 push parameters in the REGISTER Contact (validated by the core).
    if (kv.count("pn-provider")) c.push_provider = kv["pn-provider"].c_str();
    if (kv.count("pn-param")) c.push_param = kv["pn-param"].c_str();
    if (kv.count("pn-prid")) c.push_prid = kv["pn-prid"].c_str();
    if (kv.count("transport")) {
        auto& s = kv["transport"];
        if (s == "udp") c.transport = DG_TRANSPORT_UDP;
        else if (s == "tcp") c.transport = DG_TRANSPORT_TCP;
        else if (s == "tls") c.transport = DG_TRANSPORT_TLS;
        else return cli_err("transport must be udp|tcp|tls");
    }
    if (kv.count("srtp")) {
        auto& s = kv["srtp"];
        if (s == "disabled") c.srtp = DG_SRTP_DISABLED;
        else if (s == "optional") c.srtp = DG_SRTP_OPTIONAL;
        else if (s == "mandatory") c.srtp = DG_SRTP_MANDATORY;
        else return cli_err("srtp must be disabled|optional|mandatory");
    }
    if (kv.count("srtp-insecure")) {
        auto& s = kv["srtp-insecure"];
        if (s != "0" && s != "1") return cli_err("srtp-insecure must be 0 or 1");
        c.srtp_allow_insecure_signaling = s == "1";
    }
    if (kv.count("expiry")) {
        auto v = parse_int(kv["expiry"], 0, UINT32_MAX);
        if (!v) return cli_err("expiry must be a non-negative integer");
        c.reg_expiry_sec = static_cast<uint32_t>(*v);
    }
    c.register_on_add = 1;
    if (kv.count("register")) {
        auto& s = kv["register"];
        if (s != "0" && s != "1") return cli_err("register must be 0 or 1");
        c.register_on_add = s == "1";
    }

    std::string password;
    if (kv.count("password-env")) {
        const char* v = std::getenv(kv["password-env"].c_str());
        if (!v) {
            Result r;
            r.code = DG_ERR_INVALID_ARG;
            r.error = "environment variable '" + kv["password-env"] + "' is not set";
            return r;
        }
        password = v;
        c.password = password.c_str();
    }

    dg_account_id id = 0;
    dg_status s = dg_account_add(g_engine, &c, &id);
    if (!password.empty()) std::fill(password.begin(), password.end(), '\0');
    Result r = from_status(s);
    if (s == DG_OK) r.extra = ",\"account_id\":" + std::to_string(id);
    return r;
}

Result run(const std::vector<std::string>& t, bool& quit) {
    const std::string& c = t[0];
    auto need = [&](size_t n) { return t.size() == n + 1; };
    if (c == "account-add") return cmd_account_add(t);
    if (c == "account-remove" || c == "register" || c == "unregister") {
        auto id = id_arg(t, 1);
        if (!need(1) || !id) return cli_err("usage: " + c + " <account_id>");
        if (c == "account-remove") return from_status(dg_account_remove(g_engine, *id));
        return from_status(dg_account_set_registered(g_engine, *id, c == "register"));
    }
    if (c == "call") {
        auto id = id_arg(t, 1);
        if (!need(2) || !id) return cli_err("usage: call <account_id> <destination>");
        dg_call_id cid = 0;
        dg_status s = dg_call_make(g_engine, *id, t[2].c_str(), &cid);
        Result r = from_status(s);
        if (s == DG_OK) r.extra = ",\"call_id\":" + std::to_string(cid);
        return r;
    }
    if (c == "answer" || c == "hold" || c == "resume" || c == "mute" || c == "unmute") {
        auto id = id_arg(t, 1);
        if (!need(1) || !id) return cli_err("usage: " + c + " <call_id>");
        if (c == "answer") return from_status(dg_call_answer(g_engine, *id));
        if (c == "hold" || c == "resume") return from_status(dg_call_set_hold(g_engine, *id, c == "hold"));
        return from_status(dg_call_set_mute(g_engine, *id, c == "mute"));
    }
    if (c == "hangup") {
        auto id = id_arg(t, 1);
        std::optional<long long> sip = 0;
        if (t.size() == 3) sip = parse_int(t[2], 0, 699);
        if ((t.size() != 2 && t.size() != 3) || !id || !sip) return cli_err("usage: hangup <call_id> [sip_status]");
        return from_status(dg_call_hangup(g_engine, *id, static_cast<int32_t>(*sip)));
    }
    if (c == "transfer") {
        auto id = id_arg(t, 1);
        if (!need(2) || !id) return cli_err("usage: transfer <call_id> <destination>");
        return from_status(dg_call_transfer(g_engine, *id, t[2].c_str()));
    }
    if (c == "attended") {
        auto id = id_arg(t, 1);
        auto consultation = id_arg(t, 2);
        if (!need(2) || !id || !consultation) return cli_err("usage: attended <call_id> <consultation_call_id>");
        return from_status(dg_call_transfer_attended(g_engine, *id, *consultation));
    }
    if (c == "presence") {
        auto id = id_arg(t, 1);
        if (!need(2) || !id) return cli_err("usage: presence <account_id> <destination>");
        dg_presence_id pid = 0;
        dg_status s = dg_presence_subscribe(g_engine, *id, t[2].c_str(), &pid);
        Result r = from_status(s);
        if (s == DG_OK) r.extra = ",\"presence_id\":" + std::to_string(pid);
        return r;
    }
    if (c == "presence-stop") {
        auto id = id_arg(t, 1);
        if (!need(1) || !id) return cli_err("usage: presence-stop <presence_id>");
        return from_status(dg_presence_unsubscribe(g_engine, *id));
    }
    if (c == "level") {
        auto id = id_arg(t, 1);
        if (!need(1) || !id) return cli_err("usage: level <call_id>");
        float remote = 0.0f, local = 0.0f;
        dg_status s = dg_call_get_audio_level(g_engine, *id, &remote, &local);
        Result r = from_status(s);
        if (s == DG_OK) r.extra = ",\"remote_level\":" + std::to_string(remote) + ",\"local_level\":" + std::to_string(local);
        return r;
    }
    if (c == "dtmf") {
        auto id = id_arg(t, 1);
        if (!need(2) || !id) return cli_err("usage: dtmf <call_id> <digits>");
        return from_status(dg_call_send_dtmf(g_engine, *id, t[2].c_str()));
    }
    if (c == "stats") {
        auto id = id_arg(t, 1);
        if (!need(1) || !id) return cli_err("usage: stats <call_id>");
        dg_call_stats st{};
        st.struct_size = sizeof st;
        dg_status s = dg_call_get_stats(g_engine, *id, &st);
        Result r = from_status(s);
        if (s == DG_OK)
            r.extra = ",\"duration_ms\":" + std::to_string(st.duration_ms) +
                      ",\"rx_packets\":" + std::to_string(st.rx_packets) +
                      ",\"tx_packets\":" + std::to_string(st.tx_packets) +
                      ",\"rx_lost\":" + std::to_string(st.rx_lost) +
                      ",\"rx_jitter_usec\":" + std::to_string(st.rx_jitter_usec) +
                      ",\"rtt_usec\":" + std::to_string(st.rtt_usec);
        return r;
    }
    if (c == "devices") {
        if (!need(0)) return cli_err("usage: devices");
        uint32_t count = 0;
        dg_status s = dg_audio_device_count(g_engine, &count);
        std::string arr = "[";
        for (uint32_t i = 0; s == DG_OK && i < count; ++i) {
            dg_audio_device d{};
            d.struct_size = sizeof d;
            s = dg_audio_device_get(g_engine, i, &d);
            if (s != DG_OK) break;
            if (i) arr += ',';
            arr += "{\"id\":" + std::to_string(d.id) + ",\"name\":" + jstr(d.name) + ",\"driver\":" + jstr(d.driver) +
                   ",\"input_channels\":" + std::to_string(d.input_channels) +
                   ",\"output_channels\":" + std::to_string(d.output_channels) +
                   ",\"default_input\":" + (d.is_default_input ? "true" : "false") +
                   ",\"default_output\":" + (d.is_default_output ? "true" : "false") + "}";
        }
        arr += "]";
        Result r = from_status(s);
        if (s != DG_OK) return r;
        int32_t cap = 0, play = 0;
        s = dg_audio_get_devices(g_engine, &cap, &play);
        r = from_status(s);
        if (s == DG_OK) {
            r.extra = ",\"devices\":" + arr + ",\"capture\":" + std::to_string(cap) +
                      ",\"playback\":" + std::to_string(play);
        }
        return r;
    }
    if (c == "set-devices") {
        if (!need(2)) return cli_err("usage: set-devices <capture_id|default> <playback_id|default>");
        int32_t ids[2] = {DG_AUDIO_DEVICE_DEFAULT, DG_AUDIO_DEVICE_DEFAULT};
        for (int i = 0; i < 2; ++i) {
            const std::string& a = t[static_cast<size_t>(i) + 1];
            if (a == "default") continue;
            auto v = parse_int(a, 0, INT32_MAX);
            if (!v) return cli_err("usage: set-devices <capture_id|default> <playback_id|default>");
            ids[i] = static_cast<int32_t>(*v);
        }
        return from_status(dg_audio_set_devices(g_engine, ids[0], ids[1]));
    }
    if (c == "refresh-devices") {
        if (!need(0)) return cli_err("usage: refresh-devices");
        return from_status(dg_audio_refresh_devices(g_engine));
    }
    if (c == "audio-session") {
        auto v = need(1) ? parse_int(t[1], 0, 1) : std::nullopt;
        if (!v) return cli_err("usage: audio-session <0|1>");
        return from_status(dg_audio_session_set_active(g_engine, static_cast<int32_t>(*v)));
    }
    if (c == "history") {
        if (t.size() > 2) return cli_err("usage: history [offset]");
        long long offset = 0;
        if (t.size() == 2) {
            auto v = parse_int(t[1], 0, UINT32_MAX);
            if (!v) return cli_err("usage: history [offset]");
            offset = *v;
        }
        return cmd_history(static_cast<uint32_t>(offset));
    }
    if (c == "history-clear") {
        if (!need(0)) return cli_err("usage: history-clear");
        return from_status(dg_history_clear(g_engine));
    }
    if (c == "saved-accounts") {
        if (!need(0)) return cli_err("usage: saved-accounts");
        return cmd_saved_accounts();
    }
    if (c == "saved-account-put") return cmd_saved_account_put(t);
    if (c == "saved-account-delete") {
        if (!need(1)) return cli_err("usage: saved-account-delete <uuid>");
        return from_status(dg_saved_account_delete(g_engine, t[1].c_str()));
    }
    if (c == "network-changed") {
        if (!need(0)) return cli_err("usage: network-changed");
        return from_status(dg_engine_handle_network_change(g_engine));
    }
    if (c == "sleep") {
        auto ms = need(1) ? parse_int(t[1], 0, 3600000) : std::nullopt;
        if (!ms) return cli_err("usage: sleep <ms> (0..3600000)");
        std::this_thread::sleep_for(std::chrono::milliseconds(*ms));
        return {};
    }
    if (c == "quit") {
        if (!need(0)) return cli_err("usage: quit");
        quit = true;
        return {};
    }
    return cli_err("unknown command '" + c + "'");
}

void print_result(const std::string& cmd, long seq, const Result& r) {
    std::string status = r.cli_error ? "CLI_ERROR" : status_name(r.code);
    std::string j = "{\"type\":\"result\",\"cmd\":" + jstr(cmd) + ",\"seq\":" + std::to_string(seq) +
                    ",\"status\":" + jstr(status) + ",\"status_code\":" + std::to_string(r.code) +
                    ",\"error\":" + jstr(r.error) + r.extra + "}";
    emit_line(j);
}

void usage_err(const std::string& m) {
    std::fprintf(stderr, "dringg-cli: %s\n", m.c_str());
}

}  // namespace

int main(int argc, char** argv) {
    dg_engine_config cfg{};
    cfg.struct_size = sizeof cfg;
    cfg.abi_version = DG_ABI_VERSION;
    cfg.on_event = on_event;
    cfg.on_log = on_log;
    cfg.log_level = DG_LOG_WARN;
    std::string ca_file, stun, dns_servers, db_path;
    bool have_dns = false;  // "--dns-servers ''" is passed through (and refused by the core)

    for (int i = 1; i < argc; ++i) {
        std::string a = argv[i];
        auto val = [&](long long lo, long long hi) -> std::optional<long long> {
            if (i + 1 >= argc) return std::nullopt;
            return parse_int(argv[++i], lo, hi);
        };
        if (a == "--null-audio") cfg.null_audio = 1;
        else if (a == "--tls") cfg.enable_tls = 1;
        else if (a == "--insecure-skip-verify") cfg.tls_insecure_skip_verify = 1;
        else if (a == "--log-level") {
            auto v = val(0, 5);
            if (!v) { usage_err("--log-level needs 0..5"); return 64; }
            cfg.log_level = static_cast<dg_log_level>(*v);
        } else if (a == "--udp-port" || a == "--tcp-port" || a == "--tls-port") {
            auto v = val(0, 65535);
            if (!v) { usage_err(a + " needs 0..65535"); return 64; }
            (a == "--udp-port" ? cfg.udp_port : a == "--tcp-port" ? cfg.tcp_port : cfg.tls_port) =
                static_cast<uint16_t>(*v);
        } else if (a == "--ca-file" || a == "--stun" || a == "--dns-servers" || a == "--db") {
            if (i + 1 >= argc) { usage_err(a + " needs a value"); return 64; }
            (a == "--ca-file" ? ca_file : a == "--stun" ? stun : a == "--db" ? db_path : dns_servers) = argv[++i];
            if (a == "--dns-servers") have_dns = true;
        } else if (a == "--tls-trust") {
            std::string v = i + 1 < argc ? argv[++i] : "";
            if (v == "system") cfg.tls_trust_mode = DG_TLS_TRUST_SYSTEM;
            else if (v == "file") cfg.tls_trust_mode = DG_TLS_TRUST_FILE_ONLY;
            else { usage_err("--tls-trust needs system or file"); return 64; }
        } else if (a == "--audio-session") {
            std::string v = i + 1 < argc ? argv[++i] : "";
            if (v == "auto") cfg.audio_session_mode = DG_AUDIO_SESSION_AUTOMATIC;
            else if (v == "app") cfg.audio_session_mode = DG_AUDIO_SESSION_APP_CONTROLLED;
            else { usage_err("--audio-session needs auto or app"); return 64; }
        } else {
            usage_err("unknown option " + a);
            return 64;
        }
    }
    if (!ca_file.empty()) cfg.tls_ca_file = ca_file.c_str();
    if (!stun.empty()) cfg.stun_server = stun.c_str();
    if (have_dns) cfg.dns_servers = dns_servers.c_str();
    if (!db_path.empty()) cfg.db_path = db_path.c_str();
    // Log level default is 2 (warn) unless overridden above.
    if (cfg.log_level == 0) cfg.log_level = DG_LOG_INFO;  // ABI: 0 means INFO

    dg_status s = dg_engine_create(&cfg, &g_engine);
    if (s != DG_OK) {
        emit_line("{\"type\":\"fatal\",\"status\":" + jstr(status_name(static_cast<int>(s))) + ",\"status_code\":" +
                  std::to_string(static_cast<int>(s)) + ",\"error\":" + jstr(dg_last_error_message()) + "}");
        return 2;
    }
    emit_line("{\"type\":\"ready\",\"abi\":" + std::to_string(dg_abi_version()) +
              ",\"version\":" + jstr(dg_version_string()) + "}");

    std::string line;
    long seq = 0;
    bool quit = false;
    std::string quit_name = "quit";
    while (!quit && std::getline(std::cin, line)) {
        ++seq;
        std::istringstream is(line);
        std::vector<std::string> t;
        for (std::string w; is >> w;) t.push_back(w);
        if (t.empty()) {
            print_result("", seq, cli_err("empty command"));
            continue;
        }
        Result r = run(t, quit);
        if (quit) break;
        print_result(t[0], seq, r);
    }
    // quit or EOF: destroy the engine, then report.
    ++seq;
    Result r = from_status(dg_engine_destroy(g_engine));
    g_engine = nullptr;
    print_result("quit", quit ? seq - 1 : seq, r);
    return 0;
}
