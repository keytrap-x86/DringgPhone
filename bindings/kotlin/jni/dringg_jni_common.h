// JNI shim of the Kotlin binding: shared helpers. Marshalling only, no logic (BIND-020).
//
// Rules this shim follows (docs/architecture/native-interop.md, dringg.h):
//  - every C struct handed to the core is zero-initialised and its struct_size set to sizeof (this header's version);
//  - event fields are read only when the core's own dg_event.struct_size covers them (an older core passes a smaller
//    struct); strings are copied into Java byte arrays INSIDE the callback, no core pointer is retained;
//  - Java strings travel as UTF-8 byte arrays (not JNI "modified UTF-8"): NewStringUTF would reject 4-byte sequences;
//  - the event thread is attached to the JVM once, as a daemon, and detached when the thread exits (pthread key);
//  - the core's log callback runs on arbitrary threads (PJSIP threads included): it only queues the line in C++; a
//    dedicated shim thread delivers the lines to Java, so no PJSIP thread ever calls into the JVM;
//  - no C++ exception crosses a JNI or C boundary: every entry point and callback is wrapped (guarded / try-catch);
//  - a pending Java exception thrown by a sink is cleared right after the call (the Kotlin sinks never throw anyway);
//  - secrets (passwords and push registration tokens) are copied into buffers wiped before they are freed.
//
// Static review checklist for local references (run when editing any file of this directory):
//  [x] callbacks on native-owned threads (event thread, log thread) never return to Java, so EVERY local reference they
//      create is inside a PushLocalFrame/PopLocalFrame pair (dringg_jni_engine.cpp: on_event, deliver_log);
//  [x] entry points called from Java create a bounded number of local refs (<= 16) except loops: the loops that fill
//      object arrays (saved accounts, history, audio devices) DeleteLocalRef each element after SetObjectArrayElement;
//  [x] GetObjectClass results are deleted after the method id is looked up;
//  [x] global references (event sink, log sink) are created once per engine and deleted in teardown_context, after
//      dg_engine_destroy returned and the log thread was joined;
//  [x] no jclass/jobject is cached across calls except those global references.
//
// The JNI names below must match org.dringg.binding.JniBridge (all @JvmStatic external funs).
#pragma once

#include <jni.h>

#include <dringg/dringg.h>

#include <condition_variable>
#include <cstddef>
#include <cstdint>
#include <deque>
#include <mutex>
#include <string>
#include <thread>
#include <utility>
#include <vector>

#define DGJNI_FN(name) JNIEXPORT jint JNICALL Java_org_dringg_binding_JniBridge_##name

