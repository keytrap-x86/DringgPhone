// Engine lifecycle C ABI: create, destroy, network change.
#include "api.hpp"
#include "account_manager.hpp"
#include "dns_config.hpp"
#include "trust_store.hpp"
#include "validate.hpp"

#include <pjsua2.hpp>

#include <cstddef>
#include <exception>
#include <memory>
#include <mutex>
#include <vector>

namespace dringg {
namespace {

// One engine per process (ADR 0009). The slot stays taken from the start of a
// successful create claim until destroy has fully finished.
std::mutex g_slot_mutex;
bool g_slot_taken = false;         // guarded by g_slot_mutex
bool g_pjsip_abandoned = false;    // guarded by g_slot_mutex: sticky once PJSIP was leaked on teardown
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
    // tls_ca_file and tls_trust_mode are read only with enable_tls = 1 (dringg.h): with TLS off they are
    // ignored entirely, whatever they hold (an app may keep FILE_ONLY configured without a file).
    if (c.enable_tls) {
        if (c.tls_ca_file && (!validation::valid_path(c.tls_ca_file) || *c.tls_ca_file == '\0')) {
            return fail(DG_ERR_INVALID_ARG, "config.tls_ca_file is empty or contains control characters");
        }
        if (c.tls_trust_mode != DG_TLS_TRUST_SYSTEM && c.tls_trust_mode != DG_TLS_TRUST_FILE_ONLY) {
            return fail(DG_ERR_INVALID_ARG, "config.tls_trust_mode out of range");
        }
        if (c.tls_trust_mode == DG_TLS_TRUST_FILE_ONLY && !c.tls_ca_file) {
            return fail(DG_ERR_INVALID_ARG,
                        "config.tls_trust_mode DG_TLS_TRUST_FILE_ONLY requires config.tls_ca_file");
        }
    }
    if (c.audio_session_mode != DG_AUDIO_SESSION_AUTOMATIC && c.audio_session_mode != DG_AUDIO_SESSION_APP_CONTROLLED) {
        return fail(DG_ERR_INVALID_ARG, "config.audio_session_mode out of range");
    }
    if (c.db_path && !validation::valid_path(c.db_path)) {
        return fail(DG_ERR_INVALID_ARG, "config.db_path is too long or contains control characters");
    }
    if (c.dns_servers) {
        std::vector<dns::Server> servers;
        std::string why;
        if (!dns::parse_servers(c.dns_servers, servers, why)) {
            return fail(DG_ERR_INVALID_ARG, "config.dns_servers: " + why);
        }
    }
    return DG_OK;
}

// Builds the TLS trust-anchor bundle (CORE-013) into `cfg`. Runs on the
// creating thread before the engine starts, so failures map to clear statuses.
dg_status load_trust_anchors(const dg_engine_config& c, EngineConfig& cfg) {
    if (!cfg.enable_tls || cfg.tls_insecure_skip_verify) return DG_OK;  // nothing to verify against
    trust::Bundle bundle;
    std::string source;
    // The file is read first: an unusable tls_ca_file is an invalid argument on every platform, also
    // where SYSTEM mode itself is unavailable (Windows, Android: INVALID_STATE below).
    trust::Bundle file;
    if (c.tls_ca_file && trust::append_pem_file(c.tls_ca_file, file) == 0) {
        return fail(DG_ERR_INVALID_ARG,
                    "config.tls_ca_file is unreadable or contains no PEM certificate: " + std::string(c.tls_ca_file));
    }
    if (c.tls_trust_mode == DG_TLS_TRUST_SYSTEM) {
        trust::SystemResult sys = trust::load_system_anchors();
        if (sys.status == trust::SystemStatus::unsupported) {
            return fail(DG_ERR_INVALID_STATE, "tls_trust_mode DG_TLS_TRUST_SYSTEM: " + sys.detail);
        }
        if (sys.status == trust::SystemStatus::native) {
            // Platform TLS backend (iOS SecTrust via Apple SSL) evaluates against OS roots directly.
            log::debug("TLS: " + sys.detail);
            source = sys.bundle.source;
        } else if (sys.status == trust::SystemStatus::empty) {
            if (!c.tls_ca_file) {
                return fail(DG_ERR_INVALID_STATE, "TLS: no system trust anchors could be loaded (" + sys.detail +
                                                      ") and no tls_ca_file is given; refusing to create a TLS "
                                                      "transport that can never verify a server");
            }
            log::warn("TLS: no system trust anchors could be loaded (" + sys.detail + "); only tls_ca_file is used");
        } else {
            log::debug("TLS: " + sys.detail);
            bundle = std::move(sys.bundle);
            source = bundle.count ? bundle.source : "";
        }
    }
    if (c.tls_ca_file) {
        trust::append_pem_certs(file.pem, bundle);  // duplicates of system anchors are skipped
        source += (source.empty() ? "" : " + ") + std::string("tls_ca_file ") + c.tls_ca_file;
    }
    cfg.tls_ca_pem = std::move(bundle.pem);
    cfg.tls_ca_count = bundle.count;
    cfg.tls_ca_source = std::move(source);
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
    cfg.tls_trust_mode = cfg.enable_tls ? static_cast<dg_tls_trust>(c.tls_trust_mode) : DG_TLS_TRUST_SYSTEM;
    cfg.stun_server = optional_string(c.stun_server);
    cfg.null_audio = c.null_audio != 0;
    cfg.tls_insecure_skip_verify = c.tls_insecure_skip_verify != 0;
    // Zero (AUTOMATIC) when an older caller's struct_size does not cover it (read_sized).
    cfg.app_controlled_audio = c.audio_session_mode == DG_AUDIO_SESSION_APP_CONTROLLED;  // validated
    if (c.db_path) cfg.db_path = c.db_path;
    if (c.dns_servers) {
        std::vector<dns::Server> servers;
        std::string ignored;
        dns::parse_servers(c.dns_servers, servers, ignored);  // validated
        cfg.dns_servers = std::move(servers);
    }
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

        dg_engine_config c = read_sized(config);
        // REVIEW-002 S6: a caller built against the header before tls_trust_mode
        // that passed tls_ca_file trusted only that file; keep it that way
        // instead of silently adding every OS root (SYSTEM is 0).
        if (!sized_covers(config, offsetof(dg_engine_config, tls_trust_mode) + sizeof(c.tls_trust_mode)) &&
            c.tls_ca_file && *c.tls_ca_file != '\0') {
            c.tls_trust_mode = DG_TLS_TRUST_FILE_ONLY;
        }
        if (dg_status s = validate(c); s != DG_OK) return s;
        EngineConfig cfg = to_engine_config(c);

        {
            std::lock_guard<std::mutex> lock(g_slot_mutex);
            if (g_pjsip_abandoned) {
                return fail(DG_ERR_INVALID_STATE,
                            "a previous engine could not release PJSIP (blocked sound device); restart the process");
            }
            if (g_slot_taken) return fail(DG_ERR_ALREADY_EXISTS, "an engine already exists in this process");
            g_slot_taken = true;
        }

        log::install(c.on_log, c.log_user_data, cfg.log_level);
        std::unique_ptr<dg_engine> engine;
        dg_status status = DG_ERR_INTERNAL;
        try {
            status = load_trust_anchors(c, cfg);
            if (status != DG_OK) {
                std::string detail = last_error();
                log::uninstall();
                release_slot();
                return fail(status, detail);
            }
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
        const bool audio_quiet = engine->impl.stop();
        delete engine;
        log::uninstall();
        {
            std::lock_guard<std::mutex> lock(g_slot_mutex);
            if (!audio_quiet) g_pjsip_abandoned = true;
            g_slot_taken = false;
            g_live_engine = nullptr;
        }
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_engine_handle_network_change(dg_engine* engine) {
    return engine_call(engine, [](Engine& e) -> dg_status {
        e.request_network_change();  // debounced recovery sequence: engine.cpp (CORE-036)
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_engine_set_dns_servers(dg_engine* engine, const char* dns_servers) {
    return engine_call(engine, [dns_servers](Engine& e) -> dg_status {
        if (!dns_servers) return fail(DG_ERR_INVALID_ARG, "dns_servers is NULL");
        std::vector<dns::Server> servers;
        std::string why;
        if (!dns::parse_servers(dns_servers, servers, why)) {
            return fail(DG_ERR_INVALID_ARG, "dns_servers: " + why);
        }
        return e.set_dns_servers(std::move(servers));
    });
}

DG_API dg_status DG_CALL dg_engine_set_availability(dg_engine* engine, dg_availability availability) {
    const int32_t raw = abi_enum_value(availability);
    return engine_call(engine, [raw](Engine& impl) -> dg_status {
        if (raw < DG_AVAILABILITY_AVAILABLE || raw > DG_AVAILABILITY_DO_NOT_DISTURB)
            return fail(DG_ERR_INVALID_ARG, "availability out of range");
        return impl.accounts().set_availability(static_cast<dg_availability>(raw));
    });
}

} // extern "C"
