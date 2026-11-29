package main

import (
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// udevRules gives the person sitting at this computer the keyboard, mouse and camera devices.
// TAG+="uaccess" makes systemd-logind add an ACL for the user of the active session, which works
// at once (no log out) and follows whoever is logged in. GROUP="input" covers systems without logind.
const udevRules = `# FAI DeskLink: keyboard, mouse and camera access for the person using this computer
KERNEL=="uinput", SUBSYSTEM=="misc", MODE="0660", GROUP="input", OPTIONS+="static_node=uinput", TAG+="uaccess"
SUBSYSTEM=="input", KERNEL=="event*", TAG+="uaccess"
SUBSYSTEM=="video4linux", TAG+="uaccess"
`

// shQuote quotes s for sh: 'it'\”s'.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// inputAccessScript runs as root (through pkexec) to let this user use the keyboard, mouse and
// camera devices. Every step is allowed to fail on its own so one odd system tool (for example
// usermod with LDAP users) does not stop the steps that make it work right away.
func inputAccessScript(u string) string {
	q := shQuote(u)
	return `mkdir -p /etc/udev/rules.d && printf '%s' ` + shQuote(udevRules) + ` > /etc/udev/rules.d/70-fai-desklink.rules || exit 3
mkdir -p /etc/modules-load.d && echo uinput > /etc/modules-load.d/fai-desklink.conf
modprobe uinput 2>/dev/null || true
getent group input >/dev/null || groupadd -r input 2>/dev/null || true
usermod -aG input ` + q + ` 2>/dev/null || true
getent group video >/dev/null && usermod -aG video ` + q + ` 2>/dev/null || true
udevadm control --reload-rules 2>/dev/null || true
udevadm trigger --action=change --subsystem-match=misc --subsystem-match=input --subsystem-match=video4linux 2>/dev/null || true
udevadm settle --timeout=10 2>/dev/null || true
[ -e /dev/uinput ] && chgrp input /dev/uinput 2>/dev/null && chmod 0660 /dev/uinput 2>/dev/null
# works now, without logging out: give this user access to the devices that exist today
if command -v setfacl >/dev/null 2>&1; then
  for d in /dev/uinput /dev/input/event* /dev/video*; do [ -e "$d" ] && setfacl -m u:` + q + `:rw "$d" 2>/dev/null; done
fi
true`
}

// pkexec exit codes: 126 = the password window was closed, 127 = wrong password or no
// password agent running.
func rootErr(err error) error {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		switch ee.ExitCode() {
		case 126:
			return errors.New("The password window was closed, so nothing was changed. Press Allow again")
		case 127:
			return errors.New("Linux did not accept the password (or no password window could open). Press Allow again, or run the installer in a terminal")
		}
	}
	return err
}

func asRoot(script string) error {
	if have("pkexec") {
		return rootErr(exec.Command("pkexec", "sh", "-c", script).Run())
	}
	for _, t := range []string{"x-terminal-emulator", "gnome-terminal", "konsole", "xterm"} {
		if have(t) {
			return exec.Command(t, "-e", "sudo", "sh", "-c", script).Run()
		}
	}
	return exec.Command("sudo", "-n", "sh", "-c", script).Run()
}

// inGroupFile: the user is listed in the group in /etc/group (or the directory service), even if
// this running app was started before that and does not have the group yet.
func inGroupFile(group string) (listed, active bool) {
	g, err := user.LookupGroup(group)
	if err != nil {
		return false, false
	}
	if u, err := user.Current(); err == nil {
		if ids, err := u.GroupIds(); err == nil {
			for _, id := range ids {
				if id == g.Gid {
					listed = true
				}
			}
		}
	}
	if gs, err := os.Getgroups(); err == nil {
		for _, id := range gs {
			if strconv.Itoa(id) == g.Gid {
				active = true
			}
		}
	}
	return listed, active
}

// inputProblem says in plain words what still blocks the keyboard and mouse ("" = nothing).
// afterAllow: the person just pressed Allow and gave the password.
func inputProblem(afterAllow bool) string {
	if (&linPlat{}).CheckPermission() == nil {
		return ""
	}
	if _, err := os.Stat("/dev/uinput"); err != nil {
		return "Linux has no /dev/uinput yet (the uinput module is not loaded). Press Allow; if it stays like this, restart the computer."
	}
	listed, active := inGroupFile("input")
	switch {
	case afterAllow && listed && !active:
		return "Allowed, but this Linux applies it only after you log out and back in. If it still says this after that, restart the computer."
	case afterAllow:
		return "Linux still blocks /dev/input or /dev/uinput. Restart the computer and open FAI DeskLink again; if it stays blocked, run: ls -l /dev/uinput /dev/input/event* and send us the output."
	case listed && !active:
		return "Almost done: press Allow once more to finish now, no logging out needed."
	}
	return "Asks for your password once. It works right away, without logging out."
}

// cameras lists the camera devices and whether this user can open them.
func cameras() (all, blocked []string) {
	all, _ = filepath.Glob("/dev/video*")
	for _, d := range all {
		// access(2), not open(2): opening a camera can switch it (and its light) on for a moment
		if syscall.Access(d, 6) != nil { // 6 = R_OK|W_OK
			blocked = append(blocked, d)
		}
	}
	return all, blocked
}

// snapCameraBlocked: the app window is a Snap browser (Ubuntu's Chromium) that is not allowed to
// use the camera. Returns the snap name.
func snapCameraBlocked() string {
	b := appBrowser()
	if !strings.HasPrefix(b, "/snap/") || !have("snap") {
		return ""
	}
	name := filepath.Base(b)
	out, err := exec.Command("snap", "connections", name).Output()
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) >= 3 && f[0] == "camera" {
			if f[2] == "-" {
				return name
			}
			return ""
		}
	}
	return name
}

