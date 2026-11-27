cmake_minimum_required(VERSION 3.25)

project(DringgPhone VERSION 0.1.0 LANGUAGES C CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)
set(CMAKE_CXX_VISIBILITY_PRESET hidden)
set(CMAKE_C_VISIBILITY_PRESET hidden)
set(CMAKE_VISIBILITY_INLINES_HIDDEN ON)
set(CMAKE_EXPORT_COMPILE_COMMANDS ON)

option(DRINGG_BUILD_TESTS "Build the DringgPhone unit tests" ${PROJECT_IS_TOP_LEVEL})
set(DRINGG_SANITIZE "" CACHE STRING
    "Comma-separated -fsanitize= list for the whole build (e.g. address,undefined or thread)")

if(DRINGG_SANITIZE)
  add_compile_options(-fsanitize=${DRINGG_SANITIZE} -fno-omit-frame-pointer -fno-sanitize-recover=all)
  add_link_options(-fsanitize=${DRINGG_SANITIZE})
endif()

find_package(Threads REQUIRED)

if(WIN32)
# ---------------------------------------------------------------------------
# Windows (MSVC): PJSIP, OpenSSL, Opus and SQLite built by
# scripts/build-deps-windows.ps1 into third_party/install/windows-x64 (no
# pkg-config on Windows: the libraries are listed explicitly). Configure with
# the windows-dev / windows-release presets (CMakePresets.json).
# ---------------------------------------------------------------------------
if(NOT MSVC OR NOT CMAKE_SIZEOF_VOID_P EQUAL 8)
  message(FATAL_ERROR "The Windows build supports MSVC x64 only (run from a VS x64 developer environment).")
endif()
option(DRINGG_WINDOWS_STATIC_CRT "Use the isolated /MT dependency prefix for standalone Windows releases" OFF)
if(DRINGG_WINDOWS_STATIC_CRT)
  set(_dg_expected_crt "MultiThreaded")
  set(_dg_default_windows_deps "windows-x64-static")
else()
  set(_dg_expected_crt "MultiThreadedDLL")
  set(_dg_default_windows_deps "windows-x64")
endif()
if(NOT CMAKE_MSVC_RUNTIME_LIBRARY STREQUAL "${_dg_expected_crt}")
  # All native objects must match the selected release CRT. Existing Rust builds keep /MD;
  # the standalone MyGo executable opts into a separate /MT dependency prefix.
  message(FATAL_ERROR "Configure with -DCMAKE_MSVC_RUNTIME_LIBRARY=${_dg_expected_crt} and dependencies built for that CRT.")
endif()
# /utf-8: sources are UTF-8; without it MSVC reads them in the system code page (e.g. 1252) and re-encodes
# non-ASCII string literals. NOMINMAX / WIN32_LEAN_AND_MEAN: <windows.h> (PJSIP's headers, secure_zero.hpp)
# must neither define min/max macros nor pull in the old <winsock.h>, which clashes with <winsock2.h>.
add_compile_options(/utf-8)
add_compile_definitions(NOMINMAX WIN32_LEAN_AND_MEAN)
set(DRINGG_WINDOWS_DEPS_PREFIX "${PROJECT_SOURCE_DIR}/third_party/install/${_dg_default_windows_deps}"
    CACHE PATH "Install prefix of OpenSSL, Opus and SQLite built by scripts/build-deps-windows.ps1")
set(DRINGG_PJSIP_PREFIX "${DRINGG_WINDOWS_DEPS_PREFIX}/pjsip"
    CACHE PATH "Install prefix of the pinned PJSIP build")
set(_dg_pjlib "${DRINGG_PJSIP_PREFIX}/lib/pjproject.lib")
if(NOT EXISTS "${_dg_pjlib}")
  message(FATAL_ERROR
    "PJSIP not found: ${_dg_pjlib} does not exist.\n"
    "Build the Windows dependencies first:  powershell -ExecutionPolicy Bypass -File scripts\\build-deps-windows.ps1\n"
    "(or point DRINGG_WINDOWS_DEPS_PREFIX / DRINGG_PJSIP_PREFIX at an existing install).")
endif()
foreach(_dg_name IN ITEMS ssl crypto opus sqlite3)
  set(_dg_file "${_dg_name}")
  if(_dg_name MATCHES "^(ssl|crypto)$")
    set(_dg_file "lib${_dg_name}")  # OpenSSL's static libraries are libssl.lib / libcrypto.lib
  endif()
  find_library(DRINGG_LIB_${_dg_name} NAMES ${_dg_file} PATHS "${DRINGG_WINDOWS_DEPS_PREFIX}/lib" NO_DEFAULT_PATH)
  if(NOT DRINGG_LIB_${_dg_name})
    message(FATAL_ERROR "${_dg_file}.lib not found in ${DRINGG_WINDOWS_DEPS_PREFIX}/lib (run scripts\\build-deps-windows.ps1)")
  endif()
endforeach()
# The SQLite amalgamation of the dependency build (Unix: the system library, ADR 0004).
set(SQLite3_INCLUDE_DIR "${DRINGG_WINDOWS_DEPS_PREFIX}/include" CACHE PATH "SQLite headers")
set(SQLite3_LIBRARY "${DRINGG_LIB_sqlite3}" CACHE FILEPATH "SQLite library")

