package scanner

import (
	"net"
	"strings"
	"sync"
)

type Engine struct {
	dial    DialFunc
	ffiMu   sync.Mutex
	credsMu sync.RWMutex
	creds   VendorCredentials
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
	}
}

func (e *Engine) SetVendorCredentials(vc VendorCredentials) {
	e.credsMu.Lock()
	e.creds = vc
	e.credsMu.Unlock()
}

func (e *Engine) GetVendorCredentials() VendorCredentials {
	e.credsMu.RLock()
	defer e.credsMu.RUnlock()
	return e.creds
}

func (e *Engine) buildAuthCandidates(user, pass, makeName, firmware string) []CredPair {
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

	fwLow := strings.ToLower(firmware)
	makeLow := strings.ToLower(makeName)

	// 1. Явно заданные креды площадки имеют высший приоритет
	if user != "" || pass != "" {
		add(user, pass)
	}

	// 2. Креды определённого вендора/прошивки из глобальных настроек
	if strings.Contains(fwLow, "vnish") {
		add(vc.Vnish.User, vc.Vnish.Pass)
	}
	if strings.Contains(makeLow, "bitmain") || strings.Contains(makeLow, "antminer") {
		add(vc.Bitmain.User, vc.Bitmain.Pass)
	}
	if strings.Contains(makeLow, "whatsminer") || strings.Contains(makeLow, "microbt") {
		add(vc.Whatsminer.User, vc.Whatsminer.Pass)
	}

	// 3. Все сохранённые пользовательские пары по вендорам
	add(vc.Bitmain.User, vc.Bitmain.Pass)
	add(vc.Vnish.User, vc.Vnish.Pass)
	add(vc.Whatsminer.User, vc.Whatsminer.Pass)

	// 4. Заводские значения по умолчанию как резерв
	add("root", "root")
	add("admin", "admin")
	if pass != "" {
		add("super", pass)
	}
	add("super", "super")

	return list
}
