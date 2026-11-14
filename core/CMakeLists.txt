# dringg_core — the shared native engine behind the public C ABI.

# iOS (CORE-039). Configure with the CMake-native iOS support, e.g. for the
# simulator:
#   cmake -S . -B build/ios-sim -G Ninja -DCMAKE_SYSTEM_NAME=iOS \
#     -DCMAKE_OSX_SYSROOT=iphonesimulator -DCMAKE_OSX_ARCHITECTURES=arm64 \
#     -DCMAKE_OSX_DEPLOYMENT_TARGET=16.0 -DDRINGG_BUILD_TESTS=OFF \
#     -DDRINGG_PJSIP_PREFIX=$PWD/third_party/install/ios-arm64-simulator/pjsip
# (device: CMAKE_OSX_SYSROOT=iphoneos, prefix third_party/install/ios-arm64/pjsip).
# DEVELOPER_DIR must point at a full Xcode (not the Command Line Tools). Only
# the static library is built for iOS (tests and the CLI cannot run there).
# The root CMakeLists.txt derives its default PJSIP prefix from the HOST, so
# without -DDRINGG_PJSIP_PREFIX an iOS configure would silently pick the macOS
# PJSIP: refuse that here with the exact directory that is expected.
if(CMAKE_SYSTEM_NAME STREQUAL "iOS")
  if(CMAKE_OSX_ARCHITECTURES)
    list(GET CMAKE_OSX_ARCHITECTURES 0 _dg_ios_arch)
  else()
    set(_dg_ios_arch arm64)
  endif()
  if(CMAKE_OSX_SYSROOT MATCHES "[Ss]imulator")
    set(_dg_ios_slice "ios-${_dg_ios_arch}-simulator")
  else()
    set(_dg_ios_slice "ios-${_dg_ios_arch}")
  endif()
  # An iOS slice is installed as third_party/install/<slice>/pjsip (OpenSSL and Opus
  # under <slice>/include and <slice>/lib); a plain <slice> prefix is accepted as well.
  set(_dg_ios_expected "${PROJECT_SOURCE_DIR}/third_party/install/${_dg_ios_slice}/pjsip")
  if(NOT DRINGG_PJSIP_PREFIX MATCHES "/${_dg_ios_slice}(/pjsip)?/?$")
    message(FATAL_ERROR
      "iOS build (sysroot '${CMAKE_OSX_SYSROOT}', arch ${_dg_ios_arch}) needs a PJSIP built for "
      "${_dg_ios_slice}, but DRINGG_PJSIP_PREFIX is ${DRINGG_PJSIP_PREFIX}.\n"
      "Expected: ${_dg_ios_expected}/lib/pkgconfig/libpjproject.pc\n"
      "Build PJSIP for that slice, then configure with -DDRINGG_PJSIP_PREFIX=${_dg_ios_expected}")
  endif()
endif()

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
  src/source_addr.cpp       # CORE-041: Via/Contact host from the route to each destination
  src/system_resolver.cpp   # CORE-041: SIP server resolution through the system resolver (Apple default)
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
set(_dg_openssl_find_opts "")
if(CMAKE_SYSTEM_NAME STREQUAL "iOS")
  # The iOS OpenSSL is installed next to the iOS PJSIP (<slice>/include), outside
  # the SDK sysroot that CMake's iOS mode would otherwise confine the search to.
  get_filename_component(_dg_ios_slice_dir "${DRINGG_PJSIP_PREFIX}" DIRECTORY)
  list(APPEND _dg_openssl_hints "${DRINGG_PJSIP_PREFIX}/include" "${_dg_ios_slice_dir}/include")
  set(_dg_openssl_find_opts NO_CMAKE_FIND_ROOT_PATH)
endif()
if(DRINGG_LIB_crypto)
  get_filename_component(_dg_crypto_dir "${DRINGG_LIB_crypto}" DIRECTORY)
  list(APPEND _dg_openssl_hints "${_dg_crypto_dir}/../include")
endif()
if(DEFINED ENV{OPENSSL_ROOT_DIR})
  list(APPEND _dg_openssl_hints "$ENV{OPENSSL_ROOT_DIR}/include")
endif()
find_path(DRINGG_OPENSSL_INCLUDE_DIR openssl/x509.h HINTS ${_dg_openssl_hints} ${_dg_openssl_find_opts})
if(NOT DRINGG_OPENSSL_INCLUDE_DIR)
  message(FATAL_ERROR "OpenSSL headers (openssl/x509.h) not found; set OPENSSL_ROOT_DIR")
endif()
target_include_directories(dringg_core SYSTEM PRIVATE ${DRINGG_OPENSSL_INCLUDE_DIR})
if(APPLE)
  # libresolv: system DNS server discovery on macOS and iOS (dns_config.cpp).
  target_link_libraries(dringg_core PRIVATE resolv)
  if(CMAKE_SYSTEM_NAME STREQUAL "Darwin")
    # Keychain trust-store export (trust_store_apple.cpp, macOS only).
    target_link_libraries(dringg_core PRIVATE "-framework Security" "-framework CoreFoundation")
  endif()
  # iOS: PJSIP's CoreAudio backend needs AVFoundation, AudioToolbox and
  # Foundation; they come from the iOS libpjproject.pc (Libs.private).
endif()

if(MSVC)
  target_compile_options(dringg_core PRIVATE /W4)
else()
  target_compile_options(dringg_core PRIVATE -Wall -Wextra -Wpedantic)
endif()

if(DRINGG_BUILD_TESTS)
  add_subdirectory(tests)
endif()
