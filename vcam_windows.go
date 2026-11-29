package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	utf16x "unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Windows side of the FAI DeskLink Camera (see vcam.go and vcam/README.md).
//
// Install (once, administrator): the camera DLL embedded in this app is copied to
// C:\Program Files\FAI DeskLink, Local Service / Local System get read access (Frame Server runs
// as those), and its COM class is registered in HKLM. The elevated part is one PowerShell script
// passed on the command line (not a file another program could swap), and it checks the copied
// DLL's SHA-256 before registering it.
// Use (every start, no administrator): this app loads that DLL and calls FaiVcamStart, which adds
// the camera for this user with MFCreateVirtualCamera; Windows removes it when the app exits.

const (
	vcamCLSID   = "{6F3A1C52-8D2E-4B7A-9C41-2E5B7D90A1C3}"
	vcamDLLName = "FAI-DeskLink-Camera.dll"
	vcamMinOS   = 22000 // Windows 11: MFCreateVirtualCamera
)

func vcamOSBuild() uint32 { return windows.RtlGetVersion().BuildNumber }

// vcamSupported: can this PC have the camera at all? "" = yes, else why not.
func vcamSupported() string {
	if len(vcamDLL) == 0 {
		return "The FAI DeskLink Camera is not available for Windows on ARM yet."
	}
	if b := vcamOSBuild(); b < vcamMinOS {
		return fmt.Sprintf("The FAI DeskLink Camera needs Windows 11 (this PC has Windows build %d).", b)
	}
	return ""
}

func vcamDir() string {
	pf := os.Getenv("ProgramW6432")
	if pf == "" {
		pf = os.Getenv("ProgramFiles")
	}
	if pf == "" {
		pf = `C:\Program Files`
	}
	return filepath.Join(pf, "FAI DeskLink")
}

// vcamInstalled returns the registered camera DLL, or "" when it is not installed.
func vcamInstalled() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Classes\CLSID\`+vcamCLSID+`\InprocServer32`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return ""
	}
	defer k.Close()
	p, _, err := k.GetStringValue("")
	if err != nil || p == "" {
		return ""
	}
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

func vcamEmbeddedHash() string {
	h := sha256.Sum256(vcamDLL)
	return strings.ToUpper(hex.EncodeToString(h[:]))
}

// vcamCurrent: is the installed DLL the one this version of the app carries?
func vcamCurrent(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	h := sha256.Sum256(b)
	return strings.ToUpper(hex.EncodeToString(h[:])) == vcamEmbeddedHash()
}

func vcamPlatformState() map[string]any {
	st := map[string]any{"supported": false}
	if why := vcamSupported(); why != "" {
		st["why"] = why
		return st
	}
	st["supported"] = true
	p := vcamInstalled()
	st["installed"] = p != ""
	st["update"] = p != "" && !vcamCurrent(p)
	vcamInst.Lock()
	st["stage"], st["instErr"] = vcamInst.stage, vcamInst.err
	vcamInst.Unlock()
	return st
}

// ---------------------------------------------------------------- install / remove (elevated)

var vcamInst = struct {
	sync.Mutex
	stage, err string // "" | install | done | failed
}{}

func psLit(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// runElevatedPS runs a PowerShell script as administrator (the Windows approval prompt) and
// returns its exit code. 1223 = the prompt was answered No.
func runElevatedPS(script string) (int, error) {
	u := utf16x.Encode([]rune(script))
	b := make([]byte, len(u)*2)
	for i, c := range u {
		b[2*i], b[2*i+1] = byte(c), byte(c>>8)
	}
	enc := base64.StdEncoding.EncodeToString(b)
	outer := "try { $p = Start-Process -FilePath powershell.exe -Verb RunAs -Wait -PassThru -WindowStyle Hidden " +
		"-ArgumentList '-NoProfile','-NonInteractive','-ExecutionPolicy','Bypass','-EncodedCommand','" + enc + "' -ErrorAction Stop; exit $p.ExitCode } catch { exit 1223 }"
	err := hidden("powershell", "-NoProfile", "-NonInteractive", "-Command", outer).Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), nil
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}

// installVcam copies and registers the camera. It asks for administrator approval.
func installVcam() error {
	if why := vcamSupported(); why != "" {
		return errors.New(why)
	}
	if p := vcamInstalled(); p != "" && vcamCurrent(p) {
		return nil
	}
	tmp, err := os.MkdirTemp("", "fai-desklink-camera")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	src := filepath.Join(tmp, vcamDLLName)
	if err := os.WriteFile(src, vcamDLL, 0o644); err != nil {
		return err
	}
	dir := vcamDir()
	dst := filepath.Join(dir, vcamDLLName)
	key := `HKLM:\SOFTWARE\Classes\CLSID\` + vcamCLSID
	script := `$ErrorActionPreference = 'Stop'
