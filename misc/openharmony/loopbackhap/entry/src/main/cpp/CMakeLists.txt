cmake_minimum_required(VERSION 3.5.0)
project(apprun)

set(CMAKE_CXX_STANDARD 17)

# libapprun.so is the native half of the app-domain test runner. ArkTS loads it
# through NAPI (import apprun from 'libapprun.so'), which puts this code inside
# an OpenHarmony application process (uid 200200xx, u:r:app:s0) rather than in
# the hdc shell domain.
add_library(apprun SHARED apprun.cpp)

target_link_libraries(apprun PUBLIC libace_napi.z.so)
