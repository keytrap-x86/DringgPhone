// PUSH-002: push gateway support in the core (ADR 0014).
//  - RFC 8599 push parameters on dg_account_config: strict validation (unit
//    tables and dg_account_add), and on the wire: the Contact URI of every
//    REGISTER carries them (first REGISTER, after PJSUA's NAT Contact rewrite,
//    after dg_engine_handle_network_change), the Contact of calls does not.
//  - The gateway's call token: X-Dringg-Call-Token of an incoming INVITE is
//    delivered as dg_event.push_token (valid, either case, surrounding blanks),
//    and ignored when missing, malformed, oversized or duplicated.
// The SIP tests run against local SIPp scenarios on 127.0.0.1
// (core/tests/sipp/registrar_ok.xml, registrar_nat.xml, uac_token*.xml,
// uas_answer.xml) and skip (doctest MESSAGE) when `sipp` is not on PATH.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "validate.hpp"

#include <chrono>
#include <condition_variable>
#include <cstddef>
#include <mutex>
#include <optional>
#include <sstream>
#include <string>
#include <thread>
#include <vector>

namespace {

using namespace std::chrono_literals;
using dgtest::reserve_udp_port;
using dgtest::scenario;
using dgtest::Sipp;
using dgtest::sipp_available;
namespace v = dringg::validation;

// A fake APNs device token (64 hex digits) and pn-param (no real team id).
constexpr const char* kPrid = "0f1e2d3c4b5a69788796a5b4c3d2e1f00112233445566778899aabbccddeeff";
constexpr const char* kParam = "TEAMID1234.org.dringg.phone.voip";

// ---- pure validation ------------------------------------------------------------

TEST_CASE("push params: validation table") {
    CHECK(v::validate_push_fields(nullptr, nullptr, nullptr) == DG_OK);
    CHECK(v::validate_push_fields("", "", "") == DG_OK);
    CHECK(v::validate_push_fields("apns", kParam, kPrid) == DG_OK);
    CHECK(v::validate_push_fields("apns", nullptr, kPrid) == DG_OK);  // pn-param is optional
    CHECK(v::validate_push_fields("fcm", nullptr, "dGVzdA:APA91b-x_y.z~1") == DG_OK);

    // Partial sets.
    CHECK(v::validate_push_fields(nullptr, kParam, kPrid) == DG_ERR_INVALID_ARG);
    CHECK(v::validate_push_fields("apns", kParam, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(v::validate_push_fields("apns", kParam, "") == DG_ERR_INVALID_ARG);
    CHECK(v::validate_push_fields(nullptr, kParam, nullptr) == DG_ERR_INVALID_ARG);

    // Anything that could inject URI parameters, URI headers or header syntax.
    for (const char* bad : {"ap;ns", "ap=ns", "ap ns", "ap>ns", "ap<ns", "ap\"ns", "ap?ns", "ap&ns", "ap%41ns",
                            "ap\r\nns", "ap\tns", "ap.ns", "ap:ns", "ap\xc3\xa9ns", "ap,ns", "ap/ns"}) {
        CAPTURE(bad);
        CHECK(v::validate_push_fields(bad, nullptr, kPrid) == DG_ERR_INVALID_ARG);
    }
    for (const char* bad : {"T.b;voip", "T.b voip", "T.b=x", "T.b>x", "T.b\nX: y", "T.b?x=y", "T:b", "T.b%3b",
                            "T.b/v", "T.b\x7f"}) {
        CAPTURE(bad);
        CHECK(v::validate_push_fields("apns", bad, kPrid) == DG_ERR_INVALID_ARG);
    }
    for (const char* bad : {"abc;pn-provider=x", "abc def", "abc>", "abc\r\nVia: x", "abc=", "abc?", "abc%20",
                            "abc&d", "abc\"", "abc/d", "abc@d", "abc[d]"}) {
        CAPTURE(bad);
        CHECK(v::validate_push_fields("apns", kParam, bad) == DG_ERR_INVALID_ARG);
    }

    // Lengths: provider <= 32, param <= 255, prid <= 512.
    CHECK(v::validate_push_fields(std::string(32, 'a').c_str(), nullptr, kPrid) == DG_OK);
    CHECK(v::validate_push_fields(std::string(33, 'a').c_str(), nullptr, kPrid) == DG_ERR_INVALID_ARG);
    CHECK(v::validate_push_fields("apns", std::string(255, 'p').c_str(), kPrid) == DG_OK);
    CHECK(v::validate_push_fields("apns", std::string(256, 'p').c_str(), kPrid) == DG_ERR_INVALID_ARG);
    CHECK(v::validate_push_fields("apns", nullptr, std::string(512, 'f').c_str()) == DG_OK);
    CHECK(v::validate_push_fields("apns", nullptr, std::string(513, 'f').c_str()) == DG_ERR_INVALID_ARG);
}

TEST_CASE("push params: Contact URI parameter text") {
    CHECK(v::push_contact_uri_params(nullptr, nullptr, nullptr).empty());
    CHECK(v::push_contact_uri_params("apns", kParam, kPrid) ==
          std::string(";pn-provider=apns;pn-param=") + kParam + ";pn-prid=" + kPrid);
    CHECK(v::push_contact_uri_params("apns", "", "abc") == ";pn-provider=apns;pn-prid=abc");
}

TEST_CASE("push call token: header value parsing") {
    std::string out;
    CHECK(v::parse_call_token("7c9e6679-7425-40de-944b-e07fc1f90ae7", out));
    CHECK(out == "7c9e6679-7425-40de-944b-e07fc1f90ae7");
    CHECK(v::parse_call_token("  7C9E6679-7425-40DE-944B-E07FC1F90AE7\t", out));
    CHECK(out == "7c9e6679-7425-40de-944b-e07fc1f90ae7");
    for (const char* bad : {"", " ", "7c9e6679742540de944be07fc1f90ae7", "{7c9e6679-7425-40de-944b-e07fc1f90ae7}",
                            "urn:uuid:7c9e6679-7425-40de-944b-e07fc1f90ae7", "7c9e6679-7425-40de-944b-e07fc1f90ae",
                            "7c9e6679-7425-40de-944b-e07fc1f90ae7x", "7c9e6679-7425-40de-944b-e07fc1f90ae7, x",
                            "7c9e6679-7425-40de-944b-e07fc1f90aeg", "7c9e6679_7425-40de-944b-e07fc1f90ae7",
                            "7c9e6679-7425-40de-944b-e07fc1f9 ae7", "not-a-uuid"}) {
        CAPTURE(bad);
        CHECK_FALSE(v::parse_call_token(bad, out));
    }
    CHECK_FALSE(v::parse_call_token(std::string(65, ' ') + "7c9e6679-7425-40de-944b-e07fc1f90ae7", out));
}

// ---- events -----------------------------------------------------------------------

struct CallEv {
    dg_call_id call_id = 0;
    dg_call_state state{};
    dg_call_direction direction{};
    std::optional<std::string> token;
    std::optional<std::string> remote_uri;
    std::optional<std::string> reason;
};

struct Recorder {
    std::mutex mutex;
    std::condition_variable cv;
    std::vector<CallEv> calls;
    std::vector<std::pair<dg_account_id, dg_reg_state>> regs;
    bool size_ok = true;

    static void DG_CALL callback(const dg_event* ev, void* user_data) {
        auto* self = static_cast<Recorder*>(user_data);
        std::lock_guard<std::mutex> lock(self->mutex);
        // The core always passes its own struct: the appended field is covered.
        if (ev->struct_size < offsetof(dg_event, push_token) + sizeof(const char*)) self->size_ok = false;
        if (ev->type == DG_EVENT_CALL_STATE) {
            CallEv c;
            c.call_id = ev->call_id;
            c.state = ev->call_state;
            c.direction = ev->direction;
            if (ev->push_token) c.token = std::string(ev->push_token);
            if (ev->remote_uri) c.remote_uri = std::string(ev->remote_uri);
            if (ev->reason) c.reason = std::string(ev->reason);
            self->calls.push_back(std::move(c));
        } else if (ev->type == DG_EVENT_REG_STATE) {
            self->regs.emplace_back(ev->account_id, ev->reg_state);
        } else if (ev->push_token) {
            self->size_ok = false;  // never set outside call state events
        }
        self->cv.notify_all();
    }

    std::optional<CallEv> wait_call(dg_call_state state, std::chrono::milliseconds timeout = 10s) {
        std::unique_lock<std::mutex> lock(mutex);
        std::optional<CallEv> found;
        cv.wait_for(lock, timeout, [&] {
            for (const auto& c : calls) {
                if (c.state == state) {
                    found = c;
                    return true;
                }
            }
            return false;
        });
        return found;
    }

    // Number of REGISTERED events of `acc` so far.
    size_t registered(dg_account_id acc) {
        std::lock_guard<std::mutex> lock(mutex);
        size_t n = 0;
        for (const auto& [id, st] : regs) n += (id == acc && st == DG_REG_REGISTERED) ? 1 : 0;
        return n;
    }
    bool wait_registered(dg_account_id acc, size_t count, std::chrono::milliseconds timeout = 10s) {
        std::unique_lock<std::mutex> lock(mutex);
        return cv.wait_for(lock, timeout, [&] {
            size_t n = 0;
            for (const auto& [id, st] : regs) n += (id == acc && st == DG_REG_REGISTERED) ? 1 : 0;
            return n >= count;
        });
    }
    std::vector<CallEv> snapshot() {
        std::lock_guard<std::mutex> lock(mutex);
        return calls;
    }
};

struct PushEngine {
    Recorder rec;
    dg_engine* h = nullptr;
    uint16_t port = 0;

    PushEngine() {
        port = reserve_udp_port();
        dg_engine_config c = dgtest::base_config(&Recorder::callback, &rec);
        c.udp_port = port;
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    }
    ~PushEngine() { destroy(); }
    void destroy() {
        if (!h) return;
        CHECK(dg_engine_destroy(h) == DG_OK);
        h = nullptr;
    }

    dg_account_id add(uint16_t peer_port, bool reg, const char* provider = "apns", const char* param = kParam,
                      const char* prid = kPrid) {
        const std::string domain = "127.0.0.1:" + std::to_string(peer_port);
        dg_account_config a = dgtest::account_config("tester", domain.c_str());
        a.transport = DG_TRANSPORT_UDP;
        a.register_on_add = reg ? 1 : 0;
        a.push_provider = provider;
        a.push_param = param;
        a.push_prid = prid;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
        return id;
    }
    std::string target() const { return "sip:tester@127.0.0.1:" + std::to_string(port); }
    std::string addr() const { return "127.0.0.1:" + std::to_string(port); }
};

// ---- dg_account_add ------------------------------------------------------------------

TEST_CASE("push params: dg_account_add accepts valid parameters and rejects hostile ones") {
    PushEngine e;
    dg_account_config a = dgtest::account_config("tester", "127.0.0.1:5999");
    a.register_on_add = 0;
    a.push_provider = "apns";
    a.push_param = kParam;
    a.push_prid = kPrid;
    dg_account_id id = 0;
    CHECK(dg_account_add(e.h, &a, &id) == DG_OK);
    CHECK(id > 0);

    a.push_prid = "abc;transport=tcp";
    CHECK(dg_account_add(e.h, &a, &id) == DG_ERR_INVALID_ARG);
    CHECK(std::string(dg_last_error_message()).find("push_prid") != std::string::npos);
    a.push_prid = kPrid;
    a.push_param = "x>\r\nContact: <sip:evil@192.0.2.1>";
    CHECK(dg_account_add(e.h, &a, &id) == DG_ERR_INVALID_ARG);
    a.push_param = kParam;
    a.push_provider = nullptr;
    CHECK(dg_account_add(e.h, &a, &id) == DG_ERR_INVALID_ARG);
}

TEST_CASE("push params: a caller built against the version 1 struct (88 bytes) gets no push parameters") {
    PushEngine e;
    // Garbage where the push fields would be: an older caller's struct ends at 88 bytes.
    dg_account_config a = dgtest::account_config("tester", "127.0.0.1:5999");
    a.register_on_add = 0;
    a.push_provider = "bad;provider";
    a.push_prid = "bad>";
    a.struct_size = 88;
    dg_account_id id = 0;
    CHECK(dg_account_add(e.h, &a, &id) == DG_OK);
}

// ---- REGISTER on the wire -------------------------------------------------------------

// Contact header lines of the REGISTER requests in a SIPp message log.
std::vector<std::string> register_contacts(const std::string& log) {
    std::vector<std::string> out;
    std::istringstream in(log);
    std::string line;
    bool in_register = false;
    while (std::getline(in, line)) {
        if (!line.empty() && line.back() == '\r') line.pop_back();
        if (line.rfind("REGISTER sip:", 0) == 0) {
            in_register = true;
            continue;
        }
        if (line.rfind("SIP/2.0 ", 0) == 0 || line.rfind("----", 0) == 0) in_register = false;
        if (in_register && (line.rfind("Contact:", 0) == 0 || line.rfind("m:", 0) == 0)) {
            out.push_back(line);
            in_register = false;
        }
    }
    return out;
}

// Request lines + Contact of every INVITE in a SIPp message log.
std::vector<std::string> invite_contacts(const std::string& log) {
    std::vector<std::string> out;
    std::istringstream in(log);
    std::string line;
    bool in_invite = false;
    while (std::getline(in, line)) {
        if (!line.empty() && line.back() == '\r') line.pop_back();
        if (line.rfind("INVITE sip:", 0) == 0) {
            in_invite = true;
            continue;
        }
        if (in_invite && (line.rfind("Contact:", 0) == 0 || line.rfind("m:", 0) == 0)) {
            out.push_back(line);
            in_invite = false;
        }
    }
    return out;
}

const std::string kExpectedParams = std::string(";pn-provider=apns;pn-param=") + kParam + ";pn-prid=" + kPrid;

// Waits until the SIPp log shows at least `n` REGISTER Contacts; returns them.
std::vector<std::string> wait_contacts(Sipp& sipp, size_t n, std::chrono::milliseconds timeout = 5s) {
    const auto deadline = std::chrono::steady_clock::now() + timeout;
    std::vector<std::string> contacts;
    while (std::chrono::steady_clock::now() < deadline) {
        contacts = register_contacts(sipp.report());
        if (contacts.size() >= n) break;
        std::this_thread::sleep_for(100ms);
    }
    return contacts;
}

// The pn-* parameters belong inside the Contact URI (before '>'), exactly once.
void check_contact(const std::string& contact) {
    CAPTURE(contact);
    const size_t at = contact.find(kExpectedParams);
    REQUIRE(at != std::string::npos);
    const size_t close = contact.find('>');
    REQUIRE(close != std::string::npos);
    CHECK(at < close);
    CHECK(contact.find(kExpectedParams, at + 1) == std::string::npos);
    CHECK(contact.find("pn-prid=", contact.find("pn-prid=") + 1) == std::string::npos);
}

TEST_CASE("push params: every REGISTER Contact carries the pn-* URI parameters (SIPp registrar)") {
    if (!sipp_available()) return;
    const uint16_t rport = reserve_udp_port();
    Sipp registrar(scenario("registrar_ok.xml"), rport, {{"expires", "300"}}, {}, {"-m", "1000", "-deadcall_wait", "0"});
    PushEngine e;
    const dg_account_id acc = e.add(rport, true);
    REQUIRE(e.rec.wait_registered(acc, 1));
    const auto contacts = wait_contacts(registrar, 1);
    REQUIRE(contacts.size() >= 1);
    for (const auto& c : contacts) check_contact(c);

    // Re-registration by the user (set_registered 0 then 1): still there, also on the unregister.
    REQUIRE(dg_account_set_registered(e.h, acc, 0) == DG_OK);
    std::this_thread::sleep_for(500ms);
    REQUIRE(dg_account_set_registered(e.h, acc, 1) == DG_OK);
    REQUIRE(e.rec.wait_registered(acc, 2));
    const auto again = wait_contacts(registrar, 3);
    REQUIRE(again.size() >= 3);
    for (const auto& c : again) check_contact(c);
    e.destroy();
}

TEST_CASE("push params: after PJSUA's NAT Contact rewrite the new REGISTER still carries them") {
    if (!sipp_available()) return;
    const uint16_t rport = reserve_udp_port();
    // 192.0.2.99 (TEST-NET-1): the registrar claims to see us there.
    Sipp registrar(scenario("registrar_nat.xml"), rport, {{"expires", "300"}, {"received", "192.0.2.99"}}, {},
                   {"-m", "1000", "-deadcall_wait", "0"});
    PushEngine e;
    const dg_account_id acc = e.add(rport, true);
    REQUIRE(e.rec.wait_registered(acc, 1));
    // The rewrite registers again with the Contact on 192.0.2.99.
    const auto deadline = std::chrono::steady_clock::now() + 8s;
    std::vector<std::string> contacts;
    bool rewritten = false;
    while (std::chrono::steady_clock::now() < deadline && !rewritten) {
        contacts = register_contacts(registrar.report());
        for (const auto& c : contacts) rewritten = rewritten || c.find("@192.0.2.99") != std::string::npos;
        if (!rewritten) std::this_thread::sleep_for(100ms);
    }
    CAPTURE(registrar.report());
    REQUIRE(rewritten);
    REQUIRE(contacts.size() >= 2);
    for (const auto& c : contacts) check_contact(c);
    e.destroy();
}

TEST_CASE("push params: the REGISTER after dg_engine_handle_network_change still carries them") {
    if (!sipp_available()) return;
    const uint16_t rport = reserve_udp_port();
    Sipp registrar(scenario("registrar_ok.xml"), rport, {{"expires", "300"}}, {}, {"-m", "1000", "-deadcall_wait", "0"});
    PushEngine e;
    const dg_account_id acc = e.add(rport, true);
    REQUIRE(e.rec.wait_registered(acc, 1));
    REQUIRE(wait_contacts(registrar, 1).size() == 1);
    REQUIRE(dg_engine_handle_network_change(e.h) == DG_OK);
    REQUIRE(e.rec.wait_registered(acc, 2, 5s));
    const auto contacts = wait_contacts(registrar, 2);
    REQUIRE(contacts.size() >= 2);
    for (const auto& c : contacts) check_contact(c);
    e.destroy();
}

TEST_CASE("push params: the Contact of an outgoing INVITE does not carry them") {
    if (!sipp_available()) return;
    const uint16_t uport = reserve_udp_port();
    Sipp uas(scenario("uas_answer.xml"), uport, {});
    PushEngine e;
    const dg_account_id acc = e.add(uport, false);
    const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(uport);
    dg_call_id call = 0;
    REQUIRE(dg_call_make(e.h, acc, dest.c_str(), &call) == DG_OK);
    REQUIRE(e.rec.wait_call(DG_CALL_ACTIVE));
    std::vector<std::string> contacts;
    const auto deadline = std::chrono::steady_clock::now() + 5s;
    while (contacts.empty() && std::chrono::steady_clock::now() < deadline) {
        contacts = invite_contacts(uas.report());
        if (contacts.empty()) std::this_thread::sleep_for(100ms);
    }
    REQUIRE(contacts.size() >= 1);
    for (const auto& c : contacts) {
        CAPTURE(c);
        CHECK(c.find("pn-") == std::string::npos);
    }
    CHECK(dg_call_hangup(e.h, call, 0) == DG_OK);
    REQUIRE(e.rec.wait_call(DG_CALL_ENDED));
    e.destroy();
}

// ---- call token on an incoming INVITE ---------------------------------------------------

// One incoming call from SIPp with the given scenario/keys; returns the token
// the core reported on INCOMING (and checks every state event of the call
// carries the same value), then rejects it with 603.
std::optional<std::string> incoming_token(const char* scenario_name, const dgtest::SippKeys& keys) {
    PushEngine e;
    e.add(reserve_udp_port(), false);
    dgtest::SippKeys all = keys;
    all.emplace_back("target", e.target());
    Sipp uac(scenario(scenario_name), reserve_udp_port(), all, e.addr());
    const auto incoming = e.rec.wait_call(DG_CALL_INCOMING);
    REQUIRE(incoming.has_value());
    CHECK(incoming->direction == DG_DIR_INCOMING);
    CHECK(dg_call_hangup(e.h, incoming->call_id, 603) == DG_OK);
    REQUIRE(e.rec.wait_call(DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uac);
    for (const auto& c : e.rec.snapshot()) {
        if (c.call_id == incoming->call_id) CHECK(c.token == incoming->token);
    }
    {
        std::lock_guard<std::mutex> lock(e.rec.mutex);
        CHECK(e.rec.size_ok);
    }
    e.destroy();
    return incoming->token;
}

TEST_CASE("push call token: a valid X-Dringg-Call-Token is reported on the incoming call") {
    if (!sipp_available()) return;
    const auto t = incoming_token("uac_token.xml", {{"token", "7c9e6679-7425-40de-944b-e07fc1f90ae7"}});
    REQUIRE(t.has_value());
    CHECK(*t == "7c9e6679-7425-40de-944b-e07fc1f90ae7");
}

TEST_CASE("push call token: upper case is reported in lower case") {
    if (!sipp_available()) return;
    const auto t = incoming_token("uac_token.xml", {{"token", "7C9E6679-7425-40DE-944B-E07FC1F90AE7"}});
    REQUIRE(t.has_value());
    CHECK(*t == "7c9e6679-7425-40de-944b-e07fc1f90ae7");
}

// I18N-001: a PBX that sends the display name as ISO-8859-1 (uac_latin1.xml: From "BALL Eug<0xE8>ne").
// The event's remote_uri is what apps show (calls screen, notification) and what the history stores.
TEST_CASE("incoming call: a Latin-1 display name reaches the apps as UTF-8") {
    if (!sipp_available()) return;
    PushEngine e;
    e.add(reserve_udp_port(), false);
    Sipp uac(scenario("uac_latin1.xml"), reserve_udp_port(), {{"target", e.target()}}, e.addr());
    const auto incoming = e.rec.wait_call(DG_CALL_INCOMING);
    REQUIRE(incoming.has_value());
    REQUIRE(incoming->remote_uri.has_value());
    CAPTURE(*incoming->remote_uri);
    CHECK(incoming->remote_uri->find("\"BALL Eug\xC3\xA8ne\" <sip:caller@") == 0);
    CHECK(incoming->remote_uri->find("\xEF\xBF\xBD") == std::string::npos);
    CHECK(dg_call_hangup(e.h, incoming->call_id, 603) == DG_OK);
    REQUIRE(e.rec.wait_call(DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uac);
    for (const auto& c : e.rec.snapshot()) {
        if (c.call_id == incoming->call_id) CHECK(c.remote_uri == incoming->remote_uri);  // same on every state event
    }
    e.destroy();
}

TEST_CASE("push call token: no header -> no token") {
    if (!sipp_available()) return;
    // uac_call.xml: an INVITE without the header (answered, then hung up by the core).
    PushEngine e;
    e.add(reserve_udp_port(), false);
    Sipp uac(scenario("uac_call.xml"), reserve_udp_port(), {{"target", e.target()}}, e.addr());
    const auto incoming = e.rec.wait_call(DG_CALL_INCOMING);
    REQUIRE(incoming.has_value());
    CHECK_FALSE(incoming->token.has_value());
    CHECK(dg_call_answer(e.h, incoming->call_id) == DG_OK);
    REQUIRE(e.rec.wait_call(DG_CALL_ACTIVE));
    CHECK(dg_call_hangup(e.h, incoming->call_id, 0) == DG_OK);
    REQUIRE(e.rec.wait_call(DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uac);
    for (const auto& c : e.rec.snapshot()) CHECK_FALSE(c.token.has_value());
    e.destroy();
}

TEST_CASE("push call token: malformed values are ignored, the call is still offered") {
    if (!sipp_available()) return;
    for (const char* bad : {"not-a-uuid", "7c9e6679742540de944be07fc1f90ae7", "{7c9e6679-7425-40de-944b-e07fc1f90ae7}",
                            "7c9e6679-7425-40de-944b-e07fc1f90ae7;x=1", "<sip:evil@192.0.2.1>",
                            "7c9e6679-7425-40de-944b-e07fc1f90ae7 7c9e6679-7425-40de-944b-e07fc1f90ae7"}) {
        CAPTURE(bad);
        CHECK_FALSE(incoming_token("uac_token.xml", {{"token", bad}}).has_value());
    }
}

TEST_CASE("push call token: an oversized value is ignored") {
    if (!sipp_available()) return;
    CHECK_FALSE(incoming_token("uac_token.xml", {{"token", std::string(300, 'a')}}).has_value());
    CHECK_FALSE(
        incoming_token("uac_token.xml", {{"token", "7c9e6679-7425-40de-944b-e07fc1f90ae7" + std::string(40, '0')}})
            .has_value());
}

TEST_CASE("push call token: duplicated headers are ignored (also when both carry the same token)") {
    if (!sipp_available()) return;
    CHECK_FALSE(incoming_token("uac_token_dup.xml", {{"token", "7c9e6679-7425-40de-944b-e07fc1f90ae7"},
                                                     {"token2", "7c9e6679-7425-40de-944b-e07fc1f90ae7"}})
                    .has_value());
    CHECK_FALSE(incoming_token("uac_token_dup.xml", {{"token", "7c9e6679-7425-40de-944b-e07fc1f90ae7"},
                                                     {"token2", "11111111-2222-3333-4444-555555555555"}})
                    .has_value());
}

} // namespace
