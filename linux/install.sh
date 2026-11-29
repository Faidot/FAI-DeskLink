#!/bin/bash
# FAI DeskLink @VERSION@ installer for Linux (x64 / arm64). Run:  bash FAI-DeskLink-Linux-x64.run
# Installs for the current user, then asks for each permission the app needs.
#   --uninstall   remove FAI DeskLink        --yes   answer Yes to every question
#   --update      used by the app's own updater: replace the app, ask nothing, start it again
set -e
USER="${USER:-$(id -un)}"
NAME="FAI DeskLink"; VER="@VERSION@"
DIR="$HOME/.local/share/fai-desklink"; BIN="$HOME/.local/bin"; APPS="$HOME/.local/share/applications"
ICONS="$HOME/.local/share/icons/hicolor/256x256/apps"; AUTO="${XDG_CONFIG_HOME:-$HOME/.config}/autostart"
YES=0; UPDATE=0; for a in "$@"; do [ "$a" = "--yes" ] && YES=1; [ "$a" = "--update" ] && YES=1 && UPDATE=1; done
b=$(tput bold 2>/dev/null || true); n=$(tput sgr0 2>/dev/null || true)
say(){ printf '%s\n' "$*"; }
ask(){ # ask "question" default(y/n)
  [ $YES = 1 ] && return 0
  local d=${2:-y} hint="[Y/n]"; [ "$d" = n ] && hint="[y/N]"
  read -r -p "$1 $hint " r </dev/tty || r=""
  r=${r:-$d}; [[ "$r" =~ ^[Yy] ]]
}
root(){ if [ "$(id -u)" = 0 ]; then sh -c "$1"; elif command -v sudo >/dev/null; then sudo sh -c "$1"; elif command -v pkexec >/dev/null; then pkexec sh -c "$1"; else say "Cannot get administrator rights (no sudo/pkexec)."; return 1; fi; }
stop_app(){ curl -s -m 3 -X POST -H 'X-KM: 1' http://127.0.0.1:24801/api/quit >/dev/null 2>&1 || wget -q -T 3 --header='X-KM: 1' --post-data= -O /dev/null http://127.0.0.1:24801/api/quit 2>/dev/null || true; sleep 1; }
stop_all(){ stop_app; pkill -f "$DIR/fai-desklink" 2>/dev/null || true; sleep 1; } # also the window and tray

if [ "$1" = "--uninstall" ]; then
  stop_app
  rm -rf "$DIR" "$BIN/fai-desklink" "$APPS/fai-desklink.desktop" "$ICONS/fai-desklink.png" "$AUTO/fai-desklink.desktop"
  say "$NAME was removed. (The keyboard/mouse permission rule stays in /etc/udev/rules.d/70-fai-desklink.rules; delete it with sudo if you want.)"
  exit 0
fi

say "${b}$NAME $VER${n} — one keyboard and mouse for your Mac, Windows and Linux computers,"
say "plus shared clipboard, files, microphone, speakers and camera."
say ""
ask "Install $NAME for user $USER?" y || exit 0
case "$(uname -m)" in x86_64|amd64) A=x64;; aarch64|arm64) A=arm64;; *) A=?;; esac
say "Installing into $DIR …"
if [ $UPDATE = 1 ]; then stop_all; else stop_app; fi
mkdir -p "$DIR" "$BIN" "$APPS" "$ICONS"
LINE=$(awk '/^__PAYLOAD__$/{print NR; exit}' "$0")
tail -n +$((LINE+1)) "$0" | tar -xz -C "$DIR"
chmod +x "$DIR/fai-desklink"
ln -sf "$DIR/fai-desklink" "$BIN/fai-desklink"
cp "$DIR/fai-desklink.png" "$ICONS/fai-desklink.png"
cat > "$APPS/fai-desklink.desktop" <<DESK
[Desktop Entry]
Type=Application
Name=$NAME
Comment=Share keyboard, mouse, clipboard, files, sound and camera between computers
Exec="$DIR/fai-desklink"
Icon=fai-desklink
Categories=Utility;Network;
Terminal=false
DESK
command -v update-desktop-database >/dev/null && update-desktop-database "$APPS" >/dev/null 2>&1 || true
say "✓ Installed. Find “$NAME” in your app menu, or run: fai-desklink"
say ""
if [ $UPDATE = 1 ]; then # keep every earlier choice (permissions, firewall, start at login)
  (setsid "$DIR/fai-desklink" --background >/dev/null 2>&1 &)
  [ -n "$DISPLAY$WAYLAND_DISPLAY" ] && (sleep 2; setsid "$DIR/fai-desklink" >/dev/null 2>&1 &)
  exit 0
fi

say "${b}Step 1 of 4 — Keyboard, mouse & camera permission${n}"
say "To share this computer's keyboard, mouse and camera, and to be controlled from another computer,"
say "$NAME must use /dev/input, /dev/uinput and /dev/video*. This adds a udev rule that gives the person"
say "using this computer access to them, and adds $USER to the 'input' and 'video' groups."
if ask "Allow keyboard, mouse & camera access now? (asks for your password)" y; then
  if root "mkdir -p /etc/udev/rules.d /etc/modules-load.d
