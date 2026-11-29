#!/bin/bash
# Builds the FAI DeskLink Camera (vcam/bin/FAI-DeskLink-Camera-x64.dll) with MinGW-w64.
#   Linux: apt install g++-mingw-w64-x86-64    macOS: brew install mingw-w64
# The built DLL is committed, so the main build.sh works without MinGW too.
set -e; cd "$(dirname "$0")"
CXX=${CXX:-x86_64-w64-mingw32-g++}
command -v "$CXX" >/dev/null || { echo "vcam: $CXX not found, keeping the committed bin/FAI-DeskLink-Camera-x64.dll"; exit 0; }
mkdir -p bin
"$CXX" -std=c++17 -O2 -Wall -Wno-unknown-pragmas -Wno-delete-non-virtual-dtor -fno-exceptions -fno-rtti \
  -shared -static -static-libgcc -static-libstdc++ -s -Wl,--no-insert-timestamp \
  -o bin/FAI-DeskLink-Camera-x64.dll fai_camera.cpp fai_camera.def \
  -lmfplat -lmfuuid -lole32 -lws2_32 -luuid -ladvapi32
echo "vcam: built bin/FAI-DeskLink-Camera-x64.dll ($(wc -c < bin/FAI-DeskLink-Camera-x64.dll) bytes)"
