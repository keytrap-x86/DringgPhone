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

find_package(Threads REQUIRED)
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

if(DRINGG_BUILD_TESTS)
  enable_testing()
endif()

add_subdirectory(core)

if(EXISTS "${CMAKE_CURRENT_SOURCE_DIR}/tools/dringg-cli/CMakeLists.txt")
  add_subdirectory(tools/dringg-cli)
endif()
