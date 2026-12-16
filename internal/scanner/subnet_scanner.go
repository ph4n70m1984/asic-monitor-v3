package scanner

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

func ExpandCIDR(cidr string) ([]string, error) {
	prefix, err := netip.ParsePrefix(strings.TrimSpace(cidr))
	if err != nil {
		return nil, err
	}
	prefix = prefix.Masked()
	var ips []string
	for addr := prefix.Addr(); prefix.Contains(addr); addr = addr.Next() {
		if addr.Is4() {
			b := addr.As4()
			if b[3] == 0 || b[3] == 255 {
				continue
			}
		}
		ips = append(ips, addr.String())
	}
	return ips, nil
}

func (e *Engine) probeMinerCmd(targetIP, cmdJSON string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()

	conn, err := e.dial(ctx, "tcp", net.JoinHostPort(targetIP, "4028"))
	if err != nil {
		return false
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(2500 * time.Millisecond))

	if _, err := conn.Write([]byte(cmdJSON + "\n")); err != nil {
		return false
	}

	buf := make([]byte, 2048)
	n, _ := conn.Read(buf)
	if n == 0 {
		return false
	}

	resp := string(buf[:n])
	return strings.Contains(resp, "\"STATUS\"") ||
		strings.Contains(resp, "\"SUMMARY\"") ||
		strings.Contains(resp, "\"Msg\"") ||
		strings.Contains(resp, "\"salt\"") ||
		strings.Contains(resp, "\"code\"")
}

func (e *Engine) isRealMiner(targetIP string) bool {
	if e.probeMinerCmd(targetIP, `{"command":"summary"}`) {
		return true
	}
	return e.probeMinerCmd(targetIP, `{"cmd":"get.device.info"}`)
}

func (e *Engine) ScanSubnetsWithProgress(subnets []string, onProgress func(done, total, found int)) []string {
	var allIPs []string
	for _, s := range subnets {
		if ips, err := ExpandCIDR(s); err == nil {
			allIPs = append(allIPs, ips...)
		}
	}

	total := len(allIPs)
	if total == 0 {
		if onProgress != nil {
			onProgress(0, 0, 0)
		}
		return make([]string, 0)
	}

	if onProgress != nil {
		onProgress(0, total, 0)
	}

	var discovered []string
	var mu sync.Mutex
	seen := make(map[string]bool)
	var doneCount atomic.Int32
	var foundCount atomic.Int32

	sem := make(chan struct{}, 32)
	var wg sync.WaitGroup

	for _, ip := range allIPs {
		wg.Add(1)
		go func(targetIP string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			if e.isRealMiner(targetIP) {
				mu.Lock()
				if !seen[targetIP] {
					seen[targetIP] = true
					discovered = append(discovered, targetIP)
					foundCount.Add(1)
				}
				mu.Unlock()
			}

			d := int(doneCount.Add(1))
			if onProgress != nil && (d%8 == 0 || d == total) {
				onProgress(d, total, int(foundCount.Load()))
			}
		}(ip)
	}
	wg.Wait()
	return discovered
}

func (e *Engine) ScanSubnets(subnets []string) []string {
	return e.ScanSubnetsWithProgress(subnets, nil)
}
