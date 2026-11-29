FAI DeskLink 2.5.0 - one keyboard and mouse for your Mac, Windows and Linux computers
(formerly "FAI KM Share")

Also shares: clipboard, files, microphone, speakers / computer sound, and camera.

INSTALL
 Mac:     open FAI-DeskLink-macOS.dmg, drag "FAI DeskLink" to Applications, open it
          (first time: right-click > Open). The old "FAI KM Share" app is moved to the Trash.
 Windows: run FAI-DeskLink-Setup-x64.exe (FAI-DeskLink-Setup-arm64.exe on ARM PCs).
          Setup asks, step by step: start with Windows, firewall (admin prompt), microphone/camera.
 Linux:   bash FAI-DeskLink-Linux-x64.run   (or -arm64.run)
          The installer asks, step by step: keyboard & mouse access (sudo), clipboard and sound
          tools, firewall ports 24800 and 24802, start at login. Log out and back in once afterwards.

FIRST START
 The app opens on the Permissions page. It lists every permission with a green tick or an Allow button:
  Mac:     Accessibility, Input Monitoring, Microphone, Camera, Local Network (macOS 15+),
           Firewall, Open at login
  Windows: Firewall, Microphone, Camera, Start with Windows
  Linux:   Keyboard & mouse, Clipboard tool, Sound tools, Firewall, Start at login
 Press Allow on each, then "Done - go to Computers".

IF THE COMPUTERS DON'T FIND EACH OTHER
 Windows:     set the network to Private (Settings > Network & internet > your network) and tick
              FAI DeskLink for Private in Windows Security > Firewall & network protection >
              Allow an app through firewall.
 macOS 13:    there is no Local Network setting (it starts with macOS 15). Check System Settings >
              Network > Firewall > Options: FAI DeskLink = Allow incoming connections.
 macOS 15+:   System Settings > Privacy & Security > Local Network: switch FAI DeskLink on.

PLUG-IN WEBCAM AND MIC (new in 2.5.0)
 A shared microphone or camera stays switched off until another computer uses it. Windows:
 install VB-CABLE once (you can rename "CABLE Output" to "FAI DeskLink Microphone" in Sound
 settings), then pick it in any app; the other computer's mic switches on while that app records
 and off when it stops. The camera switches on while another computer's window shows it.
 Sound & Camera has "Keep ... on all the time" if you prefer that.

MEETINGS (new in 2.4.0)
 Use the other computer's microphone in Google Meet, Zoom or Teams: install a free virtual
 microphone (Windows: VB-CABLE, pick "CABLE Output" in the call app; Mac: BlackHole 2ch; Linux:
 built in). The shared microphone is never played on the speakers, so it does not echo.
 Ctrl+Alt+Shift+M turns the shared microphone, speakers and camera off and on.

UPDATES (new in 2.3.0)
 FAI DeskLink checks for a new version when it starts and every 6 hours. When one is out, a popup
 offers "Update now". It downloads the installer, checks its SHA-256 checksum, installs it and opens
 the app again. Your settings and added computers stay. Settings > Updates has "Check now".
 Coming from 2.2.0? Install 2.3.0 by hand once; after that it updates itself.

ADD YOUR COMPUTERS (new in 2.2.0)
 1. Open FAI DeskLink on both computers (same Wi-Fi or network, version 2.2.0 on both).
    From 2.6.6: set the SAME group key on both (first-start guide, or Settings > Group key).
 2. On one of them press "Add computer", check your group key, then pick the computer.
    Only computers with your key are listed ("Show all" lists the others). Click Add.
 3. Both screens show the same 6-digit code. Press Allow on the other computer.
 4. Done. They connect by themselves from now on, also after a restart.
 Computers page: choose whose Keyboard, Mic, Speakers and Camera are used, or Remove a computer.
 Choices and settings (clipboard, Mac <-> PC shortcuts, scrolling) are the same on every linked
 computer; change them on any one. Ports used: TCP 24800 (link) and 24802 (Add computer).

"UNKNOWN PUBLISHER" / "APPLE COULD NOT VERIFY" WARNING
 The builds are not signed with a paid certificate yet, so it is safe to continue:
 Windows: More info > Run anyway.
 Mac:     right-click FAI DeskLink in Applications > Open > Open
          (macOS 15+: System Settings > Privacy & Security > Open Anyway).

SOUND & CAMERA tab
 - Share my microphone: your voice plays on the other computer.
 - Share this computer's sound: music/video/calls play on the other computer's speakers
   (Windows and Linux capture it directly; a Mac needs a loopback device such as BlackHole).
 - Play it on / Volume / Mute: where sound from the other computers plays here.
 - To use the other computer's mic inside Zoom/Teams: Linux - choose "FAI DeskLink virtual
   microphone"; Mac - BlackHole; Windows - VB-CABLE. Then pick that as the mic in the call app.
 - Share my camera: shows your camera in the other computer's FAI DeskLink window
   (keep the window open while sharing).

Hotkeys on the host: Scroll Lock locks the cursor · Ctrl+Alt+Shift+0-9 jumps to a computer ·
Ctrl+Alt+Shift+Esc takes control back.
