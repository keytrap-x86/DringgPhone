// Registration retry policy (retry_policy.hpp): pure tables, no engine.
#include <doctest/doctest.h>

#include "retry_policy.hpp"

#include <chrono>
#include <vector>

using namespace std::chrono_literals;
using dringg::retry::Backoff;
using dringg::retry::FailureClass;
using dringg::retry::Millis;
using dringg::retry::Params;

namespace {

// Fake uniform source returning a fixed value.
dringg::retry::UnitRandom fixed(double u) {
    return [u] { return u; };
}

// Fake uniform source cycling through a table.
struct Sequence {
    std::vector<double> values;
    size_t i = 0;
    double operator()() { return values[i++ % values.size()]; }
};

} // namespace

TEST_CASE("retry policy: production numbers are 5 s, x2, cap 300 s, +/-20 %") {
    const Params p = dringg::retry::kDefaultParams;
    CHECK(p.first == 5000ms);
    CHECK(p.multiplier == 2);
    CHECK(p.cap == 300000ms);
    CHECK(p.jitter == doctest::Approx(0.2));
}

TEST_CASE("retry policy: base sequence doubles up to the cap and stays there") {
    const Params p = dringg::retry::kDefaultParams;
    const std::vector<Millis> expected = {5s, 10s, 20s, 40s, 80s, 160s, 300s, 300s, 300s};
    for (unsigned n = 0; n < expected.size(); ++n) {
        CAPTURE(n);
        CHECK(dringg::retry::base_delay(p, n) == expected[n]);
    }
    // Saturates instead of overflowing.
    CHECK(dringg::retry::base_delay(p, 1000) == 300s);
    CHECK(dringg::retry::base_delay(Params{1ms, 1000, 10s, 0.2}, 50) == 10s);
}

TEST_CASE("retry policy: Backoff::next without jitter (u = 0.5) follows the base sequence") {
    Backoff b;
    const auto mid = fixed(0.5);
    const std::vector<Millis> expected = {5s, 10s, 20s, 40s, 80s, 160s, 300s, 300s};
    for (size_t i = 0; i < expected.size(); ++i) {
        CAPTURE(i);
        CHECK(b.next(mid) == expected[i]);
    }
    CHECK(b.failures() == expected.size());
}

TEST_CASE("retry policy: jitter bounds with a fake RNG are exactly +/-20 % of the base") {
    const Params p = dringg::retry::kDefaultParams;
    // u = 0 -> -20 %, u -> 1 -> +20 %, u = 0.25 -> -10 %.
    CHECK(dringg::retry::jittered(p, 5s, 0.0) == 4000ms);
    CHECK(dringg::retry::jittered(p, 5s, 1.0) == 6000ms);
    CHECK(dringg::retry::jittered(p, 5s, 0.25) == 4500ms);
    CHECK(dringg::retry::jittered(p, 300s, 0.0) == 240s);
    CHECK(dringg::retry::jittered(p, 300s, 1.0) == 360s);
    // Out-of-range draws are clamped (a broken source cannot produce a negative or huge delay).
    CHECK(dringg::retry::jittered(p, 5s, -3.0) == 4000ms);
    CHECK(dringg::retry::jittered(p, 5s, 7.0) == 6000ms);

    // Every step of a long run stays within its own bounds for any draw.
    Sequence seq{{0.0, 0.999999, 0.5, 0.1, 0.9, 0.33}};
    dringg::retry::UnitRandom rnd = [&seq] { return seq(); };
    Backoff b;
    for (unsigned n = 0; n < 12; ++n) {
        const Millis base = dringg::retry::base_delay(p, n);
        const Millis d = b.next(rnd);
        CAPTURE(n);
        CHECK(d.count() >= base.count() * 8 / 10);
        CHECK(d.count() <= base.count() * 12 / 10);
    }
}

TEST_CASE("retry policy: reset returns to the first step") {
    Backoff b;
    const auto mid = fixed(0.5);
    CHECK(b.next(mid) == 5s);
    CHECK(b.next(mid) == 10s);
    CHECK(b.next(mid) == 20s);
    b.reset();  // success / set_registered(1) / network change
    CHECK(b.failures() == 0);
    CHECK(b.next(mid) == 5s);
    CHECK(b.next(mid) == 10s);
}

TEST_CASE("retry policy: Retry-After is a floor, capped at the cap") {
    Backoff b;
    const auto mid = fixed(0.5);
    CHECK(b.next(mid, 30s) == 30s);    // 5 s step raised to 30 s
    CHECK(b.next(mid, 3s) == 10s);     // floor below the step: the step wins
    CHECK(b.next(mid, 3600s) == 300s); // floor capped at 300 s
}

TEST_CASE("retry policy: failure classification") {
    using dringg::retry::classify;
    for (int code : {401, 403, 407}) {
        CAPTURE(code);
        CHECK(classify(code) == FailureClass::kCredentials);
    }
    for (int code : {0, 400, 404, 408, 423, 480, 486, 500, 502, 503, 504, 600, 603}) {
        CAPTURE(code);
        CHECK(classify(code) == FailureClass::kTransient);
    }
}

TEST_CASE("retry policy: on_failure retries transient failures only and counts only those") {
    Backoff b;
    const auto mid = fixed(0.5);
    auto d = dringg::retry::on_failure(b, 503, mid);
    CHECK(d.retry);
    CHECK(d.delay == 5s);
    d = dringg::retry::on_failure(b, 403, mid);
    CHECK_FALSE(d.retry);
    d = dringg::retry::on_failure(b, 401, mid);
    CHECK_FALSE(d.retry);
    CHECK(b.failures() == 1);
    d = dringg::retry::on_failure(b, 0, mid);  // transport error / DNS failure / timeout
    CHECK(d.retry);
    CHECK(d.delay == 10s);
    d = dringg::retry::on_failure(b, 503, mid, 120s);
    CHECK(d.retry);
    CHECK(d.delay == 120s);
}

TEST_CASE("retry policy: test override of the parameters") {
    CHECK(dringg::retry::active_params().first == 5s);
    dringg::retry::set_params_for_testing(Params{200ms, 2, 2s, 0.2});
    CHECK(dringg::retry::active_params().first == 200ms);
    CHECK(dringg::retry::active_params().cap == 2s);
    dringg::retry::set_params_for_testing(std::nullopt);
    CHECK(dringg::retry::active_params().first == 5s);
}