namespace dgjni {

extern JavaVM* g_vm;

// ---- shim errors -----------------------------------------------------------------------------------------------
// The shim's own failure text for the CURRENT thread; cleared when an entry point starts. nLastErrorMessage returns it
// when set, otherwise dg_last_error_message() (both are thread-local, and a Java thread maps to one native thread).
void set_shim_error(const char* message);
void clear_shim_error();
const std::string& shim_error();

// ---- strings ---------------------------------------------------------------------------------------------------
// A NUL-terminated copy of a Java byte[] holding UTF-8 without a terminator, alive for one call. A null array gives
// get() == nullptr. The buffer is wiped before it is released (it may hold the password).
class CStr {
public:
    CStr(JNIEnv* env, jbyteArray bytes);
    ~CStr();
    CStr(const CStr&) = delete;
    CStr& operator=(const CStr&) = delete;
    const char* get() const { return is_null_ ? nullptr : buffer_.data(); }
    size_t size() const { return is_null_ ? 0 : buffer_.size() - 1; }
    bool ok() const { return ok_; }

private:
    std::vector<char> buffer_;
    bool is_null_ = true;
    bool ok_ = true;
};

// Copies a NUL-terminated core string into a new byte[] (nullptr for a null pointer or when allocation fails).
jbyteArray to_bytes(JNIEnv* env, const char* text);
// Copies a fixed-size char field: up to the first NUL, never beyond `capacity`.
jbyteArray fixed_to_bytes(JNIEnv* env, const char* field, size_t capacity);
// Copies `bytes` into the fixed-size `field` with a NUL terminator. False (and a shim error) when it does not fit.
bool copy_fixed(char* field, size_t capacity, const CStr& value, const char* name);

// ---- arrays ----------------------------------------------------------------------------------------------------
bool has_length(JNIEnv* env, jarray array, jsize minimum);
void put_int(JNIEnv* env, jintArray array, jsize index, jint value);
void put_long(JNIEnv* env, jlongArray array, jsize index, jlong value);
// Stores `value` at `index` and deletes the local reference.
void put_bytes(JNIEnv* env, jobjectArray array, jsize index, jbyteArray value);

// ---- threads ---------------------------------------------------------------------------------------------------
// The JNIEnv of the current thread, attaching it once as a daemon thread named `name` when it is not attached yet.
// Threads attached here are detached automatically when they exit. nullptr when attaching failed.
JNIEnv* attached_env(const char* name);

// ---- engine context --------------------------------------------------------------------------------------------
struct LogLine {
    int level;
    std::string message;
};

// Bounded queue between the core's log callback (any thread) and the shim's log thread.
class LogQueue {
public:
    static constexpr size_t kCapacity = 2000;
    void push(int level, const char* message);
    // Blocks until lines are available or stop() was called. Returns false when stopped and drained.
    bool pop_all(std::vector<LogLine>& out, size_t& dropped);
    void stop();

private:
    std::mutex mutex_;
    std::condition_variable cv_;
    std::deque<LogLine> lines_;
    size_t dropped_ = 0;
    bool stopped_ = false;
};

// Everything the C callbacks need. Owned by Handle; passed to the core as user_data; it outlives the engine.
struct EngineContext {
    jobject event_sink = nullptr; // global ref, NativeEventSink
    jmethodID on_event = nullptr;
    jobject log_sink = nullptr;   // global ref, NativeLogSink, or nullptr
    jmethodID on_log = nullptr;
    LogQueue logs;
    std::thread log_thread;
};

// What Kotlin holds as a jlong.
struct Handle {
    dg_engine* engine = nullptr;
    EngineContext* context = nullptr;
};

inline Handle* handle_of(jlong h) { return reinterpret_cast<Handle*>(static_cast<intptr_t>(h)); }
inline dg_engine* engine_of(jlong h) {
    Handle* p = handle_of(h);
    return p == nullptr ? nullptr : p->engine;
}

// Runs an entry point body: clears the shim error first and maps any C++ exception to DG_ERR_INTERNAL.
template <class F>
jint guarded(F&& body) noexcept {
    clear_shim_error();
    try {
        return static_cast<jint>(body());
    } catch (const std::bad_alloc&) {
        set_shim_error("out of memory in the JNI shim");
    } catch (...) {
        set_shim_error("unexpected error in the JNI shim");
    }
    return DG_ERR_INTERNAL;
}

// Engine of `h` or DG_ERR_INVALID_STATE (the Kotlin side never passes a destroyed handle, this is a safety net).
#define DGJNI_ENGINE(var, h)                                                                                       \
    dg_engine* var = ::dgjni::engine_of(h);                                                                        \
    if (var == nullptr) {                                                                                          \
        ::dgjni::set_shim_error("engine handle is not valid");                                                     \
        return DG_ERR_INVALID_STATE;                                                                               \
    }

// The C callbacks and the context teardown (dringg_jni_engine.cpp).
void DG_CALL on_event(const dg_event* event, void* user_data);
void DG_CALL on_log(dg_log_level level, const char* message, void* user_data);
void start_log_thread(EngineContext* context);
void teardown_context(JNIEnv* env, EngineContext* context);

} // namespace dgjni
