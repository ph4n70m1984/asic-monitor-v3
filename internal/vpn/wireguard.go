package vpn

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

type Status struct {
	Connected        bool   `json:"connected"`
	Endpoint         string `json:"endpoint"`
	Address          string `json:"address"`
	LastHandshakeSec int64  `json:"last_handshake_sec"`
	HandshakeAgeSec  int64  `json:"handshake_age_sec"`
	Error            string `json:"error,omitempty"`
}

type Manager struct {
	mu          sync.RWMutex
	dev         *device.Device
	tnet        *netstack.Net
	status      Status
	enabled     bool
	rawHash     string
	connectedAt time.Time
}

func NewManager() *Manager {
	return &Manager{}
}

func (m *Manager) Connect(rawConfig string) error {
	m.mu.RLock()
	if m.enabled && m.rawHash == rawConfig {
		m.mu.RUnlock()
		return nil
	}
	m.mu.RUnlock()

	return m.connectInternal(rawConfig)
}

// Reconnect принудительно пересоздаёт UDP-сокет и перепривязывает туннель к текущему сетевому маршруту
func (m *Manager) Reconnect() error {
	m.mu.RLock()
	raw := m.rawHash
	active := m.enabled && raw != ""
	m.mu.RUnlock()

	if !active {
		return nil
	}
	return m.connectInternal(raw)
}

func (m *Manager) connectInternal(rawConfig string) error {
	m.Disconnect()

	cfg, err := ParseWgConfig(rawConfig)
	if err != nil {
		m.setError(err.Error())
		return err
	}

	tunDev, tnet, err := netstack.CreateNetTUN(
		[]netip.Addr{cfg.LocalIP},
		cfg.DNS,
		cfg.MTU,
	)
	if err != nil {
		m.setError(fmt.Sprintf("ошибка netstack TUN: %v", err))
		return err
	}

	dev := device.NewDevice(tunDev, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	if err := dev.IpcSet(cfg.UAPI()); err != nil {
		dev.Close()
		m.setError(fmt.Sprintf("ошибка конфигурации WG: %v", err))
		return err
	}

	if err := dev.Up(); err != nil {
		dev.Close()
		m.setError(fmt.Sprintf("ошибка запуска WG: %v", err))
		return err
	}

	m.mu.Lock()
	m.dev = dev
	m.tnet = tnet
	m.enabled = true
	m.rawHash = rawConfig
	m.connectedAt = time.Now()
	m.status = Status{
		Connected: true,
		Endpoint:  cfg.Endpoint,
		Address:   cfg.LocalIP.String(),
	}
	m.mu.Unlock()

	return nil
}

func (m *Manager) Disconnect() {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.dev != nil {
		m.dev.Close()
		m.dev = nil
	}
	m.tnet = nil
	m.enabled = false
	m.rawHash = ""
	m.connectedAt = time.Time{}
	m.status = Status{Connected: false}
}

// GetLastHandshake возвращает время последнего успешного рукопожатия WireGuard через UAPI
func (m *Manager) GetLastHandshake() time.Time {
	m.mu.RLock()
	dev := m.dev
	active := m.enabled && dev != nil
	m.mu.RUnlock()

	if !active {
		return time.Time{}
	}

	ipcOut, err := dev.IpcGet()
	if err != nil {
		return time.Time{}
	}

	var latestSec int64
	scanner := bufio.NewScanner(strings.NewReader(ipcOut))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "last_handshake_time_sec=") {
			valStr := strings.TrimPrefix(line, "last_handshake_time_sec=")
			if sec, err := strconv.ParseInt(valStr, 10, 64); err == nil && sec > latestSec {
				latestSec = sec
			}
		}
	}

	if latestSec <= 0 {
		return time.Time{}
	}
	return time.Unix(latestSec, 0)
}

// IsStale проверяет, не устарело ли рукопожатие (старше maxAge при активном профиле)
func (m *Manager) IsStale(maxAge time.Duration) bool {
	m.mu.RLock()
	active := m.enabled && m.dev != nil
	connAt := m.connectedAt
	m.mu.RUnlock()

	if !active {
		return false
	}

	hs := m.GetLastHandshake()
	if hs.IsZero() {
		// Рукопожатия ещё не было — считаем зависшим, если прошло больше maxAge с момента старта сокета
		return !connAt.IsZero() && time.Since(connAt) > maxAge
	}
	return time.Since(hs) > maxAge
}

func (m *Manager) GetStatus() Status {
	m.mu.RLock()
	st := m.status
	active := m.enabled && m.dev != nil
	m.mu.RUnlock()

	if active {
		if hs := m.GetLastHandshake(); !hs.IsZero() {
			st.LastHandshakeSec = hs.Unix()
			st.HandshakeAgeSec = int64(time.Since(hs).Seconds())
		}
	}
	return st
}

