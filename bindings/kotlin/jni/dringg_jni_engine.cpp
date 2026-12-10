// JNI shim: library functions, engine lifetime, network change and the event/log callbacks.
#include "dringg_jni_common.h"

#include <cstring>
#include <memory>
#ifndef NDEBUG
#include <array>
#include <atomic>
#include <chrono>
#endif

namespace dgjni {

namespace {

// Reads a dg_event field only when the core's struct_size covers it (dringg.h: "check struct_size before reading or
// copying a field beyond it"). struct_size itself is the first field and always present.
template <class T>
T field_or(const dg_event* e, size_t offset, T fallback) {
    if (static_cast<size_t>(e->struct_size) < offset + sizeof(T)) return fallback;
    T value;
    std::memcpy(&value, reinterpret_cast<const unsigned char*>(e) + offset, sizeof(T));
    return value;
}

#define DGJNI_EVENT_FIELD(e, name, fallback) \
    field_or<decltype(dg_event::name)>((e), offsetof(dg_event, name), (fallback))

#ifndef NDEBUG
// One engine event thread writes fixed atomic slots. A debug IO reader gets a best-effort bounded snapshot.
// No allocation, file/network IO, JNI call, string, pointer or credential enters the event-thread recording path.
constexpr std::size_t kDebugRows = 128;
constexpr std::size_t kDebugColumns = 8;
struct DebugNumericRow {
    std::atomic<std::uint64_t> committed{0};
    std::array<std::atomic<std::int64_t>, kDebugColumns - 1> values{};
};
std::array<DebugNumericRow, kDebugRows> g_debug_rows{};
std::atomic<std::uint64_t> g_debug_sequence{0};
static_assert(std::atomic<std::int64_t>::is_always_lock_free, "Debug evidence must never lock the event thread");

void record_debug_event(jint type, jint account, jint call, jint call_state, jint direction, jint reg) noexcept {
    const std::uint64_t sequence = g_debug_sequence.fetch_add(1, std::memory_order_relaxed) + 1;
    DebugNumericRow& row = g_debug_rows[(sequence - 1) % kDebugRows];
    row.committed.store(0, std::memory_order_release);
    const auto now = std::chrono::duration_cast<std::chrono::nanoseconds>(
        std::chrono::steady_clock::now().time_since_epoch()).count();
    const std::int64_t values[kDebugColumns - 1] = {now, type, account, call, call_state, direction, reg};
    for (std::size_t i = 0; i < kDebugColumns - 1; ++i) row.values[i].store(values[i], std::memory_order_relaxed);
    row.committed.store(sequence, std::memory_order_release);
}
#else
void record_debug_event(jint, jint, jint, jint, jint, jint) noexcept {}
#endif

void deliver_log(JNIEnv* env, EngineContext* ctx, int level, const std::string& message) {
    if (env->PushLocalFrame(4) != JNI_OK) {
        env->ExceptionClear();
        return;
    }
    jbyteArray text = to_bytes(env, message.c_str());
    env->CallVoidMethod(ctx->log_sink, ctx->on_log, static_cast<jint>(level), text);
    if (env->ExceptionCheck()) env->ExceptionClear();
    env->PopLocalFrame(nullptr);
}

void log_thread_main(EngineContext* ctx) {
    JNIEnv* env = attached_env("dringg-log");
    std::vector<LogLine> batch;
    size_t dropped = 0;
    while (ctx->logs.pop_all(batch, dropped)) {
        if (env == nullptr) continue; // cannot deliver; keep draining so the queue never blocks the core
        if (dropped > 0) {
            deliver_log(env, ctx, DG_LOG_WARN,
                        "[dringg-jni] " + std::to_string(dropped) + " log lines dropped (log consumer too slow)");
        }
        for (const LogLine& line : batch) deliver_log(env, ctx, line.level, line.message);
        batch.clear();
    }
    // The thread exits here; attached_env's pthread key detaches it from the JVM.
}

} // namespace

void DG_CALL on_event(const dg_event* e, void* user_data) {
    auto* ctx = static_cast<EngineContext*>(user_data);
    if (e == nullptr || ctx == nullptr || ctx->event_sink == nullptr) return;
    try {
        const jint type = static_cast<jint>(DGJNI_EVENT_FIELD(e, type, static_cast<dg_event_type>(0)));
        const jint account = DGJNI_EVENT_FIELD(e, account_id, 0);
        const jint call = DGJNI_EVENT_FIELD(e, call_id, 0);
        const jint reg = static_cast<jint>(DGJNI_EVENT_FIELD(e, reg_state, static_cast<dg_reg_state>(0)));
        const jint call_state = static_cast<jint>(DGJNI_EVENT_FIELD(e, call_state, static_cast<dg_call_state>(0)));
        const jint direction = static_cast<jint>(DGJNI_EVENT_FIELD(e, direction, static_cast<dg_call_direction>(0)));
        record_debug_event(type, account, call, call_state, direction, reg);
        JNIEnv* env = attached_env("dringg-events");
        if (env == nullptr) {
            record_debug_event(-3, account, call, call_state, direction, reg);
            return;
        }
        if (env->PushLocalFrame(8) != JNI_OK) {
            record_debug_event(-2, account, call, call_state, direction, reg);
            env->ExceptionClear();
            return;
        }
        const jint media = static_cast<jint>(DGJNI_EVENT_FIELD(e, media_state, static_cast<dg_media_state>(0)));
        const jint sip = DGJNI_EVENT_FIELD(e, sip_status, 0);
        const jint srtp = DGJNI_EVENT_FIELD(e, srtp_active, 0);
        const jint dtmf = static_cast<jint>(static_cast<unsigned char>(DGJNI_EVENT_FIELD(e, dtmf_digit, '\0')));
        const char* uri = DGJNI_EVENT_FIELD(e, remote_uri, static_cast<const char*>(nullptr));
        const char* reason = DGJNI_EVENT_FIELD(e, reason, static_cast<const char*>(nullptr));
        const char* codec = DGJNI_EVENT_FIELD(e, codec, static_cast<const char*>(nullptr));
        const jint transfer = DGJNI_EVENT_FIELD(e, transfer_state, 0); // appended field: 0 for an older core
        const jint audio = DGJNI_EVENT_FIELD(e, audio_state, 0);       // appended field: 0 for an older core
        const jint presence_id = DGJNI_EVENT_FIELD(e, presence_id, 0);
        const jint presence_state = DGJNI_EVENT_FIELD(e, presence_state, 0);
        const char* push_token = DGJNI_EVENT_FIELD(e, push_token, static_cast<const char*>(nullptr));
        const jint recording_state = DGJNI_EVENT_FIELD(e, recording_state, 0);
        const jlong recording_duration_ms = static_cast<jlong>(DGJNI_EVENT_FIELD(e, recording_duration_ms, 0u));
        const char* recording_path = DGJNI_EVENT_FIELD(e, recording_path, static_cast<const char*>(nullptr));

        // Copied now: the pointers are valid only during this callback.
        jbyteArray j_uri = to_bytes(env, uri);
        jbyteArray j_reason = to_bytes(env, reason);
        jbyteArray j_codec = to_bytes(env, codec);
        jbyteArray j_push_token = to_bytes(env, push_token);
        jbyteArray j_recording_path = to_bytes(env, recording_path);
        env->CallVoidMethod(ctx->event_sink, ctx->on_event, type, account, call, reg, call_state, direction, media, sip,
                            srtp, dtmf, j_uri, j_reason, j_codec, transfer, audio, presence_id, presence_state,
                            j_push_token, recording_state, recording_duration_ms, j_recording_path);
        if (env->ExceptionCheck()) {
            record_debug_event(-1, account, call, call_state, direction, reg);
            env->ExceptionClear();
        }
        env->PopLocalFrame(nullptr);
    } catch (...) {
        // Never let a C++ exception reach the core's event thread.
    }
}

void DG_CALL on_log(dg_log_level level, const char* message, void* user_data) {
    // Arbitrary core threads (PJSIP included): queue only, never touch the JVM, never call dg_*.
    auto* ctx = static_cast<EngineContext*>(user_data);
    if (ctx == nullptr) return;
    try {
        ctx->logs.push(static_cast<int>(level), message);
    } catch (...) {
    }
}

void start_log_thread(EngineContext* ctx) { ctx->log_thread = std::thread(log_thread_main, ctx); }

void teardown_context(JNIEnv* env, EngineContext* ctx) {
    if (ctx == nullptr) return;
    ctx->logs.stop();
    if (ctx->log_thread.joinable()) ctx->log_thread.join();
    if (ctx->event_sink != nullptr) env->DeleteGlobalRef(ctx->event_sink);
    if (ctx->log_sink != nullptr) env->DeleteGlobalRef(ctx->log_sink);
    ctx->event_sink = nullptr;
    ctx->log_sink = nullptr;
}

} // namespace dgjni

