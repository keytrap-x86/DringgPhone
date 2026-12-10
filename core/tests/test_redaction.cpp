#include <doctest/doctest.h>

#include "test_support.hpp"

#include "log.hpp"

#include <regex>
#include <string>

using dringg::log::redact;

namespace {
bool contains(const std::string& haystack, const std::string& needle) {
    return haystack.find(needle) != std::string::npos;
}
} // namespace

TEST_CASE("redact: Digest Authorization header loses its whole value") {
    const std::string in =
        "Authorization: Digest username=\"alice\", realm=\"example.com\", nonce=\"5f2a\", "
        "uri=\"sip:example.com\", response=\"6629fae49393a05397450978507c4ef1\", algorithm=MD5";
    const std::string out = redact(in);
    CHECK(out == "Authorization: <redacted>");
    CHECK(!contains(out, "6629fae49393a05397450978507c4ef1"));
}

TEST_CASE("redact: headers inside a full SIP message, with folding and any case") {
    const std::string in = "REGISTER sip:example.com SIP/2.0\r\n"
                           "Via: SIP/2.0/UDP 10.0.0.1:5060;branch=z9hG4bK776\r\n"
                           "Proxy-Authorization: Digest username=\"bob\", realm=\"x\",\r\n"
                           "  response=\"deadbeefcafe\"\r\n"
                           "authorization:digest username=\"bob\", response=\"0badc0de\"\r\n"
                           "Content-Length: 0\r\n";
    const std::string out = redact(in);
    CHECK(!contains(out, "deadbeefcafe"));
    CHECK(!contains(out, "0badc0de"));
    CHECK(contains(out, "REGISTER sip:example.com SIP/2.0\r\n"));
    CHECK(contains(out, "Via: SIP/2.0/UDP 10.0.0.1:5060;branch=z9hG4bK776\r\n"));
    CHECK(contains(out, "Proxy-Authorization: <redacted>\r\n"));
    CHECK(contains(out, "authorization: <redacted>\r\n"));
    CHECK(contains(out, "Content-Length: 0\r\n"));
}

TEST_CASE("redact: credential key=value forms") {
    CHECK(redact("password=hunter2 next") == "password=<redacted> next");
    CHECK(redact("login user=bob&password=hunter2&x=1") == "login user=bob&password=<redacted>&x=1");
    CHECK(redact("Password = \"hunter 2\";") == "Password = \"<redacted>\";");
    CHECK(redact("pwd=abc,secret=xyz") == "pwd=<redacted>,secret=<redacted>");
    CHECK(redact("passwd='p a s s'") == "passwd='<redacted>'");
    CHECK(redact("response=6629fae4, cnonce=\"0a4f\"") == "response=<redacted>, cnonce=\"<redacted>\"");
    CHECK(redact("{\"password\":\"hunter2\"}") == "{\"password\":\"<redacted>\"}");
    CHECK(redact("password=\"unterminated\nnext line") == "password=\"<redacted>\nnext line");
}

TEST_CASE("redact: ordinary text is left intact") {
    const std::string samples[] = {
        "",
        "Call to sip:alice@example.com answered: 200 OK",
        "waiting for response from server",
        "Request failed: 401 Unauthorized",
        "WWW-Authenticate: Digest realm=\"example.com\", algorithm=MD5, qop=\"auth\"",
        "keep-alive timer fired; keyboard layout changed; key=value; monkey=1234567890123456789",
        "a=rtpmap:0 PCMU/8000\r\na=fingerprint:sha-256 AB:CD:EF:01:23:45:67:89\r\na=crypto-suite none",
        "sip:alice@example.com:5060 and sip:example.com:5060 and <sip:bob@host;transport=tcp>",
        "TX: disable enc auth",
        "dumping key=--key too long--",
        "noresponse=5 passwords_total=3",
        "sip:+15551234567@example.com;transport=tcp",
        "Contact: <sip:alice@10.0.0.1:5060;pn-provider=apns;pn-param=TEAM.bundle.voip>",
        "missing X-Dringg-Call-Token header",
    };
    for (const std::string& s : samples) CHECK(redact(s) == s);
}

TEST_CASE("log sink never receives credentials and honours the level") {
    dgtest::LogCapture capture;
    dg_engine_config c = dgtest::base_config();
    c.on_log = &dgtest::LogCapture::callback;
    c.log_user_data = &capture;
    c.log_level = DG_LOG_INFO;
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);

    dringg::log::info("Proxy-Authorization: Digest username=\"bob\", response=\"feedface01\"");
    dringg::log::info("account password=hunter2");
    dringg::log::debug("debug-level-marker");

    REQUIRE(dg_engine_destroy(engine) == DG_OK);
    bool saw_started = false;
    for (const std::string& line : capture.snapshot()) {
        CHECK(!contains(line, "feedface01"));
        CHECK(!contains(line, "hunter2"));
        CHECK(!contains(line, "debug-level-marker"));
        if (contains(line, "engine started")) saw_started = true;
    }
    CHECK(saw_started);
}

