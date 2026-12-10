/* DringgPhone PJSIP compile-time configuration (all platforms). */
#define PJ_HAS_IPV6 1
#define PJSUA_MAX_CALLS 8
#define PJSUA_MAX_ACC 16
#define PJMEDIA_HAS_VIDEO 0
#define PJMEDIA_HAS_SRTP 1
#define PJSIP_HAS_TLS_TRANSPORT 1
#define PJMEDIA_HAS_OPUS_CODEC 1
#define PJMEDIA_HAS_G722_CODEC 1
/* Unused codecs: keep the binary and attack surface small. */
#define PJMEDIA_HAS_SPEEX_CODEC 0
#define PJMEDIA_HAS_ILBC_CODEC 0
#define PJMEDIA_HAS_GSM_CODEC 0
#define PJMEDIA_HAS_L16_CODEC 0
#define PJMEDIA_HAS_G7221_CODEC 0

/* iOS (the 2.17 equivalent of PJ_CONFIG_IPHONE in config_site_sample.h; that sample is not
 * included, only the settings DringgPhone needs are set here). */
#if defined(__APPLE__)
#include <TargetConditionals.h>
#if TARGET_OS_IPHONE
#define PJMEDIA_AUDIO_DEV_HAS_PORTAUDIO 0
#define PJMEDIA_AUDIO_DEV_HAS_WMME 0
#define PJMEDIA_AUDIO_DEV_HAS_COREAUDIO 1
#define PJSUA_DEFAULT_CODEC_QUALITY 4
/* Use Apple's Network.framework / SecTrust backend for TLS on iOS (CORE-040) so
 * DG_TLS_TRUST_SYSTEM verifies against the iOS system trust store natively, while
 * keeping OpenSSL linked for SRTP and PEM normalisation. os_auto.h is included
 * before config_site.h by pj/config.h, so undefine PJ_SSL_SOCK_IMP first. */
#ifndef PJ_HAS_SSL_SOCK
#define PJ_HAS_SSL_SOCK 1
#endif
#undef PJ_SSL_SOCK_IMP
#define PJ_SSL_SOCK_IMP PJ_SSL_SOCK_IMP_APPLE
#endif
#endif

/* Android (NDK build: scripts/build-pjsip-android.sh). __ANDROID__ is the compiler's own define, so this
 * block is invisible to every other platform. */
#if defined(__ANDROID__)
/* Audio backend: OpenSL ES, the native backend PJSIP ships (no extra dependency; Oboe is not approved as a
 * dependency, media-engine.md M-6 stays open). The default PJSIP Android backend, android_jni_dev.c, drives
 * AudioRecord/AudioTrack through JNI from PJSIP's own threads, which threading-model.md rules out. */
#define PJMEDIA_AUDIO_DEV_HAS_OPENSL 1
#define PJMEDIA_AUDIO_DEV_HAS_ANDROID_JNI 0
/* No JNI_OnLoad inside pjlib: the core's .so is loaded by the app's own JNI layer, which owns JNI_OnLoad.
 * Nothing left in this build needs the JVM (video and MediaCodec are off; the GUID generator is
 * guid_simple.c, see scripts/build-pjsip-android.sh). */
#define PJ_JNI_HAS_JNI_ONLOAD 0
#define PJMEDIA_HAS_ANDROID_MEDIACODEC 0
#endif

/* Windows desktop (MSVC build: scripts/build-deps-windows.ps1). PJSIP's Visual Studio projects have no
 * configure step, so what ./configure detects on Unix is requested here. */
#if defined(_WIN32)
/* TLS through the pinned OpenSSL (configure sets this from --with-ssl on Unix); PJ_SSL_SOCK_IMP then
 * defaults to PJ_SSL_SOCK_IMP_OPENSSL. */
#define PJ_HAS_SSL_SOCK 1
/* Audio backend. PJSIP 2.17's WASAPI backend (wasapi_dev.cpp, PJMEDIA_AUDIO_DEV_HAS_WASAPI) is written for
 * UWP only (C++/CX, Windows::Media::Devices, ActivateAudioInterfaceAsync; its .vcxproj compiles it only when
 * API_Family != WinDesktop), so a desktop build cannot use it. The desktop backend is WMME (waveIn/waveOut),
 * which Windows Vista+ routes through the WASAPI shared-mode audio engine. */
#define PJMEDIA_AUDIO_DEV_HAS_WASAPI 0
#define PJMEDIA_AUDIO_DEV_HAS_WMME 1
/* Resolve the full endpoint friendly name through its exact MMDevice id.
 * The Windows build retains a UTF-8 copy beyond PJSIP's fixed-size name field. */
#define PJMEDIA_WMME_DEV_USE_MMDEVICE_API 1
#endif
