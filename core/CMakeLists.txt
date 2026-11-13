# dringg_core — the shared native engine behind the public C ABI.

# Add new translation units here (e.g. src/account_manager.cpp, src/api_account.cpp).
set(DRINGG_CORE_SOURCES
  src/account_manager.cpp
  src/api_account.cpp
  src/api_audio.cpp
  src/api_call.cpp
  src/api_engine.cpp
  src/api_library.cpp
  src/audio_devices.cpp
  src/call_manager.cpp
  src/engine.cpp
  src/error.cpp
  src/event_dispatcher.cpp
  src/log.cpp
  src/poll_waker.cpp
)

add_library(dringg_core STATIC ${DRINGG_CORE_SOURCES})
add_library(dringg::core ALIAS dringg_core)

target_include_directories(dringg_core
  PUBLIC  ${CMAKE_CURRENT_SOURCE_DIR}/include
  PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/src)
target_compile_features(dringg_core PUBLIC cxx_std_20)
target_compile_definitions(dringg_core PRIVATE DRINGG_VERSION_STRING="${PROJECT_VERSION}")
target_link_libraries(dringg_core PRIVATE dringg_pjproject Threads::Threads)

if(MSVC)
  target_compile_options(dringg_core PRIVATE /W4)
else()
  target_compile_options(dringg_core PRIVATE -Wall -Wextra -Wpedantic)
endif()

if(DRINGG_BUILD_TESTS)
  add_subdirectory(tests)
endif()