// REVIEW-001 R20 residual: log lines built in noexcept functions and catch
// handlers go through log::safe (fixed buffer, no allocation before write()).
TEST_CASE("log::safe composes numbers and text without allocating, cut at the buffer size, still redacted") {
    static_assert(noexcept(dringg::log::safe::warn({"a", 1})), "log::safe must be noexcept");
    dgtest::LogCapture capture;
    dg_engine_config c = dgtest::base_config();
    c.on_log = &dgtest::LogCapture::callback;
    c.log_user_data = &capture;
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
    const std::string reason = "boom";
    const int32_t id = -42;
    const uint64_t big = 18446744073709551615ull;
    dringg::log::safe::warn({"call ", id, ": failed (", std::size_t{7}, ", ", big, "): ", reason, " password=hunter2"});
    dringg::log::safe::error({std::string(2000, 'x'), "tail-never-seen"});
    dringg::log::safe::debug({"debug-level-marker"});
    REQUIRE(dg_engine_destroy(engine) == DG_OK);
    bool composed = false;
    bool cut = false;
    for (const std::string& line : capture.snapshot()) {
        if (contains(line, "call -42: failed (7, 18446744073709551615): boom")) composed = true;
        CHECK(!contains(line, "hunter2"));
        CHECK(!contains(line, "tail-never-seen"));
        CHECK(!contains(line, "debug-level-marker"));
        if (line.size() >= dringg::log::kSafeMessageMax && line.find_first_not_of('x') == std::string::npos) cut = true;
    }
    CHECK(composed);
    CHECK(cut);
}

TEST_CASE("redact: SDES SRTP master keys") {
    const std::string key = "WVNfX19WQ1NUQUNLQUNLTUFTVEVSS0VZMTIzNDU2Nzg5MA";
    const std::string out =
        redact("a=crypto:1 AES_CM_128_HMAC_SHA1_80 inline:" + key + "|2^20|1:32 KDR=1\r\n");
    CHECK(out == "a=crypto:1 AES_CM_128_HMAC_SHA1_80 inline:<redacted>|2^20|1:32 KDR=1\r\n");
    CHECK(redact("a=crypto:2 AES_CM_128_HMAC_SHA1_32 inline:" + key + "+/==") ==
          "a=crypto:2 AES_CM_128_HMAC_SHA1_32 inline:<redacted>");
}

TEST_CASE("redact: PJSIP SRTP trace lines") {
    const std::string line = "TX: AES_CM_128_HMAC_SHA1_80 key=YWJjZGVmZ2hpamtsbW5vcHFyc3R1dnd4eXo=";
    CHECK(redact(line) == "TX: AES_CM_128_HMAC_SHA1_80 key=<redacted>");
    CHECK(redact("  RX: AES_CM_128_HMAC_SHA1_80 key=YWJjZGVmZ2hpamtsbW5vcHFyc3R1dnd4eXo=") ==
          "  RX: AES_CM_128_HMAC_SHA1_80 key=<redacted>");
}

TEST_CASE("redact: digest challenge fields anywhere") {
    CHECK(redact("WWW-Authenticate: Digest realm=\"x\", nonce=\"dcd98b7102dd2f0e\", opaque=\"5ccc069c\"") ==
          "WWW-Authenticate: Digest realm=\"x\", nonce=\"<redacted>\", opaque=\"<redacted>\"");
    CHECK(redact("Authentication-Info: nextnonce=\"abc123\", rspauth=\"0\"") ==
          "Authentication-Info: nextnonce=\"<redacted>\", rspauth=\"0\"");
    CHECK(redact("Proxy-Authenticate: Digest nonce=abc,opaque=def") ==
          "Proxy-Authenticate: Digest nonce=<redacted>,opaque=<redacted>");
}

TEST_CASE("redact: password in SIP URIs") {
    CHECK(redact("sip:alice:s3cret@example.com") == "sip:alice:<redacted>@example.com");
    CHECK(redact("To: <sips:bob:p%40ss@host:5061;transport=tls>") ==
          "To: <sips:bob:<redacted>@host:5061;transport=tls>");
}

