// CORE-022: call history. Recorder driven by synthetic event sequences, the
// store (retention, paging, delete), the C ABI, and one gated live test.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "call_history.hpp"
#include "storage/schema.hpp"
#include "validate.hpp"

#include <chrono>
#include <cstdlib>
#include <cstring>
#include <fstream>
#include <iterator>
#include <string>
#include <thread>
#include <vector>

namespace {

using namespace dringg;
using namespace std::chrono_literals;

std::string read_file(const std::string& path) {
    std::ifstream in(path, std::ios::binary);
    return std::string(std::istreambuf_iterator<char>(in), std::istreambuf_iterator<char>());
}

// ---- recorder fixture: in-memory database, scripted clock -------------------------

struct Recorded {
    std::unique_ptr<storage::Database> db = storage::open_and_migrate(":memory:");
    HistoryStore store{*db};
    int64_t unix_ms = 1'700'000'000'000;
    int64_t steady = 10'000;
    int changes = 0;
    CallHistoryRecorder recorder;

    explicit Recorded(CallHistoryRecorder::IdentityLookup identity = default_identity())
        : recorder(
              store, std::move(identity), [this] { ++changes; },
              CallHistoryRecorder::Clock{[this] { return unix_ms; }, [this] { return steady; }}) {}

    static CallHistoryRecorder::IdentityLookup default_identity() {
        return [](dg_account_id id) -> std::optional<AccountIdentity> {
            if (id != 1) return std::nullopt;
            return AccountIdentity{"abcdef01-2345-4678-9abc-def012345678", "1001@pbx.example.com"};
        };
    }

    void advance(int64_t ms) {
        unix_ms += ms;
        steady += ms;
    }

    void state(dg_call_id call, dg_call_state st, dg_call_direction dir, const char* remote, int32_t code = 0,
               const char* reason = nullptr, dg_account_id account = 1) {
        Event ev;
        ev.type = DG_EVENT_CALL_STATE;
        ev.account_id = account;
        ev.call_id = call;
        ev.call_state = st;
        ev.direction = dir;
        if (remote) ev.remote_uri = remote;
        ev.sip_status = code;
        if (reason) ev.reason = reason;
        recorder.on_event(ev);
    }

    void media(dg_call_id call, dg_media_state st, const char* codec, int srtp) {
        Event ev;
        ev.type = DG_EVENT_CALL_MEDIA;
        ev.call_id = call;
        ev.media_state = st;
        ev.srtp_active = srtp;
        if (codec) ev.codec = codec;
        recorder.on_event(ev);
    }

    HistoryRow newest() {
        auto row = store.get(0);
        REQUIRE(row);
        return *row;
    }
};

constexpr const char* kPeer = "<sip:600@pbx.example.com>";

} // namespace

TEST_CASE("history recorder: outgoing answered call") {
    Recorded r;
    r.state(1, DG_CALL_DIALING, DG_DIR_OUTGOING, kPeer);
    r.advance(300);
    r.state(1, DG_CALL_RINGING, DG_DIR_OUTGOING, kPeer, 180, "Ringing");
    r.advance(200);
    r.state(1, DG_CALL_CONNECTING, DG_DIR_OUTGOING, kPeer, 200, "OK");
    r.state(1, DG_CALL_ACTIVE, DG_DIR_OUTGOING, kPeer, 200, "OK");
    const int64_t answered_at = r.unix_ms;
    r.media(1, DG_MEDIA_ACTIVE, "opus/48000", 1);
    r.advance(4200);
    r.media(1, DG_MEDIA_LOCAL_HOLD, "opus/48000", 1);
    r.state(1, DG_CALL_ENDED, DG_DIR_OUTGOING, kPeer, 200, "Normal call clearing");
    REQUIRE(r.store.count() == 1);
    CHECK(r.changes == 1);

    const HistoryRow row = r.newest();
    CHECK(row.direction == DG_DIR_OUTGOING);
    CHECK(row.remote_uri == "sip:600@pbx.example.com");
    CHECK(row.remote_display.empty());
    CHECK(row.account_uuid == "abcdef01-2345-4678-9abc-def012345678");
    CHECK(row.account_label == "1001@pbx.example.com");
    CHECK(row.started_at == 1'700'000'000'000);
    CHECK(row.answered_at == answered_at);
    CHECK(row.ended_at == r.unix_ms);
    CHECK(row.duration_ms == 4200);
    CHECK(row.end_sip_status == 200);
    CHECK(row.end_reason == "Normal call clearing");
    CHECK(row.answered == 1);
    CHECK(row.missed == 0);
    CHECK(row.srtp == 1);
    CHECK(row.codec == "opus/48000");
}

TEST_CASE("history recorder: outgoing call that fails") {
    Recorded r;
    r.state(7, DG_CALL_DIALING, DG_DIR_OUTGOING, kPeer);
    r.advance(1500);
    r.state(7, DG_CALL_ENDED, DG_DIR_OUTGOING, kPeer, 503, "Service Unavailable");
    REQUIRE(r.store.count() == 1);
    const HistoryRow row = r.newest();
    CHECK(row.answered == 0);
    CHECK(row.missed == 0);
    CHECK(row.answered_at == 0);
    CHECK(row.duration_ms == 0);
    CHECK(row.end_sip_status == 503);
    CHECK(row.end_reason == "Service Unavailable");
    CHECK(row.codec.empty());
    CHECK(row.srtp == 0);
    CHECK(row.ended_at - row.started_at == 1500);
}

