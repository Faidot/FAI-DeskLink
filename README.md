<p align="center"><img src="icon.png" width="96" alt="FAI DeskLink icon"></p>

<h1 align="center">FAI DeskLink</h1>

<p align="center"><b>One keyboard and mouse for your Mac, Windows and Linux computers</b><br>
plus a shared clipboard, file transfer, microphone, speakers and camera.<br>
Version 2.0.0 · formerly “FAI KM Share”</p>

---

## Download

Click a file to download it directly.

| System | Download | Size |
|---|---|---|
| **Mac** (Intel and Apple Silicon, macOS 11+) | [⬇ FAI-DeskLink-macOS.dmg](https://github.com/Faidot/FAI-DeskLink/raw/main/dist/FAI-DeskLink-macOS.dmg) | 7.5 MB |
| **Windows** (Intel / AMD, Windows 10/11) | [⬇ FAI-DeskLink-Setup-x64.exe](https://github.com/Faidot/FAI-DeskLink/raw/main/dist/FAI-DeskLink-Setup-x64.exe) | 22 MB |
| **Windows on ARM** | [⬇ FAI-DeskLink-Setup-arm64.exe](https://github.com/Faidot/FAI-DeskLink/raw/main/dist/FAI-DeskLink-Setup-arm64.exe) | 20 MB |
| **Linux** (Intel / AMD) | [⬇ FAI-DeskLink-Linux-x64.run](https://github.com/Faidot/FAI-DeskLink/raw/main/dist/FAI-DeskLink-Linux-x64.run) | 3.4 MB |
| **Linux on ARM** | [⬇ FAI-DeskLink-Linux-arm64.run](https://github.com/Faidot/FAI-DeskLink/raw/main/dist/FAI-DeskLink-Linux-arm64.run) | 3.0 MB |

More: [Install notes](dist/README.txt) · [Text test guide](dist/TEST-GUIDE.txt) · [Visual guide (HTML)](docs/fai-desklink-guide.html)

> Install the same version on **every** computer. Sound, camera and the Setup tab need 2.0.0 on both sides.

## Contents

1. [How it connects](#how-it-connects)
2. [Install on each computer](#install-on-each-computer)
3. [Connect two computers](#connect-two-computers)
4. [All features at a glance](#all-features-at-a-glance)
5. [Using each feature](#using-each-feature)
6. [Test checklist](#test-checklist)
7. [Hotkeys](#hotkeys-on-the-host)
8. [If something fails](#if-something-fails)
9. [Build from source](#build-from-source)

---

## How it connects

One computer is the **host**: its keyboard and mouse are the ones you use. The others are **clients**. They talk directly over your own network on TCP port **24800**, encrypted (AES-GCM) with your shared passphrase. Nothing goes over the internet.

```mermaid
flowchart TB
    H["HOST · e.g. Windows PC<br/>your keyboard and mouse"]
    N(["Same Wi-Fi / office network<br/>TCP 24800 · encrypted with the passphrase"])
    C1["CLIENT · Mac"]
    C2["CLIENT · Linux or another PC"]
    H <--> N
    N <--> C1
    N <--> C2
```

What travels between them:

| What | Direction |
|---|---|
| Pointer, clicks, scrolling, typing | host → the client the pointer is on |
| Clipboard text and files | both ways |
| Microphone and computer sound | both ways |
| Camera pictures | both ways |

Move the pointer past a screen edge and it appears on the computer placed on that side in the **Screens** tab.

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

## Connect two computers

Do this once. After that they find each other and reconnect by themselves, also after a restart.

| # | On | Do this | You should see |
|---|---|---|---|
| 1 | Both | Join the same Wi-Fi or office network. On a Mac use cable **or** Wi-Fi, not both. | – |
| 2 | Host | **Connect** tab → **Host**. Enter a device name and a passphrase (4+ characters). | Your IP address under the name |
| 3 | Host | Press **Start sharing**. | Yellow status “Waiting…” |
| 4 | Client | **Connect** tab → **Client**. Same passphrase. Press **Scan** and tap the host, or type its IP. | The host's IP in the box |
| 5 | Client | Press **Start sharing**. | A fingerprint code on both computers |
| 6 | Both | Check the codes match and press **Approve**. | Green **Linked up** with a latency, e.g. 4 ms |
| 7 | Host | **Screens** tab: drag each screen to the side where it really stands. | Green bars where screens meet |

Now move the pointer past that edge of the host's screen.

---

## All features at a glance

Legend: ✅ works · ⚠️ works with a note · 🧪 test status

| Feature | Where in the app | Mac | Windows | Linux | Tested |
|---|---|:-:|:-:|:-:|---|
| Shared keyboard & mouse | Connect → Start sharing | ✅ | ✅ | ✅ | Real Mac + automated |
| Screen layout & edge alignment | Screens | ✅ | ✅ | ✅ | Automated |
| Mouse & keyboard routing | Connect → Mouse & keyboard | ✅ | ✅ | ✅ | Automated |
| Ctrl ↔ Cmd between Mac and PC | Settings | ✅ | ✅ | ✅ | Automated |
| Shared clipboard (text) | Settings → Share clipboard | ✅ | ✅ | ⚠️ needs xclip / wl-clipboard | Real Mac + automated |
| Send files | Files · Screens | ✅ | ✅ | ⚠️ Files tab only | Real Mac + automated |
| Share my microphone | Sound & Camera | ✅ | ✅ | ✅ | Automated |
| Share computer sound | Sound & Camera | ⚠️ needs BlackHole | ✅ | ✅ | Automated |
| Speakers, volume, mute | Sound & Camera | ✅ | ✅ | ✅ | Real Mac + automated |
| Remote mic in Zoom / Teams | Sound & Camera → Play it on | ⚠️ BlackHole | ⚠️ VB-CABLE | ✅ built in | Not yet |
| Share my camera | Sound & Camera | ✅ | ✅ | ✅ in browser | Automated |
| Live latency, CPU, memory | Monitor | ✅ | ✅ | ✅ | Real Mac |
| Profiles (home / office) | Settings → Profiles | ✅ | ✅ | ✅ | Automated |
| Fingerprint pairing & trusted list | Connect · Settings | ✅ | ✅ | ✅ | Real Mac + automated |
| Setup & permissions | Setup | ✅ | ✅ | ✅ | Real Mac |
| Start at login, tray / menu bar | Settings · Setup | ✅ | ✅ | ⚠️ no tray icon | Real Mac |
| Activity log & diagnostics | Activity | ✅ | ✅ | ✅ | Real Mac |

“Automated” = tests run over a real encrypted connection for every pairing (PC→Mac, Mac→PC, PC→PC, Mac→Mac, Linux→PC, Mac→Linux) with simulated screens and sound. Windows and Linux builds have not yet been run on real machines.

---

## Using each feature

### Keyboard & mouse
- Move past the screen edge to cross; move back to return.
- **Connect → Mouse & keyboard**: *Mouse here* puts the pointer on a computer; *Keyboard here* sends all typing to a computer wherever the pointer is; *Keyboard follows the mouse* restores normal behaviour.
- **Settings → Mac ↔ PC shortcuts** (on by default): Ctrl+C on a PC keyboard is Cmd+C on the Mac and the reverse. *Always swap* also does it between two Macs or two PCs.

### Clipboard & files
- Copy on one computer, paste on the other (text).
- **Files** tab: pick the computer, drop files or press *Choose files*. They arrive in `Downloads/FAI DeskLink`.
- Or drag a file in Finder / File Explorer across the screen edge and let go on the other computer.

### Sound & Camera
- **Share my microphone**: your voice plays on the other computer. The level bar shows it's working.
- **Share this computer's sound**: music, video and calls play on the other computer's speakers. On a Mac choose a loopback device such as the free [BlackHole](https://github.com/ExistentialAudio/BlackHole) as the source.
- **Sound from my other computers**: choose *Play it on*, *Volume* and *Mute*.
- **Use the other computer's mic in Zoom / Teams / Meet**: Linux → choose *FAI DeskLink virtual microphone*, then pick *FAI-DeskLink-Remote-Microphone* in the call app. Mac → BlackHole. Windows → [VB-CABLE](https://vb-audio.com/Cable/).
- **Share my camera**: your camera shows in the other computer's FAI DeskLink window. Keep your window open while sharing.

---

## Test checklist

Tick each test as it passes (GitHub lets you tick these in an issue or copy). Run them for every pair you use.

### Install & permissions
- [ ] **I1 Mac: install over the old version** — Quit the old app, drag FAI DeskLink to Applications, open it.<br>*Expected:* old app in the Trash; window opens on the Setup tab.
- [ ] **I2 Mac: allow every permission** — Setup tab: Allow on Microphone and Camera, OK on macOS's questions.<br>*Expected:* all rows green except Local Network (information only).
- [ ] **I3 Windows: run Setup** — Yes to Welcome and Steps 1–3, approve the admin prompt.<br>*Expected:* summary says Network: allowed; FAI DeskLink shortcut on the desktop.
- [ ] **I4 Windows: Setup tab** — open the app, look at Setup.<br>*Expected:* Firewall, Microphone, Camera, Start with Windows are green.

### Link
- [ ] **L1 Link up** — follow [Connect two computers](#connect-two-computers).<br>*Expected:* fingerprints match; both show Linked up.
- [ ] **L2 Reconnect after restart** — restart the client and log in.<br>*Expected:* Linked up again within a minute, without touching anything.
- [ ] **L3 Wrong passphrase is refused** — change the passphrase on the client only, Start.<br>*Expected:* “Authentication failed”; nothing is controlled.

### Keyboard & mouse
- [ ] **K1 Cross the edge** — move the host's pointer past the edge.<br>*Expected:* pointer appears on the client; host pointer stays still and hidden.
- [ ] **K2 Typing and clicks** — on the client type, right-click, scroll.<br>*Expected:* all work on the client.
- [ ] **K3 Mac ↔ PC shortcuts** — PC host, Mac client: Ctrl+C / Ctrl+V in a text box on the Mac.<br>*Expected:* acts as Cmd+C / Cmd+V (and Cmd+C on a Mac host acts as Ctrl+C on the PC).
- [ ] **K4 Come back** — move back across the edge; also try Ctrl+Alt+Shift+Esc.<br>*Expected:* the pointer returns to the host.
- [ ] **K5 Routing** — Keyboard here on the client while the mouse stays on the host.<br>*Expected:* typing goes to the client. Turn *Keyboard follows the mouse* back on afterwards.

### Clipboard & files
- [ ] **S1 Clipboard both ways** — copy on one, paste on the other, then reverse.<br>*Expected:* same text both ways.
- [ ] **S2 Send a file** — Files tab, drop a file.<br>*Expected:* progress bar fills; file in Downloads/FAI DeskLink on the other computer.
- [ ] **S3 Drag across the edge** — drag a file past the edge, let go on the other computer.<br>*Expected:* the file is copied there.

### Sound & camera
- [ ] **M1 Microphone** — on A turn on Share my microphone and talk.<br>*Expected:* A shows LIVE with a moving bar; B plays your voice and lists A with a MIC tag.
- [ ] **M2 Computer sound** — on a PC or Linux computer share its sound and play a video.<br>*Expected:* the other computer plays it (Mac: choose BlackHole first).
- [ ] **M3 Speakers, volume, mute** — change Play it on, Volume, Mute.<br>*Expected:* sound moves, gets louder/quieter, stops while muted.
- [ ] **M4 Camera** — on A turn on Share my camera.<br>*Expected:* preview on A; within a second B shows it; Full screen works.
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
| “Authentication failed” | The passphrases differ. Type the same one on both, then Stop and Start. |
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
| `core.go`, `proto.go`, `route.go` | Linking, encrypted protocol, mouse/keyboard routing |
| `plat_darwin.go`, `plat_windows.go`, `plat_linux.go` | Keyboard and mouse per system |
| `media.go`, `audio_*.go` | Microphone, sound and camera sharing |
| `perm_*.go` | Setup tab permissions per system |
| `ui.html` | The app window |
| `cmd/setup/` | Windows installer |
| `linux/install.sh` | Linux installer |
| `dist/` | Ready-built installers |
