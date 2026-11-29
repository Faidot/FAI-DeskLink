# FAI DeskLink Camera (Windows 11 virtual camera)

A free camera called **FAI DeskLink Camera** that every Windows 11 app can pick (Meet, Zoom,
Teams, the Camera app, OBS, browsers). It shows the camera of the other computer you linked with
FAI DeskLink, usually your Mac.

## How it works, in simple words

Think of a USB webcam: Windows lists it, apps open it, and its light comes on only while an app
uses it. This does the same, with software only:

1. **The camera DLL** (`fai_camera.cpp`) is a Media Foundation *media source*. Windows 11's camera
   service, **Frame Server**, loads it when an app opens "FAI DeskLink Camera". There is no
   kernel driver, so no driver certificate is needed.
2. **FAI DeskLink adds the camera** each time it starts, with `MFCreateVirtualCamera` (Windows 11
   build 22000 or newer). Windows removes it again when FAI DeskLink quits. No administrator is
   needed for this part.
3. **While an app streams**, the DLL connects to FAI DeskLink on `127.0.0.1:24803` and receives
   1280x720 NV12 pictures (the other computer's camera, scaled and colour-converted in Go). It
   offers 1280x720 and 640x360 at 30 frames per second, repeating the newest picture.
4. **On demand**: an open connection means "an app is using the camera", so FAI DeskLink asks the
   other computer to switch its camera on. When the app stops, the connection closes and the
   other computer's camera turns off a few seconds later. With no picture yet, apps see a dark
   frame with an orange camera symbol.

```
Meet / Zoom / Teams ──► Frame Server ──► FAI-DeskLink-Camera.dll ──TCP 127.0.0.1:24803──► FAI DeskLink ◄── Mac camera (JPEG over the link)
```

## Install (once, administrator)

Setup step 4, or **Sound & Camera → Add FAI DeskLink Camera** in the app (`KMShare.exe --install-vcam`):

1. copies the DLL embedded in the app to `C:\Program Files\FAI DeskLink\FAI-DeskLink-Camera.dll`
   (Frame Server runs as Local Service and cannot read files in your user folder);
2. checks the copied file's SHA-256 against the one built into the app;
3. gives Local Service and Local System read access to that folder;
4. registers COM class `{6F3A1C52-8D2E-4B7A-9C41-2E5B7D90A1C3}` in `HKLM\SOFTWARE\Classes\CLSID`
   (Frame Server only reads the machine registry).

The elevated step is a PowerShell script passed on the command line with `-EncodedCommand`, so no
other program can swap it. Uninstalling FAI DeskLink removes the camera (another approval prompt).

## Signing

The DLL is not code-signed. Frame Server loads unsigned user-mode media sources (the open-source
VCamSample this is modelled on is unsigned too). It can be blocked when **Smart App Control** or a
company **WDAC / App Control** policy is on: then sign it (`build.sh` already signs it when
`WIN_PFX`/`WIN_SIGN_CMD` is set, see `docs/SIGNING.md`).

## Build

`./vcam/build.sh` (MinGW-w64: `apt install g++-mingw-w64-x86-64` or `brew install mingw-w64`).
The build is reproducible and the result is committed in `bin/`, so the main `build.sh` works
without MinGW. ARM64 Windows: not built yet (needs an ARM64 toolchain such as MSVC or llvm-mingw).

## Troubleshooting

- **The camera is not in the list**: Sound & Camera shows why (needs Windows 11, not installed, or
  Windows' error code). `0x80070005` (access denied) usually means Frame Server cannot read the
  DLL: install it again from the page.
- **Black frame with an orange camera**: no picture from the other computer yet. Check that the
  other computer shares its camera ("Show this camera on my other computers") and that its
  FAI DeskLink window is open.
- Log: `%APPDATA%\KMShare\activity.log` shows "An app is using the FAI DeskLink Camera" and
  "No app uses the FAI DeskLink Camera now".

Structure follows Simon Mourier's MIT-licensed [VCamSample](https://github.com/smourier/VCamSample),
rewritten without WIL / C++/WinRT so it builds with MinGW.
