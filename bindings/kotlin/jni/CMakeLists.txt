# JNI shim of the Kotlin binding (BIND-020). Built by AGP's externalNativeBuild ONLY when the Gradle property
# dringg.native=true is set (bindings/kotlin/build.gradle.kts), once per ABI of dringg.abis. Inputs (README.md):
#
#   DRINGG_REPO_ROOT     the repository root; the prebuilt core is looked up per ABI at
#                          1. build/android/jniLibs/${ANDROID_ABI}/libdringg.so      (scripts/build-core-android.sh)
#                          2. third_party/install/android-${ANDROID_ABI}/lib/libdringg.so
#   DRINGG_CORE_LIBRARY  optional explicit path to libdringg.so (overrides the lookup; single-ABI builds only)
#   DRINGG_CORE_INCLUDE  directory holding dringg/dringg.h (default: <repo>/core/include, the authoritative header)
#
# Output: libdringg_jni.so (this shim, static libc++ like the core). AGP packages it together with the IMPORTED
# libdringg.so into the AAR/APK for each ABI.
cmake_minimum_required(VERSION 3.22.1)
project(dringg_jni LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

if(NOT DEFINED DRINGG_REPO_ROOT OR DRINGG_REPO_ROOT STREQUAL "")
    get_filename_component(DRINGG_REPO_ROOT "${CMAKE_CURRENT_LIST_DIR}/../../.." ABSOLUTE)
endif()
if(NOT DEFINED DRINGG_CORE_INCLUDE OR DRINGG_CORE_INCLUDE STREQUAL "")
    set(DRINGG_CORE_INCLUDE "${DRINGG_REPO_ROOT}/core/include")
endif()

if(NOT DEFINED DRINGG_CORE_LIBRARY OR DRINGG_CORE_LIBRARY STREQUAL "")
    set(_candidates
        "${DRINGG_REPO_ROOT}/build/android/jniLibs/${ANDROID_ABI}/libdringg.so"
        "${DRINGG_REPO_ROOT}/third_party/install/android-${ANDROID_ABI}/lib/libdringg.so")
    foreach(_c IN LISTS _candidates)
        if(EXISTS "${_c}")
            set(DRINGG_CORE_LIBRARY "${_c}")
            break()
        endif()
    endforeach()
endif()
if(NOT DEFINED DRINGG_CORE_LIBRARY OR NOT EXISTS "${DRINGG_CORE_LIBRARY}")
    message(FATAL_ERROR
        "The Android core library for ${ANDROID_ABI} is missing (looked for build/android/jniLibs/${ANDROID_ABI}/"
        "libdringg.so and third_party/install/android-${ANDROID_ABI}/lib/libdringg.so under ${DRINGG_REPO_ROOT}).\n"
        "Build it first (scripts/build-core-android.sh ${ANDROID_ABI}) or build without -Pdringg.native=true.")
endif()
if(NOT EXISTS "${DRINGG_CORE_INCLUDE}/dringg/dringg.h")
    message(FATAL_ERROR "dringg/dringg.h not found under DRINGG_CORE_INCLUDE=${DRINGG_CORE_INCLUDE}")
endif()
message(STATUS "dringg_jni: ${ANDROID_ABI} core = ${DRINGG_CORE_LIBRARY}")

add_library(dringg SHARED IMPORTED)
set_target_properties(dringg PROPERTIES
    IMPORTED_LOCATION "${DRINGG_CORE_LIBRARY}"
    INTERFACE_INCLUDE_DIRECTORIES "${DRINGG_CORE_INCLUDE}")

add_library(dringg_jni SHARED
    dringg_jni_common.cpp
    dringg_jni_engine.cpp
    dringg_jni_calls.cpp
    dringg_jni_audio.cpp
    dringg_jni_storage.cpp)

target_compile_definitions(dringg_jni PRIVATE DRINGG_USE_SHARED)
target_compile_options(dringg_jni PRIVATE -Wall -Wextra -Werror -fvisibility=hidden)
target_link_libraries(dringg_jni PRIVATE dringg)
# 16 KB page size compatibility (Android 15+ devices with 16 KB pages; required for Play from late 2025).
# --exclude-libs,ALL: the statically linked libc++ stays private (only JNI_OnLoad and Java_* are exported).
target_link_options(dringg_jni PRIVATE "-Wl,-z,max-page-size=16384" "-Wl,--no-undefined" "-Wl,--exclude-libs,ALL")
