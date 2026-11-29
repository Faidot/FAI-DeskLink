<p align="center"><img src="icon.png" width="96" alt="FAI DeskLink app icon: two overlapping screens"></p>

<h1 align="center">FAI DeskLink</h1>

<p align="center"><b>Share one keyboard, mouse, microphone, speakers and camera between Mac, Windows and Linux computers.</b><br>
Free, open-source software KVM with a shared clipboard and file transfer. Works over your local network, no cloud, no account.<br>
Version 2.5.0 · formerly “FAI KM Share”</p>

<p align="center">
<a href="https://desklink.sudofaizan.me"><b>Website</b></a> ·
<a href="#download"><b>Download</b></a> ·
<a href="https://desklink.sudofaizan.me/compare"><b>Compare with Synergy, Mouse without Borders, Input Leap</b></a> ·
<a href="#faq"><b>FAQ</b></a>
</p>

<p align="center">
<img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-E8431A">
<img alt="Platforms: macOS, Windows, Linux" src="https://img.shields.io/badge/platforms-macOS%20%7C%20Windows%20%7C%20Linux-161412">
<img alt="Price: free" src="https://img.shields.io/badge/price-free-13834F">
</p>

## What is FAI DeskLink?

FAI DeskLink lets you use **one keyboard and mouse on several computers**, the way a hardware KVM switch would, but over your network and for free. Move the pointer past the edge of your Mac's screen and it appears on your Windows PC or Linux machine; keep typing there, copy and paste between them, and drag files across.

Unlike other keyboard and mouse sharing apps, it also shares **audio and video devices**:

- 🎤 **Microphone:** use your Mac's mic on your Windows PC, or the other way round.
- 🔊 **Speakers:** hear every computer's sound on one set of speakers or one headset.
- 📷 **Camera:** show one webcam on another computer.
- 📋 **Clipboard and files:** copy on one computer, paste on another; send files and folders.
- 🔒 **Private:** encrypted, local network only, no account, no telemetry.

Good for: a work laptop plus a home PC on one desk, a Mac and a Windows gaming PC, developers with a Linux box next to a Mac, or anyone who wants one headset and one webcam for every computer.

### FAI DeskLink vs Synergy, Mouse without Borders, Input Leap, ShareMouse and AudioRelay

| | FAI DeskLink | Synergy 3 | Mouse without Borders | Input Leap / Barrier | ShareMouse | AudioRelay |
|---|:-:|:-:|:-:|:-:|:-:|:-:|
| Price | **Free** | Paid | Free | Free | Free for 2 PCs, paid for more | Free + paid |
| Mac · Windows · Linux | ✅ ✅ ✅ | ✅ ✅ ✅ | ❌ ✅ ❌ | ✅ ✅ ✅ | ✅ ✅ ❌ | ✅ ✅ ✅ |
| Keyboard & mouse | ✅ | ✅ | ✅ | ✅ | ✅ | ❌ |
| Clipboard & files | ✅ | Clipboard | ✅ (1 file, ≤100 MB) | Partly | Paid versions | ❌ |
| Microphone · speakers | ✅ | – | – | – | – | ✅ |
| Camera | ✅ | ❌ | – | – | – | ❌ |
| Open source | ✅ MIT | Core only (Deskflow) | ✅ (PowerToys) | ✅ GPL-2.0 | ❌ | ❌ |

Checked on each vendor's website in November 2026; “–” means the vendor does not list it. Barrier is no longer developed and the Input Leap repository was archived in July 2026. Full notes, and where the others are stronger: **[desklink.sudofaizan.me/compare](https://desklink.sudofaizan.me/compare)**.

---

## Download

Click a file to download it directly.

