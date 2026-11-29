package main

import _ "embed"

// vcamDLL is the camera built from vcam/fai_camera.cpp (vcam/build.sh). Setup / the Sound & Camera
// page copies it to Program Files and registers it.
//
//go:embed vcam/bin/FAI-DeskLink-Camera-x64.dll
var vcamDLL []byte
