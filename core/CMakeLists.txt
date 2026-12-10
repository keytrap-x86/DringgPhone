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
  src/api_presence.cpp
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
  src/presence_manager.cpp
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
if(ANDROID)
  # Android (BUILD-ANDROID): OpenSSL, Opus, SQLite and PJSIP are built by scripts/build-deps-android.sh and
  # scripts/build-pjsip-android.sh into third_party/install/android-<abi>/{include,lib} and .../pjsip;
  # configure with the NDK toolchain file and -DDRINGG_PJSIP_PREFIX=<that>/pjsip (scripts/build-core-android.sh).
  # The NDK has no SQLite the app may link: the pinned amalgamation of that prefix is used (as on Windows).
  if(NOT DRINGG_PJSIP_PREFIX MATCHES "/android-${ANDROID_ABI}/pjsip/?$")
    message(FATAL_ERROR
      "Android build (ABI ${ANDROID_ABI}) needs the PJSIP built for it, but DRINGG_PJSIP_PREFIX is ${DRINGG_PJSIP_PREFIX}.\n"
      "Run scripts/build-core-android.sh ${ANDROID_ABI}, or configure with "
      "-DDRINGG_PJSIP_PREFIX=${PROJECT_SOURCE_DIR}/third_party/install/android-${ANDROID_ABI}/pjsip")
  endif()
  get_filename_component(DRINGG_ANDROID_DEPS_PREFIX "${DRINGG_PJSIP_PREFIX}" DIRECTORY)
  set(SQLite3_INCLUDE_DIR "${DRINGG_ANDROID_DEPS_PREFIX}/include" CACHE PATH "SQLite headers")
  set(SQLite3_LIBRARY "${DRINGG_ANDROID_DEPS_PREFIX}/lib/libsqlite3.a" CACHE FILEPATH "SQLite library")
  # The root CMakeLists.txt reads PJSIP's relocatable libpjproject.pc (prefix=${pcfiledir}/../..); the
  # -lssl -lcrypto -lopus it names stay bare there (the NDK toolchain confines find_library to the
  # sysroot), so the directory of the pinned Android builds goes on the link line.
  target_link_directories(dringg_pjproject INTERFACE "${DRINGG_ANDROID_DEPS_PREFIX}/lib")
  # libpjproject.pc also names -lstdc++, which the NDK resolves to libc++_shared.so; the C++ runtime is
  # chosen by ANDROID_STL instead (c++_static in scripts/build-core-android.sh: libdringg.so is the only
  # C++ library of the app and needs no libc++_shared.so next to it).
  get_target_property(_dg_pj_link dringg_pjproject INTERFACE_LINK_LIBRARIES)
  list(REMOVE_ITEM _dg_pj_link "-lstdc++")
  set_property(TARGET dringg_pjproject PROPERTY INTERFACE_LINK_LIBRARIES "${_dg_pj_link}")
endif()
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
elseif(ANDROID)
  # The Android OpenSSL sits next to the Android PJSIP, outside the NDK sysroot.
  list(APPEND _dg_openssl_hints "${DRINGG_ANDROID_DEPS_PREFIX}/include")
  set(_dg_openssl_find_opts NO_DEFAULT_PATH NO_CMAKE_FIND_ROOT_PATH)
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
  elseif(CMAKE_SYSTEM_NAME STREQUAL "iOS")
    # PJSIP's Apple SSL backend (PJ_SSL_SOCK_IMP_APPLE) uses Network.framework and Security.framework (SecTrust).
    target_link_libraries(dringg_core PRIVATE "-framework Network" "-framework Security" "-framework CoreFoundation")
  endif()
  # iOS: PJSIP's CoreAudio backend needs AVFoundation, AudioToolbox and
  # Foundation; they come from the iOS libpjproject.pc (Libs.private).
endif()

if(MSVC)
  target_compile_options(dringg_core PRIVATE /W4)
else()
  target_compile_options(dringg_core PRIVATE -Wall -Wextra -Wpedantic)
endif()

if(ANDROID)
  # libdringg.so (BUILD-ANDROID): the whole dringg_core archive plus PJSIP, OpenSSL, Opus, SQLite and the
  # static libc++ (ANDROID_STL=c++_static) in one shared library for System.loadLibrary("dringg"). Only the
  # C ABI (dg_*) is exported, plus room for the JNI layer (JNI_On*, Java_*) that will be linked into it.
  # 16 KB page alignment (Android 15+ devices, the 16 KB emulator images) is requested explicitly.
  set(_dg_so_src "${CMAKE_CURRENT_BINARY_DIR}/dringg_android_so.c")
  set(_dg_so_map "${CMAKE_CURRENT_BINARY_DIR}/libdringg.map")
  file(WRITE "${_dg_so_src}" "/* libdringg.so: dringg_core is linked in whole (core/CMakeLists.txt). */\n")
  file(WRITE "${_dg_so_map}" "{\n  global:\n    dg_*;\n    JNI_On*;\n    Java_*;\n  local:\n    *;\n};\n")
  add_library(dringg_shared SHARED "${_dg_so_src}")
  set_target_properties(dringg_shared PROPERTIES OUTPUT_NAME dringg LINK_DEPENDS "${_dg_so_map}")
  target_link_libraries(dringg_shared PRIVATE "$<LINK_LIBRARY:WHOLE_ARCHIVE,dringg_core>")
  target_link_options(dringg_shared PRIVATE
    "-Wl,--version-script=${_dg_so_map}" "-Wl,-z,max-page-size=16384" "-Wl,--no-undefined")
