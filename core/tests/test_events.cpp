#include <doctest/doctest.h>

#include "test_support.hpp"

#include "engine.hpp"

#include <atomic>
#include <chrono>
#include <mutex>
#include <string>
#include <thread>
#include <vector>

namespace {

struct Recorded {
    dg_event_type type;
    dg_call_id call_id;
    int32_t sip_status;
    bool remote_uri_null;
    std::string remote_uri;
    bool reason_null;
    bool codec_null;
    uint32_t struct_size;
};

struct Recorder {
    std::mutex mutex;
    std::vector<Recorded> events;
    std::atomic<int> count{0};
    std::chrono::milliseconds delay{0};

    static void DG_CALL callback(const dg_event* ev, void* user_data) {
        auto* self = static_cast<Recorder*>(user_data);
        if (self->delay.count() > 0) std::this_thread::sleep_for(self->delay);
        Recorded r{ev->type,
                   ev->call_id,
                   ev->sip_status,
                   ev->remote_uri == nullptr,
                   ev->remote_uri ? ev->remote_uri : "",
                   ev->reason == nullptr,
                   ev->codec == nullptr,
                   ev->struct_size};
        {
            std::lock_guard<std::mutex> lock(self->mutex);
            self->events.push_back(std::move(r));
        }
        self->count++;
    }
};

dringg::Event call_event(int i) {
    dringg::Event ev;
    ev.type = DG_EVENT_CALL_STATE;
    ev.call_id = i;
    ev.sip_status = 100 + i;
    std::string uri = "sip:user" + std::to_string(i) + "@example.com";
    ev.remote_uri = uri;  // the core owns its copy
    return ev;
}

void wait_for(const std::atomic<int>& counter, int expected) {
    const auto deadline = std::chrono::steady_clock::now() + std::chrono::seconds(10);
    while (counter.load() < expected && std::chrono::steady_clock::now() < deadline) {
        std::this_thread::sleep_for(std::chrono::milliseconds(1));
    }
}

} // namespace

TEST_CASE("events are delivered serially, in order, with owned string copies") {
    Recorder rec;
    dg_engine_config c = dgtest::base_config(&Recorder::callback, &rec);
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);

    constexpr int kFromEngine = 300;
    constexpr int kFromCaller = 300;
    // First batch posted from engine-thread code (as account/call managers will).
    REQUIRE(engine->impl.run_on_engine([&]() -> dg_status {
        for (int i = 1; i <= kFromEngine; ++i) engine->impl.post_event(call_event(i));
        return DG_OK;
    }) == DG_OK);
    for (int i = kFromEngine + 1; i <= kFromEngine + kFromCaller; ++i) {
        CHECK(engine->impl.post_event(call_event(i)));
    }
    dringg::Event null_strings;
    null_strings.type = DG_EVENT_DTMF;
    null_strings.call_id = 9999;
    null_strings.dtmf_digit = '5';
    engine->impl.post_event(null_strings);

    wait_for(rec.count, kFromEngine + kFromCaller + 1);
    REQUIRE(dg_engine_destroy(engine) == DG_OK);

    std::lock_guard<std::mutex> lock(rec.mutex);
    REQUIRE(rec.events.size() == static_cast<size_t>(kFromEngine + kFromCaller + 1));
    for (int i = 1; i <= kFromEngine + kFromCaller; ++i) {
        const Recorded& r = rec.events[static_cast<size_t>(i - 1)];
        CHECK(r.type == DG_EVENT_CALL_STATE);
        CHECK(r.call_id == i);
        CHECK(r.sip_status == 100 + i);
        CHECK(!r.remote_uri_null);
        CHECK(r.remote_uri == "sip:user" + std::to_string(i) + "@example.com");
        CHECK(r.reason_null);
        CHECK(r.codec_null);
        CHECK(r.struct_size == sizeof(dg_event));
    }
    const Recorded& last = rec.events.back();
    CHECK(last.type == DG_EVENT_DTMF);
    CHECK(last.remote_uri_null);
}

TEST_CASE("destroy drains queued events and no callback fires after it returns") {
    Recorder rec;
    rec.delay = std::chrono::milliseconds(2);
    dg_engine_config c = dgtest::base_config(&Recorder::callback, &rec);
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);

    constexpr int kEvents = 50;
    for (int i = 1; i <= kEvents; ++i) engine->impl.post_event(call_event(i));
    REQUIRE(dg_engine_destroy(engine) == DG_OK);

    const int at_return = rec.count.load();
    CHECK(at_return == kEvents);
    std::this_thread::sleep_for(std::chrono::milliseconds(100));
    CHECK(rec.count.load() == at_return);
}

namespace {
struct Reentrant {
    std::atomic<dg_engine*> engine{nullptr};
    std::atomic<int> api_status{-1};
    std::atomic<int> destroy_status{-1};
    std::atomic<int> done{0};

    static void DG_CALL callback(const dg_event*, void* user_data) {
        auto* self = static_cast<Reentrant*>(user_data);
        dg_engine* e = self->engine.load();
        self->api_status = dg_engine_handle_network_change(e);  // posts and waits: allowed
        self->destroy_status = dg_engine_destroy(e);            // refused on the event thread
        self->done++;
    }
};
} // namespace

TEST_CASE("event callback may call the API but not dg_engine_destroy") {
    Reentrant state;
    dg_engine_config c = dgtest::base_config(&Reentrant::callback, &state);
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
    state.engine = engine;

    dringg::Event ev;
    ev.type = DG_EVENT_REG_STATE;
    ev.account_id = 1;
    engine->impl.post_event(ev);
    wait_for(state.done, 1);

    CHECK(state.api_status == DG_OK);
    CHECK(state.destroy_status == DG_ERR_INVALID_STATE);
    CHECK(dg_engine_destroy(engine) == DG_OK);
}
