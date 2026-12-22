package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"asic-monitor/internal/scanner"
)

var sharedRelayClient = &http.Client{
	Timeout: 8 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     60 * time.Second,
	},
}

type relaySiteSnapshotResponse struct {
	OK                    bool                  `json:"ok"`
	SiteTag               string                `json:"site_tag"`
	UpdatedUnix           int64                 `json:"updated_unix"`
	WhitelistCheckEnabled bool                  `json:"whitelist_check_enabled"`
	WhitelistActive       bool                  `json:"whitelist_active"`
	WhitelistCheckedUnix  int64                 `json:"whitelist_checked_unix"`
	WhitelistDetail       string                `json:"whitelist_detail"`
	Miners                []scanner.MinerOutput `json:"miners"`
}

type relayCommandRequest struct {
	IP      string      `json:"ip"`
	Action  string      `json:"action"`            // pause | resume | restart | set_pools
	Pools   []PoolEntry `json:"pools,omitempty"`   // заполняется для set_pools
	Restart bool        `json:"restart,omitempty"` // перезагрузка после смены пулов
}

type relayCommandResponse struct {
	OK        bool   `json:"ok"`
	CommandID string `json:"command_id"`
	Status    string `json:"status"`
}

type relayCommandStatus struct {
	ID          string `json:"id"`
	SiteTag     string `json:"site_tag"`
	IP          string `json:"ip"`
	Action      string `json:"action"`
	Status      string `json:"status"` // queued | sent | ok | error
	Error       string `json:"error,omitempty"`
	CreatedUnix int64  `json:"created_unix"`
	UpdatedUnix int64  `json:"updated_unix"`
}

func (s *FarmService) pollSiteFromRelay(site SiteConfig) {
	serverURL := strings.TrimRight(strings.TrimSpace(site.ServerURL), "/")
	siteTag := strings.TrimSpace(site.SiteTag)
	apiKey := strings.TrimSpace(site.APIKey)

	if serverURL == "" || siteTag == "" || apiKey == "" {
		s.addLog(fmt.Sprintf("[%s] Relay API: не заполнены server_url, site_tag или api_key", site.Name))
		return
	}

	url := fmt.Sprintf("%s/api/v1/client/sites/%s", serverURL, siteTag)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		s.addLog(fmt.Sprintf("[%s] Relay API: ошибка запроса: %v", site.Name, err))
		return
	}
	req.Header.Set("X-API-Key", apiKey)

	resp, err := sharedRelayClient.Do(req)
	if err != nil {
		s.addLog(fmt.Sprintf("[%s] Relay API недоступен (%s): %v", site.Name, serverURL, err))
		return
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		s.addLog(fmt.Sprintf("[%s] Relay API: ошибка чтения ответа: %v", site.Name, err))
		return
	}

	if resp.StatusCode != http.StatusOK {
		s.addLog(fmt.Sprintf("[%s] Relay API HTTP %d: %s", site.Name, resp.StatusCode, strings.TrimSpace(string(body))))
		return
	}

	var snap relaySiteSnapshotResponse
	if err := json.Unmarshal(body, &snap); err != nil {
		s.addLog(fmt.Sprintf("[%s] Relay API: ошибка разбора JSON: %v", site.Name, err))
		return
	}

	nowUnix := time.Now().Unix()
	if snap.UpdatedUnix > 0 {
		nowUnix = snap.UpdatedUnix
	}

	registryDirty := false
	ips := make([]string, 0, len(snap.Miners))
	ipSet := make(map[string]bool, len(snap.Miners))

	s.mu.Lock()
	for _, item := range snap.Miners {
		if item.IP == "" {
			continue
		}
		item.SiteID = site.ID

		if !ipSet[item.IP] {
			ipSet[item.IP] = true
			ips = append(ips, item.IP)
		}

		s.telemetry[item.IP] = item

		if item.Online {
			s.failStreak[item.IP] = 0
			delete(s.lastLoggedPollErr, item.IP)

			wName := item.WorkerShort
			if wName == "" {
				wName = item.IP
			}
			macNorm := normalizeMAC(item.MAC)
			k := deviceRegistryKey(site.ID, macNorm, item.IP)

			for oldKey, oldRec := range s.registry {
				if oldKey == k || oldRec.SiteID != site.ID {
					continue
				}
				sameIP := oldRec.LastIP == item.IP
				sameMAC := macNorm != "" && normalizeMAC(oldRec.MAC) == macNorm
				if sameIP || sameMAC {
					delete(s.registry, oldKey)
					registryDirty = true
				}
			}

			prevRec, exists := s.registry[k]
			if !exists || prevRec.LastIP != item.IP || prevRec.Worker != wName || prevRec.MAC != macNorm || prevRec.Model != item.Model || prevRec.Firmware != item.Firmware {
				registryDirty = true
			}
			s.registry[k] = WorkerRecord{
				Key:          k,
				SiteID:       site.ID,
				MAC:          macNorm,
				Worker:       wName,
				LastIP:       item.IP,
				Make:         item.Make,
				Model:        item.Model,
				Firmware:     item.Firmware,
				LastSeenUnix: nowUnix,
			}
		}
	}

	// Сохраняем ранее известные IP этой площадки, если они временно пропали из снапшота
	for _, rec := range s.registry {
		if rec.SiteID == site.ID && rec.LastIP != "" && !ipSet[rec.LastIP] {
			ipSet[rec.LastIP] = true
			ips = append(ips, rec.LastIP)
		}
	}
	s.knownIPs[site.ID] = ips

	// Обновление статуса режима БС и определение перехода (false <-> true)
	prevWL := s.wlState[site.ID]
	s.wlState[site.ID] = siteWhitelistState{
		CheckEnabled: snap.WhitelistCheckEnabled,
		Active:       snap.WhitelistActive,
		CheckedUnix:  snap.WhitelistCheckedUnix,
		Detail:       snap.WhitelistDetail,
		Seen:         true,
	}
	wlChanged := snap.WhitelistCheckEnabled && prevWL.Seen && prevWL.Active != snap.WhitelistActive
	wlNowActive := snap.WhitelistActive
	wlDetail := strings.TrimSpace(snap.WhitelistDetail)
	pushEnabled := s.pushSettings.Enabled

	if registryDirty {
		s.saveRegistryLocked()
	}
	s.mu.Unlock()

	if wlChanged {
		tag := site.SiteTag
		if tag == "" {
			tag = site.Name
		}
		if wlNowActive {
			s.addLog(fmt.Sprintf("[%s] 🛡 Включен режим БС (%s)", site.Name, wlDetail))
			if pushEnabled && s.push != nil {
				body := fmt.Sprintf("Площадка %s: провайдер ограничил доступ (TCP-пробы заблокированы).", tag)
				if wlDetail != "" {
					body += " " + wlDetail
				}
				s.push.SendAlert(
					fmt.Sprintf("wl_%s_on", site.ID),
					fmt.Sprintf("🛡 Режим БС: %s", site.Name),
					body,
					"#7C3AED",
				)
			}
		} else {
			s.addLog(fmt.Sprintf("[%s] 🟢 Режим БС снят", site.Name))
			if pushEnabled && s.push != nil {
				s.push.SendAlert(
					fmt.Sprintf("wl_%s_off", site.ID),
					fmt.Sprintf("🟢 БС снят: %s", site.Name),
					fmt.Sprintf("Площадка %s: внешний доступ восстановлен.", tag),
					"#16A34A",
				)
			}
		}
	}

	s.emitStateNow()
}