endif()

# Desktop shared library (ADR 0016): libdringg.dylib / libdringg.so / dringg.dll, the whole dringg_core archive
# plus PJSIP, OpenSSL and Opus in ONE library that exports only the C ABI (dg_*), so a host without a C toolchain
# (Go with purego / syscall.LoadLibrary, no cgo) can load it at run time. Additive: OFF by default, the static
# target above is unchanged. The exported names are read from the public header (every DG_API ... dg_*( ... )),
# so a new function is exported without touching this file.
option(DRINGG_BUILD_DESKTOP_SHARED "Build the desktop shared library of the core (target dringg_desktop_shared)" OFF)
if(DRINGG_BUILD_DESKTOP_SHARED AND NOT ANDROID AND NOT CMAKE_SYSTEM_NAME STREQUAL "iOS")
  # The header is a configure dependency: a new dg_* declaration re-runs configure and regenerates the export list.
  set(_dg_header "${CMAKE_CURRENT_SOURCE_DIR}/include/dringg/dringg.h")
  set_property(DIRECTORY APPEND PROPERTY CMAKE_CONFIGURE_DEPENDS "${_dg_header}")
  file(STRINGS "${_dg_header}" _dg_decls REGEX "DG_CALL +dg_[a-z0-9_]+ *\\(")
  set(_dg_exports "")
  foreach(_dg_line IN LISTS _dg_decls)
    if(_dg_line MATCHES "DG_CALL +(dg_[a-z0-9_]+) *\\(")
      list(APPEND _dg_exports "${CMAKE_MATCH_1}")
    endif()
  endforeach()
  list(REMOVE_DUPLICATES _dg_exports)
  list(LENGTH _dg_exports _dg_export_count)
  if(_dg_export_count LESS 20)
    message(FATAL_ERROR "desktop shared library: found only ${_dg_export_count} dg_* declarations in dringg.h")
  endif()
  message(STATUS "desktop shared library exports ${_dg_export_count} dg_* functions")

  set(_dg_dsk_src "${CMAKE_CURRENT_BINARY_DIR}/dringg_desktop_so.c")
  file(WRITE "${_dg_dsk_src}" "/* libdringg: dringg_core is linked in whole (core/CMakeLists.txt). */\n")
  add_library(dringg_desktop_shared SHARED "${_dg_dsk_src}")
  set_target_properties(dringg_desktop_shared PROPERTIES OUTPUT_NAME dringg LINKER_LANGUAGE CXX)
  target_link_libraries(dringg_desktop_shared PRIVATE "$<LINK_LIBRARY:WHOLE_ARCHIVE,dringg_core>")

  if(APPLE)
    # One symbol per line, with the leading underscore of Mach-O.
    set(_dg_dsk_list "${CMAKE_CURRENT_BINARY_DIR}/libdringg.exports")
    set(_dg_text "")
    foreach(_dg_name IN LISTS _dg_exports)
      string(APPEND _dg_text "_${_dg_name}\n")
    endforeach()
    file(WRITE "${_dg_dsk_list}" "${_dg_text}")
    set_target_properties(dringg_desktop_shared PROPERTIES LINK_DEPENDS "${_dg_dsk_list}" MACOSX_RPATH ON)
    target_link_options(dringg_desktop_shared PRIVATE "-Wl,-exported_symbols_list,${_dg_dsk_list}" "-Wl,-dead_strip")
  elseif(WIN32)
    # MSVC: the module-definition file is the export list (DG_API is not dllexport in the static objects);
    # /WHOLEARCHIVE comes from the WHOLE_ARCHIVE link feature above. NOT built or run on this host.
    set(_dg_dsk_def "${CMAKE_CURRENT_BINARY_DIR}/dringg.def")
    set(_dg_text "LIBRARY dringg\nEXPORTS\n")
    foreach(_dg_name IN LISTS _dg_exports)
      string(APPEND _dg_text "    ${_dg_name}\n")
    endforeach()
    file(WRITE "${_dg_dsk_def}" "${_dg_text}")
    set_target_properties(dringg_desktop_shared PROPERTIES LINK_DEPENDS "${_dg_dsk_def}")
    target_link_options(dringg_desktop_shared PRIVATE "/DEF:${_dg_dsk_def}")
  else()
    # Linux: a version script; everything else stays local to the library.
    set(_dg_dsk_map "${CMAKE_CURRENT_BINARY_DIR}/libdringg.map")
    set(_dg_text "{\n  global:\n")
    foreach(_dg_name IN LISTS _dg_exports)
      string(APPEND _dg_text "    ${_dg_name};\n")
    endforeach()
    string(APPEND _dg_text "  local:\n    *;\n};\n")
    file(WRITE "${_dg_dsk_map}" "${_dg_text}")
    set_target_properties(dringg_desktop_shared PROPERTIES LINK_DEPENDS "${_dg_dsk_map}")
    target_link_options(dringg_desktop_shared PRIVATE "-Wl,--version-script=${_dg_dsk_map}" "-Wl,--no-undefined")
  endif()
endif()

if(DRINGG_BUILD_TESTS)
  add_subdirectory(tests)
endif()
