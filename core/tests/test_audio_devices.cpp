// CORE-034: audio device enumeration, selection and refresh.
// Pure helpers run against fake device lists; the ABI tests run with the null
// audio device (no sound device is ever opened); the real-device tests are
// gated on DRINGG_AUDIO_TESTS=1.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "audio_devices.hpp"
#include "engine.hpp"

#include <pjsua2.hpp>

#include <cstdlib>
#include <cstring>
#include <string>
#include <vector>

using namespace dringg;

namespace {

AudioDeviceEntry dev(int32_t id, const char* name, const char* driver, int in, int out, bool def_in = false,
                     bool def_out = false) {
    AudioDeviceEntry e;
    e.id = id;
    e.name = name;
    e.driver = driver;
    e.input_channels = in;
    e.output_channels = out;
    e.default_input = def_in;
    e.default_output = def_out;
    return e;
}

AudioDeviceList fake_list() {
    return {dev(0, "Built-in Mic", "CoreAudio", 1, 0, true, false),
            dev(1, "Built-in Speakers", "CoreAudio", 0, 2, false, true),
            dev(2, "USB Headset", "CoreAudio", 1, 2)};
}

struct EngineFixture {
    dg_engine* engine = nullptr;
    dgtest::EventLog events;
    explicit EngineFixture(int null_audio = 1) {
        dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &events);
        c.null_audio = null_audio;
        REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
    }
    ~EngineFixture() { CHECK(dg_engine_destroy(engine) == DG_OK); }
    size_t changed_events() {
        size_t n = 0;
        for (const auto& e : events.snapshot()) n += e.type == DG_EVENT_AUDIO_DEVICES_CHANGED ? 1 : 0;
        return n;
    }
};

bool gated() {
    const char* v = std::getenv("DRINGG_AUDIO_TESTS");
    return v && std::string(v) == "1";
}

} // namespace

// ---- pure helpers ---------------------------------------------------------

#if defined(_WIN32)
TEST_CASE("WMME device names are decoded before UTF-8 sanitising") {
    // The French Remote Desktop output name uses a CP-1252 curly apostrophe.
    const std::string raw = "Sortie audio de l\x92ordinateur di";
    const std::string expected = "Sortie audio de l\xE2\x80\x99ordinateur di";
    CHECK(audio::sanitize_utf8(audio::wmme_name_utf8(raw, 1252), 128) == expected);
    CHECK(audio::wmme_name_utf8("Haut-parleurs int\xE9gr\xE9s", 1252) == "Haut-parleurs int\xC3\xA9gr\xC3\xA9s");
    CHECK(audio::wmme_name_utf8("Wave mapper", 1252) == "Wave mapper");
    CHECK(audio::wmme_name_utf8("", 1252).empty());
    // Use the declared code page even when ANSI bytes happen to look like UTF-8.
    CHECK(audio::wmme_name_utf8("\xC3\xA9", 1252) == "\xC3\x83\xC2\xA9");
    CHECK(audio::wmme_name_utf8("\x83\x7D\x83\x43\x83\x4E", 932) == "\xE3\x83\x9E\xE3\x82\xA4\xE3\x82\xAF");
    // Windows can also have UTF-8 configured as its ANSI code page.
    CHECK(audio::wmme_name_utf8(expected, 65001) == expected);
    // The existing ABI length bound must still avoid splitting converted text.
    CHECK(audio::sanitize_utf8(audio::wmme_name_utf8("ab\x92", 1252), 5) == "ab");
    CHECK(audio::sanitize_utf8(audio::wmme_name_utf8("ab\x92", 1252), 6) == "ab\xE2\x80\x99");
}
#endif

