package plugins

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

type sitePoolRule struct {
	SiteID          string
	AllowedStratums []string
	AllowedWorker   string
}

type poolAlertState struct {
	lastAlert  time.Time
	lastReason string
}

type PoolGuardPlugin struct {
	mu     sync.Mutex
	host   HostAPI
	cfg    map[string]any
	states map[string]*poolAlertState
}

func NewPoolGuard() *PoolGuardPlugin {
	return &PoolGuardPlugin{
		cfg:    make(map[string]any),
		states: make(map[string]*poolAlertState),
	}
}

func (p *PoolGuardPlugin) Manifest() Manifest {
	return Manifest{
		ID:          "pool-guard",
		Name:        "Защита пула и воркера (анти-взлом)",
		Version:     "1.0.0",
		Description: "Моментальное уведомление при подмене Stratum URL или имени воркера с индивидуальными правилами на каждую площадку",
		Fields: []FieldSchema{
			{
				Key:         "rules",
				Label:       "Правила по площадкам (по одному на строку)",
				Type:        "textarea",
				Default:     "",
				Placeholder: "site-1 | trustpool.cc, emcd.io | Nosdrya.\nsite-2 | k8x.com | Angelina05.",
				Help:        "Формат: ID площадки | разрешённые пулы через запятую | префикс воркера. Пустое поле = не проверять.",
			},
			{
				Key:     "use_regex",
				Label:   "Режим Regex (для продвинутых)",
				Type:    "bool",
				Default: false,
				Help:    "Если включено, стратумы и воркер проверяются как регулярные выражения (regexp).",
			},
			{
				Key:     "action_on_mismatch",
				Label:   "Действие при подмене",
				Type:    "select",
				Default: "alert",
				Options: []FieldOption{
					{Label: "Только уведомление (Push + лог)", Value: "alert"},
					{Label: "Уведомление + поставить на паузу", Value: "pause"},
				},
			},
			{
				Key:     "cooldown_min",
				Label:   "Пауза между повторными алертами (мин)",
				Type:    "number",
				Default: 5,
				Help:    "Первое срабатывание всегда отправляется моментально.",
			},
		},
	}
}

func (p *PoolGuardPlugin) Start(_ context.Context, host HostAPI, cfg map[string]any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.host = host
	p.cfg = cfg
	return nil
}

func (p *PoolGuardPlugin) Stop() error {
	return nil
}

func (p *PoolGuardPlugin) UpdateConfig(cfg map[string]any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg = cfg
	return nil
}

func (p *PoolGuardPlugin) OnEvent(ctx context.Context, ev Event) error {
	if ev.Type != EventTelemetryUpdate || ev.MinerIP == "" {
		return nil
	}

	p.mu.Lock()
	host := p.host
	cfg := p.cfg
	if host == nil || cfg == nil {
		p.mu.Unlock()
		return nil
	}

	rulesRaw, _ := cfg["rules"].(string)
	useRegex := asBool(cfg["use_regex"], false)
	action := asString(cfg["action_on_mismatch"], "alert")
	cooldown := time.Duration(asFloat(cfg["cooldown_min"], 5)) * time.Minute

	rule, found := findSiteRule(rulesRaw, ev.SiteID)
	if !found {
		p.mu.Unlock()
		return nil
	}

	poolURL := strings.TrimSpace(asString(ev.Data["pool_url"], ""))
	worker := strings.TrimSpace(ev.Worker)

	var reasons []string

	// 1. Проверка Stratum URL (если правило задано и пул известен)
	if len(rule.AllowedStratums) > 0 && poolURL != "" {
		if !matchAny(poolURL, rule.AllowedStratums, useRegex) {
			reasons = append(reasons, fmt.Sprintf("чужой пул: %s", poolURL))
		}
	}

	// 2. Проверка имени воркера (если правило задано и воркер известен)
	if rule.AllowedWorker != "" && worker != "" && worker != ev.MinerIP {
		if !matchOne(worker, rule.AllowedWorker, useRegex) {
			reasons = append(reasons, fmt.Sprintf("чужой воркер: %s", worker))
		}
	}

	key := ev.SiteID + "|" + ev.MinerIP
	if len(reasons) == 0 {
		delete(p.states, key)
		p.mu.Unlock()
		return nil
	}

	reasonText := strings.Join(reasons, ", ")
	now := time.Now()
	st, ok := p.states[key]
	if ok && st.lastReason == reasonText && now.Sub(st.lastAlert) < cooldown {
		p.mu.Unlock()
		return nil
	}
	p.states[key] = &poolAlertState{
		lastAlert:  now,
		lastReason: reasonText,
	}
	p.mu.Unlock()

	siteLabel := ev.SiteName
	if siteLabel == "" {
		siteLabel = ev.SiteID
	}

	// Моментальный алерт
	msg := fmt.Sprintf("ВНИМАНИЕ! %s (%s): %s", ev.MinerIP, siteLabel, reasonText)
	host.Log("[pool-guard] " + msg)
	host.SendPush("🚨 ПОДМЕНА ПУЛА / ВОРКЕРА", msg, "error")

	// Опционально ставим на паузу, чтобы не майнить на взломщика
	if action == "pause" {
		if err := host.PauseMiner(ctx, ev.SiteID, ev.MinerIP); err != nil {
			errMsg := fmt.Sprintf("Не удалось поставить на паузу %s (%s): %v", ev.MinerIP, siteLabel, err)
			host.Log("[pool-guard] " + errMsg)
			host.SendPush("Ошибка паузы (pool-guard)", errMsg, "error")
			return err
		}
		host.Log(fmt.Sprintf("[pool-guard] Асик %s (%s) остановлен", ev.MinerIP, siteLabel))
	}

	return nil
}

func findSiteRule(raw string, siteID string) (sitePoolRule, bool) {
	target := strings.TrimSpace(siteID)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 2 {
			continue
		}
		id := strings.TrimSpace(parts[0])
		if id != target && id != "*" {
			continue
		}
		var stratums []string
		for _, s := range strings.Split(parts[1], ",") {
			s = strings.TrimSpace(s)
			if s != "" {
				stratums = append(stratums, s)
			}
		}
		var worker string
		if len(parts) >= 3 {
			worker = strings.TrimSpace(parts[2])
		}
		return sitePoolRule{
			SiteID:          id,
			AllowedStratums: stratums,
			AllowedWorker:   worker,
		}, true
	}
	return sitePoolRule{}, false
}

func matchAny(value string, patterns []string, useRegex bool) bool {
	for _, pat := range patterns {
		if matchOne(value, pat, useRegex) {
			return true
		}
	}
	return false
}

func matchOne(value, pattern string, useRegex bool) bool {
	if useRegex {
		re, err := regexp.Compile(pattern)
		if err != nil {
			return false
		}
		return re.MatchString(value)
	}
	return strings.Contains(strings.ToLower(value), strings.ToLower(pattern))
}
