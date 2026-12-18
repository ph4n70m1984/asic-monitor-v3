package vpn

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

type VPNProfile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	WgConfigRaw string `json:"wg_config_raw"`
}

type SiteRoute struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	CIDR         string `json:"cidr"`
	Enabled      bool   `json:"enabled"`
	VPNMode      string `json:"vpn_mode"`       // "direct" | "auto" | "profile"
	VPNProfileID string `json:"vpn_profile_id"` // ID профиля при vpn_mode == "profile"
}

type tunnelEntry struct {
	profile       VPNProfile
	mgr           *Manager
	prefixes      []netip.Prefix
	lastReconnect time.Time
}

type NetRouter struct {
	mu      sync.RWMutex
	tunnels map[string]*tunnelEntry
	routes  []SiteRoute
}

func NewNetRouter() *NetRouter {
	return &NetRouter{
		tunnels: make(map[string]*tunnelEntry),
	}
}

func (r *NetRouter) Sync(profiles []VPNProfile, routes []SiteRoute) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.routes = routes
	activeIDs := make(map[string]bool)
	var firstErr error

	for _, p := range profiles {
		if !p.Enabled || strings.TrimSpace(p.WgConfigRaw) == "" {
			continue
		}
		activeIDs[p.ID] = true

		parsed, err := ParseWgConfig(p.WgConfigRaw)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("VPN %s: %w", p.Name, err)
			}
			continue
		}

		var prefixes []netip.Prefix
		for _, cidr := range parsed.AllowedIPs {
			if pfx, err := netip.ParsePrefix(strings.TrimSpace(cidr)); err == nil {
				prefixes = append(prefixes, pfx)
			}
		}

		entry, exists := r.tunnels[p.ID]
		if !exists {
			entry = &tunnelEntry{mgr: NewManager()}
			r.tunnels[p.ID] = entry
		}
		entry.profile = p
		entry.prefixes = prefixes

		if err := entry.mgr.Connect(p.WgConfigRaw); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("VPN %s: %w", p.Name, err)
		}
	}

	for id, entry := range r.tunnels {
		if !activeIDs[id] {
			entry.mgr.Disconnect()
			delete(r.tunnels, id)
		}
	}
	return firstErr
}

// ReconnectAll принудительно перепривязывает UDP-сокеты всех активных VPN-профилей к текущей сети
func (r *NetRouter) ReconnectAll() (int, error) {
	r.mu.Lock()
	entries := make([]*tunnelEntry, 0, len(r.tunnels))
	for _, e := range r.tunnels {
		if e.profile.Enabled {
			entries = append(entries, e)
		}
	}
	r.mu.Unlock()

	reconnected := 0
	var firstErr error
	for _, e := range entries {
		if err := e.mgr.Reconnect(); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", e.profile.Name, err)
			}
		} else {
			reconnected++
			r.mu.Lock()
			e.lastReconnect = time.Now()
			r.mu.Unlock()
		}
	}
	return reconnected, firstErr
}

// CheckAndHeal проверяет LastHandshake активных туннелей; если он старше maxAge (например, 180с),
// перепривязывает UDP-сокет к текущему маршруту (актуально при включении Xray или смене Wi-Fi/LTE)
func (r *NetRouter) CheckAndHeal(maxAge time.Duration) []string {
	r.mu.RLock()
	entries := make([]*tunnelEntry, 0, len(r.tunnels))
	for _, e := range r.tunnels {
		if e.profile.Enabled {
			entries = append(entries, e)
		}
	}
	r.mu.RUnlock()

	var healed []string
	for _, e := range entries {
		r.mu.RLock()
		sinceLast := time.Since(e.lastReconnect)
		r.mu.RUnlock()

		// Защита от слишком частых переподключений (не чаще раза в 60 секунд на профиль)
		if sinceLast < 60*time.Second {
			continue
		}

		if e.mgr.IsStale(maxAge) {
			if err := e.mgr.Reconnect(); err == nil {
				r.mu.Lock()
				e.lastReconnect = time.Now()
				r.mu.Unlock()
				healed = append(healed, e.profile.Name)
			}
		}
	}
	return healed
}

func (r *NetRouter) GetProfileStatus(profileID string) Status {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if entry, ok := r.tunnels[profileID]; ok {
		return entry.mgr.GetStatus()
	}
	return Status{Connected: false}
}

// ResolveSiteVPN возвращает статус и имя VPN-туннеля, обслуживающего данную площадку
func (r *NetRouter) ResolveSiteVPN(site SiteRoute) (connected bool, label string, vpnIP string) {
	if site.VPNMode == "direct" || site.VPNMode == "" {
		return false, "", ""
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	if site.VPNMode == "profile" && site.VPNProfileID != "" {
		if entry, ok := r.tunnels[site.VPNProfileID]; ok {
			st := entry.mgr.GetStatus()
			return st.Connected, entry.profile.Name, st.Address
		}
		return false, "VPN не найден", ""
	}

	sitePfx, err := netip.ParsePrefix(strings.TrimSpace(site.CIDR))
	if err != nil {
		return false, "", ""
	}
	siteAddr := sitePfx.Addr()

	var best *tunnelEntry
	bestBits := -1
	for _, entry := range r.tunnels {
		for _, pfx := range entry.prefixes {
			if pfx.Contains(siteAddr) && pfx.Bits() > bestBits {
				best = entry
				bestBits = pfx.Bits()
			}
		}
	}

	if best != nil {
		st := best.mgr.GetStatus()
		return st.Connected, best.profile.Name, st.Address
	}
	return false, "", ""
}

func (r *NetRouter) findManagerForIP(targetIP netip.Addr) *Manager {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, rt := range r.routes {
		if !rt.Enabled {
			continue
		}
		pfx, err := netip.ParsePrefix(strings.TrimSpace(rt.CIDR))
		if err != nil || !pfx.Contains(targetIP) {
			continue
		}
		if rt.VPNMode == "direct" {
			return nil
		}
		if rt.VPNMode == "profile" && rt.VPNProfileID != "" {
			if entry, ok := r.tunnels[rt.VPNProfileID]; ok {
				return entry.mgr
			}
		}
	}

	var best *tunnelEntry
	bestBits := -1
	for _, entry := range r.tunnels {
		for _, pfx := range entry.prefixes {
			if pfx.Contains(targetIP) && pfx.Bits() > bestBits {
				best = entry
				bestBits = pfx.Bits()
			}
		}
	}
	if best != nil {
		return best.mgr
	}
	return nil
}

func (r *NetRouter) DialForIP(ctx context.Context, network, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if targetIP, err := netip.ParseAddr(host); err == nil {
		if mgr := r.findManagerForIP(targetIP); mgr != nil {
			return mgr.DialContext(ctx, network, addr)
		}
	}

	var d net.Dialer
	return d.DialContext(ctx, network, addr)
}

func (r *NetRouter) HTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:         r.DialForIP,
			MaxIdleConns:        200,
			IdleConnTimeout:     30 * time.Second,
			TLSHandshakeTimeout: 5 * time.Second,
		},
	}
}