TEST_CASE("redact: full INVITE with SDP and 401 challenge") {
    const std::string key = "WVNfX19WQ1NUQUNLQUNLTUFTVEVSS0VZMTIzNDU2Nzg5MA";
    const std::string invite =
        "INVITE sip:bob:pw123@example.com SIP/2.0\r\n"
        "Via: SIP/2.0/UDP 10.0.0.1:5060;branch=z9hG4bK776\r\n"
        "Proxy-Authorization: Digest username=\"alice\", nonce=\"n0nce\", cnonce=\"cn0nce\", "
        "response=\"abcdef0123456789\"\r\n"
        "Content-Type: application/sdp\r\n\r\n"
        "v=0\r\no=- 1 1 IN IP4 10.0.0.1\r\ns=-\r\nc=IN IP4 10.0.0.1\r\nt=0 0\r\n"
        "m=audio 4000 RTP/SAVP 0 101\r\na=rtpmap:0 PCMU/8000\r\n"
        "a=fingerprint:sha-256 AB:CD:EF\r\n"
        "a=crypto:1 AES_CM_128_HMAC_SHA1_80 inline:" + key + "|2^31\r\n"
        "a=crypto:2 AES_CM_128_HMAC_SHA1_32 inline:" + key + "|2^31\r\n";
    const std::string out = redact(invite);
    for (const char* secret : {"pw123", "n0nce", "cn0nce", "abcdef0123456789", key.c_str()}) {
        CHECK(!contains(out, secret));
    }
    CHECK(contains(out, "Via: SIP/2.0/UDP 10.0.0.1:5060;branch=z9hG4bK776\r\n"));
    CHECK(contains(out, "a=rtpmap:0 PCMU/8000\r\n"));
    CHECK(contains(out, "a=fingerprint:sha-256 AB:CD:EF\r\n"));
    CHECK(contains(out, "m=audio 4000 RTP/SAVP 0 101\r\n"));
    CHECK(contains(out, "inline:<redacted>|2^31\r\n"));

    const std::string r401 =
        "SIP/2.0 401 Unauthorized\r\n"
        "WWW-Authenticate: Digest realm=\"example.com\", nonce=\"1a2b3c4d5e6f\", opaque=\"op4que\", "
        "algorithm=MD5, qop=\"auth\"\r\n"
        "Content-Length: 0\r\n";
    const std::string o2 = redact(r401);
    CHECK(!contains(o2, "1a2b3c4d5e6f"));
    CHECK(!contains(o2, "op4que"));
    CHECK(contains(o2, "realm=\"example.com\""));
    CHECK(contains(o2, "algorithm=MD5"));
    CHECK(contains(o2, "SIP/2.0 401 Unauthorized\r\n"));
}

TEST_CASE("trace-level log output of a running engine carries no SRTP key material") {
    dgtest::LogCapture capture;
    dg_engine_config c = dgtest::base_config();
    c.on_log = &dgtest::LogCapture::callback;
    c.log_user_data = &capture;
    c.log_level = DG_LOG_TRACE;
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
    CHECK(dg_engine_handle_network_change(engine) == DG_OK);
    // PJSIP's own trace path, as transport_srtp.c emits it.
    dringg::log::write(DG_LOG_TRACE, "TX: AES_CM_128_HMAC_SHA1_80 key=YWJjZGVmZ2hpamtsbW5vcHFyc3R1dnd4eXo=");
    dringg::log::write(DG_LOG_TRACE, "a=crypto:1 AES_CM_128_HMAC_SHA1_80 inline:YWJjZGVmZ2hpamtsbW5vcHFyc3R1dnd4eXo|2^20");
    REQUIRE(dg_engine_destroy(engine) == DG_OK);
    const std::regex key_re("inline:[A-Za-z0-9+/]{20,}");
    const std::regex key_trace_re("key=[A-Za-z0-9+/=]{16,}");
    size_t n = 0;
    for (const std::string& line : capture.snapshot()) {
        ++n;
        CHECK(!std::regex_search(line, key_re));
        CHECK(!std::regex_search(line, key_trace_re));
    }
    CHECK(n > 2);
}

TEST_CASE("redact: RFC 8599 pn-prid push token in Contact headers and JSON") {
    const std::string fcm_token = "fcm_tok:APA91b.foo~bar-baz_0123456789";
    const std::string reg =
        "REGISTER sip:example.com SIP/2.0\r\n"
        "Via: SIP/2.0/TLS 10.0.0.1:5061;branch=z9hG4bK123\r\n"
        "Contact: <sip:alice@10.0.0.1:5061;transport=tls;pn-provider=fcm;pn-param=proj.app;pn-prid=" +
        fcm_token + ">;expires=600\r\n"
        "Content-Length: 0\r\n";
    const std::string out = redact(reg);
    CHECK(!contains(out, fcm_token));
    CHECK(!contains(out, "APA91b"));
    CHECK(!contains(out, "fcm_tok"));
    CHECK(contains(out, ";pn-provider=fcm;pn-param=proj.app;pn-prid=<redacted>>;expires=600\r\n"));

    // Mixed case, trailing URI param, and quoted forms.
    CHECK(redact("<sip:a@h;PN-PRID=abc:def_123~4.5-6;ob>") ==
          "<sip:a@h;PN-PRID=<redacted>;ob>");
    CHECK(redact("pn-prid=\"quoted:token_with~chars.1-2\";pn-provider=apns") ==
          "pn-prid=\"<redacted>\";pn-provider=apns");

    // JSON forms.
    CHECK(redact("{\"pn-prid\":\"eXam_ple:tok~en.123-456\",\"pn-provider\":\"fcm\"}") ==
          "{\"pn-prid\":\"<redacted>\",\"pn-provider\":\"fcm\"}");
    CHECK(redact("{\"PN-PRID\": \"abc:def_123\"}") ==
          "{\"PN-PRID\": \"<redacted>\"}");
}

