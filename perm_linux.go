package main

import (
	"os"
	"os/exec"
	"os/user"
	"strings"
)

const udevRule = `KERNEL=="uinput", MODE="0660", GROUP="input", OPTIONS+="static_node=uinput"`

// inputAccessScript runs as root (through pkexec) to let this user use the keyboard and mouse devices.
func inputAccessScript(u string) string {
	return `set -e
echo '` + udevRule + `' > /etc/udev/rules.d/70-fai-desklink.rules
echo uinput > /etc/modules-load.d/fai-desklink.conf
modprobe uinput || true
getent group input >/dev/null || groupadd -r input
usermod -aG input '` + u + `'
udevadm control --reload-rules || true
udevadm trigger || true
chgrp input /dev/uinput 2>/dev/null || true
chmod 0660 /dev/uinput 2>/dev/null || true`
}

func asRoot(script string) error {
	if have("pkexec") {
		return exec.Command("pkexec", "sh", "-c", script).Run()
	}
	for _, t := range []string{"x-terminal-emulator", "gnome-terminal", "konsole", "xterm"} {
		if have(t) {
			return exec.Command(t, "-e", "sudo", "sh", "-c", script).Run()
		}
	}
	return exec.Command("sudo", "-n", "sh", "-c", script).Run()
}

func ufwActive() bool {
	out, err := exec.Command("sh", "-c", "ufw status 2>/dev/null || firewall-cmd --state 2>/dev/null").Output()
	return err == nil && (strings.Contains(string(out), "Status: active") || strings.TrimSpace(string(out)) == "running")
}

func permList() []perm {
	var out []perm
	p := perm{ID: "input", Name: "Keyboard & mouse", Why: "Lets FAI DeskLink read this computer's keyboard and mouse, and type and move the pointer when another computer controls it."}
	if (&linPlat{}).CheckPermission() == nil {
		p.Status = "ok"
	} else {
		p.Status, p.Button = "needed", "Allow"
		p.Note = "Asks for your password once, then log out and back in."
	}
	out = append(out, p)
	clip := perm{ID: "clip", Name: "Clipboard tool", Why: "Copy on one computer, paste on another."}
	if g, _ := clipCmds(); g != nil {
		clip.Status = "ok"
	} else {
		clip.Status, clip.Button = "needed", "Install"
		clip.Note = "Installs wl-clipboard (Wayland) or xclip (X11)."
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
	out = append(out, perm{ID: "cam", Name: "Camera", Status: "info", Why: "Show this computer's camera on another computer.",
		Note: "The browser window asks for the camera when you press Share my camera."})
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
	case "input":
		u, err := user.Current()
		if err != nil {
			return err
		}
		return asRoot(inputAccessScript(u.Username))
	case "clip":
		p := "xclip"
		if os.Getenv("WAYLAND_DISPLAY") != "" {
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
