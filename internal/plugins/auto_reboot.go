package plugins

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

type autoRebootState struct {
	attempts   int
	lastAction time.Time
	locked     bool
	notified   bool
}

type AutoRebootPlugin struct {
	mu     sync.Mutex
	host   HostAPI
	cfg    map[string]any
	states map[string]*autoRebootState
}

func NewAutoReboot() *AutoRebootPlugin {
	return &AutoRebootPlugin{
		cfg:    make(map[string]any),
		states: make(map[string]*autoRebootState),
	}
}

func (p *AutoRebootPlugin) Manifest() Manifest {
	return Manifest{
		ID:          "auto-reboot",
		Name:        "Авто-перезапуск и защита от перегрева",
		Version:     "1.0.0",
		Description: "Перезапуск или пауза асиков по просадке хешрейта, платам и температуре с лимитом попыток",
		Fields: []FieldSchema{
			{
				Key:         "site_ids",
				Label:       "ID площадок (через запятую)",
				Type:        "string",
				Default:     "",
				Placeholder: "site-1, site-2 (пусто = все)",
			},
			{
				Key:     "ignore_missing_board",
				Label:   "Не перезагружать, если не активна хотя бы одна плата",
				Type:    "bool",
				Default: true,
			},
			{
				Key:     "min_hashrate_pct",
				Label:   "Мин. хешрейт (% от номинала)",
				Type:    "number",
				Default: 80,
				Help:    "0 — отключить контроль по хешрейту",
			},
			{
				Key:     "min_board_ratio_pct",
				Label:   "Мин. доля активных плат (%)",
				Type:    "number",
				Default: 66.7,
				Help:    "66.7% = 2 из 3 плат. 0 — отключить",
			},
			{
				Key:     "low_hash_action",
				Label:   "Действие при просадке хешрейта / плат",
				Type:    "select",
				Default: "restart",
				Options: []FieldOption{
					{Label: "Перезагрузить", Value: "restart"},
					{Label: "Поставить на паузу", Value: "pause"},
				},
			},
			{
				Key:     "overheat_temp_c",
				Label:   "Уставка перегрева (°C)",
				Type:    "number",
				Default: 85,
				Help:    "0 — контроль перегрева выключен",
			},
			{
				Key:     "overheat_action",
				Label:   "Действие при перегреве",
				Type:    "select",
				Default: "pause",
				Options: []FieldOption{
					{Label: "Поставить на паузу", Value: "pause"},
					{Label: "Перезагрузить", Value: "restart"},
				},
			},
			{
				Key:     "max_attempts",
				Label:   "Макс. попыток подряд",
				Type:    "number",
				Default: 3,
				Help:    "После лимита — уведомление и остановка авто-управления",
			},
			{
				Key:     "cooldown_min",
				Label:   "Пауза между попытками (мин)",
				Type:    "number",
				Default: 10,
			},
			{
				Key:     "reset_after_min",
				Label:   "Сброс счётчика при стабильной работе (мин)",
				Type:    "number",
				Default: 30,
			},
			{
				Key:     "notify_push",
				Label:   "Отправлять Push при срабатывании",
				Type:    "bool",
				Default: true,
			},
		},
	}
}

func (p *AutoRebootPlugin) Start(_ context.Context, host HostAPI, cfg map[string]any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.host = host
	p.cfg = cfg
	return nil
}

func (p *AutoRebootPlugin) Stop() error {
	return nil
}

func (p *AutoRebootPlugin) UpdateConfig(cfg map[string]any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg = cfg
	return nil
}

// ResetDevice сбрасывает блокировку конкретного асика (можно привязать к кнопке в UI).
func (p *AutoRebootPlugin) ResetDevice(siteID, ip string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.states, siteID+"|"+ip)
}