func (s *FarmService) sendRelayCommand(site SiteConfig, ip, action string) error {
	return s.sendRelayPayload(site, relayCommandRequest{
		IP:     ip,
		Action: action,
	}, 10*time.Second)
}

func (s *FarmService) sendRelayPoolsCommand(site SiteConfig, ip string, pools []PoolEntry, restart bool) error {
	return s.sendRelayPayload(site, relayCommandRequest{
		IP:      ip,
		Action:  "set_pools",
		Pools:   pools,
		Restart: restart,
	}, 15*time.Second)
}

func (s *FarmService) sendRelayPayload(site SiteConfig, reqBody relayCommandRequest, timeout time.Duration) error {
	serverURL := strings.TrimRight(strings.TrimSpace(site.ServerURL), "/")
	siteTag := strings.TrimSpace(site.SiteTag)
	apiKey := strings.TrimSpace(site.APIKey)

	if serverURL == "" || siteTag == "" || apiKey == "" {
		return fmt.Errorf("не заполнены параметры relay-сервера для площадки %s", site.Name)
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return err
	}

	url := fmt.Sprintf("%s/api/v1/client/sites/%s/command", serverURL, siteTag)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", apiKey)

	client := &http.Client{Timeout: timeout, Transport: sharedRelayClient.Transport}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("ошибка отправки команды на relay: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("relay HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var cmdResp relayCommandResponse
	if json.Unmarshal(body, &cmdResp) == nil && cmdResp.CommandID != "" {
		s.addLog(fmt.Sprintf("[%s] Команда %s -> %s в очереди (%s)", site.Name, reqBody.Action, reqBody.IP, cmdResp.CommandID))
		go s.waitRelayCommandAck(site, cmdResp.CommandID, reqBody.Action, reqBody.IP)
		return nil
	}

	s.addLog(fmt.Sprintf("[%s] Команда %s -> %s отправлена через Relay API", site.Name, reqBody.Action, reqBody.IP))
	return nil
}

func (s *FarmService) waitRelayCommandAck(site SiteConfig, cmdID, action, ip string) {
	serverURL := strings.TrimRight(strings.TrimSpace(site.ServerURL), "/")
	siteTag := strings.TrimSpace(site.SiteTag)
	apiKey := strings.TrimSpace(site.APIKey)
	url := fmt.Sprintf("%s/api/v1/client/sites/%s/commands/%s", serverURL, siteTag, cmdID)

	client := &http.Client{Timeout: 6 * time.Second, Transport: sharedRelayClient.Transport}
	deadline := time.Now().Add(45 * time.Second)
	lastStatus := "queued"

	for time.Now().Before(deadline) {
		time.Sleep(1500 * time.Millisecond)

		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			continue
		}
		req.Header.Set("X-API-Key", apiKey)

		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		_ = resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			continue
		}

		var st relayCommandStatus
		if json.Unmarshal(body, &st) != nil {
			continue
		}

		if st.Status != lastStatus {
			lastStatus = st.Status
			if s.app != nil {
				s.app.Event.Emit("farm:command_status", map[string]any{
					"site_id":    site.ID,
					"command_id": cmdID,
					"ip":         ip,
					"action":     action,
					"status":     st.Status,
					"error":      st.Error,
				})
			}
		}

		switch st.Status {
		case "ok":
			s.addLog(fmt.Sprintf("[%s] Команда %s -> %s подтверждена агентом (OK)", site.Name, action, ip))
			return
		case "error":
			s.addLog(fmt.Sprintf("[%s] Ошибка выполнения %s -> %s на агенте: %s", site.Name, action, ip, st.Error))
			return
		}
	}

	s.addLog(fmt.Sprintf("[%s] Таймаут подтверждения команды %s -> %s (последний статус: %s)", site.Name, action, ip, lastStatus))
}