using namespace dgjni;

extern "C" {

JNIEXPORT jlongArray JNICALL Java_org_dringg_binding_JniBridge_nDebugCallEvents(JNIEnv* env, jclass) {
#ifndef NDEBUG
    std::array<jlong, dgjni::kDebugRows * dgjni::kDebugColumns> snapshot{};
    std::size_t count = 0;
    const std::uint64_t last = dgjni::g_debug_sequence.load(std::memory_order_acquire);
    const std::uint64_t first = last >= dgjni::kDebugRows ? last - dgjni::kDebugRows + 1 : 1;
    for (std::uint64_t sequence = first; sequence <= last; ++sequence) {
        const dgjni::DebugNumericRow& row = dgjni::g_debug_rows[(sequence - 1) % dgjni::kDebugRows];
        if (row.committed.load(std::memory_order_acquire) != sequence) continue;
        std::array<jlong, dgjni::kDebugColumns> values{};
        values[0] = static_cast<jlong>(sequence);
        for (std::size_t i = 1; i < dgjni::kDebugColumns; ++i)
            values[i] = static_cast<jlong>(row.values[i - 1].load(std::memory_order_relaxed));
        if (row.committed.load(std::memory_order_acquire) != sequence) continue;
        for (jlong value : values) snapshot[count++] = value;
    }
    jlongArray out = env->NewLongArray(static_cast<jsize>(count));
    if (out != nullptr && count != 0) env->SetLongArrayRegion(out, 0, static_cast<jsize>(count), snapshot.data());
    return out;
#else
    return env->NewLongArray(0);
#endif
}

DGJNI_FN(nAbiVersion)(JNIEnv*, jclass) { return static_cast<jint>(dg_abi_version()); }

JNIEXPORT jbyteArray JNICALL Java_org_dringg_binding_JniBridge_nVersionString(JNIEnv* env, jclass) {
    return to_bytes(env, dg_version_string());
}

JNIEXPORT jbyteArray JNICALL Java_org_dringg_binding_JniBridge_nStatusString(JNIEnv* env, jclass, jint status) {
    return to_bytes(env, dg_status_string(static_cast<dg_status>(status)));
}

JNIEXPORT jbyteArray JNICALL Java_org_dringg_binding_JniBridge_nLastErrorMessage(JNIEnv* env, jclass) {
    const std::string& shim = shim_error();
    return to_bytes(env, shim.empty() ? dg_last_error_message() : shim.c_str());
}

DGJNI_FN(nEngineCreate)(JNIEnv* env, jclass, jbyteArray user_agent, jint log_level, jint udp_port, jint tcp_port,
                        jint tls_port, jboolean enable_tls, jbyteArray tls_ca_file, jbyteArray stun_server,
                        jboolean null_audio, jboolean tls_insecure_skip_verify, jint tls_trust_mode,
                        jbyteArray dns_servers, jbyteArray db_path, jint audio_session_mode, jobject event_sink,
                        jobject log_sink, jlongArray out_handle) {
    return guarded([&]() -> jint {
        if (event_sink == nullptr || !has_length(env, out_handle, 1)) return DG_ERR_INVALID_ARG;
        CStr ua(env, user_agent), ca(env, tls_ca_file), stun(env, stun_server), dns(env, dns_servers), db(env, db_path);
        if (!ua.ok() || !ca.ok() || !stun.ok() || !dns.ok() || !db.ok()) return DG_ERR_INTERNAL;

        auto ctx = std::make_unique<EngineContext>();
        jclass event_class = env->GetObjectClass(event_sink);
        ctx->on_event = env->GetMethodID(event_class, "onEvent", "(IIIIIIIIII[B[B[BIIII[BIJ[B)V");
        env->DeleteLocalRef(event_class);
        if (ctx->on_event == nullptr) {
            env->ExceptionClear();
            set_shim_error("NativeEventSink.onEvent has an unexpected signature");
            return DG_ERR_INTERNAL;
        }
        if (log_sink != nullptr) {
            jclass log_class = env->GetObjectClass(log_sink);
            ctx->on_log = env->GetMethodID(log_class, "onLog", "(I[B)V");
            env->DeleteLocalRef(log_class);
            if (ctx->on_log == nullptr) {
                env->ExceptionClear();
                set_shim_error("NativeLogSink.onLog has an unexpected signature");
                return DG_ERR_INTERNAL;
            }
        }
        // Guard context teardown on any early return or exception before ownership transfers to Handle.
        struct CtxGuard {
            JNIEnv* env;
            EngineContext* ctx;
            ~CtxGuard() {
                if (ctx != nullptr) teardown_context(env, ctx);
            }
        } ctx_guard{env, ctx.get()};

        ctx->event_sink = env->NewGlobalRef(event_sink);
        if (ctx->event_sink == nullptr) {
            env->ExceptionClear();
            set_shim_error("failed to retain NativeEventSink global reference");
            return DG_ERR_INTERNAL;
        }
        if (log_sink != nullptr) {
            ctx->log_sink = env->NewGlobalRef(log_sink);
            if (ctx->log_sink == nullptr) {
                env->ExceptionClear();
                set_shim_error("failed to retain NativeLogSink global reference");
                return DG_ERR_INTERNAL;
            }
            start_log_thread(ctx.get());
        }

        // Pre-allocate Handle before dg_engine_create so nothing can throw after engine creation succeeds.
        auto h = std::make_unique<Handle>();

        dg_engine_config c;
        std::memset(&c, 0, sizeof(c));
        c.struct_size = static_cast<uint32_t>(sizeof(c));
        c.abi_version = DG_ABI_VERSION;
        c.user_agent = ua.get();
        c.on_event = on_event;
        c.event_user_data = ctx.get();
        c.on_log = log_sink != nullptr ? on_log : nullptr;
        c.log_user_data = ctx.get();
        c.log_level = static_cast<dg_log_level>(log_level);
        c.udp_port = static_cast<uint16_t>(udp_port);
        c.tcp_port = static_cast<uint16_t>(tcp_port);
        c.tls_port = static_cast<uint16_t>(tls_port);
        c.enable_tls = enable_tls ? 1 : 0;
        c.tls_ca_file = ca.get();
        c.stun_server = stun.get();
        c.null_audio = null_audio ? 1 : 0;
        c.tls_insecure_skip_verify = tls_insecure_skip_verify ? 1 : 0;
        c.tls_trust_mode = tls_trust_mode;
        c.dns_servers = dns.get();
        c.db_path = db.get();
        c.audio_session_mode = audio_session_mode;
        c.reserved0 = 0;

        dg_engine* engine = nullptr;
        const dg_status st = dg_engine_create(&c, &engine);
        if (st != DG_OK || engine == nullptr) {
            // No callback fires for an engine that was never created; ctx_guard releases what this call made.
            return st != DG_OK ? st : DG_ERR_INTERNAL;
        }
        ctx_guard.ctx = nullptr;
        h->engine = engine;
        h->context = ctx.release();
        put_long(env, out_handle, 0, static_cast<jlong>(reinterpret_cast<intptr_t>(h.release())));
        return DG_OK;
    });
}

DGJNI_FN(nEngineDestroy)(JNIEnv* env, jclass, jlong handle) {
    return guarded([&]() -> jint {
        Handle* h = handle_of(handle);
        if (h == nullptr) return DG_OK;
        const dg_status st = dg_engine_destroy(h->engine);
        if (st == DG_ERR_INVALID_STATE) return st; // called from a callback: the engine is still alive
        // dg_engine_destroy joined the core threads: no callback can run any more.
        teardown_context(env, h->context);
        delete h->context;
        delete h;
        return st;
    });
}

DGJNI_FN(nHandleNetworkChange)(JNIEnv*, jclass, jlong handle) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_engine_handle_network_change(e);
    });
}

DGJNI_FN(nSetDnsServers)(JNIEnv* env, jclass, jlong handle, jbyteArray dns_servers) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        CStr dns(env, dns_servers);
        if (!dns.ok()) return DG_ERR_INTERNAL;
        return dg_engine_set_dns_servers(e, dns.get());
    });
}

} // extern "C"
