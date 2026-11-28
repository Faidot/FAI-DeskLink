FAI DeskLink 2.1.2 - one keyboard and mouse for your Mac, Windows and Linux computers
(formerly "FAI KM Share")

Also shares: clipboard, files, microphone, speakers / computer sound, and camera.

INSTALL
 Mac:     open FAI-DeskLink-macOS.dmg, drag "FAI DeskLink" to Applications, open it
          (first time: right-click > Open). The old "FAI KM Share" app is moved to the Trash.
 Windows: run FAI-DeskLink-Setup-x64.exe (FAI-DeskLink-Setup-arm64.exe on ARM PCs).
          Setup asks, step by step: start with Windows, firewall (admin prompt), microphone/camera.
 Linux:   bash FAI-DeskLink-Linux-x64.run   (or -arm64.run)
          The installer asks, step by step: keyboard & mouse access (sudo), clipboard and sound
          tools, firewall port 24800, start at login. Log out and back in once afterwards.

FIRST START
 The app opens on the Setup tab. It lists every permission with a green tick or an Allow button:
  Mac:     Accessibility, Input Monitoring, Microphone, Camera, Local Network (macOS 15+),
           Firewall, Open at login
  Windows: Firewall, Microphone, Camera, Start with Windows
  Linux:   Keyboard & mouse, Clipboard tool, Sound tools, Firewall, Start at login
 Press Allow on each, then "Done - go to Connect".

IF THE COMPUTERS DON'T FIND EACH OTHER
 Windows:     set the network to Private (Settings > Network & internet > your network) and tick
              FAI DeskLink for Private in Windows Security > Firewall & network protection >
              Allow an app through firewall.
 macOS 13:    there is no Local Network setting (it starts with macOS 15). Check System Settings >
              Network > Firewall > Options: FAI DeskLink = Allow incoming connections.
 macOS 15+:   System Settings > Privacy & Security > Local Network: switch FAI DeskLink on.

LINK (no Host/Client to choose any more)
 1. Same passphrase on every computer, press Connect on each. They find each other.
 2. Approve the fingerprint once on each computer.
 3. Connect tab > "Your computers": choose whose Keyboard & mouse, Microphone, Speakers and Camera
    are used. Choices and settings (clipboard, Mac <-> PC shortcuts, scrolling) are the same on
    every linked computer; change them on any one.
 After that they start at login and reconnect by themselves.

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
