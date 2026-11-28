package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Linux sound through PulseAudio / PipeWire's command-line tools (parec/pacat, or pw-record/
// pw-play, or ALSA's arecord/aplay). "This computer's sound" is the default output's monitor.
// Received microphone sound can go to a virtual microphone that other apps can pick.

const virtualMic = "fai-virtual-mic"

type linAudio struct{}

func newAudio() audioSys { return linAudio{} }

func have(n string) bool { _, err := exec.LookPath(n); return err == nil }

func (linAudio) loopbackNote() string {
	if !have("parec") && !have("pw-record") {
		return "Install PulseAudio tools (package pulseaudio-utils) to send this computer's sound."
	}
	return ""
}

func pulseList(kind string) []audioDev {
	if !have("pactl") {
		return nil
	}
	out, err := exec.Command("pactl", "list", kind).Output()
	if err != nil {
		return nil
	}
	var devs []audioDev
	var cur *audioDev
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(l, "Name: "):
			devs = append(devs, audioDev{ID: strings.TrimPrefix(l, "Name: ")})
			cur = &devs[len(devs)-1]
		case strings.HasPrefix(l, "Description: ") && cur != nil:
			cur.Name = strings.TrimPrefix(l, "Description: ")
		}
	}
	return devs
}

func (linAudio) inputs() []audioDev {
	var out []audioDev
	for _, d := range pulseList("sources") {
		if d.ID == virtualMic+"-in" {
			continue
		}
		if d.Name == "" {
			d.Name = d.ID
		}
		out = append(out, d)
	}
	return out
}

func (linAudio) outputs() []audioDev {
	var out []audioDev
	if have("pactl") {
		out = append(out, audioDev{ID: virtualMic, Name: "FAI DeskLink virtual microphone (use it as the mic in other apps)"})
	}
	for _, d := range pulseList("sinks") {
		if d.ID == virtualMic {
			continue
		}
		if d.Name == "" {
			d.Name = d.ID
		}
		out = append(out, d)
	}
	return out
}

var vmicOnce sync.Mutex

// ensureVirtualMic creates a null sink plus a microphone that records it.
func ensureVirtualMic() error {
	vmicOnce.Lock()
	defer vmicOnce.Unlock()
	out, _ := exec.Command("pactl", "list", "short", "sinks").Output()
	if bytes.Contains(out, []byte(virtualMic)) {
		return nil
	}
	if err := exec.Command("pactl", "load-module", "module-null-sink", "sink_name="+virtualMic,
		"sink_properties=device.description=FAI-DeskLink-Remote-Sound").Run(); err != nil {
		return errors.New("cannot create the virtual microphone (pactl load-module failed)")
	}
	exec.Command("pactl", "load-module", "module-remap-source", "master="+virtualMic+".monitor",
		"source_name="+virtualMic+"-in", "source_properties=device.description=FAI-DeskLink-Remote-Microphone").Run()
	return nil
}

func (linAudio) capture(id string, loop bool, fn func([]byte)) (func(), error) {
	var c *exec.Cmd
	src := id
	if loop && src == "" {
		src = "@DEFAULT_MONITOR@"
	}
	switch {
	case have("parec"):
		args := []string{"--raw", "--format=s16le", "--rate=48000", "--channels=2", "--latency-msec=20"}
		if src != "" {
			args = append(args, "-d", src)
		}
		c = exec.Command("parec", args...)
	case have("pw-record") && !loop:
		args := []string{"--format", "s16", "--rate", "48000", "--channels", "2"}
		if src != "" {
			args = append(args, "--target", src)
		}
		c = exec.Command("pw-record", append(args, "-")...)
	case have("arecord") && !loop:
		c = exec.Command("arecord", "-q", "-f", "S16_LE", "-r", "48000", "-c", "2", "-t", "raw")
	default:
		return nil, errors.New("no recording tool found: install pulseaudio-utils (parec) or pipewire")
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, err
	}
	fr := &framer{fn: fn}
	go func() {
		buf := make([]byte, aBytes)
		for {
			n, err := out.Read(buf)
			if n > 0 {
				fr.add(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	return func() { c.Process.Kill(); c.Wait() }, nil
}

type linOut struct {
	c  *exec.Cmd
	in io.WriteCloser
	q  *pcmQueue
	mu sync.Mutex
	on bool
}

func (o *linOut) Write(b []byte) { o.q.push(b) }
func (o *linOut) Close() {
	o.mu.Lock()
	o.on = false
	o.mu.Unlock()
	o.in.Close()
	o.c.Process.Kill()
	go o.c.Wait()
}

func (linAudio) play(id string) (audioOut, error) {
	if id == virtualMic {
		if err := ensureVirtualMic(); err != nil {
			return nil, err
		}
	}
	var c *exec.Cmd
	switch {
	case have("pacat"):
		args := []string{"--playback", "--raw", "--format=s16le", "--rate=48000", "--channels=2", "--latency-msec=60"}
		if id != "" {
			args = append(args, "-d", id)
		}
		c = exec.Command("pacat", args...)
	case have("pw-play"):
		args := []string{"--format", "s16", "--rate", "48000", "--channels", "2"}
		if id != "" {
			args = append(args, "--target", id)
		}
		c = exec.Command("pw-play", append(args, "-")...)
	case have("aplay"):
		c = exec.Command("aplay", "-q", "-f", "S16_LE", "-r", "48000", "-c", "2", "-t", "raw")
	default:
		return nil, errors.New("no playback tool found: install pulseaudio-utils (pacat) or pipewire")
	}
	in, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, err
	}
	o := &linOut{c: c, in: in, q: newPCMQueue(6), on: true}
	go func() { // feed the player at real-time pace, with silence when nothing arrived
		buf := make([]byte, aBytes)
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for range tick.C {
			o.mu.Lock()
			on := o.on
			o.mu.Unlock()
			if !on {
				return
			}
			o.q.fill(buf)
			if _, err := in.Write(buf); err != nil {
				return
			}
		}
	}()
	return o, nil
}
