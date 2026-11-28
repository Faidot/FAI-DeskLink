package main

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const fwTool = "/usr/libexec/ApplicationFirewall/socketfilterfw"

// macMajor returns the major macOS version (13 = Ventura, 15 = Sequoia), 0 if unknown.
func macMajor() int {
	v, err := syscall.Sysctl("kern.osproductversion")
	if err != nil {
		return 0
	}
	m, err := strconv.Atoi(strings.SplitN(v, ".", 2)[0])
	if err != nil {
		return 0
	}
	return m
}

// hasLocalNetworkPrivacy: macOS 15 (Sequoia) and later gate the local network per app.
func hasLocalNetworkPrivacy() bool { m := macMajor(); return m == 0 || m >= 15 }

var (
	lanMu    sync.Mutex
	lanState = "unknown" // unknown | ok | denied | nonet
	lanAt    time.Time
)

// lanProbeTarget picks an address on this Mac's own LAN (the first host of the subnet).
func lanProbeTarget() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := n.IP.To4()
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		ones, bits := n.Mask.Size()
		if bits != 32 || ones > 30 {
			continue
		}
		base := uint32(ip[0])<<24 | uint32(ip[1])<<16 | uint32(ip[2])<<8 | uint32(ip[3])
		t := (base & (^uint32(0) << (32 - ones))) + 1
		if t == base {
			t++
		}
		return net.IPv4(byte(t>>24), byte(t>>16), byte(t>>8), byte(t)).String()
	}
	return ""
}

// probeLocalNetwork sends one UDP packet to the LAN. The first send makes macOS show
// "find devices on local networks?"; when denied macOS fails at once with no route to host.
func probeLocalNetwork() string {
	t := lanProbeTarget()
	st := "nonet"
	if t != "" {
		st = "ok"
		c, err := net.Dial("udp4", net.JoinHostPort(t, "9"))
		if err == nil {
			_, err = c.Write([]byte("fai-desklink"))
			c.Close()
		}
		if errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EPERM) {
			st = "denied"
		}
	}
	lanMu.Lock()
	lanState, lanAt = st, time.Now()
	lanMu.Unlock()
	return st
}

func localNetworkState() string {
	lanMu.Lock()
	st, at := lanState, lanAt
	lanMu.Unlock()
	if st == "unknown" || time.Since(at) > 5*time.Second {
		st = probeLocalNetwork()
	}
	return st
}

// appBundle returns the path of the running .app (or the executable when not in a bundle).
func appBundle() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return ""
	}
	if i := strings.Index(exe, ".app/Contents/MacOS/"); i >= 0 {
		return exe[:i+len(".app")]
	}
	return exe
}

func fwOut(args ...string) string {
	out, _ := exec.Command(fwTool, args...).CombinedOutput()
	return strings.ToLower(string(out))
}

// firewallState: off | ok | blockall | blocked
func firewallState() string {
	if !strings.Contains(fwOut("--getglobalstate"), "enabled") {
		return "off"
	}
	if strings.Contains(fwOut("--getblockall"), "enabled") {
		return "blockall"
	}
	app := appBundle()
	if app == "" {
		return "ok"
	}
	if strings.Contains(fwOut("--getappblocked", app), "permitted") {
		return "ok"
	}
	return "blocked"
}

// allowThroughFirewall adds the app to the macOS firewall (asks for the admin password).
func allowThroughFirewall() error {
	app := appBundle()
	if app == "" {
		return errors.New("cannot find the app")
	}
	q := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(app)
	script := `set p to quoted form of "` + q + `"` + "\n" +
		`do shell script "` + fwTool + ` --add " & p & " ; ` + fwTool + ` --unblockapp " & p with administrator privileges with prompt "FAI DeskLink needs to let your other computers connect to this Mac."`
	out, err := exec.Command("osascript", "-e", script).CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "-128") {
			return errors.New("cancelled")
		}
		return errors.New(strings.TrimSpace(string(out)))
	}
	return nil
}

func netPerms() []perm {
	var out []perm
	if hasLocalNetworkPrivacy() {
		p := perm{ID: "net", Name: "Local Network", Why: "Lets your computers find and reach each other."}
		switch localNetworkState() {
		case "ok":
			p.Status = "ok"
		case "denied":
			p.Status, p.Button = "denied", "Open Settings"
			p.Note = "macOS is blocking DeskLink. In System Settings → Privacy & Security → Local Network, switch FAI DeskLink on (if it is already on, switch it off and on again), then quit and reopen DeskLink."
		case "nonet":
			p.Status = "info"
			p.Note = "Join the same Wi-Fi or office network as your other computers."
		default:
			p.Status, p.Button = "needed", "Allow"
			p.Note = "Press Allow, then choose Allow when macOS asks about finding devices on local networks."
		}
		out = append(out, p)
	}
	fw := perm{ID: "fw", Name: "Firewall", Why: "Lets your other computers find and connect to this Mac (ports 24800 and 24802)."}
	switch firewallState() {
	case "off", "ok":
		fw.Status = "ok"
	case "blockall":
		fw.Status, fw.Button = "denied", "Open Settings"
		fw.Note = "The firewall blocks all incoming connections. In System Settings → Network → Firewall → Options, turn off “Block all incoming connections”."
	default:
		fw.Status, fw.Button = "needed", "Allow"
		fw.Note = "Press Allow and enter your Mac password to let DeskLink through the firewall."
	}
	return append(out, fw)
}

func netAsk(id string) error {
	switch id {
	case "net":
		if localNetworkState() == "denied" {
			openPrivacy("Privacy_LocalNetwork")
			return nil
		}
		probeLocalNetwork()
		time.Sleep(1500 * time.Millisecond)
		probeLocalNetwork()
	case "fw":
		if firewallState() == "blockall" {
			exec.Command("open", "x-apple.systempreferences:com.apple.Network-Settings.extension?Firewall").Start()
			return nil
		}
		return allowThroughFirewall()
	}
	return nil
}

// startupNetCheck triggers the Local Network prompt early and logs what blocks other computers.
func startupNetCheck(service bool) {
	if hasLocalNetworkPrivacy() && probeLocalNetwork() == "denied" && service {
		eng.logf("macOS is blocking the local network for DeskLink: System Settings → Privacy & Security → Local Network → switch FAI DeskLink on, then reopen DeskLink")
	}
	if service && firewallState() == "blockall" {
		eng.logf("The macOS firewall blocks all incoming connections: other computers cannot connect to this Mac")
	}
}
