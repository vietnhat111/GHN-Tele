package main

import (
	"net"
	"sort"
	"sync"
	"time"
)

const (
	smbPort     = "445"
	scanWorkers = 64
	scanTimeout = 700 * time.Millisecond
)

func ownIPs() []net.IP {
	var out []net.IP
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil && n.IP.IsPrivate() {
			out = append(out, n.IP)
		}
	}
	return out
}

// scanOpen: các máy đang mở cổng chia sẻ của Windows. dial tách ra để test.
func scanOpen(targets []string, dial func(host string) bool) []string {
	jobs := make(chan string)
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		out []string
	)
	for i := 0; i < scanWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for h := range jobs {
				if dial(h) {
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

func dialSMB(host string) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, smbPort), scanTimeout)
	if err != nil {
		return false
	}
	c.Close()
	return true
}
