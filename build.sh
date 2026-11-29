#!/bin/bash
# Builds dist/ : Windows setup exes, universal macOS DMG, Linux .run installers (no Xcode needed)
set -e; cd "$(dirname "$0")"; export CGO_ENABLED=0
V=2.6.4
MAC=0; [ "$(uname)" = Darwin ] && MAC=1   # the DMG needs macOS (codesign, hdiutil); on Linux it is built by GitHub Actions
MAC_ONLY=${MAC_ONLY:-0}   # MAC_ONLY=1 (used by CI): build only the DMG, keep the committed Windows/Linux files so latest.json matches them
[ $MAC_ONLY = 1 ] && [ $MAC = 0 ] && { echo "MAC_ONLY=1 needs macOS"; exit 1; }
rm -rf build; [ $MAC_ONLY = 0 ] && rm -f dist/*.exe dist/*.run; [ $MAC = 1 ] && rm -f dist/*.dmg; APP="build/dmg/FAI DeskLink.app"; mkdir -p dist "$APP/Contents/MacOS" "$APP/Contents/Resources"
# ---- optional code signing (removes the "unknown publisher" / "unidentified developer" warnings)
# Windows: WIN_PFX=path/to/cert.pfx and WIN_PFX_PASS=… (needs osslsigncode), or WIN_SIGN_CMD="command that signs \$1"
# macOS:   MAC_SIGN_ID="Developer ID Application: … (TEAMID)" and, to notarize, NOTARY_PROFILE=<xcrun notarytool keychain profile>
# Without them the builds are unsigned (Windows) / ad-hoc signed (macOS), as before. See docs/SIGNING.md.
winsign() {
  if [ -n "$WIN_SIGN_CMD" ]; then $WIN_SIGN_CMD "$1"
  elif [ -n "$WIN_PFX" ]; then
    osslsigncode sign -pkcs12 "$WIN_PFX" -pass "$WIN_PFX_PASS" -n "FAI DeskLink" -i "https://github.com/Faidot/FAI-DeskLink" \
      -h sha256 -t http://timestamp.digicert.com -in "$1" -out "$1.signed" && mv "$1.signed" "$1"
  fi
}
if [ $MAC_ONLY = 0 ]; then
# ---- Windows
./vcam/build.sh   # FAI DeskLink Camera (Windows 11 virtual camera DLL), embedded in the app
winsign vcam/bin/FAI-DeskLink-Camera-x64.dll
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui" -o dist/KMShare-Windows-x64.exe .
GOOS=windows GOARCH=arm64 go build -ldflags "-H windowsgui" -o dist/KMShare-Windows-arm64.exe .
for A in amd64 arm64; do
  N=x64; [ $A = arm64 ] && N=arm64
  winsign dist/KMShare-Windows-$N.exe
  cp dist/KMShare-Windows-$N.exe cmd/setup/KMShare.exe
  GOOS=windows GOARCH=$A go build -ldflags "-H windowsgui" -o dist/FAI-DeskLink-Setup-$N.exe ./cmd/setup
  winsign dist/FAI-DeskLink-Setup-$N.exe
  rm dist/KMShare-Windows-$N.exe cmd/setup/KMShare.exe
done
# ---- Linux (.run = installer script + tar.gz payload)
for A in amd64 arm64; do
  N=x64; [ $A = arm64 ] && N=arm64
  P=build/linux-$N; mkdir -p $P
  GOOS=linux GOARCH=$A go build -ldflags "-s -w" -o $P/fai-desklink .
  cp icon.png $P/fai-desklink.png
  tar -C $P -czf build/payload-$N.tgz fai-desklink fai-desklink.png
  sed "s/@VERSION@/$V/" linux/install.sh > dist/FAI-DeskLink-Linux-$N.run
  cat build/payload-$N.tgz >> dist/FAI-DeskLink-Linux-$N.run
  chmod +x dist/FAI-DeskLink-Linux-$N.run
done
fi
if [ $MAC = 1 ]; then
# ---- macOS
GOOS=darwin GOARCH=amd64 go build -ldflags "-s -w" -o build/km-amd64 .
GOOS=darwin GOARCH=arm64 go build -ldflags "-s -w" -o build/km-arm64 .
python3 - <<'PY'
import struct
a=open('build/km-amd64','rb').read(); b=open('build/km-arm64','rb').read()
al=1<<14; pad=lambda n:(n+al-1)//al*al
oa=pad(48); ob=pad(oa+len(a))
out=struct.pack('>II',0xcafebabe,2)+struct.pack('>5I',0x01000007,3,oa,len(a),14)+struct.pack('>5I',0x0100000C,0,ob,len(b),14)
out=out.ljust(oa,b'\0')+a; out=out.ljust(ob,b'\0')+b
open('build/dmg/FAI DeskLink.app/Contents/MacOS/KMShare','wb').write(out)
PY
chmod +x "$APP/Contents/MacOS/KMShare"
cp assets/AppIcon.icns "$APP/Contents/Resources/AppIcon.icns"
cat > "$APP/Contents/Info.plist" <<PL
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>FAI DeskLink</string><key>CFBundleDisplayName</key><string>FAI DeskLink</string>
<key>CFBundleIdentifier</key><string>com.terafort.kmshare</string><key>CFBundleExecutable</key><string>KMShare</string>
<key>CFBundlePackageType</key><string>APPL</string><key>CFBundleIconFile</key><string>AppIcon</string><key>CFBundleVersion</key><string>$V</string>
<key>CFBundleShortVersionString</key><string>$V</string><key>LSMinimumSystemVersion</key><string>12.0</string>
<key>NSAppTransportSecurity</key><dict><key>NSAllowsLocalNetworking</key><true/></dict><key>NSHighResolutionCapable</key><true/><key>NSHumanReadableCopyright</key><string>Copyright © FAI</string>
<key>NSMicrophoneUsageDescription</key><string>FAI DeskLink sends your microphone to your other computer when you turn on "Share my microphone".</string>
<key>NSCameraUsageDescription</key><string>FAI DeskLink shows your camera on your other computer when you turn on "Share my camera".</string>
<key>NSLocalNetworkUsageDescription</key><string>FAI DeskLink connects to your other computers on this network to share the keyboard, mouse, clipboard, files, sound and camera.</string>
<key>NSBonjourServices</key><array><string>_faidesklink._tcp</string></array>
</dict></plist>
PL
if [ -n "$MAC_SIGN_ID" ]; then   # Developer ID: hardened runtime, needed for notarization
  codesign --force --options runtime --timestamp --entitlements assets/entitlements.plist -s "$MAC_SIGN_ID" -i com.terafort.kmshare "$APP"
else
  codesign --force --deep -s - -i com.terafort.kmshare -r='designated => identifier "com.terafort.kmshare"' "$APP"
fi
ln -s /Applications build/dmg/Applications; cp dist/README.txt build/dmg/
hdiutil create -volname "FAI DeskLink" -srcfolder build/dmg -ov -format UDZO dist/FAI-DeskLink-macOS.dmg >/dev/null
if [ -n "$MAC_SIGN_ID" ]; then
  codesign --force --timestamp -s "$MAC_SIGN_ID" dist/FAI-DeskLink-macOS.dmg
  if [ -n "$NOTARY_PROFILE" ]; then
    xcrun notarytool submit dist/FAI-DeskLink-macOS.dmg --keychain-profile "$NOTARY_PROFILE" --wait
    xcrun stapler staple dist/FAI-DeskLink-macOS.dmg
  fi
fi
else echo "Not on macOS: kept the existing dist/FAI-DeskLink-macOS.dmg (build it on a Mac or with GitHub Actions)"; fi
# ---- dist/latest.json: what the website reads to show the newest version and download links
V=$V python3 - <<'PY'
import hashlib, json, os, time
# FEED_BASE: download address of these files. CI sets it for test builds of a branch; the build
# that runs after a merge to main writes main again.
base = os.environ.get("FEED_BASE") or "https://github.com/Faidot/FAI-DeskLink/raw/main/dist/"
plat = {"FAI-DeskLink-macOS.dmg": "mac", "FAI-DeskLink-Setup-x64.exe": "windows_x64", "FAI-DeskLink-Setup-arm64.exe": "windows_arm64",
        "FAI-DeskLink-Linux-x64.run": "linux_x64", "FAI-DeskLink-Linux-arm64.run": "linux_arm64"}
files = {}
for name, key in plat.items():
    path = "dist/" + name
    if os.path.exists(path):
        b = open(path, "rb").read()
        files[key] = {"name": name, "url": base + name, "size": len(b), "sha256": hashlib.sha256(b).hexdigest()}
out = {"app": "FAI DeskLink", "version": os.environ["V"], "built": time.strftime("%Y-%m-%d"),
       "notes": os.environ.get("NOTES", ""), "repo": "https://github.com/Faidot/FAI-DeskLink"}
# the app's own update check (Settings > Updates) reads these keys
for key, k in (("mac", "mac"), ("windows", "windows_x64")):
    if k in files:
        out[key], out["sha256_" + key] = files[k]["url"], files[k]["sha256"]
out["files"] = files
json.dump(out, open("dist/latest.json", "w"), indent=2)
PY
rm -rf build; ls -lh dist