try {
  $dir = ` + psLit(dir) + `; $dst = ` + psLit(dst) + `; $key = ` + psLit(key) + `
  New-Item -ItemType Directory -Force -Path $dir | Out-Null
  if (Test-Path -LiteralPath $dst) {
    # Frame Server may still have the old camera loaded: move it aside, it is deleted next time
    try { Remove-Item -LiteralPath $dst -Force } catch { Rename-Item -LiteralPath $dst -NewName ('FAI-DeskLink-Camera.old-' + [guid]::NewGuid().ToString('N') + '.dll') }
  }
  Copy-Item -LiteralPath ` + psLit(src) + ` -Destination $dst -Force
  if ((Get-FileHash -LiteralPath $dst -Algorithm SHA256).Hash -ne '` + vcamEmbeddedHash() + `') { Remove-Item -LiteralPath $dst -Force; exit 3 }
  Unblock-File -LiteralPath $dst -ErrorAction SilentlyContinue
  # Frame Server (Local Service) and Frame Server Monitor (Local System) load the camera
  & icacls.exe $dir /grant '*S-1-5-19:(OI)(CI)RX' '*S-1-5-18:(OI)(CI)RX' | Out-Null
  New-Item -Path ($key + '\InprocServer32') -Force | Out-Null
  Set-Item -Path $key -Value 'FAI DeskLink Camera'
  Set-Item -Path ($key + '\InprocServer32') -Value $dst
  New-ItemProperty -Path ($key + '\InprocServer32') -Name ThreadingModel -Value 'Both' -PropertyType String -Force | Out-Null
  Get-ChildItem -LiteralPath $dir -Filter 'FAI-DeskLink-Camera.old-*.dll' | Remove-Item -Force -ErrorAction SilentlyContinue
  exit 0
} catch { exit 2 }`
	code, err := runElevatedPS(script)
	switch {
	case err != nil:
		return errors.New("cannot start PowerShell to install the camera")
	case code == 1223:
		return errors.New("administrator approval was cancelled, so the camera was not installed")
	case code == 3:
		return errors.New("the copied camera file did not match, so it was not installed. Try again")
	case code != 0:
		return fmt.Errorf("the camera install failed (code %d)", code)
	}
	if p := vcamInstalled(); p == "" || !vcamCurrent(p) {
		return errors.New("the camera install finished but Windows does not list it. Try again")
	}
	return nil
}

// uninstallVcam removes the camera for every user (administrator).
func uninstallVcam() error {
	if vcamInstalled() == "" {
		return nil
	}
	dir := vcamDir()
	script := `try {
  Remove-Item -Path ` + psLit(`HKLM:\SOFTWARE\Classes\CLSID\`+vcamCLSID) + ` -Recurse -Force -ErrorAction SilentlyContinue
  $dir = ` + psLit(dir) + `
  Get-ChildItem -LiteralPath $dir -Filter 'FAI-DeskLink-Camera*.dll' -ErrorAction SilentlyContinue | ForEach-Object {
    try { Remove-Item -LiteralPath $_.FullName -Force } catch { Rename-Item -LiteralPath $_.FullName -NewName ('FAI-DeskLink-Camera.old-' + [guid]::NewGuid().ToString('N') + '.dll') -ErrorAction SilentlyContinue }
  }
  if (-not (Get-ChildItem -LiteralPath $dir -ErrorAction SilentlyContinue)) { Remove-Item -LiteralPath $dir -Force -ErrorAction SilentlyContinue }
  exit 0
} catch { exit 2 }`
	code, err := runElevatedPS(script)
	if err != nil || code != 0 {
		return fmt.Errorf("the camera was not removed (code %d)", code)
	}
	return nil
}

// startVcamInstall runs installVcam in the background (Sound & Camera page button).
func startVcamInstall() {
	vcamInst.Lock()
	if vcamInst.stage == "install" {
		vcamInst.Unlock()
		return
	}
	vcamInst.stage, vcamInst.err = "install", ""
	vcamInst.Unlock()
	go func() {
		err := installVcam()
		vcamInst.Lock()
		if err != nil {
			vcamInst.stage, vcamInst.err = "failed", err.Error()
		} else {
			vcamInst.stage = "done"
		}
		vcamInst.Unlock()
		if err != nil {
			eng.logf("The %s was not installed: %v", vcamName, err)
			return
		}
		eng.logf("The %s is installed", vcamName)
		vcamStop() // load the new DLL
		h := &vcamDLLHandle
		h.Lock()
		if h.dll != nil {
			h.dll.Release()
		}
		h.dll, h.start, h.stop, h.path, h.tried = nil, nil, nil, "", time.Time{}
		h.Unlock()
		vcamSync(mediaCfg())
	}()
}

// ---------------------------------------------------------------- add the camera while the app runs

var vcamDLLHandle struct {
	sync.Mutex
	dll         *syscall.DLL
	start, stop *syscall.Proc
	path        string
	tried       time.Time
}

// vcamSync adds or removes the camera to match the setting. Called every second (mediaTick).
func vcamSync(cfg MediaCfg) {
	want := !cfg.NoVcam && vcamSupported() == ""
	vc.Lock()
	on := vc.on
	vc.Unlock()
	if want == on {
		return
	}
	if !want {
		vcamStop()
		return
	}
	vcamDLLHandle.Lock()
	recent := time.Since(vcamDLLHandle.tried) < 30*time.Second
	if !recent {
		vcamDLLHandle.tried = time.Now()
	}
	vcamDLLHandle.Unlock()
	if !recent {
		vcamStartNow()
	}
}

func vcamSetErr(s string) {
	vc.Lock()
	changed := vc.err != s
	vc.err = s
	vc.Unlock()
	if changed && s != "" {
		eng.logf("%s: %s", vcamName, s)
	}
}

func vcamStartNow() {
	path := vcamInstalled()
	if path == "" {
		vcamSetErr("") // not installed: the page offers the install button
		return
	}
	// the pictures' address first, so the camera finds it as soon as an app opens it
	vc.Lock()
	if vc.ln == nil {
		ln, err := net.Listen("tcp", vcamAddr)
		if err != nil {
			vc.Unlock()
			vcamSetErr("port 24803 is in use (is FAI DeskLink running for another Windows user?)")
			return
		}
		vc.ln = ln
		go vcamServe(ln)
	}
	vc.Unlock()
	h := &vcamDLLHandle
	h.Lock()
	if h.dll == nil || h.path != path {
		dll, err := syscall.LoadDLL(path)
		if err != nil {
			h.Unlock()
			vcamSetErr("cannot load the camera: " + err.Error())
			return
		}
		start, err1 := dll.FindProc("FaiVcamStart")
		stop, err2 := dll.FindProc("FaiVcamStop")
		if err1 != nil || err2 != nil {
			h.Unlock()
			vcamSetErr("the installed camera is too old: install it again")
			return
		}
		h.dll, h.start, h.stop, h.path = dll, start, stop, path
	}
	start := h.start
	h.Unlock()
	name, _ := syscall.UTF16PtrFromString(vcamName)
	r, _, _ := start.Call(uintptr(unsafe.Pointer(name)))
	if hr := int32(r); hr < 0 {
		msg := fmt.Sprintf("Windows did not add the camera (error 0x%08X)", uint32(hr))
		if uint32(hr) == 0x80070005 {
			msg += ": access denied. Install the camera again from this page"
		}
		vcamSetErr(msg)
		return
	}
	vc.Lock()
	vc.on, vc.err = true, ""
	vc.Unlock()
	eng.logf("Added the %s: apps on this PC can now choose it", vcamName)
}

func vcamStop() {
	h := &vcamDLLHandle
	h.Lock()
	stop := h.stop
	h.Unlock()
	vc.Lock()
	on := vc.on
	vc.on = false
	vc.Unlock()
	if on && stop != nil {
		stop.Call()
		eng.logf("Removed the %s", vcamName)
	}
}
