// Registration retry policy (CORE-011 / CORE-036, sip-engine.md section 4,
// open question S-2 resolved). PURE: no PJSIP, no clock, no global RNG; the
// account code (account_manager.cpp) feeds it SIP status codes and a uniform
// random source and schedules the returned delay itself.
//
// Policy as implemented:
//  - Classification of a failed REGISTER (final status as reported by PJSIP,
//    after PJSIP's own digest retry and 423 Min-Expires retry):
//      401, 407 (credentials were sent and rejected, or none were configured)
//      and 403                         -> kCredentials: NO automatic retry.
//      everything else (404, 408, 423 that PJSIP could not fix, 480, 5xx,
//      6xx, local transport / DNS / timeout errors with code 0 or a code
//      PJSIP synthesised)              -> kTransient: exponential back-off.
//  - Back-off: the n-th consecutive transient failure (n = 0, 1, ...) waits
//      base(n) = min(first * multiplier^n, cap), then +/- jitter * base(n)
//    drawn from the injected uniform source. Defaults: 5 s, x2, cap 300 s,
//    +/-20 %; so 5, 10, 20, 40, 80, 160, 300, 300, ... s (each +/-20 %; at
//    the cap 240..360 s, so clients that failed together do not stay in step).
//  - A Retry-After value (503 and other responses) is a floor, itself capped
//    at `cap`: delay = max(jittered, min(retry_after, cap)).
//  - reset() (back to the 5 s step) on: a successful registration,
//    dg_account_set_registered(1), dg_engine_handle_network_change.
#pragma once

#include <chrono>
#include <functional>
#include <optional>

namespace dringg::retry {

using Millis = std::chrono::milliseconds;

struct Params {
    Millis first{5000};       // delay after the first transient failure
    unsigned multiplier = 2;  // growth per further consecutive failure
    Millis cap{300000};       // upper bound of the (un-jittered) base delay
    double jitter = 0.2;      // +/- fraction of the base delay
};

// The production values (FR-REG-006: initial 5 s, cap 300 s, jitter).
inline constexpr Params kDefaultParams{};

enum class FailureClass {
    kTransient,    // retry with back-off
    kCredentials,  // no automatic retry: wait for set_registered(1) or a network change
};

// Classifies the final status of a failed REGISTER. `sip_status` 0 means no
// SIP response (transport error, DNS failure, local timeout).
FailureClass classify(int sip_status) noexcept;

// Uniform random number in [0, 1). Injected so tests are deterministic.
using UnitRandom = std::function<double()>;

// Base delay (no jitter) before attempt n+1 after n+1 consecutive failures
// (n counted from 0).
Millis base_delay(const Params& params, unsigned n) noexcept;

// Applies the jitter for one draw `u` in [0, 1): base * (1 + jitter * (2u - 1)).
Millis jittered(const Params& params, Millis base, double u) noexcept;

// Consecutive-failure counter of one account.
class Backoff {
public:
    explicit Backoff(Params params = kDefaultParams) : params_(params) {}

    // Delay before the next attempt after one more transient failure; counts
    // the failure. `retry_after`: the server's Retry-After, if any.
    Millis next(const UnitRandom& random, std::optional<std::chrono::seconds> retry_after = std::nullopt);

    // Back to the first step (success, set_registered(1), network change).
    void reset() noexcept { failures_ = 0; }

    unsigned failures() const noexcept { return failures_; }
    const Params& params() const noexcept { return params_; }

private:
    Params params_;
    unsigned failures_ = 0;
};

// What to do after a failed REGISTER: no retry, or retry after `delay`.
struct Decision {
    bool retry = false;
    Millis delay{0};
};

// classify() + Backoff::next() in one step (credentials failures do not count
// as back-off steps).
Decision on_failure(Backoff& backoff, int sip_status, const UnitRandom& random,
                    std::optional<std::chrono::seconds> retry_after = std::nullopt);

// Parameters accounts use for their Backoff: kDefaultParams unless a test
// overrode them. Thread-safe; read when an account is added.
Params active_params();
// TEST HOOK: shorter timings for SIPp tests (nullopt restores the defaults).
// Set it before adding the accounts it should apply to.
void set_params_for_testing(std::optional<Params> params);

} // namespace dringg::retry
