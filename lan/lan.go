// Package lan: dò máy trong cùng mạng nội bộ.
package lan

import (
	"net"
	"sort"
	"sync"
	"time"
)

const (
	workers     = 64
	dialTimeout = 700 * time.Millisecond
)

// OwnIPs: các IPv4 nội bộ của máy này.
func OwnIPs() []net.IP {
	var out []net.IP
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil && n.IP.IsPrivate() {
			out = append(out, n.IP)
		}
	}
	return out
}

// Targets: thuần — các IP cùng 3 số đầu (254/mạng), gồm cả máy này.
func Targets(own []net.IP) []string {
	seen := map[string]bool{}
	var out []string
	for _, ip := range own {
		v4 := ip.To4()
		if v4 == nil || !v4.IsPrivate() {
			continue
		}
		for i := 1; i < 255; i++ {
			s := net.IPv4(v4[0], v4[1], v4[2], byte(i)).String()
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// Find: các máy mà try trả true (chạy song song, xếp thứ tự ổn định).
func Find(targets []string, try func(host string) bool) []string {
	jobs := make(chan string)
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		out []string
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for h := range jobs {
				if try(h) {
					mu.Lock()
					out = append(out, h)
					mu.Unlock()
				}
			}
		}()
	}
	for _, t := range targets {
		jobs <- t
	}
	close(jobs)
	wg.Wait()
	sort.Strings(out)
	return out
}

// Open: cổng TCP có mở không.
func Open(host, port string) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), dialTimeout)
	if err != nil {
		return false
	}
	c.Close()
	return true
}
