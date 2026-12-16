package scanner

import (
	"net"
	"strings"
	"sync"
)

type Engine struct {
	dial        DialFunc
	ffiMu       sync.Mutex
	credsMu     sync.RWMutex
	creds       VendorCredentials
	authCacheMu sync.RWMutex
	authCache   map[string]CredPair
}

func NewEngine(dial DialFunc) *Engine {
	if dial == nil {
		var d net.Dialer
		dial = d.DialContext
	}
	return &Engine{
		dial: dial,
		creds: VendorCredentials{
			Bitmain:    CredPair{User: "root", Pass: "root"},
			Whatsminer: CredPair{User: "super", Pass: "super"},
			Vnish:      CredPair{User: "admin", Pass: "admin"},
		},
		authCache: make(map[string]CredPair),
	}
}

func (e *Engine) SetVendorCredentials(vc VendorCredentials) {
	e.credsMu.Lock()
	e.creds = vc
	e.credsMu.Unlock()

	// Сбрасываем кэш при смене глобальных паролей
	e.authCacheMu.Lock()
	e.authCache = make(map[string]CredPair)
	e.authCacheMu.Unlock()
}

func (e *Engine) GetVendorCredentials() VendorCredentials {
	e.credsMu.RLock()
	defer e.credsMu.RUnlock()
	return e.creds
}

func (e *Engine) getCachedAuth(ip string) (CredPair, bool) {
	e.authCacheMu.RLock()
	defer e.authCacheMu.RUnlock()
	cp, ok := e.authCache[ip]
	return cp, ok
}

func (e *Engine) setCachedAuth(ip string, cp CredPair) {
	if ip == "" || cp.User == "" {
		return
	}
	e.authCacheMu.Lock()
	e.authCache[ip] = cp
	e.authCacheMu.Unlock()
}

func (e *Engine) clearCachedAuth(ip string) {
	e.authCacheMu.Lock()
	delete(e.authCache, ip)
	e.authCacheMu.Unlock()
}

func (e *Engine) buildAuthCandidates(ip, user, pass, makeName, firmware string) []CredPair {
	vc := e.GetVendorCredentials()

	var list []CredPair
	seen := make(map[string]bool)
	add := func(u, p string) {
		if u == "" {
			return
		}
		key := u + "\x00" + p
		if !seen[key] {
			seen[key] = true
			list = append(list, CredPair{User: u, Pass: p})
		}
	}

	// 1. Кэшированная успешная пара для данного IP
	if cached, ok := e.getCachedAuth(ip); ok {
		add(cached.User, cached.Pass)
	}

	// 2. Явно заданные креды площадки
	if user != "" || pass != "" {
		add(user, pass)
	}

	// 3. Креды определённого вендора/прошивки из глобальных настроек
	fwLow := strings.ToLower(firmware)
	makeLow := strings.ToLower(makeName)

	if strings.Contains(fwLow, "vnish") {
		add(vc.Vnish.User, vc.Vnish.Pass)
	}
	if strings.Contains(makeLow, "bitmain") || strings.Contains(makeLow, "antminer") {
		add(vc.Bitmain.User, vc.Bitmain.Pass)
	}
	if strings.Contains(makeLow, "whatsminer") || strings.Contains(makeLow, "microbt") {
		add(vc.Whatsminer.User, vc.Whatsminer.Pass)
	}

	// 4. Все сохранённые пользовательские пары по вендорам
	add(vc.Bitmain.User, vc.Bitmain.Pass)
	add(vc.Vnish.User, vc.Vnish.Pass)
	add(vc.Whatsminer.User, vc.Whatsminer.Pass)

	// 5. Заводские значения по умолчанию как резерв
	add("root", "root")
	add("admin", "admin")
	if pass != "" {
		add("super", pass)
	}
	add("super", "super")

	return list
}
