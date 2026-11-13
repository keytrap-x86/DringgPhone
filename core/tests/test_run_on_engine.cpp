#include <doctest/doctest.h>

#include "test_support.hpp"

#include "engine.hpp"
#include "error.hpp"

#include <pjmedia/errno.h>
#include <pjsip/sip_errno.h>
#include <pjsua2.hpp>

#include <stdexcept>
#include <string>
#include <thread>
#include <vector>

namespace {

struct EngineFixture {
    dg_engine* engine = nullptr;
    EngineFixture() {
        dg_engine_config c = dgtest::base_config();
        REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
    }
    ~EngineFixture() { CHECK(dg_engine_destroy(engine) == DG_OK); }
    dringg::Engine& impl() { return engine->impl; }
};

std::string last_error() { return dg_last_error_message(); }

} // namespace

TEST_CASE_FIXTURE(EngineFixture, "tasks run on the engine thread") {
    CHECK(dringg::Engine::current() == nullptr);
    dringg::Engine* seen = nullptr;
    std::thread::id tid;
    CHECK(impl().run_on_engine([&]() -> dg_status {
        DG_ASSERT_ENGINE_THREAD();
        seen = dringg::Engine::current();
        tid = std::this_thread::get_id();
        (void)impl().endpoint();  // engine-thread-only accessor
        return DG_OK;
    }) == DG_OK);
    CHECK(seen == &impl());
    CHECK(tid != std::this_thread::get_id());
}

TEST_CASE_FIXTURE(EngineFixture, "per-caller ordering is preserved across concurrent callers") {
    constexpr int kThreads = 4;
    constexpr int kPerThread = 100;
    std::vector<std::pair<int, int>> order;  // engine-thread confined
    std::vector<std::thread> callers;
    std::vector<int> failures(kThreads, 0);
    for (int t = 0; t < kThreads; ++t) {
        callers.emplace_back([&, t] {
            for (int i = 0; i < kPerThread; ++i) {
                dg_status s = impl().run_on_engine([&order, t, i]() -> dg_status {
                    order.emplace_back(t, i);
                    return DG_OK;
                });
                if (s != DG_OK) failures[static_cast<size_t>(t)]++;
            }
        });
    }
    for (auto& th : callers) th.join();
    for (int f : failures) CHECK(f == 0);

    REQUIRE(order.size() == static_cast<size_t>(kThreads * kPerThread));
    std::vector<int> next(kThreads, 0);
    for (auto [t, i] : order) {
        CHECK(i == next[static_cast<size_t>(t)]);
        next[static_cast<size_t>(t)] = i + 1;
    }
}

TEST_CASE_FIXTURE(EngineFixture, "exceptions are mapped to dg_status with detail on the calling thread") {
    SUBCASE("pj::Error from SIP -> DG_ERR_SIP") {
        CHECK(impl().run_on_engine([]() -> dg_status {
            throw pj::Error(PJSIP_EINVALIDURI, "sipCall", "bad uri", __FILE__, __LINE__);
        }) == DG_ERR_SIP);
        CHECK(last_error().find("bad uri") != std::string::npos);
    }
    SUBCASE("pj::Error from media -> DG_ERR_MEDIA") {
        CHECK(impl().run_on_engine([]() -> dg_status {
            throw pj::Error(PJMEDIA_ERRNO_START + 1, "mediaCall", "codec trouble", __FILE__, __LINE__);
        }) == DG_ERR_MEDIA);
        CHECK(last_error().find("codec trouble") != std::string::npos);
    }
    SUBCASE("std::exception -> DG_ERR_INTERNAL") {
        CHECK(impl().run_on_engine([]() -> dg_status { throw std::runtime_error("boom"); }) ==
              DG_ERR_INTERNAL);
        CHECK(last_error().find("boom") != std::string::npos);
    }
    SUBCASE("unknown exception -> DG_ERR_INTERNAL") {
        CHECK(impl().run_on_engine([]() -> dg_status { throw 42; }) == DG_ERR_INTERNAL);
        CHECK(!last_error().empty());
    }
    SUBCASE("returned status carries fail() detail") {
        CHECK(impl().run_on_engine([]() -> dg_status {
            return dringg::fail(DG_ERR_NOT_FOUND, "no such call 7");
        }) == DG_ERR_NOT_FOUND);
        CHECK(last_error() == "no such call 7");
    }
    SUBCASE("returned status without detail gets the status string") {
        CHECK(impl().run_on_engine([]() -> dg_status { return DG_ERR_LIMIT; }) == DG_ERR_LIMIT);
        CHECK(last_error() == dg_status_string(DG_ERR_LIMIT));
    }
    SUBCASE("detail is credential-redacted") {
        CHECK(impl().run_on_engine([]() -> dg_status {
            return dringg::fail(DG_ERR_SIP, "rejected password=hunter2");
        }) == DG_ERR_SIP);
        CHECK(last_error().find("hunter2") == std::string::npos);
    }
    // The engine thread survives every failure.
    CHECK(impl().run_on_engine([]() -> dg_status { return DG_OK; }) == DG_OK);
    CHECK(last_error().empty());
}

TEST_CASE_FIXTURE(EngineFixture, "last error is thread-local") {
    CHECK(impl().run_on_engine([]() -> dg_status { return dringg::fail(DG_ERR_NOT_FOUND, "mine"); }) ==
          DG_ERR_NOT_FOUND);
    std::string other;
    std::thread([&] { other = dg_last_error_message(); }).join();
    CHECK(other.empty());
    CHECK(last_error() == "mine");
}

TEST_CASE_FIXTURE(EngineFixture, "re-entrant run_on_engine on the engine thread runs inline") {
    int depth = 0;
    CHECK(impl().run_on_engine([&]() -> dg_status {
        depth = 1;
        return impl().run_on_engine([&]() -> dg_status {
            depth = 2;
            return DG_OK;
        });
    }) == DG_OK);
    CHECK(depth == 2);
}