TEST_CASE("sanitize_utf8 truncates on a code-point boundary") {
    // Each "é" is 2 bytes, "€" 3, the emoji 4.
    CHECK(audio::sanitize_utf8("abc", 128) == "abc");
    CHECK(audio::sanitize_utf8("abcdef", 4) == "abc");
    CHECK(audio::sanitize_utf8("\xC3\xA9\xC3\xA9\xC3\xA9", 6) == "\xC3\xA9\xC3\xA9");      // 5 bytes fit: 2 chars (4)
    CHECK(audio::sanitize_utf8("a\xE2\x82\xAC", 4) == "a");                              // euro needs 3 more bytes
    CHECK(audio::sanitize_utf8("a\xE2\x82\xAC", 5) == "a\xE2\x82\xAC");
    CHECK(audio::sanitize_utf8("\xF0\x9F\x8E\xA4mic", 4) == "");                         // emoji does not fit in 3
    CHECK(audio::sanitize_utf8("\xF0\x9F\x8E\xA4mic", 5) == "\xF0\x9F\x8E\xA4");
    CHECK(audio::sanitize_utf8("anything", 0).empty());
    CHECK(audio::sanitize_utf8("anything", 1).empty());

    const std::string long_name(300, '\xC3');  // never valid on its own
    for (size_t cap : {size_t{32}, size_t{128}}) {
        const std::string out = audio::sanitize_utf8(long_name + "x", cap);
        CHECK(out.size() <= cap - 1);
        CHECK(out.size() % 3 == 0);  // only whole U+FFFD
    }
    std::string multi;
    for (int i = 0; i < 100; ++i) multi += "\xE2\x82\xAC";  // 300 bytes
    const std::string cut = audio::sanitize_utf8(multi, 128);
    CHECK(cut.size() == 126);  // 42 whole code points
    CHECK(cut.size() % 3 == 0);
}

TEST_CASE("sanitize_utf8 replaces invalid sequences and control characters") {
    CHECK(audio::sanitize_utf8("a\xFF" "b", 16) == "a\xEF\xBF\xBD" "b");
    CHECK(audio::sanitize_utf8("\xC0\x80", 16) == "\xEF\xBF\xBD\xEF\xBF\xBD");            // overlong NUL
    CHECK(audio::sanitize_utf8("\xED\xA0\x80", 16) == "\xEF\xBF\xBD\xEF\xBF\xBD\xEF\xBF\xBD");  // surrogate
    CHECK(audio::sanitize_utf8("\xF4\x90\x80\x80", 16).find("\xF4") == std::string::npos);  // > U+10FFFF
    CHECK(audio::sanitize_utf8("a\xE2\x82", 16) == "a\xEF\xBF\xBD\xEF\xBF\xBD");           // truncated sequence
    CHECK(audio::sanitize_utf8("a\tb\nc\x7F", 16) == "a b c ");
}

TEST_CASE("selection is re-resolved by (name, driver) when indices shift") {
    AudioDeviceList before = fake_list();
    const AudioSelection cap = audio::key_of(before, 2);
    const AudioSelection play = audio::key_of(before, 2);
    REQUIRE(cap);

    // A new device appears in front: everything shifts by one.
    AudioDeviceList after;
    after.push_back(dev(0, "Monitor Speakers", "CoreAudio", 0, 2, false, false));
    for (AudioDeviceEntry e : before) {
        e.id += 1;
        after.push_back(e);
    }
    const audio::Reconciled r = audio::reconcile(after, cap, play);
    CHECK(r.capture_id == 3);
    CHECK(r.playback_id == 3);
    CHECK(r.capture);
    CHECK_FALSE(r.capture_fell_back);
    CHECK_FALSE(r.playback_fell_back);
}

TEST_CASE("the same name under another driver is a different device") {
    AudioDeviceList l = {dev(0, "Mic", "ALSA", 1, 0, true), dev(1, "Mic", "CoreAudio", 1, 0)};
    const AudioSelection sel = audio::key_of(l, 1);
    REQUIRE(sel);
    CHECK(audio::find_by_key(l, *sel, true) == 1);
    l.erase(l.begin() + 1);
    CHECK(audio::find_by_key(l, *sel, true) == -1);
}