func ufwActive() bool {
	out, err := exec.Command("sh", "-c", "ufw status 2>/dev/null || firewall-cmd --state 2>/dev/null").Output()
	return err == nil && (strings.Contains(string(out), "Status: active") || strings.TrimSpace(string(out)) == "running")
}

func permList() []perm {
	var out []perm
	p := perm{ID: "input", Name: "Keyboard & mouse", Why: "Lets FAI DeskLink read this computer's keyboard and mouse, and type and move the pointer when another computer controls it."}
	if why := inputProblem(false); why == "" {
		p.Status = "ok"
	} else {
		p.Status, p.Button, p.Note = "needed", "Allow", why
	}
	out = append(out, p)
	clip := perm{ID: "clip", Name: "Clipboard tool", Why: "Copy on one computer, paste on another."}
	g, _ := clipCmds()
	switch {
	case g != nil && g[0] == "wl-paste" && os.Getenv("DISPLAY") != "":
		clip.Status, clip.Button = "needed", "Install"
		clip.Note = "Installs xclip. wl-paste makes the dock icon flicker on GNOME while the clipboard is shared."
	case g != nil:
		clip.Status = "ok"
	default:
		clip.Status, clip.Button = "needed", "Install"
		clip.Note = "Installs xclip (or wl-clipboard when there is no X11/XWayland)."
	}
	out = append(out, clip)
	snd := perm{ID: "mic", Name: "Sound tools", Why: "Share microphones and speakers between computers."}
	if have("pactl") && (have("parec") || have("pw-record")) {
		snd.Status = "ok"
		snd.Note = "Linux has no microphone permission switch; the desktop shows when the mic is in use."
	} else {
		snd.Status, snd.Button = "needed", "Install"
		snd.Note = "Installs pulseaudio-utils."
	}
	out = append(out, snd)
	cam := perm{ID: "cam", Name: "Camera", Why: "Show this computer's camera on another computer."}
	all, blocked := cameras()
	switch sn := snapCameraBlocked(); {
	case len(all) == 0:
		cam.Status, cam.Note = "info", "No camera found. Plug one in, then press Share my camera."
	case len(blocked) > 0:
		cam.Status, cam.Button, cam.Note = "needed", "Allow", "This user cannot open "+strings.Join(blocked, ", ")+". Asks for your password once."
	case sn != "":
		cam.Status, cam.Button, cam.Note = "needed", "Allow", "The "+sn+" browser (Snap) that shows this window is not allowed to use the camera. Asks for your password once."
	default:
		cam.Status, cam.Note = "ok", "The DeskLink window is allowed to use the camera."
	}
	out = append(out, cam)
	fw := perm{ID: "net", Name: "Firewall", Why: "Lets your other computers connect to this one (ports 24800 and 24802)."}
	if ufwActive() {
		fw.Status, fw.Button = "needed", "Open port"
		fw.Note = "Opens TCP ports 24800 and 24802 in ufw or firewalld (asks for your password)."
	} else {
		fw.Status = "ok"
	}
	out = append(out, fw)
	cfgMu.Lock()
	auto := appCfg.Autostart
	cfgMu.Unlock()
	lg := perm{ID: "login", Name: "Start at login", Why: "Starts FAI DeskLink when you log in, so your computers reconnect by themselves."}
	if auto {
		lg.Status = "ok"
	} else {
		lg.Status, lg.Button = "needed", "Turn on"
	}
	out = append(out, lg)
	return out
}

func pkgInstall(pkgs map[string]string) error {
	for mgr, line := range map[string]string{"apt-get": "apt-get install -y ", "dnf": "dnf install -y ", "pacman": "pacman -S --noconfirm ", "zypper": "zypper install -y "} {
		if have(mgr) {
			return asRoot(line + pkgs[mgr])
		}
	}
	return os.ErrNotExist
}

func permAsk(id string) error {
	switch id {
	case "input", "cam":
		u, err := user.Current()
		if err != nil {
			return err
		}
		script := inputAccessScript(u.Username)
		if sn := snapCameraBlocked(); sn != "" && id == "cam" {
			script += "\nsnap connect " + shQuote(sn+":camera") + " || true"
		}
		if err := asRoot(script); err != nil {
			return err
		}
		if id == "input" && have("pkexec") { // pkexec waits for the script; a terminal window may not
			if why := inputProblem(true); why != "" {
				return errors.New(why)
			}
		}
		return nil
	case "clip":
		p := "xclip" // works through XWayland too, without the flicker of wl-paste on GNOME
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") != "" {
			p = "wl-clipboard"
		}
		return pkgInstall(map[string]string{"apt-get": p, "dnf": p, "pacman": p, "zypper": p})
	case "mic":
		return pkgInstall(map[string]string{"apt-get": "pulseaudio-utils", "dnf": "pulseaudio-utils", "pacman": "libpulse", "zypper": "pulseaudio-utils"})
	case "net":
		return asRoot("if command -v ufw >/dev/null; then ufw allow 24800/tcp && ufw allow 24802/tcp; fi; if command -v firewall-cmd >/dev/null; then firewall-cmd --permanent --add-port=24800/tcp --add-port=24802/tcp && firewall-cmd --reload; fi")
	case "login":
		cfgMu.Lock()
		appCfg.Autostart = true
		saveConfig(appCfg)
		cfgMu.Unlock()
		return setAutostart(true)
	}
	return nil
}

func removeOldApp() {}
