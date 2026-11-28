package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const vbCableSupported = true

var vbClient = &http.Client{Timeout: 3 * time.Minute}

// installVBCable downloads VB-CABLE from vb-audio.com, checks that its setup is signed by
// VB-Audio, and runs it with administrator approval (Windows shows its prompt). If the quiet
// install does not work, VB-Audio's own setup window opens instead.
func installVBCable() error {
	if vbCablePresent() {
		return nil
	}
	dir := filepath.Join(os.TempDir(), "fai-desklink-vbcable")
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	zipPath := filepath.Join(dir, "vbcable.zip")
	var err error
	for _, u := range vbCablePacks {
		if err = vbDownload(u, zipPath); err == nil {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("cannot download VB-CABLE from vb-audio.com (%v). Use \"Open vb-audio.com\" to get it there", err)
	}
	setup, err := vbUnzip(zipPath, dir)
	if err != nil {
		return err
	}
	if err := vbSignedByVBAudio(setup); err != nil {
		return err
	}
	vbCableSet("install", "")
	if err := vbRunElevated(setup, "-i -h"); err != nil {
		return err
	}
	if vbWaitPresent(20 * time.Second) {
		return nil
	}
	// quiet install did not take: open VB-Audio's own window (the user presses Install Driver)
	if err := vbRunElevated(setup, ""); err != nil {
		return err
	}
	if vbWaitPresent(20 * time.Second) {
		return nil
	}
	return errors.New("VB-CABLE setup finished but the CABLE devices are not there yet. Restart the PC, then open this page again")
}

func vbDownload(url, path string) error {
	resp, err := vbClient.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return errors.New(resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(resp.Body, 64<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// vbUnzip extracts the pack (flat names only, never outside dir) and returns this PC's setup.
func vbUnzip(zipPath, dir string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", errors.New("the VB-CABLE download is not a valid zip file")
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := filepath.Base(strings.ReplaceAll(f.Name, "\\", "/"))
		if name == "." || name == ".." || name == "" {
			continue
		}
		dst := filepath.Join(dir, filepath.Dir(filepath.FromSlash(cleanRel(f.Name))), name)
		if !strings.HasPrefix(dst, dir+string(filepath.Separator)) {
			continue
		}
		os.MkdirAll(filepath.Dir(dst), 0o700)
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		out, err := os.Create(dst)
		if err == nil {
			_, err = io.Copy(out, io.LimitReader(rc, 64<<20))
			out.Close()
		}
		rc.Close()
		if err != nil {
			return "", err
		}
	}
	want := "VBCABLE_Setup_x64.exe"
	switch runtime.GOARCH {
	case "386":
		want = "VBCABLE_Setup.exe"
	case "arm64":
		want = "arm64"
	}
	var found string
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || found != "" || !strings.HasSuffix(strings.ToLower(p), ".exe") {
			return nil
		}
		b := strings.ToLower(filepath.Base(p))
		if b == strings.ToLower(want) || (want == "arm64" && strings.Contains(b, "arm64") && strings.Contains(b, "setup")) {
			found = p
		}
		return nil
	})
	if found == "" {
		return "", fmt.Errorf("the VB-CABLE pack has no setup for this PC (%s). Use \"Open vb-audio.com\"", runtime.GOARCH)
	}
	return found, nil
}

// psQuote makes s a single-quoted PowerShell string.
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// vbSignedByVBAudio refuses a setup without a valid Authenticode signature from VB-Audio.
func vbSignedByVBAudio(path string) error {
	out, err := hidden("powershell", "-NoProfile", "-NonInteractive", "-Command",
		"$s=Get-AuthenticodeSignature -LiteralPath "+psQuote(path)+"; \"$($s.Status)|$($s.SignerCertificate.Subject)\"").Output()
	if err != nil {
		return errors.New("cannot check the VB-CABLE setup's signature")
	}
	r := strings.TrimSpace(string(out))
	status, subject, _ := strings.Cut(r, "|")
	if status != "Valid" || !(containsFold(subject, "Burel") || containsFold(subject, "VB-Audio")) {
		return fmt.Errorf("the VB-CABLE setup is not signed by VB-Audio (%s), so it was not run", r)
	}
	return nil
}

// vbRunElevated runs the setup with administrator rights (Windows asks) and waits for it.
func vbRunElevated(path, args string) error {
	cmd := "try { Start-Process -FilePath " + psQuote(path) + " -Verb RunAs -Wait -ErrorAction Stop"
	if args != "" {
		cmd += " -ArgumentList " + psQuote(args)
	}
	cmd += " } catch { exit 1223 }; exit 0" // 1223 = the administrator prompt was answered No
	err := hidden("powershell", "-NoProfile", "-NonInteractive", "-Command", cmd).Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1223 {
		return errors.New("administrator approval was cancelled, so VB-CABLE was not installed")
	}
	if err != nil {
		return errors.New("cannot start the VB-CABLE setup")
	}
	return nil
}

func vbWaitPresent(d time.Duration) bool {
	for end := time.Now().Add(d); ; {
		devCache.Lock()
		devCache.at = time.Time{}
		devCache.Unlock()
		if vbCablePresent() {
			return true
		}
		if time.Now().After(end) {
			return false
		}
		time.Sleep(time.Second)
	}
}
