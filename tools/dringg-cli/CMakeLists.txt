# dringg-cli — headless scriptable harness over the public C ABI (dringg.h only).
add_executable(dringg-cli main.cpp)
target_link_libraries(dringg-cli PRIVATE dringg_core Threads::Threads)
target_compile_features(dringg-cli PRIVATE cxx_std_20)
if(MSVC)
  target_compile_options(dringg-cli PRIVATE /W4)
else()
  target_compile_options(dringg-cli PRIVATE -Wall -Wextra -Wpedantic)
endif()

if(DRINGG_BUILD_TESTS)
  find_package(Python3 COMPONENTS Interpreter)
  if(Python3_Interpreter_FOUND)
    add_test(NAME cli_protocol
      COMMAND ${Python3_EXECUTABLE} -I ${CMAKE_CURRENT_SOURCE_DIR}/tests/test_cli.py $<TARGET_FILE:dringg-cli>)
    add_test(NAME cli_live
      COMMAND ${Python3_EXECUTABLE} -I ${CMAKE_CURRENT_SOURCE_DIR}/tests/test_cli_live.py $<TARGET_FILE:dringg-cli>)
    set_tests_properties(cli_live PROPERTIES SKIP_RETURN_CODE 77 TIMEOUT 60)
    set_tests_properties(cli_protocol PROPERTIES TIMEOUT 60)
  endif()
endif()
