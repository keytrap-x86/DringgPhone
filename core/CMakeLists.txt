# dringg_core — the shared native engine behind the public C ABI.

# Add new translation units here (e.g. src/account_manager.cpp, src/api_account.cpp).
set(DRINGG_CORE_SOURCES
  src/account_manager.cpp
  src/api_account.cpp
  src/api_audio.cpp
  src/api_call.cpp
  src/api_engine.cpp
  src/api_library.cpp
  src/api_storage.cpp
  src/audio_devices.cpp
  src/audio_open.cpp
  src/call_history.cpp
  src/call_manager.cpp
  src/call_transfer.cpp
  src/dns_config.cpp
  src/engine.cpp
  src/error.cpp
  src/event_dispatcher.cpp
  src/log.cpp
  src/poll_waker.cpp
  src/retry_policy.cpp
  src/saved_accounts.cpp
  src/storage/database.cpp
  src/storage/persistence.cpp
  src/storage/schema.cpp
  src/trust_store_posix.cpp   # PEM handling (all platforms) + Linux system-store discovery
)
if(APPLE)
  list(APPEND DRINGG_CORE_SOURCES src/trust_store_apple.cpp)  # Keychain trust-store export
endif()

add_library(dringg_core STATIC ${DRINGG_CORE_SOURCES})
add_library(dringg::core ALIAS dringg_core)

target_include_directories(dringg_core
  PUBLIC  ${CMAKE_CURRENT_SOURCE_DIR}/include
  PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/src)
target_compile_features(dringg_core PUBLIC cxx_std_20)
target_compile_definitions(dringg_core PRIVATE DRINGG_VERSION_STRING="${PROJECT_VERSION}")
# SQLite (system library; ADR 0004): macOS SDK, libsqlite3-dev on Linux.
find_package(SQLite3 REQUIRED)
target_link_libraries(dringg_core PRIVATE dringg_pjproject Threads::Threads SQLite::SQLite3)

# The trust store uses the OpenSSL that PJSIP links (ADR 0006) to normalise PEM
# bundles. Its headers sit next to the libcrypto found for PJSIP.
set(_dg_openssl_hints "")
if(DRINGG_LIB_crypto)
  get_filename_component(_dg_crypto_dir "${DRINGG_LIB_crypto}" DIRECTORY)
  list(APPEND _dg_openssl_hints "${_dg_crypto_dir}/../include")
endif()
if(DEFINED ENV{OPENSSL_ROOT_DIR})
  list(APPEND _dg_openssl_hints "$ENV{OPENSSL_ROOT_DIR}/include")
endif()
find_path(DRINGG_OPENSSL_INCLUDE_DIR openssl/x509.h HINTS ${_dg_openssl_hints})
if(NOT DRINGG_OPENSSL_INCLUDE_DIR)
  message(FATAL_ERROR "OpenSSL headers (openssl/x509.h) not found; set OPENSSL_ROOT_DIR")
endif()
target_include_directories(dringg_core SYSTEM PRIVATE ${DRINGG_OPENSSL_INCLUDE_DIR})
if(APPLE)
  target_link_libraries(dringg_core PRIVATE "-framework Security" "-framework CoreFoundation")
endif()

if(MSVC)
  target_compile_options(dringg_core PRIVATE /W4)
else()
  target_compile_options(dringg_core PRIVATE -Wall -Wextra -Wpedantic)
endif()

if(DRINGG_BUILD_TESTS)
  add_subdirectory(tests)
endif()
