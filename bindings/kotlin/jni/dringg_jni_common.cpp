// JNI shim: shared helpers (strings, arrays, thread attachment, log queue). See dringg_jni_common.h for the rules.
#include "dringg_jni_common.h"

#include <pthread.h>

#include <algorithm>
#include <cstring>

namespace dgjni {

JavaVM* g_vm = nullptr;

namespace {
thread_local std::string t_shim_error;

pthread_key_t g_detach_key;
pthread_once_t g_detach_once = PTHREAD_ONCE_INIT;

void detach_current_thread(void*) {
    if (g_vm != nullptr) g_vm->DetachCurrentThread();
}

void make_detach_key() { pthread_key_create(&g_detach_key, detach_current_thread); }

// Writes zeros the optimiser may not remove (the buffer may hold a password).
void wipe(void* p, size_t n) {
    volatile unsigned char* v = static_cast<volatile unsigned char*>(p);
    while (n-- > 0) *v++ = 0;
}
} // namespace

void set_shim_error(const char* message) { t_shim_error = message == nullptr ? "" : message; }
void clear_shim_error() { t_shim_error.clear(); }
const std::string& shim_error() { return t_shim_error; }

CStr::CStr(JNIEnv* env, jbyteArray bytes) {
    if (bytes == nullptr) return;
    is_null_ = false;
    const jsize n = env->GetArrayLength(bytes);
    buffer_.assign(static_cast<size_t>(n) + 1, '\0');
    if (n > 0) env->GetByteArrayRegion(bytes, 0, n, reinterpret_cast<jbyte*>(buffer_.data()));
    if (env->ExceptionCheck()) {
        env->ExceptionClear();
        ok_ = false;
        set_shim_error("could not read a string argument");
    }
}

CStr::~CStr() {
    if (!buffer_.empty()) wipe(buffer_.data(), buffer_.size());
}

jbyteArray to_bytes(JNIEnv* env, const char* text) {
    if (text == nullptr) return nullptr;
    const size_t n = std::strlen(text);
    jbyteArray out = env->NewByteArray(static_cast<jsize>(n));
    if (out == nullptr) {
        env->ExceptionClear();
        return nullptr;
    }
    if (n > 0) env->SetByteArrayRegion(out, 0, static_cast<jsize>(n), reinterpret_cast<const jbyte*>(text));
    return out;
}

jbyteArray fixed_to_bytes(JNIEnv* env, const char* field, size_t capacity) {
    const char* end = static_cast<const char*>(std::memchr(field, '\0', capacity));
    const size_t n = end == nullptr ? capacity : static_cast<size_t>(end - field);
    jbyteArray out = env->NewByteArray(static_cast<jsize>(n));
    if (out == nullptr) {
        env->ExceptionClear();
        return nullptr;
    }
    if (n > 0) env->SetByteArrayRegion(out, 0, static_cast<jsize>(n), reinterpret_cast<const jbyte*>(field));
    return out;
}

bool copy_fixed(char* field, size_t capacity, const CStr& value, const char* name) {
    std::memset(field, 0, capacity);
    if (value.get() == nullptr) return true;
    if (value.size() >= capacity) {
        std::string m = std::string(name) + " does not fit its field (" + std::to_string(capacity - 1) + " bytes)";
        set_shim_error(m.c_str());
        return false;
    }
    std::memcpy(field, value.get(), value.size());
    return true;
}

bool has_length(JNIEnv* env, jarray array, jsize minimum) {
    if (array == nullptr || env->GetArrayLength(array) < minimum) {
        set_shim_error("an output array is missing or too short");
        return false;
    }
    return true;
}

void put_int(JNIEnv* env, jintArray array, jsize index, jint value) { env->SetIntArrayRegion(array, index, 1, &value); }

void put_long(JNIEnv* env, jlongArray array, jsize index, jlong value) {
    env->SetLongArrayRegion(array, index, 1, &value);
}

void put_bytes(JNIEnv* env, jobjectArray array, jsize index, jbyteArray value) {
    env->SetObjectArrayElement(array, index, value);
    if (value != nullptr) env->DeleteLocalRef(value);
}

JNIEnv* attached_env(const char* name) {
    if (g_vm == nullptr) return nullptr;
    JNIEnv* env = nullptr;
    if (g_vm->GetEnv(reinterpret_cast<void**>(&env), JNI_VERSION_1_6) == JNI_OK) return env;
    JavaVMAttachArgs args;
    args.version = JNI_VERSION_1_6;
    args.name = const_cast<char*>(name);
    args.group = nullptr;
#if defined(__ANDROID__)
    if (g_vm->AttachCurrentThreadAsDaemon(&env, &args) != JNI_OK) return nullptr;
#else
    if (g_vm->AttachCurrentThreadAsDaemon(reinterpret_cast<void**>(&env), &args) != JNI_OK) return nullptr;
#endif
    // A non-null key value makes the destructor run at thread exit: DetachCurrentThread exactly once.
    pthread_once(&g_detach_once, make_detach_key);
    pthread_setspecific(g_detach_key, env);
    return env;
}

void LogQueue::push(int level, const char* message) {
    {
        std::lock_guard<std::mutex> lock(mutex_);
        if (stopped_) return;
        if (lines_.size() >= kCapacity) {
            lines_.pop_front();
            ++dropped_;
        }
        lines_.push_back(LogLine{level, message == nullptr ? std::string() : std::string(message)});
    }
    cv_.notify_one();
}

bool LogQueue::pop_all(std::vector<LogLine>& out, size_t& dropped) {
    std::unique_lock<std::mutex> lock(mutex_);
    cv_.wait(lock, [this] { return stopped_ || !lines_.empty(); });
    if (lines_.empty()) return false; // stopped and drained
    out.assign(std::make_move_iterator(lines_.begin()), std::make_move_iterator(lines_.end()));
    lines_.clear();
    dropped = dropped_;
    dropped_ = 0;
    return true;
}

void LogQueue::stop() {
    {
        std::lock_guard<std::mutex> lock(mutex_);
        stopped_ = true;
    }
    cv_.notify_all();
}

} // namespace dgjni

extern "C" JNIEXPORT jint JNICALL JNI_OnLoad(JavaVM* vm, void*) {
    dgjni::g_vm = vm;
    return JNI_VERSION_1_6;
}
