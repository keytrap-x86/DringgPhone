// Engine lifecycle C ABI: create, destroy, network change.
#include "api.hpp"
#include "validate.hpp"

#include <pjsua2.hpp>

#include <memory>
#include <mutex>

namespace dringg {
namespace {

// One engine per process (ADR 0009). The slot stays taken from the start of a
// successful create claim until destroy has fully finished.
std::mutex g_slot_mutex;
bool g_slot_taken = false;         // guarded by g_slot_mutex
dg_engine* g_live_engine = nullptr; // guarded by g_slot_mutex

void release_slot() {
    std::lock_guard<std::mutex> lock(g_slot_mutex);
    g_slot_taken = false;
    g_live_engine = nullptr;
}

std::optional<std::string> optional_string(const char* s) {
    return s ? std::optional<std::string>(s) : std::nullopt;
}

dg_status validate(const dg_engine_config& c) {
    if (c.abi_version != DG_ABI_VERSION) {
        return fail(DG_ERR_ABI_MISMATCH, "config.abi_version " + std::to_string(c.abi_version) +
                                             " != DG_ABI_VERSION " + std::to_string(DG_ABI_VERSION));
    }
    if (!c.on_event) return fail(DG_ERR_INVALID_ARG, "config.on_event is required");
    const int32_t level = abi_enum_value(c.log_level);
    if (level != 0 && (level < DG_LOG_ERROR || level > DG_LOG_TRACE)) {
        return fail(DG_ERR_INVALID_ARG, "config.log_level out of range");
    }
    if (c.user_agent && !validation::valid_user_agent(c.user_agent)) {
        return fail(DG_ERR_INVALID_ARG, "config.user_agent too long (max 128) or contains control characters");
    }
    if (c.stun_server && !validation::valid_host_port(c.stun_server)) {
        return fail(DG_ERR_INVALID_ARG, "config.stun_server must be host[:port]");
    }
    if (c.tls_ca_file && !validation::valid_path(c.tls_ca_file)) {
        return fail(DG_ERR_INVALID_ARG, "config.tls_ca_file contains control characters");
    }
    return DG_OK;
}

EngineConfig to_engine_config(const dg_engine_config& c) {
    EngineConfig cfg;
    cfg.user_agent = c.user_agent ? std::string(c.user_agent)
                                  : std::string("DringgPhone/") + DRINGG_VERSION_STRING;
    cfg.on_event = c.on_event;
    cfg.event_user_data = c.event_user_data;
    const int32_t level = abi_enum_value(c.log_level);  // validated
    cfg.log_level = level == 0 ? DG_LOG_INFO : static_cast<dg_log_level>(level);
    cfg.udp_port = c.udp_port;
    cfg.tcp_port = c.tcp_port;
    cfg.tls_port = c.tls_port;
    cfg.enable_tls = c.enable_tls != 0;
    cfg.tls_ca_file = optional_string(c.tls_ca_file);
    cfg.stun_server = optional_string(c.stun_server);
    cfg.null_audio = c.null_audio != 0;
    cfg.tls_insecure_skip_verify = c.tls_insecure_skip_verify != 0;
    return cfg;
}

} // namespace
} // namespace dringg

using namespace dringg;

extern "C" {

DG_API dg_status DG_CALL dg_engine_create(const dg_engine_config* config, dg_engine** out_engine) {
    return guard([&]() -> dg_status {
        if (!out_engine) return fail(DG_ERR_INVALID_ARG, "out_engine is NULL");
        *out_engine = nullptr;
        if (!config) return fail(DG_ERR_INVALID_ARG, "config is NULL");

        const dg_engine_config c = read_sized(config);
        if (dg_status s = validate(c); s != DG_OK) return s;
        EngineConfig cfg = to_engine_config(c);

        {
            std::lock_guard<std::mutex> lock(g_slot_mutex);
            if (g_slot_taken) return fail(DG_ERR_ALREADY_EXISTS, "an engine already exists in this process");
            g_slot_taken = true;
        }

        log::install(c.on_log, c.log_user_data, cfg.log_level);
        std::unique_ptr<dg_engine> engine;
        dg_status status = DG_ERR_INTERNAL;
        try {
            engine = std::make_unique<dg_engine>(std::move(cfg));
            status = engine->impl.start();
        } catch (...) {
            engine.reset();
            log::uninstall();
            release_slot();
            throw;  // mapped by guard()
        }
        if (status != DG_OK) {
            std::string detail = last_error();
            engine.reset();
            log::uninstall();
            release_slot();
            return fail(status, detail);
        }

        std::lock_guard<std::mutex> lock(g_slot_mutex);
        g_live_engine = engine.get();
        *out_engine = engine.release();
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_engine_destroy(dg_engine* engine) {
    return guard([&]() -> dg_status {
        if (!engine) return DG_OK;
        if (log::in_callback() || EventDispatcher::on_event_thread() || Engine::current() != nullptr) {
            return fail(DG_ERR_INVALID_STATE, "dg_engine_destroy must not be called from a core callback");
        }
        {
            std::lock_guard<std::mutex> lock(g_slot_mutex);
            if (engine != g_live_engine) return fail(DG_ERR_INVALID_ARG, "unknown or already destroyed engine");
            g_live_engine = nullptr;  // slot stays taken until teardown finishes
        }
        engine->impl.stop();
        delete engine;
        log::uninstall();
        release_slot();
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_engine_handle_network_change(dg_engine* engine) {
    return engine_call(engine, [](Engine& e) -> dg_status {
        pj::IpChangeParam param;  // restart listeners, shut down + re-register over new transports
        log::info("network change: restarting transports and re-registering");
        e.endpoint().handleIpChange(param);
        return DG_OK;
    });
}

} // extern "C"
