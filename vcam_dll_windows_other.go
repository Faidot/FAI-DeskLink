//go:build windows && !amd64

package main

// No ARM64 build of the camera yet (MinGW has no ARM64 target here; MSVC can build it later).
var vcamDLL []byte
