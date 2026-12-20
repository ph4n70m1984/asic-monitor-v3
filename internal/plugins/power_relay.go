package plugins

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

type RelayAction string

const (
	RelayActionOn    RelayAction = "on"
	RelayActionOff   RelayAction = "off"
	RelayActionCycle RelayAction = "cycle"
)

type RelayRule struct {
	SiteID   string
	Protocol string // ewelink_lan | tuya_local
	IP       string
	DeviceID string
	LocalKey string
	Channel  int
}

type PowerRelayPlugin struct {
	mu       sync.Mutex
	host     HostAPI
	cfg      map[string]any
	busy     map[string]bool      // siteID -> идёт выполнение
	lastExec map[string]time.Time // siteID -> время последней операции
}

func NewPowerRelay() *PowerRelayPlugin {
	return &PowerRelayPlugin{
		cfg:      make(map[string]any),
		busy:     make(map[string]bool),
		lastExec: make(map[string]time.Time),
	}
}

func (p *PowerRelayPlugin) Manifest() Manifest {
	return Manifest{
		ID:          "power-relay",
		Name:        "Питание площадки (eWeLink / Smart Life)",
		Version:     "1.0.0",
		Description: "Управление вводным умным автоматом всей площадки (on / off / cycle) по локальной сети с опциональной предварительной паузой майнеров",
		Fields: []FieldSchema{
			{
				Key:         "rules",
				Label:       "Автоматы по площадкам (по одному на строку)",
				Type:        "textarea",
				Default:     "",
				Placeholder: "site-1 | tuya_local | 192.168.1.50 | bf123456 | localkey123 | 1\nsite-2 | ewelink_lan | 192.168.2.50 | 1000abcd | key456 | 0",
				Help:        "Формат: ID площадки | протокол (tuya_local / ewelink_lan) | IP | device_id | local_key | канал (по ум. 0)",
			},
			{
				Key:     "graceful_pause",
				Label:   "Ставить майнеры на паузу перед отключением",
				Type:    "bool",
				Default: true,
				Help:    "Сначала отправляет pause всем ASIC площадки, чтобы снять нагрузку с автомата/контактора",
			},
			{
				Key:     "pause_delay_sec",
				Label:   "Пауза после остановки майнеров (сек)",
				Type:    "number",
				Default: 20,
			},
			{
				Key:     "cycle_delay_sec",
				Label:   "Время в выключенном состоянии для cycle (сек)",
				Type:    "number",
				Default: 15,
			},
			{
				Key:     "cooldown_sec",
				Label:   "Кулдаун между командами (сек)",
				Type:    "number",
				Default: 120,
			},
			{
				Key:     "notify_push",
				Label:   "Отправлять Push при переключении питания",
				Type:    "bool",
				Default: true,
			},
		},
	}
}

func (p *PowerRelayPlugin) Start(_ context.Context, host HostAPI, cfg map[string]any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.host = host
	p.cfg = cfg
	return nil
}

func (p *PowerRelayPlugin) Stop() error {
	return nil
}

func (p *PowerRelayPlugin) UpdateConfig(cfg map[string]any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg = cfg
	return nil
}

func (p *PowerRelayPlugin) OnEvent(_ context.Context, _ Event) error {
	return nil
}

// GetRule возвращает привязанный автомат для указанной площадки (для UI и Execute).
func (p *PowerRelayPlugin) GetRule(siteID string) (RelayRule, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	rulesRaw, _ := p.cfg["rules"].(string)
	return findRelayRule(rulesRaw, siteID)
}

// Execute запускает on / off / cycle для вводного автомата площадки.
// sendFn передаётся из FarmService / pluginHostAdapter, чтобы не менять общий HostAPI, если пока не нужно.
func (p *PowerRelayPlugin) Execute(
	ctx context.Context,
	siteID string,
	action RelayAction,
	sendFn func(rule RelayRule, action RelayAction, cycleDelaySec int) error,
) error {
	p.mu.Lock()
	host := p.host
	cfg := p.cfg
	if host == nil {
		p.mu.Unlock()
		return fmt.Errorf("power-relay: плагин не запущен")
	}

	rulesRaw, _ := cfg["rules"].(string)
	rule, found := findRelayRule(rulesRaw, siteID)
	if !found {
		p.mu.Unlock()
		return fmt.Errorf("умный автомат для площадки %s не настроен", siteID)
	}

	gracefulPause := asBool(cfg["graceful_pause"], true)
	pauseDelay := time.Duration(asFloat(cfg["pause_delay_sec"], 20)) * time.Second
	cycleDelaySec := int(asFloat(cfg["cycle_delay_sec"], 15))
	cooldown := time.Duration(asFloat(cfg["cooldown_sec"], 120)) * time.Second
	notifyPush := asBool(cfg["notify_push"], true)

	if p.busy[siteID] {
		p.mu.Unlock()
		return fmt.Errorf("операция с питанием площадки %s уже выполняется", siteID)
	}
	if last, ok := p.lastExec[siteID]; ok && time.Since(last) < cooldown {
		left := int((cooldown - time.Since(last)).Seconds())
		p.mu.Unlock()
		return fmt.Errorf("кулдаун автомата: подождите ещё %d с", left)
	}

	p.busy[siteID] = true
	p.mu.Unlock()

	defer func() {
		p.mu.Lock()
		delete(p.busy, siteID)
		p.lastExec[siteID] = time.Now()
		p.mu.Unlock()
	}()

	if (action == RelayActionOff || action == RelayActionCycle) && gracefulPause {
		host.Log(fmt.Sprintf("[power-relay] %s: отправка pause майнерам перед %s...", siteID, action))
		if err := host.PauseSite(ctx, siteID); err != nil {
			host.Log(fmt.Sprintf("[power-relay] %s: ошибка pause (продолжаю %s): %v", siteID, action, err))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pauseDelay):
		}
	}

	if err := sendFn(rule, action, cycleDelaySec); err != nil {
		msg := fmt.Sprintf("Ошибка %s автомата %s (%s): %v", action, siteID, rule.IP, err)
		host.Log("[power-relay] " + msg)
		if notifyPush {
			host.SendPush("Ошибка питания площадки", msg, "error")
		}
		return err
	}

	msg := fmt.Sprintf("Площадка %s: команда %s отправлена на автомат %s (%s)", siteID, action, rule.IP, rule.Protocol)
	host.Log("[power-relay] " + msg)
	if notifyPush {
		sev := "info"
		if action == RelayActionOn {
			sev = "ok"
		}
		host.SendPush("Питание площадки", msg, sev)
	}
	return nil
}

func findRelayRule(raw string, siteID string) (RelayRule, bool) {
	target := strings.TrimSpace(siteID)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 5 {
			continue
		}
		id := strings.TrimSpace(parts[0])
		if id != target {
			continue
		}
		ch := 0
		if len(parts) >= 6 {
			ch = int(asFloat(strings.TrimSpace(parts[5]), 0))
		}
		return RelayRule{
			SiteID:   id,
			Protocol: strings.ToLower(strings.TrimSpace(parts[1])),
			IP:       strings.TrimSpace(parts[2]),
			DeviceID: strings.TrimSpace(parts[3]),
			LocalKey: strings.TrimSpace(parts[4]),
			Channel:  ch,
		}, true
	}
	return RelayRule{}, false
}