TEST_CASE("redact: X-Dringg-Call-Token header in SIP INVITE, mixed case and folded") {
    const std::string tok1 = "11111111-2222-3333-4444-555555555555";
    const std::string tok2 = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee";
    const std::string tok3 = "99999999-8888-7777-6666-555555555555";
    const std::string invite =
        "INVITE sip:bob@example.com SIP/2.0\r\n"
        "Via: SIP/2.0/TLS 10.0.0.1:5061;branch=z9hG4bK776\r\n"
        "From: <sip:alice@example.com>;tag=abc\r\n"
        "To: <sip:bob@example.com>\r\n"
        "Call-ID: call-id-123@example.com\r\n"
        "X-Dringg-Call-Token: " + tok1 + "\r\n"
        "x-dringg-call-token : " + tok2 + "\r\n"
        "X-Dringg-Call-Token:\r\n"
        "  " + tok3 + "\r\n"
        "\tcontinuation-fragment\r\n"
        "Content-Length: 0\r\n";
    const std::string out = redact(invite);
    CHECK(!contains(out, tok1));
    CHECK(!contains(out, tok2));
    CHECK(!contains(out, tok3));
    CHECK(!contains(out, "continuation-fragment"));
    CHECK(contains(out, "Via: SIP/2.0/TLS 10.0.0.1:5061;branch=z9hG4bK776\r\n"));
    CHECK(contains(out, "From: <sip:alice@example.com>;tag=abc\r\n"));
    CHECK(contains(out, "To: <sip:bob@example.com>\r\n"));
    CHECK(contains(out, "Call-ID: call-id-123@example.com\r\n"));
    CHECK(contains(out, "X-Dringg-Call-Token: <redacted>\r\n"));
    CHECK(contains(out, "x-dringg-call-token : <redacted>\r\n"));
    CHECK(contains(out, "Content-Length: 0\r\n"));
}

TEST_CASE("pj_log_func redacts Authorization, pn-prid, and X-Dringg-Call-Token at trace level") {
    dgtest::LogCapture cap;
    struct UninstallGuard {
        ~UninstallGuard() { dringg::log::uninstall(); }
    } guard;
    dringg::log::install(&dgtest::LogCapture::callback, &cap, DG_LOG_TRACE);

    const std::string sip_register =
        "REGISTER sip:example.com SIP/2.0\r\n"
        "Via: SIP/2.0/TLS 10.0.0.1:5061;branch=z9hG4bKreg\r\n"
        "Authorization: Digest username=\"alice\", realm=\"example.com\", nonce=\"5f2a\", "
        "response=\"6629fae49393a05397450978507c4ef1\"\r\n"
        "Contact: <sip:alice@10.0.0.1:5061;pn-provider=apns;pn-param=TEAM.app.voip;"
        "pn-prid=TEST_PUSH_TOKEN_0123456789abcdef>\r\n"
        "Content-Length: 0\r\n";
    const std::string sip_invite =
        "INVITE sip:bob@example.com SIP/2.0\r\n"
        "Via: SIP/2.0/TLS 10.0.0.1:5061;branch=z9hG4bKinv\r\n"
        "X-Dringg-Call-Token: 11111111-2222-3333-4444-555555555555\r\n"
        "Content-Length: 0\r\n";

    dringg::log::pj_log_func(4, sip_register.c_str(), static_cast<int>(sip_register.size()));
    dringg::log::pj_log_func(4, sip_invite.c_str(), static_cast<int>(sip_invite.size()));

    const auto lines = cap.snapshot();
    REQUIRE(lines.size() == 2);
    for (const std::string& line : lines) {
        CHECK(!contains(line, "6629fae49393a05397450978507c4ef1"));
        CHECK(!contains(line, "TEST_PUSH_TOKEN_0123456789abcdef"));
        CHECK(!contains(line, "11111111-2222-3333-4444-555555555555"));
    }
    CHECK(contains(lines[0], "Authorization: <redacted>"));
    CHECK(contains(lines[0], ";pn-provider=apns;pn-param=TEAM.app.voip;pn-prid=<redacted>>"));
    CHECK(contains(lines[1], "X-Dringg-Call-Token: <redacted>"));
}
