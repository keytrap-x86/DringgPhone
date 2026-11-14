#include "retry_policy.hpp"

#include <algorithm>
#include <cmath>
#include <mutex>

namespace dringg::retry {

namespace {
std::mutex g_params_mutex;
std::optional<Params> g_test_params;  // guarded by g_params_mutex
} // namespace

FailureClass classify(int sip_status) noexcept {
    switch (sip_status) {
        case 401:  // Unauthorized: our credentials were rejected (PJSIP already retried with them)
        case 407:  // Proxy Authentication Required: same, from a proxy
        case 403:  // Forbidden: the server refuses this account
            return FailureClass::kCredentials;
        default:
            return FailureClass::kTransient;
    }
}

Millis base_delay(const Params& params, unsigned n) noexcept {
    const auto cap = std::max(params.cap, params.first);
    Millis delay = params.first;
    for (unsigned i = 0; i < n && delay < cap; ++i) {
        // Saturate instead of overflowing for large n / multipliers.
        if (params.multiplier == 0 || delay.count() > cap.count() / static_cast<long long>(params.multiplier)) {
            delay = cap;
            break;
        }
        delay *= params.multiplier;
    }
    return std::min(delay, cap);
}

Millis jittered(const Params& params, Millis base, double u) noexcept {
    const double unit = std::clamp(u, 0.0, 1.0);
    const double factor = 1.0 + params.jitter * (2.0 * unit - 1.0);
    const double ms = std::max(0.0, static_cast<double>(base.count()) * factor);
    return Millis(static_cast<Millis::rep>(std::llround(ms)));
}

Millis Backoff::next(const UnitRandom& random, std::optional<std::chrono::seconds> retry_after) {
    const Millis base = base_delay(params_, failures_);
    if (failures_ < 64) ++failures_;  // base_delay saturates long before that
    Millis delay = jittered(params_, base, random ? random() : 0.5);
    if (retry_after) {
        const Millis floor = std::min<Millis>(*retry_after, params_.cap);
        delay = std::max(delay, floor);
    }
    return delay;
}

Decision on_failure(Backoff& backoff, int sip_status, const UnitRandom& random,
                    std::optional<std::chrono::seconds> retry_after) {
    if (classify(sip_status) == FailureClass::kCredentials) return Decision{};
    return Decision{true, backoff.next(random, retry_after)};
}

Params active_params() {
    std::lock_guard<std::mutex> lock(g_params_mutex);
    return g_test_params.value_or(kDefaultParams);
}

void set_params_for_testing(std::optional<Params> params) {
    std::lock_guard<std::mutex> lock(g_params_mutex);
    g_test_params = params;
}

} // namespace dringg::retry
