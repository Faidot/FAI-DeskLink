package main

import (
	"os"
	"os/exec"

	"golang.org/x/sys/windows/registry"
)

const fwRule = "FAI DeskLink"

// consent reads Windows' privacy switch for the microphone or camera ("" when not set).
func consent(cap string) string {
	for _, p := range []string{`\NonPackaged`, ``} {
		k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\`+cap+p, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := k.GetStringValue("Value")
		k.Close()
		if err == nil && v == "Deny" {
			return "Deny"
		}
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\`+cap, registry.QUERY_VALUE); err == nil {
		v, _, _ := k.GetStringValue("Value")
		k.Close()
		if v == "Deny" {
			return "Deny"
		}
	}
	return "Allow"
}

func firewallAllowed() bool {
	if storeBuild { // the Store package adds its own rule (private and work networks) when it installs
		return true
	}
	return hidden("netsh", "advfirewall", "firewall", "show", "rule", "name="+fwRule).Run() == nil
}

// allowFirewall adds an inbound rule for this program; Windows shows its admin (UAC) prompt.
func allowFirewall() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := `advfirewall firewall add rule name="` + fwRule + `" dir=in action=allow enable=yes profile=private,domain program="` + exe + `"`
	return hidden("powershell", "-NoProfile", "-Command",
		"Start-Process netsh -Verb RunAs -Wait -WindowStyle Hidden -ArgumentList '"+args+"'").Run()
}

func permList() []perm {
	var out []perm
	p := perm{ID: "net", Name: "Windows Firewall", Why: "Lets your other computers connect to this PC."}
	if firewallAllowed() {
		p.Status = "ok"
	} else {
		p.Status, p.Button = "needed", "Allow"
		p.Note = "Windows asks for administrator approval. On a home or work network you can also choose Allow when Windows asks the first time."
	}
	out = append(out, p)
	for _, c := range [][3]string{{"mic", "microphone", "Microphone"}, {"cam", "webcam", "Camera"}} {
		p := perm{ID: c[0], Name: c[2], Why: "Lets you use this PC's " + c[1] + " on another computer."}
		if consent(c[1]) == "Deny" {
			p.Status, p.Button = "denied", "Open Settings"
			p.Note = "Turn on “Let desktop apps access your " + c[1] + "” in Settings → Privacy & security → " + c[2] + "."
		} else {
			p.Status = "ok"
		}
		out = append(out, p)
	}
	out = append(out, perm{ID: "input", Name: "Keyboard & mouse", Status: "ok",
		Why:  "Windows needs no extra permission to share the keyboard and mouse.",
		Note: "To control windows that run as administrator, start FAI DeskLink as administrator too."})
	if storeBuild {
		out = append(out, perm{ID: "login", Name: "Start with Windows", Status: "ok", Button: "Open Settings",
			Why:  "Starts FAI DeskLink in the tray when you sign in, so your computers reconnect by themselves.",
			Note: "On by default. Turn it on or off in Settings → Apps → Startup."})
		return out
	}
	cfgMu.Lock()
	auto := appCfg.Autostart
	cfgMu.Unlock()
	p = perm{ID: "login", Name: "Start with Windows", Why: "Starts FAI DeskLink in the tray when you sign in, so your computers reconnect by themselves."}
	if auto {
		p.Status = "ok"
	} else {
		p.Status, p.Button = "needed", "Turn on"
	}
	out = append(out, p)
	return out
}

func permAsk(id string) error {
	switch id {
	case "net":
		return allowFirewall()
	case "mic":
		exec.Command("rundll32", "url.dll,FileProtocolHandler", "ms-settings:privacy-microphone").Start()
	case "cam":
		exec.Command("rundll32", "url.dll,FileProtocolHandler", "ms-settings:privacy-webcam").Start()
	case "login":
		if storeBuild {
			exec.Command("rundll32", "url.dll,FileProtocolHandler", "ms-settings:startupapps").Start()
			return nil
		}
		cfgMu.Lock()
		appCfg.Autostart = true
		saveConfig(appCfg)
		cfgMu.Unlock()
		return setAutostart(true)
	}
	return nil
}

func removeOldApp() {
	// the 1.x shortcuts were called "FAI KM Share"
	for _, p := range []string{os.Getenv("APPDATA") + `\Microsoft\Windows\Start Menu\Programs\FAI KM Share.lnk`, os.Getenv("USERPROFILE") + `\Desktop\FAI KM Share.lnk`} {
		os.Remove(p)
	}
}