func (p *AutoRebootPlugin) OnEvent(ctx context.Context, ev Event) error {
	if ev.Type != EventTelemetryUpdate && ev.Type != EventMinerOffline {
		return nil
	}
	if ev.MinerIP == "" {
		return nil
	}

	p.mu.Lock()
	host := p.host
	cfg := p.cfg
	if host == nil || cfg == nil {
		p.mu.Unlock()
		return nil
	}

	// 1. Проверка площадки
	siteIDsRaw, _ := cfg["site_ids"].(string)
	if allowed := parseCSV(siteIDsRaw); len(allowed) > 0 && !containsString(allowed, ev.SiteID) {
		p.mu.Unlock()
		return nil
	}

	ignoreMissing := asBool(cfg["ignore_missing_board"], true)
	minHashPct := asFloat(cfg["min_hashrate_pct"], 80)
	minBoardPct := asFloat(cfg["min_board_ratio_pct"], 66.7)
	lowHashAction := asString(cfg["low_hash_action"], "restart")
	overheatTemp := asFloat(cfg["overheat_temp_c"], 85)
	overheatAction := asString(cfg["overheat_action"], "pause")
	maxAttempts := int(asFloat(cfg["max_attempts"], 3))
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	cooldown := time.Duration(asFloat(cfg["cooldown_min"], 10)) * time.Minute
	resetAfter := time.Duration(asFloat(cfg["reset_after_min"], 30)) * time.Minute
	notifyPush := asBool(cfg["notify_push"], true)

	// Извлекаем метрики из ev.Data
	hashrate := asFloat(ev.Data["hashrate_th"], 0)
	nominal := asFloat(ev.Data["nominal_hashrate_th"], 0)
	activeBoards := int(asFloat(ev.Data["active_boards"], 0))
	expectedBoards := int(asFloat(ev.Data["expected_boards"], 0))
	maxTemp := asFloat(ev.Data["max_temp_c"], 0)

	key := ev.SiteID + "|" + ev.MinerIP
	st, ok := p.states[key]
	if !ok {
		st = &autoRebootState{}
		p.states[key] = st
	}
	now := time.Now()
	siteLabel := ev.SiteName
	if siteLabel == "" {
		siteLabel = ev.SiteID
	}

	// 2. Защита: если не активна хотя бы одна плата — не перезагружаем
	if ignoreMissing && expectedBoards > 0 && activeBoards < expectedBoards {
		shouldNotify := !st.notified
		st.notified = true
		p.mu.Unlock()

		if shouldNotify {
			msg := fmt.Sprintf("Не активна плата (%d/%d) на %s (%s) — авто-перезапуск пропущен", activeBoards, expectedBoards, ev.MinerIP, siteLabel)
			host.Log("[auto-reboot] " + msg)
			if notifyPush {
				host.SendPush("Проблема с платой", msg, "warn")
			}
		}
		return nil
	}

	// 3. Определяем причину срабатывания (перегрев имеет приоритет)
	var action, reason string
	if overheatTemp > 0 && maxTemp >= overheatTemp {
		action = overheatAction
		reason = fmt.Sprintf("перегрев %.1f°C ≥ %.1f°C", maxTemp, overheatTemp)
	} else if ev.Type == EventMinerOffline {
		action = lowHashAction
		reason = "асик оффлайн"
	} else if minBoardPct > 0 && expectedBoards > 0 {
		pct := float64(activeBoards) / float64(expectedBoards) * 100
		if pct < minBoardPct {
			action = lowHashAction
			reason = fmt.Sprintf("активные платы %.0f%% < %.0f%%", pct, minBoardPct)
		}
	}

	if reason == "" && minHashPct > 0 && nominal > 0 {
		pct := hashrate / nominal * 100
		if pct < minHashPct {
			action = lowHashAction
			reason = fmt.Sprintf("хешрейт %.1f%% < %.1f%%", pct, minHashPct)
		}
	}

	// 4. Всё в норме — сбрасываем счётчик после resetAfter
	if reason == "" {
		if !st.locked && st.attempts > 0 && now.Sub(st.lastAction) > resetAfter {
			st.attempts = 0
			st.notified = false
		}
		p.mu.Unlock()
		return nil
	}

	// 5. Если уже заблокирован после лимита попыток — больше не дёргаем
	if st.locked {
		p.mu.Unlock()
		return nil
	}

	if st.attempts >= maxAttempts {
		st.locked = true
		attempts := st.attempts
		p.mu.Unlock()

		msg := fmt.Sprintf("Асик %s (%s): было %d попыток (%s), проблема не решена. Авто-управление остановлено.", ev.MinerIP, siteLabel, attempts, reason)
		host.Log("[auto-reboot] " + msg)
		if notifyPush {
			host.SendPush("Лимит перезапусков", msg, "error")
		}
		return nil
	}

	// 6. Анти-спам по cooldown
	if !st.lastAction.IsZero() && now.Sub(st.lastAction) < cooldown {
		p.mu.Unlock()
		return nil
	}

	st.attempts++
	st.lastAction = now
	attempt := st.attempts
	p.mu.Unlock()

	// 7. Выполняем действие через HostAPI
	var err error
	if action == "pause" {
		err = host.PauseMiner(ctx, ev.SiteID, ev.MinerIP)
	} else {
		err = host.RestartMiner(ctx, ev.SiteID, ev.MinerIP)
	}

	if err != nil {
		msg := fmt.Sprintf("Ошибка %s для %s (%s): %v", action, ev.MinerIP, siteLabel, err)
		host.Log("[auto-reboot] " + msg)
		if notifyPush {
			host.SendPush("Ошибка авто-управления", msg, "error")
		}
		return err
	}

	actionLabel := "Перезапуск"
	if action == "pause" {
		actionLabel = "Пауза"
	}
	msg := fmt.Sprintf("%s %s (%s), попытка %d/%d (%s)", actionLabel, ev.MinerIP, siteLabel, attempt, maxAttempts, reason)
	host.Log("[auto-reboot] " + msg)
	if notifyPush {
		host.SendPush("Авто-защита", msg, "info")
	}
	return nil
}

func containsString(list []string, target string) bool {
	t := strings.TrimSpace(target)
	for _, s := range list {
		if strings.TrimSpace(s) == t {
			return true
		}
	}
	return false
}

func asBool(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

func asString(v any, def string) string {
	if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	return def
}

func asFloat(v any, def float64) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return f
		}
	}
	return def
}