add_library(dringg_pjproject INTERFACE)
target_include_directories(dringg_pjproject SYSTEM INTERFACE "${DRINGG_PJSIP_PREFIX}/include")
# What PJSIP's VS projects define for x64 (build/vs/pjproject-vs14-common-config.props); config.h would
# derive the same from _WIN64, stated here so consumers and library cannot disagree.
target_compile_definitions(dringg_pjproject INTERFACE PJ_WIN64=1 PJ_M_X86_64=1)
# Win32 import libraries PJSIP and OpenSSL need: the ones their undefined __imp_ symbols resolve to
# (dumpbin /symbols, BUILD-020; the same list as bindings/rust/dringg-sys/build.rs, keep them in sync):
#   ws2_32  sockets (pjlib)                          winmm  WMME audio, timers (pjmedia)
#   ole32   CoCreateGuid (pjlib)                     crypt32, advapi32  certificate store, CryptoAPI (OpenSSL)
#   user32  window station probe (OpenSSL)           uuid   GUID data
# (iphlpapi is loaded at run time by PJSIP; kernel32 and the CRT are linked by default.)
target_link_libraries(dringg_pjproject INTERFACE
  "${_dg_pjlib}" "${DRINGG_LIB_ssl}" "${DRINGG_LIB_crypto}" "${DRINGG_LIB_opus}"
  ws2_32 winmm ole32 crypt32 advapi32 user32 uuid)
message(STATUS "PJSIP (Windows, MSVC) from ${DRINGG_PJSIP_PREFIX}")

else()
# ---------------------------------------------------------------------------
# PJSIP (built by scripts/build-pjsip.sh into third_party/install/<os>-<arch>)
# ---------------------------------------------------------------------------
string(TOLOWER "${CMAKE_HOST_SYSTEM_NAME}" _dg_host_os)
set(DRINGG_PJSIP_PREFIX
    "${PROJECT_SOURCE_DIR}/third_party/install/${_dg_host_os}-${CMAKE_HOST_SYSTEM_PROCESSOR}"
    CACHE PATH "Install prefix of the pinned PJSIP build")
set(_dg_pjsip_pcdir "${DRINGG_PJSIP_PREFIX}/lib/pkgconfig")
if(NOT EXISTS "${_dg_pjsip_pcdir}/libpjproject.pc")
  message(FATAL_ERROR
    "PJSIP not found: ${_dg_pjsip_pcdir}/libpjproject.pc does not exist.\n"
    "Build it first by running:  scripts/build-pjsip.sh\n"
    "(or point DRINGG_PJSIP_PREFIX at an existing PJSIP install).")
endif()

find_package(PkgConfig REQUIRED)
if(DEFINED ENV{PKG_CONFIG_PATH} AND NOT "$ENV{PKG_CONFIG_PATH}" STREQUAL "")
  set(ENV{PKG_CONFIG_PATH} "${_dg_pjsip_pcdir}:$ENV{PKG_CONFIG_PATH}")
else()
  set(ENV{PKG_CONFIG_PATH} "${_dg_pjsip_pcdir}")
endif()
pkg_check_modules(PJPROJECT REQUIRED libpjproject)

# libpjproject.pc names OpenSSL and Opus as bare -l flags without a search
# path; resolve them from the same roots scripts/build-pjsip.sh used.
set(_dg_dep_hints "")
foreach(_var IN ITEMS OPENSSL_ROOT_DIR OPUS_ROOT_DIR)
  if(DEFINED ENV{${_var}})
    list(APPEND _dg_dep_hints "$ENV{${_var}}/lib")
  endif()
endforeach()
find_program(DRINGG_BREW brew)
if(DRINGG_BREW)
  foreach(_formula IN ITEMS openssl@3 opus)
    execute_process(COMMAND "${DRINGG_BREW}" --prefix ${_formula}
                    OUTPUT_VARIABLE _dg_brew_prefix OUTPUT_STRIP_TRAILING_WHITESPACE
                    RESULT_VARIABLE _dg_brew_rc ERROR_QUIET)
    if(_dg_brew_rc EQUAL 0 AND _dg_brew_prefix)
      list(APPEND _dg_dep_hints "${_dg_brew_prefix}/lib")
    endif()
  endforeach()
endif()

add_library(dringg_pjproject INTERFACE)
target_include_directories(dringg_pjproject SYSTEM INTERFACE ${PJPROJECT_STATIC_INCLUDE_DIRS})
target_compile_options(dringg_pjproject INTERFACE ${PJPROJECT_STATIC_CFLAGS_OTHER})
set(_dg_pj_libs "")
set(_dg_next_is_framework FALSE)
foreach(_flag IN LISTS PJPROJECT_STATIC_LDFLAGS)
  if(_dg_next_is_framework)
    list(APPEND _dg_pj_libs "-framework ${_flag}")
    set(_dg_next_is_framework FALSE)
  elseif(_flag STREQUAL "-framework")
    set(_dg_next_is_framework TRUE)
  elseif(_flag MATCHES "^-L(.+)$")
    target_link_directories(dringg_pjproject INTERFACE "${CMAKE_MATCH_1}")
  elseif(_flag MATCHES "^-l(ssl|crypto|opus)$")
    set(_dg_name "${CMAKE_MATCH_1}")
    find_library(DRINGG_LIB_${_dg_name} NAMES ${_dg_name} HINTS ${_dg_dep_hints})
    if(DRINGG_LIB_${_dg_name})
      list(APPEND _dg_pj_libs "${DRINGG_LIB_${_dg_name}}")
    else()
      list(APPEND _dg_pj_libs "${_flag}")
    endif()
  else()
    list(APPEND _dg_pj_libs "${_flag}")
  endif()
endforeach()
target_link_libraries(dringg_pjproject INTERFACE ${_dg_pj_libs})
message(STATUS "PJSIP ${PJPROJECT_VERSION} from ${DRINGG_PJSIP_PREFIX}")
endif()

if(DRINGG_BUILD_TESTS)
  enable_testing()
endif()

add_subdirectory(core)

if(EXISTS "${CMAKE_CURRENT_SOURCE_DIR}/tools/dringg-cli/CMakeLists.txt")
  add_subdirectory(tools/dringg-cli)
endif()
