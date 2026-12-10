include(FetchContent)

# doctest, pinned (ADR 0008). Only the single header and the CTest discovery
# script are used, so the project's own CMakeLists is not added.
FetchContent_Declare(doctest
  URL      https://github.com/doctest/doctest/archive/refs/tags/v2.4.12.tar.gz
  URL_HASH SHA256=73381c7aa4dee704bd935609668cf41880ea7f19fa0504a200e13b74999c2d70
  SOURCE_SUBDIR do-not-add-subdirectory
  DOWNLOAD_EXTRACT_TIMESTAMP TRUE)
FetchContent_MakeAvailable(doctest)

add_library(dringg_doctest INTERFACE)
target_include_directories(dringg_doctest SYSTEM INTERFACE ${doctest_SOURCE_DIR})
include(${doctest_SOURCE_DIR}/scripts/cmake/doctest.cmake)

add_executable(dringg_core_tests
  test_main.cpp
  test_abi_layout.cpp
  test_account.cpp
  test_address_selection.cpp
  test_source_addr.cpp
  test_account_live.cpp
  test_audio_devices.cpp
  test_audio_open.cpp
  test_call.cpp
  test_call_history.cpp
  test_call_live.cpp
  test_call_recording.cpp
  test_call_sipp.cpp
  test_call_transfer.cpp
  test_dns.cpp
  test_engine.cpp
  test_history_contention.cpp
  test_incoming_network_change.cpp
  test_events.cpp
  test_push.cpp
  test_presence.cpp
  test_library.cpp
  test_recovery.cpp
  test_redaction.cpp
  test_retry_policy.cpp
  test_run_on_engine.cpp
  test_saved_accounts.cpp
  test_storage.cpp
  test_trust_store.cpp
  test_transfer_sipp.cpp
)
target_include_directories(dringg_core_tests PRIVATE ${PROJECT_SOURCE_DIR}/core/src)
target_link_libraries(dringg_core_tests PRIVATE dringg_core dringg_pjproject dringg_doctest Threads::Threads SQLite::SQLite3)
# test_trust_store.cpp decodes certificates with the OpenSSL that PJSIP links.
target_include_directories(dringg_core_tests SYSTEM PRIVATE ${DRINGG_OPENSSL_INCLUDE_DIR})
# SIPp scenarios used by test_call_sipp.cpp and test_transfer_sipp.cpp (tests skip when sipp is not on PATH).
# tls/test-anchor.pem: a throwaway self-signed certificate (its key was discarded) that tests trust where
# the core has no OS trust store (Windows; dgtest::enable_tls in test_support.hpp).
if(ANDROID)
  # Android: the binary runs on a device/emulator from DRINGG_ANDROID_TEST_DIR (scripts/test-core-android.sh
  # pushes sipp/ and tls/ there), not from this checkout.
  set(DRINGG_ANDROID_TEST_DIR "/data/local/tmp/dringg" CACHE STRING "Device directory the Android test binary runs from")
  target_compile_definitions(dringg_core_tests PRIVATE
    DRINGG_SIPP_SCENARIO_DIR="${DRINGG_ANDROID_TEST_DIR}/sipp"
    DRINGG_TEST_ANCHOR_PEM="${DRINGG_ANDROID_TEST_DIR}/tls/test-anchor.pem")
  target_link_options(dringg_core_tests PRIVATE "-Wl,-z,max-page-size=16384")
  # The test harness (test_support.hpp: posix_spawnp for SIPp/openssl helpers) needs API 28; the core it
  # links stays at the project's minSdk. Only this executable is compiled and linked for API 28 (a later
  # --target wins in clang), so it runs on API 28+ devices/emulators only.
  if(CMAKE_CXX_COMPILER_TARGET MATCHES "^(.*android)([0-9]+)$" AND CMAKE_MATCH_2 LESS 28)
    set(_dg_test_target "${CMAKE_MATCH_1}28")
    target_compile_options(dringg_core_tests PRIVATE "--target=${_dg_test_target}")
    target_link_options(dringg_core_tests PRIVATE "--target=${_dg_test_target}")
  endif()
else()
target_compile_definitions(dringg_core_tests PRIVATE
  DRINGG_SIPP_SCENARIO_DIR="${CMAKE_CURRENT_SOURCE_DIR}/sipp"
  DRINGG_TEST_ANCHOR_PEM="${CMAKE_CURRENT_SOURCE_DIR}/tls/test-anchor.pem")
endif()
if(NOT MSVC)
  target_compile_options(dringg_core_tests PRIVATE -Wall -Wextra -Wpedantic)
endif()

# One CTest test per doctest test case (each runs in its own process). Not for Android: discovery runs
# the cross-compiled binary on the build host; scripts/test-core-android.sh runs it via adb.
if(NOT ANDROID)
  doctest_discover_tests(dringg_core_tests)
endif()