TEST_CASE("history recorder: incoming answered call, display name parsed") {
    Recorded r;
    r.state(2, DG_CALL_INCOMING, DG_DIR_INCOMING, "\"Alice \\\"Al\\\" Example\" <sip:alice@remote.example.org>;tag=1");
    r.advance(2000);
    r.state(2, DG_CALL_CONNECTING, DG_DIR_INCOMING, nullptr, 200, "OK");
    r.state(2, DG_CALL_ACTIVE, DG_DIR_INCOMING, nullptr, 200, "OK");
    r.media(2, DG_MEDIA_ACTIVE, "PCMA/8000", 0);
    r.advance(10'000);
    r.state(2, DG_CALL_ENDED, DG_DIR_INCOMING, nullptr, 200, "OK");
    const HistoryRow row = r.newest();
    CHECK(row.direction == DG_DIR_INCOMING);
    CHECK(row.remote_uri == "sip:alice@remote.example.org");
    CHECK(row.remote_display == "Alice \"Al\" Example");
    CHECK(row.answered == 1);
    CHECK(row.missed == 0);
    CHECK(row.duration_ms == 10'000);
    CHECK(row.codec == "PCMA/8000");
    CHECK(row.srtp == 0);
}

TEST_CASE("history recorder: incoming call the caller gave up on is missed") {
    Recorded r;
    r.state(3, DG_CALL_INCOMING, DG_DIR_INCOMING, "<sip:bob@remote.example.org>");
    r.advance(3000);
    r.state(3, DG_CALL_ENDED, DG_DIR_INCOMING, nullptr, 487, "Request Terminated");
    const HistoryRow row = r.newest();
    CHECK(row.missed == 1);
    CHECK(row.answered == 0);
    CHECK(row.end_sip_status == 487);
}

TEST_CASE("history recorder: incoming call, missed versus declined heuristic") {
    struct Spec {
        int32_t code;
        int missed;
    };
    // 480/486/600/603: sent by the core when the user rejects; the rest is the stack or the caller.
    for (const Spec& s : {Spec{603, 0}, Spec{486, 0}, Spec{600, 0}, Spec{480, 0}, Spec{487, 1}, Spec{408, 1},
                          Spec{503, 1}, Spec{0, 1}, Spec{404, 1}}) {
        CAPTURE(s.code);
        Recorded r;
        r.state(4, DG_CALL_INCOMING, DG_DIR_INCOMING, "<sip:carol@remote.example.org>");
        r.state(4, DG_CALL_ENDED, DG_DIR_INCOMING, nullptr, s.code, nullptr);
        CHECK(r.newest().missed == s.missed);
        CHECK(r.newest().answered == 0);
    }
}

TEST_CASE("history recorder: an incoming call the user answered that never became ACTIVE is not missed") {
    Recorded r;
    r.state(5, DG_CALL_INCOMING, DG_DIR_INCOMING, "<sip:dan@remote.example.org>");
    r.state(5, DG_CALL_CONNECTING, DG_DIR_INCOMING, nullptr, 200, "OK");
    r.advance(5000);
    r.state(5, DG_CALL_ENDED, DG_DIR_INCOMING, nullptr, 408, "Request Timeout");  // no ACK arrived
    const HistoryRow row = r.newest();
    CHECK(row.missed == 0);
    CHECK(row.answered == 0);
    CHECK(row.duration_ms == 0);
}

TEST_CASE("history recorder: call ended before any media") {
    Recorded r;
    r.state(6, DG_CALL_DIALING, DG_DIR_OUTGOING, kPeer);
    r.state(6, DG_CALL_ENDED, DG_DIR_OUTGOING, kPeer, 487, "Request Terminated");
    REQUIRE(r.store.count() == 1);
    const HistoryRow row = r.newest();
    CHECK(row.codec.empty());
    CHECK(row.srtp == 0);
    CHECK(row.answered == 0);
}

TEST_CASE("history recorder: duplicate ENDED, unknown calls and foreign events are ignored") {
    Recorded r;
    r.state(8, DG_CALL_DIALING, DG_DIR_OUTGOING, kPeer);
    r.state(8, DG_CALL_ENDED, DG_DIR_OUTGOING, kPeer, 603, "Decline");
    r.state(8, DG_CALL_ENDED, DG_DIR_OUTGOING, kPeer, 603, "Decline");
    CHECK(r.store.count() == 1);
    CHECK(r.changes == 1);

    r.state(99, DG_CALL_ENDED, DG_DIR_OUTGOING, kPeer, 200);  // never announced
    r.media(99, DG_MEDIA_ACTIVE, "opus/48000", 1);
    Event reg;
    reg.type = DG_EVENT_REG_STATE;
    reg.account_id = 1;
    r.recorder.on_event(reg);
    Event dtmf;
    dtmf.type = DG_EVENT_DTMF;
    dtmf.call_id = 8;
    r.recorder.on_event(dtmf);
    CHECK(r.store.count() == 1);
    CHECK(r.changes == 1);
}

TEST_CASE("history recorder: later media events without a codec keep the negotiated codec") {
    Recorded r;
    r.state(9, DG_CALL_DIALING, DG_DIR_OUTGOING, kPeer);
    r.state(9, DG_CALL_ACTIVE, DG_DIR_OUTGOING, kPeer, 200);
    r.media(9, DG_MEDIA_ACTIVE, "opus/48000", 1);
    r.media(9, DG_MEDIA_ERROR, nullptr, 0);
    r.state(9, DG_CALL_ENDED, DG_DIR_OUTGOING, kPeer, 200);
    CHECK(r.newest().codec == "opus/48000");
    CHECK(r.newest().srtp == 1);
}

TEST_CASE("history recorder: unknown account and no identity lookup leave the label empty") {
    Recorded r;
    r.state(10, DG_CALL_DIALING, DG_DIR_OUTGOING, kPeer, 0, nullptr, /*account*/ 42);
    r.state(10, DG_CALL_ENDED, DG_DIR_OUTGOING, kPeer, 404);
    CHECK(r.newest().account_uuid.empty());
    CHECK(r.newest().account_label.empty());

    Recorded none(nullptr);
    none.state(1, DG_CALL_DIALING, DG_DIR_OUTGOING, kPeer);
    none.state(1, DG_CALL_ENDED, DG_DIR_OUTGOING, kPeer, 404);
    CHECK(none.newest().account_label.empty());
}

TEST_CASE("history recorder: hostile remote text is stored as sanitised data") {
    Recorded r;
    const std::string evil = std::string("\"Evil\x01\x1b[31m\r\n NAME\xC2\x85\" <sip:x\x07@h'); DROP TABLE call_history;--") +
                             "\xff\xfe>;tag='";
    r.state(11, DG_CALL_INCOMING, DG_DIR_INCOMING, evil.c_str());
    r.state(11, DG_CALL_ENDED, DG_DIR_INCOMING, nullptr, 603, "De\x01\x02" "cline\n");
    const HistoryRow row = r.newest();
    // The URI part is not valid UTF-8 (\xff\xfe): it is read as Windows-1252, becoming U+00FF U+00FE.
    // The display name is valid UTF-8 on its own and is judged on its own: its C1 control is stripped.
    CHECK(row.remote_uri == "sip:x@h'); DROP TABLE call_history;--\xC3\xBF\xC3\xBE");
    CHECK(row.remote_display == "Evil[31m NAME");
    CHECK(row.end_reason == "Decline");
    for (const std::string* s : {&row.remote_uri, &row.remote_display, &row.end_reason}) {
        for (unsigned char c : *s) CHECK(!(c < 0x20 || c == 0x7f));
    }
    CHECK(r.store.count() == 1);  // the table survived

    // Oversized text is cut on a code-point boundary within the field size.
    std::string wide = "<sip:";
    for (int i = 0; i < 400; ++i) wide += "\xE2\x82\xAC";  // 3-byte euro signs
    wide += ">";
    r.state(12, DG_CALL_INCOMING, DG_DIR_INCOMING, wide.c_str());
    r.state(12, DG_CALL_ENDED, DG_DIR_INCOMING, nullptr, 487);
    const HistoryRow cut = r.newest();
    CHECK(cut.remote_uri.size() <= sizeof(dg_history_entry::remote_uri) - 1);
    CHECK(cut.remote_uri.size() > 200);
    CHECK(cut.remote_uri.compare(0, 4, "sip:") == 0);
    CHECK((cut.remote_uri.size() - 4) % 3 == 0);  // no split code point
}

TEST_CASE("sanitize_text: control characters, invalid UTF-8 and truncation") {
    using validation::sanitize_text;
    CHECK(sanitize_text("plain", 128) == "plain");
    CHECK(sanitize_text("a\x01" "b\x7f" "c\n", 128) == "abc");
    CHECK(sanitize_text("a\xC2\x80" "b\xC2\x9F" "c", 128) == "abc");           // C1 controls
    CHECK(sanitize_text("\xC2\xA0nbsp", 128) == "\xC2\xA0nbsp");               // U+00A0 is not a control
    // Not valid UTF-8: the whole string is read as Windows-1252 (see the transcoding test below).
    CHECK(sanitize_text("bad\xff!", 128) == "bad\xC3\xBF!");
    CHECK(sanitize_text("overlong\xC0\xAF", 128) == "overlong\xC3\x80\xC2\xAF");
    CHECK(sanitize_text("\xED\xA0\x80", 128) == "\xC3\xAD\xC2\xA0\xE2\x82\xAC");  // UTF-16 surrogate bytes
    CHECK(sanitize_text("trunc\xE2\x82", 128) == "trunc\xC3\xA2\xE2\x80\x9A");        // cut sequence
    CHECK(sanitize_text("abcdef", 4) == "abc");                                // capacity includes the NUL
    CHECK(sanitize_text("ab\xE2\x82\xAC", 5) == "ab");                         // 3-byte char does not fit in 4
    CHECK(sanitize_text("ab\xE2\x82\xAC", 6) == "ab\xE2\x82\xAC");
    CHECK(sanitize_text("x", 0).empty());
    CHECK(sanitize_text(std::string("nul\0x", 5), 16) == "nulx");
}

TEST_CASE("sanitize_text: valid UTF-8 is kept, anything else is Windows-1252") {
    using validation::sanitize_text;
    // Valid UTF-8 is never reinterpreted.
    CHECK(sanitize_text("Eug\xC3\xA8ne", 128) == "Eug\xC3\xA8ne");
    CHECK(sanitize_text("Zo\xC3\xAB", 128) == "Zo\xC3\xAB");
    CHECK(sanitize_text("Fran\xC3\xA7ois", 128) == "Fran\xC3\xA7ois");
    CHECK(sanitize_text("\xF0\x9F\x93\x9E phone", 128) == "\xF0\x9F\x93\x9E phone");  // emoji
    // Latin-1 byte from a PBX.
    CHECK(sanitize_text("BALL Eug\xE8ne", 128) == "BALL Eug\xC3\xA8ne");
    CHECK(sanitize_text("\xC9lodie \xC7" "a", 128) == "\xC3\x89lodie \xC3\x87" "a");
    // CP1252 0x80..0x9F: euro sign, curly quotes, dashes.
    CHECK(sanitize_text("5\x80", 128) == "5\xE2\x82\xAC");
    CHECK(sanitize_text("\x93q\x94 \x91r\x92 \x96 \x97", 128) ==
          "\xE2\x80\x9Cq\xE2\x80\x9D \xE2\x80\x98r\xE2\x80\x99 \xE2\x80\x93 \xE2\x80\x94");
    // The five undefined CP1252 bytes become U+FFFD.
    for (const char* b : {"\x81", "\x8D", "\x8F", "\x90", "\x9D"}) {
        CHECK(sanitize_text(std::string("a") + b + "b", 128) == "a\xEF\xBF\xBD" "b");
    }
    // One invalid byte: the whole string is transcoded, so the valid-looking UTF-8 pair becomes two characters.
    CHECK(sanitize_text("\xC3\xA8 \xE8", 128) == "\xC3\x83\xC2\xA8 \xC3\xA8");
    // Control characters are still stripped (C0, DEL) after transcoding.
    CHECK(sanitize_text("Eug\xE8" "n\x01" "e\x7f", 128) == "Eug\xC3\xA8ne");
    // Truncation applies to the transcoded text, on a code-point boundary.
    CHECK(sanitize_text("\xE8\xE8\xE8", 128) == "\xC3\xA8\xC3\xA8\xC3\xA8");
    CHECK(sanitize_text("\xE8\xE8\xE8", 6) == "\xC3\xA8\xC3\xA8");   // 4 of 5 bytes, never half a char
    CHECK(sanitize_text("\xE8\xE8\xE8", 5) == "\xC3\xA8\xC3\xA8");
    CHECK(sanitize_text("\x80\x80", 5) == "\xE2\x82\xAC");             // 3-byte result: second does not fit
    CHECK(sanitize_text("\xE8", 2).empty());
}

TEST_CASE("history recorder: a Latin-1 display name is stored as UTF-8") {
    Recorded r;
    r.state(21, DG_CALL_INCOMING, DG_DIR_INCOMING, "\"BALL Eug\xE8ne\" <sip:612@h>");
    r.state(21, DG_CALL_ENDED, DG_DIR_INCOMING, nullptr, 487, "Request Terminat\xE9");
    const HistoryRow row = r.newest();
    CHECK(row.remote_display == "BALL Eug\xC3\xA8ne");
    CHECK(row.remote_uri == "sip:612@h");
    CHECK(row.end_reason == "Request Terminat\xC3\xA9");
    // Already UTF-8 (what the live path hands the recorder): unchanged.
    r.state(22, DG_CALL_INCOMING, DG_DIR_INCOMING, "\"BALL Eug\xC3\xA8ne\" <sip:612@h>");
    r.state(22, DG_CALL_ENDED, DG_DIR_INCOMING, nullptr, 487);
    CHECK(r.newest().remote_display == "BALL Eug\xC3\xA8ne");
}

TEST_CASE("split_remote: name-addr and addr-spec forms") {
    std::string uri, display;
    split_remote("<sip:600@h>", uri, display);
    CHECK(uri == "sip:600@h");
    CHECK(display.empty());
    split_remote("Bob Smith <sip:bob@h;transport=tcp>;tag=abc", uri, display);
    CHECK(uri == "sip:bob@h;transport=tcp");
    CHECK(display == "Bob Smith");
    split_remote("sip:plain@h", uri, display);
    CHECK(uri == "sip:plain@h");
    CHECK(display.empty());
    split_remote("", uri, display);
    CHECK(uri.empty());
    split_remote("\"unterminated <sip:a@b>", uri, display);
    CHECK(uri == "sip:a@b");
}

namespace {

HistoryRow sample_row(int n) {
    HistoryRow row;
    row.account_label = "a@b";
    row.remote_uri = "sip:" + std::to_string(n) + "@h";
    row.started_at = 1000 + n;
    row.ended_at = 2000 + n;
    return row;
}

} // namespace

TEST_CASE("history store: retention cap prunes the oldest rows in the insert transaction") {
    auto db = storage::open_and_migrate(":memory:");
    HistoryStore store(*db, 5);
    for (int i = 1; i <= 8; ++i) store.insert(sample_row(i));
    CHECK(store.count() == 5);
    CHECK(store.get(0)->remote_uri == "sip:8@h");
    CHECK(store.get(4)->remote_uri == "sip:4@h");  // 1..3 were pruned
    CHECK_FALSE(store.get(5));

    // The real cap.
    static_assert(kMaxHistoryRows == 5000, "documented retention");
    auto big = storage::open_and_migrate(":memory:");
    HistoryStore all(*big);
    for (int i = 1; i <= 5010; ++i) all.insert(sample_row(i));
    CHECK(all.count() == 5000);
    CHECK(all.get(0)->remote_uri == "sip:5010@h");
    CHECK(all.get(4999)->remote_uri == "sip:11@h");
}

TEST_CASE("history store: newest-first paging, ids never reused, delete and clear") {
    auto db = storage::open_and_migrate(":memory:");
    HistoryStore store(*db);
    for (int i = 1; i <= 12; ++i) store.insert(sample_row(i));
    REQUIRE(store.count() == 12);
    for (uint32_t offset = 0; offset < 12; ++offset) {
        const auto row = store.get(offset);
        REQUIRE(row);
        CHECK(row->remote_uri == "sip:" + std::to_string(12 - offset) + "@h");
        if (offset > 0) CHECK(row->id < store.get(offset - 1)->id);
    }
    CHECK_FALSE(store.get(12));

    const int64_t id = store.get(3)->id;
    CHECK(store.erase(id));
    CHECK_FALSE(store.erase(id));
    CHECK(store.count() == 11);

    const int64_t newest = store.get(0)->id;
    CHECK(store.clear() == 11);
    CHECK(store.clear() == 0);
    CHECK(store.count() == 0);
    CHECK(store.insert(sample_row(99)) > newest);  // AUTOINCREMENT: no reuse after clear
}

TEST_CASE("history store: list matches get across offsets, limits and empty boundaries") {
    auto db = storage::open_and_migrate(":memory:");
    HistoryStore store(*db);
    for (int i = 1; i <= 15; ++i) {
        HistoryRow row = sample_row(i);
        row.direction = (i % 2 == 0) ? DG_DIR_INCOMING : DG_DIR_OUTGOING;
        row.answered = (i % 3 == 0) ? 1 : 0;
        row.missed = (row.direction == DG_DIR_INCOMING && !row.answered) ? 1 : 0;
        row.srtp = (i % 2 == 0) ? 1 : 0;
        row.end_sip_status = row.answered ? 200 : 487;
        row.answered_at = row.answered ? row.started_at + 100 : 0;
        row.duration_ms = row.answered ? 900 : 0;
        row.remote_display = "Caller " + std::to_string(i);
        row.account_uuid = (i % 2 == 0) ? "11111111-2222-4333-8444-555555555555" : "";
        row.end_reason = row.answered ? "OK" : "Request Terminated";
        row.codec = row.answered ? "opus/48000" : "";
        store.insert(row);
    }

    const auto all = store.list(0, 15);
    REQUIRE(all.size() == 15);
    for (uint32_t i = 0; i < 15; ++i) {
        const auto single = store.get(i);
        REQUIRE(single);
        CHECK(all[i].id == single->id);
        CHECK(all[i].account_uuid == single->account_uuid);
        CHECK(all[i].account_label == single->account_label);
        CHECK(all[i].direction == single->direction);
        CHECK(all[i].remote_uri == single->remote_uri);
        CHECK(all[i].remote_display == single->remote_display);
        CHECK(all[i].started_at == single->started_at);
        CHECK(all[i].answered_at == single->answered_at);
        CHECK(all[i].ended_at == single->ended_at);
        CHECK(all[i].duration_ms == single->duration_ms);
        CHECK(all[i].end_sip_status == single->end_sip_status);
        CHECK(all[i].end_reason == single->end_reason);
        CHECK(all[i].answered == single->answered);
        CHECK(all[i].missed == single->missed);
        CHECK(all[i].srtp == single->srtp);
        CHECK(all[i].codec == single->codec);
    }

    const auto page1 = store.list(0, 5);
    const auto page2 = store.list(5, 5);
    const auto page3 = store.list(10, 10);
    REQUIRE(page1.size() == 5);
    REQUIRE(page2.size() == 5);
    REQUIRE(page3.size() == 5);
    CHECK(page1.front().remote_uri == "sip:15@h");
    CHECK(page2.front().remote_uri == "sip:10@h");
    CHECK(page3.back().remote_uri == "sip:1@h");

    CHECK(store.list(15, 5).empty());
    CHECK(store.list(100, 5).empty());
    CHECK(store.list(0, 0).empty());
}

TEST_CASE("history store: list avoids per-row quadratic offset scans") {
    auto db = storage::open_and_migrate(":memory:");
    HistoryStore store(*db);
    constexpr uint32_t kRows = 5000;
    for (uint32_t i = 1; i <= kRows; ++i) store.insert(sample_row(static_cast<int>(i)));
    REQUIRE(store.count() == kRows);

    const auto t0 = std::chrono::steady_clock::now();
    std::vector<int64_t> single_ids;
    single_ids.reserve(kRows);
    for (uint32_t i = 0; i < kRows; ++i) {
        const auto row = store.get(i);
        REQUIRE(row);
        single_ids.push_back(row->id);
    }
    const auto t1 = std::chrono::steady_clock::now();
    const auto batched = store.list(0, kRows);
    const auto t2 = std::chrono::steady_clock::now();

    REQUIRE(batched.size() == kRows);
    for (uint32_t i = 0; i < kRows; ++i) CHECK(batched[i].id == single_ids[i]);

    const auto single_ns = std::chrono::duration_cast<std::chrono::nanoseconds>(t1 - t0).count();
    const auto list_ns = std::chrono::duration_cast<std::chrono::nanoseconds>(t2 - t1).count();
    MESSAGE("5000 rows: get loop = " << (single_ns / 1e6) << " ms, list = " << (list_ns / 1e6) << " ms");
    // A single range scan is >10x faster in Debug/ASan (>30x in Release) than N offset scans;
    // 4x reliably catches any regression to per-row offset queries without flaking on slow CI runners.
    CHECK(list_ns * 4 < single_ns);
}

// ---- through the C ABI ---------------------------------------------------------------

namespace {

struct HistEngine {
    dgtest::TempDir dir;
    dgtest::EventLog log;
    dg_engine* h = nullptr;
    std::string path;
    dg_account_id account = 0;

    explicit HistEngine(const char* uuid = nullptr) : path(dir.path + "/history.db") {
        dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &log);
        c.db_path = path.c_str();
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
        dg_account_config a = dgtest::account_config("tester", "127.0.0.1:1");
        a.transport = DG_TRANSPORT_TCP;  // refused at once: a fast failing call
        a.uuid = uuid;
        REQUIRE(dg_account_add(h, &a, &account) == DG_OK);
    }
    ~HistEngine() { stop(); }
    void stop() {
        if (!h) return;
        CHECK(dg_engine_destroy(h) == DG_OK);
        h = nullptr;
    }

    dg_call_id failing_call(const char* destination) {
        dg_call_id id = 0;
        REQUIRE(dg_call_make(h, account, destination, &id) == DG_OK);
        REQUIRE(log.wait_call_state(id, DG_CALL_ENDED));
        return id;
    }
    uint32_t count() {
        uint32_t n = 0;
        REQUIRE(dg_history_count(h, &n) == DG_OK);
        return n;
    }
    dg_history_entry entry(uint32_t offset) {
        dg_history_entry e{};
        e.struct_size = sizeof(e);
        REQUIRE(dg_history_get(h, offset, &e) == DG_OK);
        return e;
    }
    size_t changed_events() {
        size_t n = 0;
        for (const auto& e : log.snapshot()) n += e.type == DG_EVENT_HISTORY_CHANGED ? 1 : 0;
        return n;
    }
    bool wait_changed(size_t at_least) {
        for (int i = 0; i < 200; ++i) {
            if (changed_events() >= at_least) return true;
            std::this_thread::sleep_for(50ms);
        }
        return false;
    }
};

} // namespace

TEST_CASE("history: a call to an unreachable destination produces exactly one row with the failure status") {
    HistEngine e("11111111-2222-4333-8444-555555555555");
    const dg_call_id id = e.failing_call("100");
    REQUIRE(e.wait_changed(1));
    (void)id;
    REQUIRE(e.count() == 1);
    const dg_history_entry row = e.entry(0);
    MESSAGE("end status " << row.end_sip_status << " reason '" << row.end_reason << "'");
    CHECK(row.struct_size == sizeof(dg_history_entry));
    CHECK(row.direction == DG_DIR_OUTGOING);
    CHECK(row.answered == 0);
    CHECK(row.missed == 0);
    CHECK(row.answered_at == 0);
    CHECK(row.duration_ms == 0);
    CHECK(row.end_sip_status >= 300);  // the failure (e.g. 503 / 408), never 0 or 2xx
    CHECK(std::string(row.remote_uri).find("sip:100@127.0.0.1") == 0);
    CHECK(std::string(row.account_label) == "tester@127.0.0.1:1");
    CHECK(std::string(row.account_uuid) == "11111111-2222-4333-8444-555555555555");
    CHECK(row.started_at > 0);
    CHECK(row.ended_at >= row.started_at);
    CHECK(row.id > 0);

    // The engine shutdown ends no further calls: still one row afterwards.
    const std::string path = e.path;
    e.stop();
    auto db = storage::open_and_migrate(path);
    auto s = db->prepare("SELECT count(*) FROM call_history");
    REQUIRE(s.step());
    CHECK(s.column_int64(0) == 1);
}

TEST_CASE("history: calls still ringing at engine shutdown are recorded once") {
    HistEngine e;
    dg_account_config udp = dgtest::account_config("udp-user", "127.0.0.1:1");  // black hole: stays DIALING
    dg_account_id acc = 0;
    REQUIRE(dg_account_add(e.h, &udp, &acc) == DG_OK);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, "100", &id) == DG_OK);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_DIALING));
    const std::string path = e.path;
    e.stop();
    auto db = storage::open_and_migrate(path);
    auto s = db->prepare("SELECT count(*), min(answered), min(end_sip_status) FROM call_history");
    REQUIRE(s.step());
    CHECK(s.column_int64(0) == 1);
    CHECK(s.column_int64(1) == 0);
}