| System | Download | Size |
|---|---|---|
| **Mac** (Intel and Apple Silicon, macOS 12 Monterey or later) | [⬇ FAI-DeskLink-macOS.dmg](https://github.com/Faidot/FAI-DeskLink/raw/main/dist/FAI-DeskLink-macOS.dmg) | 7.6 MB |
| **Windows** (Intel / AMD, Windows 10/11) | [⬇ FAI-DeskLink-Setup-x64.exe](https://github.com/Faidot/FAI-DeskLink/raw/main/dist/FAI-DeskLink-Setup-x64.exe) | 20 MB |
| **Windows on ARM** | [⬇ FAI-DeskLink-Setup-arm64.exe](https://github.com/Faidot/FAI-DeskLink/raw/main/dist/FAI-DeskLink-Setup-arm64.exe) | 19 MB |
| **Linux** (Intel / AMD) | [⬇ FAI-DeskLink-Linux-x64.run](https://github.com/Faidot/FAI-DeskLink/raw/main/dist/FAI-DeskLink-Linux-x64.run) | 3.2 MB |
| **Linux on ARM** | [⬇ FAI-DeskLink-Linux-arm64.run](https://github.com/Faidot/FAI-DeskLink/raw/main/dist/FAI-DeskLink-Linux-arm64.run) | 2.9 MB |

More: [Install notes](dist/README.txt) · [Text test guide](dist/TEST-GUIDE.txt) · [Visual guide (HTML)](docs/fai-desklink-guide.html)

> Install **2.5.0 on every computer**. *Add computer* needs 2.2.0 or newer on both sides. From 2.3.0 on, the app updates itself.

### “Unknown publisher” / “Apple could not verify” warning
The downloads are not yet signed with a paid code-signing certificate, so Windows and macOS warn the first time. It is safe to continue:
- **Windows (SmartScreen):** click **More info → Run anyway**.
- **Mac:** right-click (or Control-click) *FAI DeskLink* in Applications → **Open** → **Open**. On macOS 15 and later: System Settings → Privacy & Security → scroll down → **Open Anyway**.

The warnings go away for good once the builds are signed: see [docs/SIGNING.md](docs/SIGNING.md).

### New in 2.6.6
- **Group key.** Set one key, the same on every computer you want together. *Add computer* asks you to check it first, then lists **only the computers with your key**, so other people's computers on the office network stay out of the list. **Show all** still lists the others (marked *Different key* or *Older version*), and **Add by IP address** still works.
- **Welcome guide.** On first start a 6-step guide explains the app and asks for the group key (Generate makes a strong one that is easy to type: `k7m2-q9xp-4hta-wz3e`). Open it again any time from **Guide** in the sidebar. The key is also in **Settings → Group key** (Show, Copy, Generate, Save).
- **The key never leaves the computer.** The search sends a fresh random challenge; a computer with the key answers with an HMAC proof over that challenge and its own nonce (key derived with PBKDF2, 100,000 rounds). No fixed group ID is broadcast, so groups cannot be tracked. Pairing still needs the 6-digit code and **Allow**.
- **Upgrading:** computers already added to each other keep their shared key and are counted as set. A computer with no added computers is asked to set a key. When two computers with different keys are added anyway, a key a person set beats one the app made, otherwise the bigger group keeps its key.

### New in 2.5.0
- **Your other computer works like a plug-in webcam and microphone.** The computer whose microphone or camera you share now keeps it **switched off** (no camera light, no mic indicator) until another computer actually uses it, and switches it off again a few seconds after.
  - **Microphone:** on Windows it switches on while **any app** records from the virtual microphone (Meet, Zoom, Teams, Discord, OBS, Sound Recorder…), and off when the app stops. Linux works the same with its built-in virtual microphone. On a Mac it cannot see that yet, so a Mac using another computer's mic keeps asking for it, as before.
  - **Camera:** switches on only while another computer's window is showing it.
- **One-time setup on Windows:** install the free **VB-CABLE**, then (optional) in Sound settings rename *CABLE Output* to **FAI DeskLink Microphone**. It then shows with that name in the taskbar sound menu and in every app.
- **Keep them on all the time** (Sound & Camera → *Microphone from my other computer*) if you prefer a faster start over the camera light staying off.
- Both computers need 2.5.0: a 2.4.0 computer never asks, so a shared microphone or camera on a 2.5.0 computer stays off for it.

### New in 2.4.0
- **No more echo in calls.** A microphone from another computer is never played on the speakers any more (it was heard again by the other computer and came back as echo). It goes to a **virtual microphone** instead, which you pick as the mic in Google Meet, Zoom or Teams. Windows: install the free **VB-CABLE** and pick *CABLE Output*. Mac: install the free **BlackHole 2ch**. Linux: built in. Sound & Camera → *Microphone from my other computer* shows where it goes and lets you change it.
- **Meeting shortcut: Ctrl+Alt+Shift+M** (or the button in Sound & Camera) turns the shared microphone, speakers and camera off, and the next press turns the same choice back on.
- **Mouse on one computer, keyboard on another** is easier to find on the Computers page.

### New in 2.3.0
- **Updates itself.** FAI DeskLink checks for a new version when it starts and every 6 hours (it reads `dist/latest.json` on GitHub, the same file the website shows). When one is out, a popup offers **Update now** or **Later**; Settings → Updates has the same button and a **Check now**.
- **Safe, one click.** Update now downloads the installer for your system (Mac, Windows x64/ARM, Linux x64/ARM), refuses it unless its **SHA-256** matches `latest.json`, installs it, and reopens the app. Settings and added computers stay. If anything fails nothing changes, and **Download it myself** opens the file in your browser.
- How it installs: Windows runs `FAI-DeskLink-Setup.exe --update` (no questions, keeps your start-with-Windows and firewall choices); Mac copies the new app from the DMG over the one in Applications and keeps a copy until the swap worked; Linux runs the `.run` with `--update`.
- **Moving from 2.2.0:** install 2.3.0 by hand once (2.2.0 can only download it). After that updates are automatic.

### New in 2.2.0
- **Add computer.** No passphrase to type any more. Press **Add computer**, FAI DeskLink searches your network and lists every computer running it. Pick one, check that both screens show **the same 6-digit code**, press **Allow** on the other computer: done. From then on they connect by themselves whenever both are on the same network, also after a restart.
- **One Computers page.** Every computer you added is a card showing whether it is connected, with one-click **Keyboard**, **Mic**, **Speakers** and **Camera** buttons and a **Remove** button. Removing a computer unlinks it on both sides; add it again any time.
- **New wide window.** A professional layout with a sidebar (Computers, Screens, Sound & Camera, Files, Monitor, Permissions, Settings, Activity), opening at 1180 × 760 instead of a tall narrow window.
- **Safer pairing.** The code comes from an X25519 key exchange, and the shared group key only travels encrypted after you approve the code. Uses TCP port **24802** next to 24800 (the Windows and Mac firewall rules already cover it; Linux opens both).
- **Upgrading from 2.1:** your computers stay linked with your old passphrase, now under Settings → Advanced. Computers still on 2.1 need that same passphrase typed in.
- **Ready for code signing:** `build.sh` and the Mac GitHub Action sign and notarize automatically once certificates are added (see [docs/SIGNING.md](docs/SIGNING.md)).

### New in 2.1.3
- **Publisher is now “FAI”.** Windows *Apps / Programs and Features* and the file properties of the installer show FAI as the publisher; on the Mac, *Get Info* shows “Copyright © FAI”.

### New in 2.1.2
- **Switching keyboard & mouse no longer disconnects.** Choosing a computer's keyboard and mouse on the computer that is *not* currently in use could leave both computers waiting and unlinked. The choice now always reaches the other computer before the roles swap, and if two computers ever both think they lead, they find each other and agree within about 20 seconds. Tested with 8 switches in a row, from both computers.

### New in 2.1.1
- **Mac: Local Network fixed.** DeskLink now asks macOS for Local Network access as soon as it opens (macOS 15 Sequoia and later), shows whether it is really allowed on the **Setup** tab, and opens the right page in System Settings if it was turned off.
- **Mac: firewall check (macOS 12 and later, including 13 Ventura).** If the macOS firewall would block your other computers, the Setup tab shows a **Firewall → Allow** button that adds DeskLink to the firewall (asks for your Mac password once).
- **Windows: if the Mac can't find the PC:** set the network to *Private* (Settings → Network & internet → your network) and tick FAI DeskLink for *Private* in Windows Security → Firewall & network protection → Allow an app through firewall.
- **macOS 13 Ventura:** there is no Local Network setting on macOS 13 (it starts with macOS 15); if linking fails, check System Settings → Network → Firewall → Options and set FAI DeskLink to *Allow incoming connections*.

### New in 2.1.0
- **No Host / Client choice any more.** Enter the same passphrase on each computer and press **Connect**: they find each other.
- **Choose devices after linking:** whose **keyboard & mouse**, **microphone**, **speakers** and **camera** are used, on the new *Your computers* card.
- **Settings follow you:** clipboard, Mac ↔ PC shortcuts, scrolling and device choices are the same on every linked computer. Change them on any one.
- **One-time setup:** approve each computer once. After that they start with Windows / macOS and reconnect by themselves, also when you switch whose keyboard is used.

## Contents

1. [How it connects](#how-it-connects)
2. [Install on each computer](#install-on-each-computer)
3. [Connect your computers](#connect-your-computers)
4. [Choose keyboard, mouse, mic, speakers and camera](#choose-keyboard-mouse-mic-speakers-and-camera)
5. [All features at a glance](#all-features-at-a-glance)
6. [Using each feature](#using-each-feature)
7. [Test checklist](#test-checklist)
8. [Hotkeys](#hotkeys-on-the-host)
9. [If something fails](#if-something-fails)
10. [Build from source](#build-from-source)
11. [FAQ](#faq)
12. [License](#license)

---

## How it connects

All computers run the same app; you never pick a role. The computer whose keyboard and mouse you choose leads the link, and the others follow it. They talk directly over your own network on TCP port **24800**, encrypted (AES-GCM) with your shared passphrase. Nothing goes over the internet.

```mermaid
flowchart TB
    H["Computer whose keyboard & mouse are in use<br/>e.g. Windows PC"]
    N(["Same Wi-Fi / office network<br/>TCP 24800 · encrypted with the passphrase"])
    C1["Mac"]
    C2["Linux or another PC"]
    H <--> N
    N <--> C1
    N <--> C2
```

What travels between them:

| What | Direction |
|---|---|
| Pointer, clicks, scrolling, typing | from the chosen keyboard & mouse → the computer the pointer is on |
| Settings (clipboard, shortcuts, device choices) | to every linked computer |
| Clipboard text and files | both ways |
| Microphone and computer sound | both ways |
| Camera pictures | both ways |

Move the pointer past a screen edge and it appears on the computer placed on that side in the **Screens** tab.

How they find each other: when you press **Connect**, the app looks for another FAI DeskLink with the same passphrase on your network. If it finds one it joins it; if not, it waits for the others to join it. If two computers wait at the same time, one of them joins the other automatically.

---

## Install on each computer

Each installer, or the app's **Setup** tab on first launch, asks for every permission it needs. Settings, passphrase and approved computers are kept when you upgrade.

### Mac

1. If an older version runs: menu bar icon → **Quit completely**.
2. Open `FAI-DeskLink-macOS.dmg` and drag **FAI DeskLink** to **Applications**.
3. Open it. The first time: right-click → **Open** → **Open**.
4. The **Setup** tab opens. Press **Allow** on each row and answer macOS's questions with **OK**, until all rows are green.
5. Press **Done – go to Connect**.

Permissions asked: Accessibility · Input Monitoring · Microphone · Camera · Local Network · Open at login.
The old “FAI KM Share” app is moved to the Trash automatically.

### Windows

1. Run `FAI-DeskLink-Setup-x64.exe` (ARM laptops: `FAI-DeskLink-Setup-arm64.exe`). If SmartScreen warns: **More info** → **Run anyway**.
2. **Welcome** → Yes.
3. **Step 1 – Start with Windows** → Yes (recommended).
4. **Step 2 – Network access** → Yes → Windows admin prompt → Yes.
5. **Step 3 – Microphone and camera**: if Windows blocks them, Setup opens the right Settings page; turn on “Let desktop apps access…”.
6. Final summary → **Yes** opens the app. Check the **Setup** tab is green.

Permissions asked: Firewall · Microphone · Camera · Start with Windows.

### Linux

```bash
bash FAI-DeskLink-Linux-x64.run
```

Answer the questions:

1. **Install** for your user (into `~/.local/share/fai-desklink`).
2. **Keyboard & mouse access**: asks your password once (adds a udev rule and puts you in the `input` group).
3. **Clipboard and sound tools**: installs `xclip` / `wl-clipboard` and `pulseaudio-utils` if missing.
4. **Firewall**: opens TCP 24800 in ufw or firewalld if active.
5. **Start at login**.

Then **log out and back in once**. Open **FAI DeskLink** from the app menu; it opens as an app window in Chrome/Chromium/Edge (or your default browser).
Uninstall: `bash FAI-DeskLink-Linux-x64.run --uninstall`

---

## Connect your computers

Do this once. After that they start with Windows / macOS and reconnect by themselves.

| # | On | Do this | You should see |
|---|---|---|---|
| 1 | Every computer | Join the same Wi-Fi or office network. On a Mac use cable **or** Wi-Fi, not both. | – |
| 2 | Every computer | **Connect** tab: type a device name and the **same passphrase** (4+ characters). | – |
| 3 | Every computer | Press **Connect**. | “Looking for your computers…” |
| 4 | Each computer | The first time, a fingerprint code appears. Check the codes match and press **Approve**. | Green **Linked up** with a latency, e.g. 4 ms |
| 5 | Any computer | On the **Your computers** card choose whose keyboard & mouse to use (see below). | “Using the keyboard and mouse of …” |
| 6 | Any computer | **Screens** tab: drag each screen to the side where it really stands. | Green bars where screens meet |

Now move the pointer past that edge of the screen.

If the network blocks the search, open **Connect to a specific computer (optional)** and type the other computer's address, shown under *This computer's address* on that computer.

---

## Choose keyboard, mouse, mic, speakers and camera

After linking, the **Connect** tab shows **Your computers**: one row per computer, one column per device. Press a button to choose; press a highlighted button again to turn it off. The choice is made on every linked computer at once.

| Column | Press on a computer's row to… | What happens |
|---|---|---|
| **Keyboard & mouse** | **Use** its keyboard and mouse for all computers | The link moves to that computer within a few seconds; no new approval needed |
| **Microphone** | **Use** its microphone | Its mic plays on the other computers (or on the chosen speakers) |
| **Speakers** | **Play here** | Every other computer's sound plays on these speakers |
| **Camera** | **Show** its camera | The camera appears on the other computers' Sound & Camera tab |

The same card has switches for **Mac ↔ PC shortcuts** and **Share clipboard**.

### Settings are shared

Clipboard, Mac ↔ PC shortcuts, “always swap Ctrl ↔ Cmd”, reverse scrolling and all device choices are the same on every linked computer. Change them on any computer and the others follow immediately; the most recent change wins. Per-computer things stay local: device name, theme, which microphone or speaker device to use, volume.

---

## All features at a glance

Legend: ✅ works · ⚠️ works with a note · 🧪 test status

| Feature | Where in the app | Mac | Windows | Linux | Tested |
|---|---|:-:|:-:|:-:|---|
| Shared keyboard & mouse | Connect → Start sharing | ✅ | ✅ | ✅ | Real Mac + automated |
| Screen layout & edge alignment | Screens | ✅ | ✅ | ✅ | Automated |
| Automatic linking (no Host/Client) | Connect → Connect | ✅ | ✅ | ✅ | Automated: 2 and 3 computers as separate apps |
| Choose whose keyboard & mouse | Connect → Your computers | ✅ | ✅ | ✅ | Automated |
| Choose microphone / speakers / camera | Connect → Your computers | ✅ | ✅ | ✅ | Automated |
| Settings shared across computers | Connect · Settings | ✅ | ✅ | ✅ | Automated |
| Where the pointer and typing go | Connect → Where the pointer and typing go | ✅ | ✅ | ✅ | Automated |
| Ctrl ↔ Cmd between Mac and PC | Settings | ✅ | ✅ | ✅ | Automated |
| Shared clipboard (text) | Settings → Share clipboard | ✅ | ✅ | ⚠️ needs xclip / wl-clipboard | Real Mac + automated |
| Send files | Files · Screens | ✅ | ✅ | ⚠️ Files tab only | Real Mac + automated |
| Share my microphone | Sound & Camera | ✅ | ✅ | ✅ | Automated |
| Share computer sound | Sound & Camera | ⚠️ needs BlackHole | ✅ | ✅ | Automated |
| Speakers, volume, mute | Sound & Camera | ✅ | ✅ | ✅ | Real Mac + automated |
| Remote mic in Zoom / Teams | Sound & Camera → Play it on | ⚠️ BlackHole | ⚠️ VB-CABLE | ✅ built in | Not yet |
| Share my camera | Sound & Camera | ✅ | ✅ | ✅ in browser | Automated |
| Live latency, CPU, memory | Monitor | ✅ | ✅ | ✅ | Real Mac |
| Fingerprint pairing & trusted list | Connect · Settings | ✅ | ✅ | ✅ | Real Mac + automated |
| Setup & permissions | Setup | ✅ | ✅ | ✅ | Real Mac |
| Start at login, tray / menu bar | Settings · Setup | ✅ | ✅ | ⚠️ no tray icon | Real Mac |
| Activity log & diagnostics | Activity | ✅ | ✅ | ✅ | Real Mac |

“Automated” = tests run over a real encrypted connection for every pairing (PC→Mac, Mac→PC, PC→PC, Mac→Mac, Linux→PC, Mac→Linux) with simulated screens and sound. Windows and Linux builds have not yet been run on real machines.

---

## Using each feature

### Keyboard & mouse
- Move past the screen edge to cross; move back to return.
- **Connect → Your computers → Keyboard & mouse**: choose whose keyboard and mouse control everything.
- **Connect → Where the pointer and typing go**: *Mouse here* puts the pointer on a computer; *Keyboard here* sends all typing to a computer wherever the pointer is; *Keyboard follows the mouse* restores normal behaviour.
- **Settings → Mac ↔ PC shortcuts** (on by default): Ctrl+C on a PC keyboard is Cmd+C on the Mac and the reverse. *Always swap* also does it between two Macs or two PCs.

### Clipboard & files
- Copy on one computer, paste on the other (text).
- **Files** tab: pick the computer, drop files or press *Choose files*. They arrive in `Downloads/FAI DeskLink`.
- Or drag a file in Finder / File Explorer across the screen edge and let go on the other computer.

### Sound & Camera
- **Microphone**: choose it on *Your computers*, or switch on *Use this microphone* on the Sound & Camera tab. The level bar shows it's working; pick which mic device to use there.
- **Speakers**: choose *Play here* on *Your computers*. Every other computer's sound (music, video, calls) plays there. On a Mac choose a loopback device such as the free [BlackHole](https://github.com/ExistentialAudio/BlackHole) as the source.
- **Sound from my other computers**: choose *Play it on*, *Volume* and *Mute*.
- **Use the other computer's mic in Zoom / Teams / Meet**: Linux → choose *FAI DeskLink virtual microphone*, then pick *FAI-DeskLink-Remote-Microphone* in the call app. Mac → BlackHole. Windows → [VB-CABLE](https://vb-audio.com/Cable/).
- **Camera**: choose *Show* on *Your computers*. The camera shows in the other computers' FAI DeskLink window. Keep that computer's window open while showing it.

---

## Test checklist

Tick each test as it passes (GitHub lets you tick these in an issue or copy). Run them for every pair you use.

### Install & permissions
- [ ] **I1 Mac: install over the old version** — Quit the old app, drag FAI DeskLink to Applications, open it.<br>*Expected:* old app in the Trash; window opens on the Setup tab.
- [ ] **I2 Mac: allow every permission** — Setup tab: Allow on Microphone and Camera, OK on macOS's questions.<br>*Expected:* all rows green except Local Network (information only).
- [ ] **I3 Windows: run Setup** — Yes to Welcome and Steps 1–3, approve the admin prompt.<br>*Expected:* summary says Network: allowed; FAI DeskLink shortcut on the desktop.
- [ ] **I4 Windows: Setup tab** — open the app, look at Setup.<br>*Expected:* Firewall, Microphone, Camera, Start with Windows are green.

### Link
- [ ] **L1 Link up without roles** — same passphrase on both, press Connect on both (no Host/Client to choose).<br>*Expected:* one approval on each the first time; both show Linked up and the *Your computers* card.
- [ ] **L1b Switch keyboard & mouse** — on *Your computers* press **Use** under Keyboard & mouse on the other computer.<br>*Expected:* within a few seconds it relinks with no approval; the hero says “Using the keyboard and mouse of …”.
- [ ] **L1c Settings follow** — switch off *Share clipboard* on one computer.<br>*Expected:* the switch turns off on the other computer within a second.
- [ ] **L2 Reconnect after restart** — restart one computer and log in.<br>*Expected:* Linked up again within a minute, without touching anything.
- [ ] **L3 Wrong passphrase is refused** — change the passphrase on one computer only, press Connect.<br>*Expected:* “Authentication failed”; nothing is controlled.

### Keyboard & mouse
- [ ] **K1 Cross the edge** — with the keyboard & mouse of computer A in use, move A's pointer past the edge.<br>*Expected:* pointer appears on B; A's pointer stays still and hidden.
- [ ] **K2 Typing and clicks** — on the client type, right-click, scroll.<br>*Expected:* all work on the client.
- [ ] **K3 Mac ↔ PC shortcuts** — PC host, Mac client: Ctrl+C / Ctrl+V in a text box on the Mac.<br>*Expected:* acts as Cmd+C / Cmd+V (and Cmd+C on a Mac host acts as Ctrl+C on the PC).
- [ ] **K4 Come back** — move back across the edge; also try Ctrl+Alt+Shift+Esc.<br>*Expected:* the pointer returns to the host.
- [ ] **K5 Routing** — Keyboard here on the client while the mouse stays on the host.<br>*Expected:* typing goes to the client. Turn *Keyboard follows the mouse* back on afterwards.

### Clipboard & files
- [ ] **S1 Clipboard both ways** — copy on one, paste on the other, then reverse.<br>*Expected:* same text both ways.
- [ ] **S2 Send a file** — Files tab, drop a file.<br>*Expected:* progress bar fills; file in Downloads/FAI DeskLink on the other computer.
- [ ] **S3 Drag across the edge** — drag a file past the edge, let go on the other computer.<br>*Expected:* the file is copied there.

### Sound & camera
- [ ] **M1 Microphone** — *Your computers*: Microphone → Use on A; talk.<br>*Expected:* A shows LIVE with a moving bar; B plays your voice and lists A with a MIC tag.
- [ ] **M2 Speakers** — *Your computers*: Speakers → Play here on B; play a video on A (PC or Linux).<br>*Expected:* B plays it (a Mac sending its sound needs BlackHole as source).
- [ ] **M3 Speakers, volume, mute** — change Play it on, Volume, Mute.<br>*Expected:* sound moves, gets louder/quieter, stops while muted.
- [ ] **M4 Camera** — *Your computers*: Camera → Show on A (allow the camera if asked).<br>*Expected:* preview on A; within a second B shows it; Full screen works.
- [ ] **M5 Remote mic in a call app** — Linux: Play it on → virtual microphone; pick it in the call app.<br>*Expected:* the call hears the other computer's mic.

### Linux
- [ ] **X1 Installer** — run the .run file, answer the four steps, log out and in.<br>*Expected:* FAI DeskLink in the app menu; Setup tab all green.
- [ ] **X2 Linux as client** — link it to a PC or Mac host.<br>*Expected:* pointer, typing, clicks, scrolling and clipboard work.
- [ ] **X3 Linux as host** — cross to the other computer.<br>*Expected:* the other computer takes over; Linux's pointer stays still.

---

## Hotkeys on the host

| Keys | Action |
|---|---|
| `Scroll Lock` | Lock the pointer to the current screen (again to unlock) |
| `Ctrl` + `Alt` + `Shift` + `0` | Jump back to the host |
| `Ctrl` + `Alt` + `Shift` + `1`…`9` | Jump to the 1st…9th other computer (alphabetical) |
| `Ctrl` + `Alt` + `Shift` + `Esc` | Emergency: take mouse and keyboard back to the host |

---

## If something fails

| Problem | Fix |
|---|---|
| Scan finds no host | Same network on both? Setup tab: Firewall / Local Network green? Type the host's IP by hand. On a Mac with cable and Wi-Fi, turn one off. |
| “Authentication failed” | The passphrases differ. Type the same one on both, then Disconnect and Connect. |
| Both computers keep saying “Looking for your computers…” | Same passphrase and network? Open *Connect to a specific computer* and type the other computer's address. |
| Pointer crosses but typing/clicks do nothing on the Mac | Setup tab: Accessibility and Input Monitoring must be green. If they are, Quit completely and reopen. |
| Linux: “needs permission to use the keyboard and mouse” | Setup tab → Keyboard & mouse → Allow, enter your password, log out and back in. |
| No sound arrives | Sender shows LIVE and a moving bar? Receiver: Mute off, right speaker in *Play it on*. Mac: allow Microphone. Windows: Settings → Privacy & security → Microphone → let desktop apps access it. |
| Camera: “window cannot use the camera” | Open `http://127.0.0.1:24801` in Chrome, Edge or Safari on that computer and share from there. |
| Anything else | Activity tab → **Save diagnostics** on both computers and send the two zip files (the passphrase is removed). |

---

## Build from source

Requires [Go](https://go.dev). No cgo and no Xcode needed; builds every installer from a Mac.

```bash
./build.sh          # writes all installers to dist/
go test -race .     # automated tests
```

| Folder / file | What it is |
|---|---|
| `core.go`, `proto.go`, `route.go` | Engine, encrypted protocol, mouse/keyboard routing |
| `link.go` | Automatic linking, handover of keyboard & mouse, shared settings |
| `plat_darwin.go`, `plat_windows.go`, `plat_linux.go` | Keyboard and mouse per system |
| `media.go`, `audio_*.go` | Microphone, sound and camera sharing |
| `perm_*.go` | Setup tab permissions per system |
| `ui.html` | The app window |
| `cmd/setup/` | Windows installer |
| `linux/install.sh` | Linux installer |
| `dist/` | Ready-built installers |

---

## FAQ

**How do I share one keyboard and mouse between a Mac and a Windows PC?**
Install FAI DeskLink on both, press **Add computer**, check that both screens show the same 6-digit code and press **Allow**. Arrange the screens in **Screens** and move the pointer across the edge. [Step-by-step guide](https://desklink.sudofaizan.me/share-keyboard-mouse-mac-windows).

**Is there a free Synergy alternative?**
Yes: FAI DeskLink is free and open source, runs on Mac, Windows and Linux, and also shares the mic, speakers and camera. [Synergy comparison](https://desklink.sudofaizan.me/synergy-alternative).

**Is there a Mouse without Borders for Mac?**
Mouse without Borders is Windows only. FAI DeskLink works between Mac, Windows and Linux. [Details](https://desklink.sudofaizan.me/mouse-without-borders-mac).

**Can I use my Mac's microphone on my Windows PC, or play PC sound on my Mac's speakers?**
Yes, from the Computers page. [How it works](https://desklink.sudofaizan.me/share-microphone-speakers-between-computers).

**Does it work over the internet?**
No. All computers must be on the same local network. That keeps it fast and private.

**Which systems are supported?**
macOS 12 Monterey or later (Intel and Apple Silicon), Windows 10 and 11 (x64 and ARM), Linux (x64 and ARM).

---

## License

[MIT](LICENSE) © Muhammad Faizan (FAI). Developed by [Muhammad Faizan](https://www.sudofaizan.me).
