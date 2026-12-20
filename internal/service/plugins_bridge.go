package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"asic-monitor/internal/plugins"
)

type pluginHostAdapter struct {
	svc *FarmService
}

func (a *pluginHostAdapter) Log(msg string) {
	a.svc.addLog(msg)
}

func (a *pluginHostAdapter) PauseSite(_ context.Context, siteID string) error {
	a.svc.SmoothBatchAction(siteID, "pause", 3)
	return nil
}

func (a *pluginHostAdapter) ResumeSite(_ context.Context, siteID string) error {
	a.svc.SmoothBatchAction(siteID, "resume", 3)
	return nil
}

func (a *pluginHostAdapter) PauseMiner(_ context.Context, _, ip string) error {
	return a.svc.ControlMiner(ip, "pause")
}

func (a *pluginHostAdapter) ResumeMiner(_ context.Context, _, ip string) error {
	return a.svc.ControlMiner(ip, "resume")
}

func (a *pluginHostAdapter) RestartMiner(_ context.Context, _, ip string) error {
	return a.svc.ControlMiner(ip, "restart")
}

func (a *pluginHostAdapter) SendPush(title, body, severity string) {
	hexColor := "#2563EB" // info
	switch severity {
	case "ok":
		hexColor = "#16A34A"
	case "error", "alarm":
		hexColor = "#DC2626"
	case "warn", "hot":
		hexColor = "#D97706"
	}

	if a.svc.push != nil && a.svc.push.OnEmit != nil {
		a.svc.push.OnEmit(title, body, hexColor)
		return
	}
	if a.svc.app != nil {
		a.svc.app.Event.Emit("app:push_notification", map[string]string{
			"title": title,
			"body":  body,
			"color": hexColor,
		})
	}
}

// --- Методы, которые автоматически биндятся в Wails ---

func (s *FarmService) ListPlugins() []plugins.Manifest {
	if s.pluginMgr == nil {
		return []plugins.Manifest{}
	}
	return s.pluginMgr.ListManifests()
}

func (s *FarmService) SetPluginEnabled(id string, enabled bool) error {
	if s.pluginMgr == nil {
		return nil
	}
	return s.pluginMgr.SetEnabled(id, enabled)
}

func (s *FarmService) SavePluginConfig(id string, cfg map[string]any) error {
	if s.pluginMgr == nil {
		return nil
	}
	return s.pluginMgr.UpdateConfig(id, cfg)
}

func (s *FarmService) HasSitePowerRelay(siteID string) bool {
	if s.powerRelay == nil {
		return false
	}
	_, ok := s.powerRelay.GetRule(siteID)
	return ok
}

type relayCommandPayload struct {
	Protocol      string `json:"protocol"`
	IP            string `json:"ip"`
	DeviceID      string `json:"device_id"`
	LocalKey      string `json:"local_key"`
	Channel       int    `json:"channel"`
	Action        string `json:"action"`
	CycleDelaySec int    `json:"cycle_delay_sec"`
}

func (s *FarmService) findSiteConfig(siteID string) (SiteConfig, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, sc := range s.sites {
		if sc.ID == siteID {
			return sc, true
		}
	}
	return SiteConfig{}, false
}

func (s *FarmService) sendRelayActionToAgent(ctx context.Context, site SiteConfig, rule plugins.RelayRule, action plugins.RelayAction, cycleDelaySec int) error {
	relayURL := strings.TrimRight(strings.TrimSpace(site.ServerURL), "/")
	siteTag := strings.TrimSpace(site.SiteTag)
	apiKey := strings.TrimSpace(site.APIKey)
	if relayURL == "" || siteTag == "" || apiKey == "" {
		return fmt.Errorf("площадка %s не настроена для relay (нужны server_url, site_tag, api_key)", site.Name)
	}

	reqBody, err := json.Marshal(map[string]any{
		"ip":     rule.IP,
		"action": "relay_action",
		"relay": relayCommandPayload{
			Protocol:      string(rule.Protocol),
			IP:            rule.IP,
			DeviceID:      rule.DeviceID,
			LocalKey:      rule.LocalKey,
			Channel:       rule.Channel,
			Action:        string(action),
			CycleDelaySec: cycleDelaySec,
		},
	})
	if err != nil {
		return fmt.Errorf("ошибка сериализации relay_action: %w", err)
	}

	endpoint := fmt.Sprintf("%s/api/v1/client/sites/%s/command", relayURL, siteTag)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return fmt.Errorf("ошибка создания запроса relay_action: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", apiKey)

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("ошибка отправки relay_action на %s: %w", endpoint, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("relay вернул HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed struct {
		OK        bool   `json:"ok"`
		CommandID string `json:"command_id"`
		Status    string `json:"status"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err == nil {
		if !parsed.OK && parsed.Error != "" {
			return fmt.Errorf("relay отклонил команду: %s", parsed.Error)
		}
		if s.app != nil && parsed.CommandID != "" {
			status := parsed.Status
			if status == "" {
				status = "queued"
			}
			s.app.Event.Emit("farm:command_status", map[string]any{
				"site_id":    site.ID,
				"command_id": parsed.CommandID,
				"ip":         rule.IP,
				"action":     "relay_" + string(action),
				"status":     status,
			})
		}
	}

	return nil
}

func (s *FarmService) ControlSitePowerRelay(siteID, action string) error {
	if s.powerRelay == nil {
		return fmt.Errorf("плагин power-relay не инициализирован")
	}
	act := plugins.RelayAction(strings.ToLower(strings.TrimSpace(action)))
	if act != plugins.RelayActionOn && act != plugins.RelayActionOff && act != plugins.RelayActionCycle {
		return fmt.Errorf("недопустимое действие: %s (on|off|cycle)", action)
	}

	site, ok := s.findSiteConfig(siteID)
	if !ok {
		return fmt.Errorf("площадка %s не найдена", siteID)
	}

	return s.powerRelay.Execute(context.Background(), siteID, act, func(rule plugins.RelayRule, a plugins.RelayAction, cycleDelaySec int) error {
		isRelayMode := strings.EqualFold(site.VPNMode, "server") || strings.EqualFold(site.VPNMode, "agent")
		if isRelayMode || (strings.TrimSpace(site.ServerURL) != "" && strings.TrimSpace(site.SiteTag) != "") {
			return s.sendRelayActionToAgent(context.Background(), site, rule, a, cycleDelaySec)
		}
		return fmt.Errorf("локальный драйвер %s для площадки %s ещё не подключён", rule.Protocol, site.Name)
	})
}