TEST_CASE("identical names are told apart by ordinal") {
    AudioDeviceList l = {dev(0, "USB Mic", "CoreAudio", 1, 0, true), dev(1, "USB Mic", "CoreAudio", 1, 0)};
    const AudioSelection second = audio::key_of(l, 1);
    REQUIRE(second);
    CHECK(second->ordinal == 1);
    CHECK(audio::find_by_key(l, *second, true) == 1);
}

TEST_CASE("a vanished selection falls back to the default and is cleared") {
    AudioDeviceList l = fake_list();
    const AudioSelection headset = audio::key_of(l, 2);
    l.erase(l.begin() + 2);  // headset unplugged
    const audio::Reconciled r = audio::reconcile(l, headset, std::nullopt);
    CHECK(r.capture_fell_back);
    CHECK_FALSE(r.playback_fell_back);
    CHECK_FALSE(r.capture);               // selection cleared
    CHECK(r.capture_id == 0);             // default input
    CHECK(r.playback_id == 1);            // default output
}

TEST_CASE("a selection of the wrong direction does not resolve") {
    AudioDeviceList l = fake_list();
    const AudioSelection speakers = audio::key_of(l, 1);  // output only
    const audio::Reconciled r = audio::reconcile(l, speakers, std::nullopt);
    CHECK(r.capture_fell_back);
    CHECK(r.capture_id == 0);
}

TEST_CASE("an empty list resolves to no device and no fallback") {
    const audio::Reconciled r = audio::reconcile({}, std::nullopt, std::nullopt);
    CHECK(r.capture_id == -1);
    CHECK(r.playback_id == -1);
    CHECK_FALSE(r.capture_fell_back);
    CHECK(audio::default_id({}, true) == -1);
    CHECK_FALSE(audio::key_of({}, 0));
}

// ---- ABI with the null audio device ---------------------------------------

