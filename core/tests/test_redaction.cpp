#include <doctest/doctest.h>

#include "test_support.hpp"

#include "log.hpp"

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
    CHECK(redact("response=6629fae4, cnonce=\"0a4f\"") == "response=<redacted>, cnonce=\"0a4f\"");
    CHECK(redact("{\"password\":\"hunter2\"}") == "{\"password\":\"<redacted>\"}");
    CHECK(redact("password=\"unterminated\nnext line") == "password=\"<redacted>\nnext line");
}

TEST_CASE("redact: ordinary text is left intact") {
    const std::string samples[] = {
        "",
        "Call to sip:alice@example.com answered: 200 OK",
        "waiting for response from server",
        "Request failed: 401 Unauthorized",
        "WWW-Authenticate: Digest realm=\"example.com\", nonce=\"5f2a\", algorithm=MD5",
        "noresponse=5 passwords_total=3",
        "sip:+15551234567@example.com;transport=tcp",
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