func (m *Manager) setError(msg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.status = Status{Connected: false, Error: msg}
}

func (m *Manager) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	m.mu.RLock()
	tnet := m.tnet
	active := m.enabled && tnet != nil
	m.mu.RUnlock()

	if active {
		return tnet.DialContext(ctx, network, addr)
	}
	var d net.Dialer
	return d.DialContext(ctx, network, addr)
}

func (m *Manager) HTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:         m.DialContext,
			MaxIdleConns:        100,
			IdleConnTimeout:     30 * time.Second,
			TLSHandshakeTimeout: 5 * time.Second,
		},
	}
}

type ParsedConfig struct {
	PrivateKeyHex string
	LocalIP       netip.Addr
	DNS           []netip.Addr
	MTU           int
	PublicKeyHex  string
	PublicKeyB64  string
	PresharedHex  string
	Endpoint      string
	EndpointRaw   string
	AllowedIPs    []string
	Keepalive     int
}

func (c *ParsedConfig) UAPI() string {
	var b strings.Builder
	fmt.Fprintf(&b, "private_key=%s\n", c.PrivateKeyHex)
	fmt.Fprintf(&b, "public_key=%s\n", c.PublicKeyHex)
	if c.PresharedHex != "" {
		fmt.Fprintf(&b, "preshared_key=%s\n", c.PresharedHex)
	}
	if c.Endpoint != "" {
		fmt.Fprintf(&b, "endpoint=%s\n", c.Endpoint)
	}
	for _, cidr := range c.AllowedIPs {
		fmt.Fprintf(&b, "allowed_ip=%s\n", strings.TrimSpace(cidr))
	}
	if c.Keepalive > 0 {
		fmt.Fprintf(&b, "persistent_keepalive_interval=%d\n", c.Keepalive)
	}
	return b.String()
}

func keyToHex(b64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(raw) != 32 {
		return "", fmt.Errorf("некорректный ключ WireGuard (ожидается 32 байта Base64)")
	}
	return hex.EncodeToString(raw), nil
}

func ParseWgConfig(raw string) (*ParsedConfig, error) {
	// MTU 1280 исключает фрагментацию UDP-пакетов при работе поверх Xray / мобильного интернета
	cfg := &ParsedConfig{
		MTU:       1280,
		Keepalive: 15,
	}

	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(parts[0]))
		v := strings.TrimSpace(parts[1])

		switch k {
		case "privatekey":
			hx, err := keyToHex(v)
			if err != nil {
				return nil, err
			}
			cfg.PrivateKeyHex = hx
		case "address":
			first := strings.Split(v, ",")[0]
			prefix, err := netip.ParsePrefix(strings.TrimSpace(first))
			if err != nil {
				addr, err2 := netip.ParseAddr(strings.TrimSpace(first))
				if err2 != nil {
					return nil, fmt.Errorf("некорректный Address: %s", v)
				}
				cfg.LocalIP = addr
			} else {
				cfg.LocalIP = prefix.Addr()
			}
		case "dns":
			for _, d := range strings.Split(v, ",") {
				if addr, err := netip.ParseAddr(strings.TrimSpace(d)); err == nil {
					cfg.DNS = append(cfg.DNS, addr)
				}
			}
		case "mtu":
			var parsedMTU int
			if _, err := fmt.Sscanf(v, "%d", &parsedMTU); err == nil && parsedMTU > 0 {
				if parsedMTU > 1280 {
					parsedMTU = 1280
				}
				cfg.MTU = parsedMTU
			}
		case "publickey":
			hx, err := keyToHex(v)
			if err != nil {
				return nil, err
			}
			cfg.PublicKeyHex = hx
			cfg.PublicKeyB64 = v
		case "presharedkey":
			hx, err := keyToHex(v)
			if err != nil {
				return nil, err
			}
			cfg.PresharedHex = hx
		case "endpoint":
			cfg.EndpointRaw = v
			host, port, err := net.SplitHostPort(v)
			if err != nil {
				return nil, fmt.Errorf("некорректный Endpoint: %s", v)
			}
			ips, err := net.LookupIP(host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("не удалось разрешить хост %s", host)
			}
			cfg.Endpoint = net.JoinHostPort(ips[0].String(), port)
		case "allowedips":
			cfg.AllowedIPs = strings.Split(v, ",")
		case "persistentkeepalive":
			_, _ = fmt.Sscanf(v, "%d", &cfg.Keepalive)
		}
	}

	if cfg.PrivateKeyHex == "" || cfg.PublicKeyHex == "" || !cfg.LocalIP.IsValid() {
		return nil, fmt.Errorf("отсутствуют обязательные поля (PrivateKey, Address, PublicKey)")
	}
	if len(cfg.AllowedIPs) == 0 {
		cfg.AllowedIPs = []string{"0.0.0.0/0"}
	}
	return cfg, nil
}
