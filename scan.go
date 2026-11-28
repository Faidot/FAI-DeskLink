package main

import (
	"io"
	"net"
	"sort"
	"sync"
	"time"
)

// scanNetwork probes every address of each local IPv4 /24 for a KMShare host.
// A host announces itself by sending a 16-byte salt right after connect.
func scanNetwork(port int) []string {
	own := map[string]bool{}
	for _, ip := range localIPs() {
		own[ip] = true
	}
	targets := scanTargets()
	var mu sync.Mutex
	var found []string
	var wg sync.WaitGroup
	sem := make(chan struct{}, 256)
	for _, t := range targets {
		if own[t] {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(ip string) {
			defer wg.Done()
			defer func() { <-sem }()
			c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, itoa(port)), 600*time.Millisecond)
			if err != nil {
				return
			}
			defer c.Close()
			c.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
			buf := make([]byte, 16)
			if _, err := io.ReadFull(c, buf); err == nil {
				mu.Lock()
				found = append(found, ip)
				mu.Unlock()
			}
		}(t)
	}
	wg.Wait()
	sort.Strings(found)
	return found
}

// scanTargets lists the addresses of each local IPv4 network (at most 1,024 around each address).
func scanTargets() []string {
	var targets []string
	seen := map[string]bool{}
	ifs, _ := net.InterfaceAddrs()
	for _, a := range ifs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := n.IP.To4()
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		ones, _ := n.Mask.Size()
		if ones < 22 { // very large networks: scan the 1,024 addresses around this computer
			ones = 22
		}
		if ones > 30 {
			continue
		}
		base := uint32(ip[0])<<24 | uint32(ip[1])<<16 | uint32(ip[2])<<8 | uint32(ip[3])
		mask := ^uint32(0) << (32 - ones)
		netw, bcast := base&mask, base&mask|^mask
		for a := netw + 1; a < bcast; a++ {
			t := net.IPv4(byte(a>>24), byte(a>>16), byte(a>>8), byte(a)).String()
			if !seen[t] {
				seen[t] = true
				targets = append(targets, t)
			}
		}
	}
	return targets
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}