TEST_CASE("history: paging, DG_EVENT_HISTORY_CHANGED, delete and clear through the ABI") {
    HistEngine e;
    for (int i = 0; i < 3; ++i) {
        e.failing_call(("10" + std::to_string(i)).c_str());
        REQUIRE(e.wait_changed(static_cast<size_t>(i) + 1));
    }
    REQUIRE(e.count() == 3);
    CHECK(std::string(e.entry(0).remote_uri).find("sip:102@") == 0);  // newest first
    CHECK(std::string(e.entry(2).remote_uri).find("sip:100@") == 0);
    dg_history_entry out{};
    out.struct_size = sizeof(out);
    CHECK(dg_history_get(e.h, 3, &out) == DG_ERR_NOT_FOUND);

    // struct_size smaller than ours: only that prefix is written, struct_size preserved.
    const uint32_t small = static_cast<uint32_t>(offsetof(dg_history_entry, id));
    unsigned char buffer[sizeof(dg_history_entry)];
    std::memset(buffer, 0xAA, sizeof(buffer));
    std::memcpy(buffer, &small, sizeof(small));
    REQUIRE(dg_history_get(e.h, 0, reinterpret_cast<dg_history_entry*>(buffer)) == DG_OK);
    dg_history_entry view;
    std::memcpy(&view, buffer, sizeof(view));
    CHECK(view.struct_size == small);
    CHECK(view.end_sip_status >= 300);
    for (size_t i = small; i < sizeof(buffer); ++i) REQUIRE(buffer[i] == 0xAA);
    dg_history_entry tiny{};
    tiny.struct_size = 1;
    CHECK(dg_history_get(e.h, 0, &tiny) == DG_ERR_INVALID_ARG);
    CHECK(dg_history_get(e.h, 0, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_history_count(e.h, nullptr) == DG_ERR_INVALID_ARG);

    const size_t events_before = e.changed_events();
    const int64_t middle = e.entry(1).id;
    CHECK(dg_history_delete(e.h, middle) == DG_OK);
    CHECK(e.wait_changed(events_before + 1));
    CHECK(e.count() == 2);
    CHECK(dg_history_delete(e.h, middle) == DG_ERR_NOT_FOUND);
    CHECK(e.changed_events() == events_before + 1);  // a failed delete changes nothing

    CHECK(dg_history_clear(e.h) == DG_OK);
    CHECK(e.wait_changed(events_before + 2));
    CHECK(e.count() == 0);
    CHECK(dg_history_clear(e.h) == DG_OK);  // empty: fine, no event
    CHECK(dg_history_get(e.h, 0, &out) == DG_ERR_NOT_FOUND);
    std::this_thread::sleep_for(100ms);
    CHECK(e.changed_events() == events_before + 2);
}

TEST_CASE("history: dg_history_list parity, boundaries, truncated struct_size and validation") {
    HistEngine e("11111111-2222-4333-8444-555555555555");
    for (int i = 0; i < 3; ++i) {
        e.failing_call(("20" + std::to_string(i)).c_str());
        REQUIRE(e.wait_changed(static_cast<size_t>(i) + 1));
    }
    REQUIRE(e.count() == 3);

    // Exact field-by-field parity with dg_history_get for all 3 rows.
    std::vector<dg_history_entry> batch(5);
    for (auto& slot : batch) slot.struct_size = sizeof(dg_history_entry);
    uint32_t count = 99;
    REQUIRE(dg_history_list(e.h, 0, static_cast<uint32_t>(batch.size()), batch.data(), sizeof(dg_history_entry),
                            &count) == DG_OK);
    REQUIRE(count == 3);
    for (uint32_t i = 0; i < count; ++i) {
        const dg_history_entry single = e.entry(i);
        CHECK(batch[i].struct_size == single.struct_size);
        CHECK(batch[i].direction == single.direction);
        CHECK(batch[i].answered == single.answered);
        CHECK(batch[i].missed == single.missed);
        CHECK(batch[i].srtp == single.srtp);
        CHECK(batch[i].end_sip_status == single.end_sip_status);
        CHECK(batch[i].id == single.id);
        CHECK(batch[i].started_at == single.started_at);
        CHECK(batch[i].answered_at == single.answered_at);
        CHECK(batch[i].ended_at == single.ended_at);
        CHECK(batch[i].duration_ms == single.duration_ms);
        CHECK(std::string(batch[i].remote_uri) == std::string(single.remote_uri));
        CHECK(std::string(batch[i].remote_display) == std::string(single.remote_display));
        CHECK(std::string(batch[i].account_uuid) == std::string(single.account_uuid));
        CHECK(std::string(batch[i].account_label) == std::string(single.account_label));
        CHECK(std::string(batch[i].end_reason) == std::string(single.end_reason));
        CHECK(std::string(batch[i].codec) == std::string(single.codec));
    }

    // Partial slice, offset >= count, and capacity == 0.
    dg_history_entry one{};
    one.struct_size = sizeof(one);
    REQUIRE(dg_history_list(e.h, 1, 1, &one, sizeof(one), &count) == DG_OK);
    CHECK(count == 1);
    CHECK(one.id == e.entry(1).id);

    count = 99;
    REQUIRE(dg_history_list(e.h, 3, 5, batch.data(), sizeof(dg_history_entry), &count) == DG_OK);
    CHECK(count == 0);

    count = 99;
    REQUIRE(dg_history_list(e.h, 0, 0, nullptr, sizeof(dg_history_entry), &count) == DG_OK);
    CHECK(count == 0);

    // Truncated struct_size with custom entry_stride: only prefix written, struct_size & padding preserved.
    const uint32_t small = static_cast<uint32_t>(offsetof(dg_history_entry, id));
    const uint32_t stride = small + 8;
    std::vector<unsigned char> raw(3 * stride, 0xAA);
    for (size_t i = 0; i < 3; ++i) {
        std::memcpy(raw.data() + i * stride, &small, sizeof(small));
    }
    count = 0;
    REQUIRE(dg_history_list(e.h, 0, 3, reinterpret_cast<dg_history_entry*>(raw.data()), stride, &count) == DG_OK);
    REQUIRE(count == 3);
    for (size_t i = 0; i < 3; ++i) {
        dg_history_entry view{};
        std::memcpy(&view, raw.data() + i * stride, small);
        CHECK(view.struct_size == small);
        CHECK(view.end_sip_status >= 300);
        for (size_t b = small; b < stride; ++b) {
            REQUIRE(raw[i * stride + b] == 0xAA);
        }
    }

    // Argument validation.
    CHECK(dg_history_list(e.h, 0, 1, &one, sizeof(one), nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_history_list(e.h, 0, 1, nullptr, sizeof(one), &count) == DG_ERR_INVALID_ARG);
    CHECK(dg_history_list(e.h, 0, 1, &one, 0, &count) == DG_ERR_INVALID_ARG);
    CHECK(dg_history_list(e.h, 0, 0, nullptr, 0, &count) == DG_ERR_INVALID_ARG);
    CHECK(dg_history_list(e.h, 0, 1, &one, sizeof(uint32_t) - 1, &count) == DG_ERR_INVALID_ARG);

    dg_history_entry bad{};
    bad.struct_size = 1;
    CHECK(dg_history_list(e.h, 0, 1, &bad, sizeof(bad), &count) == DG_ERR_INVALID_ARG);
    bad.struct_size = sizeof(bad) + 4;
    CHECK(dg_history_list(e.h, 0, 1, &bad, sizeof(bad), &count) == DG_ERR_INVALID_ARG);

    std::vector<dg_history_entry> mixed(3);
    mixed[0].struct_size = sizeof(dg_history_entry);
    mixed[1].struct_size = 2;  // invalid on second slot
    mixed[2].struct_size = sizeof(dg_history_entry);
    CHECK(dg_history_list(e.h, 0, 3, mixed.data(), sizeof(dg_history_entry), &count) == DG_ERR_INVALID_ARG);
}

TEST_CASE("history: deleted entries are removed from the database and WAL files") {
    HistEngine e;
    const std::string marker = "zzmarker7731qq";
    e.failing_call(("sip:" + marker + "@127.0.0.1:1").c_str());
    REQUIRE(e.wait_changed(1));
    auto contains = [&](const std::string& needle) {
        return read_file(e.path).find(needle) != std::string::npos ||
               read_file(e.path + "-wal").find(needle) != std::string::npos;
    };
    auto wait_gone = [&](const std::string& needle) {
        const auto deadline = std::chrono::steady_clock::now() + 2000ms;
        while (std::chrono::steady_clock::now() < deadline) {
            if (!contains(needle)) return true;
            std::this_thread::sleep_for(20ms);
        }
        return !contains(needle);
    };
    CHECK(contains(marker));  // sanity: the grep can see recorded data
    CHECK(dg_history_delete(e.h, e.entry(0).id) == DG_OK);
    CHECK(wait_gone(marker));

    e.failing_call(("sip:" + marker + "b@127.0.0.1:1").c_str());
    REQUIRE(e.wait_changed(3));
    CHECK(contains(marker + "b"));
    CHECK(dg_history_clear(e.h) == DG_OK);
    CHECK(wait_gone(marker + "b"));
    e.stop();
    CHECK(read_file(e.path).find(marker) == std::string::npos);
}

// ---- live: one call against the Asterisk test server (gated) ---------------------------

TEST_CASE("live history: echo call 600 for about a second records one answered row") {
    const char* server = std::getenv("DRINGG_IT_SERVER");
    const char* password = std::getenv("DRINGG_IT_PASSWORD_1001");
    if (!server || !*server || !password || !*password) {
        MESSAGE("DRINGG_IT_SERVER / DRINGG_IT_PASSWORD_1001 not set: live test skipped");
        return;
    }
    dgtest::TempDir dir;
    dgtest::EventLog log;
    dg_engine* h = nullptr;
    const std::string path = dir.path + "/live.db";
    dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &log);
    c.db_path = path.c_str();
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    dg_account_config a = dgtest::account_config("1001", server);
    a.password = password;
    a.register_on_add = 1;
    a.uuid = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee";
    dg_account_id acc = 0;
    REQUIRE(dg_account_add(h, &a, &acc) == DG_OK);
    REQUIRE(log.wait_reg(acc, DG_REG_REGISTERED));

    dg_call_id call = 0;
    REQUIRE(dg_call_make(h, acc, "600", &call) == DG_OK);
    REQUIRE(log.wait_call_state(call, DG_CALL_ACTIVE));
    REQUIRE(log.wait_media(call, DG_MEDIA_ACTIVE, 0));
    std::this_thread::sleep_for(1000ms);
    CHECK(dg_call_hangup(h, call, 0) == DG_OK);
    REQUIRE(log.wait_call_state(call, DG_CALL_ENDED));

    uint32_t n = 0;
    REQUIRE(dg_history_count(h, &n) == DG_OK);
    REQUIRE(n == 1);
    dg_history_entry row{};
    row.struct_size = sizeof(row);
    REQUIRE(dg_history_get(h, 0, &row) == DG_OK);
    MESSAGE("row: duration " << row.duration_ms << " ms, codec " << row.codec << ", status " << row.end_sip_status);
    CHECK(row.direction == DG_DIR_OUTGOING);
    CHECK(row.answered == 1);
    CHECK(row.missed == 0);
    CHECK(row.duration_ms >= 800);
    CHECK(row.duration_ms <= 4000);
    CHECK(row.answered_at >= row.started_at);
    CHECK(row.ended_at >= row.answered_at);
    CHECK(std::string(row.codec).size() > 0);
    CHECK(std::string(row.remote_uri).find("sip:600@") == 0);
    CHECK(std::string(row.account_uuid) == "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee");
    CHECK(std::string(row.account_label).find("1001@") == 0);
    CHECK(row.end_sip_status == 200);
    CHECK(dg_engine_destroy(h) == DG_OK);
    // The password must not be in the file.
    CHECK(read_file(path).find(password) == std::string::npos);
    CHECK(read_file(path + "-wal").find(password) == std::string::npos);
}