TEST_CASE_FIXTURE(EngineFixture, "full audio device name is untruncated and preserves the legacy ABI") {
    std::string name = "Sortie audio de l\xE2\x80\x99ordinateur distant - ";
    for (int i = 0; i < 100; ++i) name += "\xC3\xA9";
    name += " - USB";
    // Inject only the cached list on its owner thread: no hardware or microphone needed.
    REQUIRE(engine->impl.run_on_engine([&]() -> dg_status {
        auto& list = const_cast<AudioDeviceList&>(engine->impl.audio_devices()->list());
        list = {dev(0, name.c_str(), "WMME", 0, 2, false, true)};
        return DG_OK;
    }) == DG_OK);
    dg_audio_device d{};
    d.struct_size = sizeof(d);
    uint32_t required = 0;
    REQUIRE(dg_audio_device_get_full(engine, 0, &d, nullptr, 0, &required) == DG_OK);
    CHECK(required == name.size() + 1);
    CHECK(d.struct_size == sizeof(d));
    CHECK(std::string(d.name) == audio::sanitize_utf8(name, sizeof(d.name)));
    std::vector<char> buffer(required + 1, '!');
    d.id = 99;
    CHECK(dg_audio_device_get_full(engine, 0, &d, buffer.data(), required - 1, &required) == DG_ERR_LIMIT);
    CHECK(d.id == 99);
    CHECK(buffer.front() == '!');
    REQUIRE(dg_audio_device_get_full(engine, 0, &d, buffer.data(), required, &required) == DG_OK);
    CHECK(std::string(buffer.data()) == name);
    CHECK(buffer[required] == '!');
    CHECK(d.id == 0);
    CHECK(d.output_channels == 2);
    CHECK(d.is_default_output == 1);
    CHECK(dg_audio_device_get_full(engine, 1, &d, buffer.data(), required, &required) == DG_ERR_NOT_FOUND);
    CHECK(dg_audio_device_get_full(engine, 0, &d, nullptr, 1, &required) == DG_ERR_INVALID_ARG);
    CHECK(dg_audio_device_get_full(engine, 0, &d, nullptr, 0, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_audio_device_get_full(engine, 0, nullptr, nullptr, 0, &required) == DG_ERR_INVALID_ARG);
    CHECK(dg_audio_device_get_full(nullptr, 0, &d, nullptr, 0, &required) == DG_ERR_INVALID_ARG);
    d.struct_size = 2;
    CHECK(dg_audio_device_get_full(engine, 0, &d, nullptr, 0, &required) == DG_ERR_INVALID_ARG);
}

TEST_CASE_FIXTURE(EngineFixture, "count and get are consistent") {
    uint32_t count = 0;
    REQUIRE(dg_audio_device_count(engine, &count) == DG_OK);
    int defaults_in = 0, defaults_out = 0;
    for (uint32_t i = 0; i < count; ++i) {
        dg_audio_device d{};
        d.struct_size = sizeof(d);
        REQUIRE(dg_audio_device_get(engine, i, &d) == DG_OK);
        CHECK(d.struct_size == sizeof(d));
        CHECK(d.id == static_cast<int32_t>(i));
        CHECK(std::memchr(d.name, 0, sizeof(d.name)) != nullptr);
        CHECK(std::memchr(d.driver, 0, sizeof(d.driver)) != nullptr);
        CHECK(d.input_channels + d.output_channels > 0);
        defaults_in += d.is_default_input;
        defaults_out += d.is_default_output;
    }
    CHECK(defaults_in <= 1);
    CHECK(defaults_out <= 1);
    CHECK(dg_audio_device_count(engine, &count) == DG_OK);  // stable between calls
}

TEST_CASE_FIXTURE(EngineFixture, "out-of-range index is NOT_FOUND") {
    uint32_t count = 0;
    REQUIRE(dg_audio_device_count(engine, &count) == DG_OK);
    dg_audio_device d{};
    d.struct_size = sizeof(d);
    CHECK(dg_audio_device_get(engine, count, &d) == DG_ERR_NOT_FOUND);
    CHECK(dg_audio_device_get(engine, 0xFFFFFFFFu, &d) == DG_ERR_NOT_FOUND);
}

TEST_CASE_FIXTURE(EngineFixture, "NULL arguments are INVALID_ARG") {
    uint32_t count = 0;
    dg_audio_device d{};
    d.struct_size = sizeof(d);
    CHECK(dg_audio_device_count(nullptr, &count) == DG_ERR_INVALID_ARG);
    CHECK(dg_audio_device_count(engine, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_audio_device_get(nullptr, 0, &d) == DG_ERR_INVALID_ARG);
    CHECK(dg_audio_device_get(engine, 0, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_audio_set_devices(nullptr, -1, -1) == DG_ERR_INVALID_ARG);
    int32_t tmp = 0;
    CHECK(dg_audio_get_devices(nullptr, &tmp, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_audio_refresh_devices(nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_audio_get_devices(engine, nullptr, nullptr) == DG_OK);
    d.struct_size = 2;  // cannot even hold struct_size
    CHECK(dg_audio_device_get(engine, 0, &d) == DG_ERR_INVALID_ARG);
}

TEST_CASE_FIXTURE(EngineFixture, "a smaller caller struct is never written past its struct_size") {
    uint32_t count = 0;
    REQUIRE(dg_audio_device_count(engine, &count) == DG_OK);
    if (count == 0) return;  // nothing to copy on a machine without audio devices
    unsigned char buf[sizeof(dg_audio_device) + 16];
    std::memset(buf, 0xAB, sizeof(buf));
    const uint32_t small = offsetof(dg_audio_device, is_default_input);  // header fields only
    std::memcpy(buf, &small, sizeof(small));
    REQUIRE(dg_audio_device_get(engine, 0, reinterpret_cast<dg_audio_device*>(buf)) == DG_OK);
    uint32_t size_after = 0;
    std::memcpy(&size_after, buf, sizeof(size_after));
    CHECK(size_after == small);  // caller's struct_size preserved
    for (size_t i = small; i < sizeof(buf); ++i) CHECK(buf[i] == 0xAB);
    int32_t input_channels = 0;
    std::memcpy(&input_channels, buf + offsetof(dg_audio_device, input_channels), sizeof(input_channels));
    CHECK(input_channels >= 0);  // the 0xAB fill pattern is negative: the field was written
}

TEST_CASE_FIXTURE(EngineFixture, "invalid ids are rejected and change nothing") {
    uint32_t count = 0;
    REQUIRE(dg_audio_device_count(engine, &count) == DG_OK);
    CHECK(dg_audio_set_devices(engine, static_cast<int32_t>(count), -1) == DG_ERR_NOT_FOUND);
    CHECK(dg_audio_set_devices(engine, -1, static_cast<int32_t>(count)) == DG_ERR_NOT_FOUND);
    CHECK(dg_audio_set_devices(engine, 100000, -1) == DG_ERR_NOT_FOUND);
    CHECK(dg_audio_set_devices(engine, -2, -1) == DG_ERR_INVALID_ARG);
    CHECK(dg_audio_set_devices(engine, -1, -77) == DG_ERR_INVALID_ARG);
    CHECK(std::string(dg_last_error_message()).size() > 0);
    int32_t cap = 5, play = 5;
    REQUIRE(dg_audio_get_devices(engine, &cap, &play) == DG_OK);
    CHECK(cap == DG_AUDIO_DEVICE_DEFAULT);
    CHECK(play == DG_AUDIO_DEVICE_DEFAULT);
}

TEST_CASE_FIXTURE(EngineFixture, "selection round-trips through get_devices and remembers direction") {
    int32_t cap = 0, play = 0;
    REQUIRE(dg_audio_get_devices(engine, &cap, &play) == DG_OK);
    CHECK(cap == DG_AUDIO_DEVICE_DEFAULT);
    CHECK(play == DG_AUDIO_DEVICE_DEFAULT);
    CHECK(dg_audio_set_devices(engine, DG_AUDIO_DEVICE_DEFAULT, DG_AUDIO_DEVICE_DEFAULT) == DG_OK);

    uint32_t count = 0;
    REQUIRE(dg_audio_device_count(engine, &count) == DG_OK);
    int32_t in_id = -1, out_id = -1, out_only = -1;
    for (uint32_t i = 0; i < count; ++i) {
        dg_audio_device d{};
        d.struct_size = sizeof(d);
        REQUIRE(dg_audio_device_get(engine, i, &d) == DG_OK);
        if (d.input_channels > 0 && in_id < 0) in_id = d.id;
        if (d.output_channels > 0 && out_id < 0) out_id = d.id;
        if (d.input_channels == 0 && out_only < 0) out_only = d.id;
    }
    if (in_id >= 0 && out_id >= 0) {
        CHECK(dg_audio_set_devices(engine, in_id, out_id) == DG_OK);
        REQUIRE(dg_audio_get_devices(engine, &cap, &play) == DG_OK);
        CHECK(cap == in_id);
        CHECK(play == out_id);
        CHECK(dg_audio_get_devices(engine, &cap, nullptr) == DG_OK);
        // A rejected set leaves the selection alone.
        CHECK(dg_audio_set_devices(engine, in_id, static_cast<int32_t>(count)) == DG_ERR_NOT_FOUND);
        REQUIRE(dg_audio_get_devices(engine, &cap, &play) == DG_OK);
        CHECK(cap == in_id);
        CHECK(play == out_id);
        // Back to the default.
        CHECK(dg_audio_set_devices(engine, DG_AUDIO_DEVICE_DEFAULT, DG_AUDIO_DEVICE_DEFAULT) == DG_OK);
        REQUIRE(dg_audio_get_devices(engine, &cap, &play) == DG_OK);
        CHECK(cap == DG_AUDIO_DEVICE_DEFAULT);
    }
    if (out_only >= 0) {
        CHECK(dg_audio_set_devices(engine, out_only, -1) == DG_ERR_INVALID_ARG);  // output-only as capture
    }
}

TEST_CASE_FIXTURE(EngineFixture, "null audio keeps the null device open regardless of the selection") {
    uint32_t count = 0;
    REQUIRE(dg_audio_device_count(engine, &count) == DG_OK);
    if (count > 0) {
        int32_t id = -1;
        for (uint32_t i = 0; i < count && id < 0; ++i) {
            dg_audio_device d{};
            d.struct_size = sizeof(d);
            REQUIRE(dg_audio_device_get(engine, i, &d) == DG_OK);
            if (d.output_channels > 0) id = d.id;
        }
        if (id >= 0) CHECK(dg_audio_set_devices(engine, -1, id) == DG_OK);
    }
    bool null_dev = false;
    REQUIRE(engine->impl.run_on_engine([&]() -> dg_status {
        null_dev = engine->impl.endpoint().audDevManager().getPlaybackDev() == PJSUA_SND_NULL_DEV;
        return DG_OK;
    }) == DG_OK);
    CHECK(null_dev);
}

TEST_CASE_FIXTURE(EngineFixture, "refresh with nothing changed is safe and silent") {
    for (int i = 0; i < 3; ++i) CHECK(dg_audio_refresh_devices(engine) == DG_OK);
    uint32_t count = 0;
    CHECK(dg_audio_device_count(engine, &count) == DG_OK);
    // Round trip through the engine so queued events are flushed to the event thread.
    CHECK(dg_audio_refresh_devices(engine) == DG_OK);
    CHECK(changed_events() == 0);
}

// ---- real devices (DRINGG_AUDIO_TESTS=1) ---------------------------------

TEST_CASE("real devices: enumerate, flag defaults, select every output, clean destroy") {
    if (!gated()) return;  // skipped: set DRINGG_AUDIO_TESTS=1 to run
    EngineFixture f(0);
    uint32_t count = 0;
    REQUIRE(dg_audio_device_count(f.engine, &count) == DG_OK);
    REQUIRE(count >= 1);

    bool default_in = false, default_out = false;
    std::vector<int32_t> outputs, inputs;
    for (uint32_t i = 0; i < count; ++i) {
        dg_audio_device d{};
        d.struct_size = sizeof(d);
        REQUIRE(dg_audio_device_get(f.engine, i, &d) == DG_OK);
        MESSAGE("device " << d.id << ": " << d.name << " [" << d.driver << "] in=" << d.input_channels
                          << " out=" << d.output_channels << " defIn=" << d.is_default_input
                          << " defOut=" << d.is_default_output);
        default_in = default_in || d.is_default_input;
        default_out = default_out || d.is_default_output;
        if (d.output_channels > 0) outputs.push_back(d.id);
        if (d.input_channels > 0) inputs.push_back(d.id);
    }
    CHECK(default_in);
    CHECK(default_out);

    // The sound device is only opened with a call's media, so selection does not touch the microphone.
    bool sound_active = true;
    REQUIRE(f.engine->impl.run_on_engine([&]() -> dg_status {
        sound_active = f.engine->impl.endpoint().audDevManager().sndIsActive();
        return DG_OK;
    }) == DG_OK);
    CHECK_FALSE(sound_active);

    for (int32_t id : outputs) {
        const dg_status s = dg_audio_set_devices(f.engine, DG_AUDIO_DEVICE_DEFAULT, id);
        CHECK((s == DG_OK || s == DG_ERR_MEDIA));
        if (s != DG_OK) MESSAGE("select output " << id << " failed: " << dg_last_error_message());
    }
    CHECK(dg_audio_set_devices(f.engine, DG_AUDIO_DEVICE_DEFAULT, DG_AUDIO_DEVICE_DEFAULT) == DG_OK);
    if (!inputs.empty()) CHECK(dg_audio_set_devices(f.engine, inputs.front(), DG_AUDIO_DEVICE_DEFAULT) == DG_OK);
    CHECK(dg_audio_refresh_devices(f.engine) == DG_OK);
    CHECK(f.changed_events() == 0);  // nothing was plugged or unplugged
}
