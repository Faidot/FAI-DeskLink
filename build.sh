#!/bin/bash
# Builds dist/ : Windows setup exes, universal macOS DMG, Linux .run installers (no Xcode needed)
set -e; cd "$(dirname "$0")"; export CGO_ENABLED=0
V=2.1.3
MAC=0; [ "$(uname)" = Darwin ] && MAC=1   # the DMG needs macOS (codesign, hdiutil); on Linux it is built by GitHub Actions
rm -rf build dist/*.exe dist/*.run; [ $MAC = 1 ] && rm -f dist/*.dmg; APP="build/dmg/FAI DeskLink.app"; mkdir -p dist "$APP/Contents/MacOS" "$APP/Contents/Resources"
# ---- Windows
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui" -o dist/KMShare-Windows-x64.exe .
GOOS=windows GOARCH=arm64 go build -ldflags "-H windowsgui" -o dist/KMShare-Windows-arm64.exe .
for A in amd64 arm64; do
  N=x64; [ $A = arm64 ] && N=arm64
  cp dist/KMShare-Windows-$N.exe cmd/setup/KMShare.exe
  GOOS=windows GOARCH=$A go build -ldflags "-H windowsgui" -o dist/FAI-DeskLink-Setup-$N.exe ./cmd/setup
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
<key>CFBundleShortVersionString</key><string>$V</string><key>LSMinimumSystemVersion</key><string>11.0</string>
<key>NSAppTransportSecurity</key><dict><key>NSAllowsLocalNetworking</key><true/></dict><key>NSHighResolutionCapable</key><true/><key>NSHumanReadableCopyright</key><string>Copyright © FAI</string>
<key>NSMicrophoneUsageDescription</key><string>FAI DeskLink sends your microphone to your other computer when you turn on "Share my microphone".</string>
<key>NSCameraUsageDescription</key><string>FAI DeskLink shows your camera on your other computer when you turn on "Share my camera".</string>
<key>NSLocalNetworkUsageDescription</key><string>FAI DeskLink connects to your other computers on this network to share the keyboard, mouse, clipboard, files, sound and camera.</string>
<key>NSBonjourServices</key><array><string>_faidesklink._tcp</string></array>
</dict></plist>
PL
codesign --force --deep -s - -i com.terafort.kmshare -r='designated => identifier "com.terafort.kmshare"' "$APP"
ln -s /Applications build/dmg/Applications; cp dist/README.txt build/dmg/
hdiutil create -volname "FAI DeskLink" -srcfolder build/dmg -ov -format UDZO dist/FAI-DeskLink-macOS.dmg >/dev/null
else echo "Not on macOS: kept the existing dist/FAI-DeskLink-macOS.dmg (build it on a Mac or with GitHub Actions)"; fi
rm -rf build; ls -lh dist
