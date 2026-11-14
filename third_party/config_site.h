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
#endif
#endif