printf '%s\n' '# FAI DeskLink: keyboard, mouse and camera access for the person using this computer' \
 'KERNEL==\"uinput\", SUBSYSTEM==\"misc\", MODE=\"0660\", GROUP=\"input\", OPTIONS+=\"static_node=uinput\", TAG+=\"uaccess\"' \
 'SUBSYSTEM==\"input\", KERNEL==\"event*\", TAG+=\"uaccess\"' \
 'SUBSYSTEM==\"video4linux\", TAG+=\"uaccess\"' > /etc/udev/rules.d/70-fai-desklink.rules || exit 3
echo uinput > /etc/modules-load.d/fai-desklink.conf; modprobe uinput 2>/dev/null || true
getent group input >/dev/null || groupadd -r input 2>/dev/null || true
usermod -aG input '$USER' 2>/dev/null || true; getent group video >/dev/null && usermod -aG video '$USER' 2>/dev/null || true
udevadm control --reload-rules 2>/dev/null || true
udevadm trigger --action=change --subsystem-match=misc --subsystem-match=input --subsystem-match=video4linux 2>/dev/null || true
udevadm settle --timeout=10 2>/dev/null || true
[ -e /dev/uinput ] && chgrp input /dev/uinput 2>/dev/null && chmod 0660 /dev/uinput 2>/dev/null
if command -v setfacl >/dev/null 2>&1; then for d in /dev/uinput /dev/input/event* /dev/video*; do [ -e \"\$d\" ] && setfacl -m u:'$USER':rw \"\$d\" 2>/dev/null; done; fi
true"; then
    if [ -w /dev/uinput ] && ls /dev/input/event* >/dev/null 2>&1 && [ -r "$(ls /dev/input/event* | head -n1)" ]; then say "✓ Allowed. It works right away."
    else say "✓ Allowed. If the app still says “not allowed”, ${b}log out and back in${n} (or restart) once."; RELOG=1; fi
  else say "✗ Not changed. You can do it later from the Setup tab in the app."; fi
else say "Skipped. You can allow it later from the Setup tab in the app."; fi
say ""

say "${b}Step 2 of 4 — Clipboard and sound tools${n}"
NEED=""
# xclip is always installed (tiny): it reads the clipboard on X11 and, through XWayland, on Wayland
# without the dock flicker that wl-paste causes on GNOME. wl-clipboard only on Wayland without X.
command -v xclip >/dev/null || command -v xsel >/dev/null || NEED="$NEED xclip"
[ -z "$DISPLAY" ] && [ -n "$WAYLAND_DISPLAY" ] && { command -v wl-copy >/dev/null || NEED="$NEED wl-clipboard"; }
command -v pactl >/dev/null && command -v parec >/dev/null || NEED="$NEED pulseaudio-utils"
if [ -z "$NEED" ]; then say "✓ Already installed."
else
  say "Installing$NEED (needed for clipboard and sound sharing; asks for your password) …"
  if command -v apt-get >/dev/null; then root "apt-get install -y$NEED"
  elif command -v dnf >/dev/null; then root "dnf install -y$NEED"
  elif command -v pacman >/dev/null; then root "pacman -S --needed --noconfirm ${NEED/pulseaudio-utils/libpulse}"
  elif command -v zypper >/dev/null; then root "zypper install -y$NEED"
  else false; fi && say "✓ Installed$NEED." || say "✗ Could not install$NEED. Install it with your package manager, or press Install on the Setup page in the app."
fi
say ""

say "${b}Step 3 of 4 — Firewall${n}"
if command -v ufw >/dev/null && root "ufw status" 2>/dev/null | grep -q "Status: active"; then
  if ask "Open TCP ports 24800 and 24802 in the firewall so your other computers can connect?" y; then root "ufw allow 24800/tcp && ufw allow 24802/tcp" && say "✓ Ports 24800 and 24802 open."; fi
elif command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; then
  if ask "Open TCP ports 24800 and 24802 in the firewall so your other computers can connect?" y; then root "firewall-cmd --permanent --add-port=24800/tcp --add-port=24802/tcp && firewall-cmd --reload" && say "✓ Ports 24800 and 24802 open."; fi
else say "✓ No active firewall found, nothing to do."; fi
say ""

say "${b}Step 4 of 4 — Start at login${n}"
mkdir -p "$AUTO"
if ask "Start $NAME automatically when you log in (so computers reconnect by themselves)?" y; then
  cat > "$AUTO/fai-desklink.desktop" <<DESK
[Desktop Entry]
Type=Application
Name=$NAME
Exec="$DIR/fai-desklink" --background
Icon=fai-desklink
X-GNOME-Autostart-enabled=true
NoDisplay=true
DESK
  say "✓ It will start at login."
else rm -f "$AUTO/fai-desklink.desktop"
  CFG="${XDG_CONFIG_HOME:-$HOME/.config}/KMShare"; mkdir -p "$CFG"
  [ -f "$CFG/config.json" ] || echo '{"autostart":false,"port":24800}' > "$CFG/config.json"
  say "OK, it will not start by itself."; fi
say ""
say "${b}Done.${n}"
[ "${RELOG:-0}" = 1 ] && say "Remember: if the app says the keyboard and mouse are not allowed, log out and back in once."
if ask "Open $NAME now?" y; then (setsid "$DIR/fai-desklink" >/dev/null 2>&1 &) ; fi
exit 0
__PAYLOAD__
