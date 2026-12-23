package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"asic-monitor/internal/scanner"
)

type RelayPayload struct {
	Protocol      string `json:"protocol"`        // ewelink_lan | tuya_local
	IP            string `json:"ip"`              // локальный IP автомата
	DeviceID      string `json:"device_id"`       // ID устройства
	LocalKey      string `json:"local_key"`       // локальный ключ
	Channel       int    `json:"channel"`         // канал реле (0, 1...)
	Action        string `json:"action"`          // on | off | cycle
	CycleDelaySec int    `json:"cycle_delay_sec"` // пауза в выключенном состоянии для cycle
}

type PendingCommand struct {
	ID      string               `json:"id"`
	IP      string               `json:"ip"`
	Action  string               `json:"action"`            // pause | resume | restart | set_pools | relay_action
	Pools   []scanner.PoolConfig `json:"pools,omitempty"`   // заполняется для set_pools
	Restart bool                 `json:"restart,omitempty"` // перезагрузка после смены пулов
	Relay   *RelayPayload        `json:"relay,omitempty"`   // заполняется для relay_action
}

type PushPayload struct {
	SiteTag               string                `json:"site_tag"`
	Miners                []scanner.MinerOutput `json:"miners"`
	WhitelistCheckEnabled bool                  `json:"whitelist_check_enabled"`
	WhitelistActive       bool                  `json:"whitelist_active"`
	WhitelistCheckedUnix  int64                 `json:"whitelist_checked_unix,omitempty"`
	WhitelistDetail       string                `json:"whitelist_detail,omitempty"`
}

type PushResponse struct {
	OK       bool             `json:"ok"`
	Commands []PendingCommand `json:"commands"`
}

type CommandAckRequest struct {
	ID     string `json:"id"`
	Status string `json:"status"` // ok | error
	Error  string `json:"error,omitempty"`
}

func sendCommandAck(client *http.Client, serverURL, siteTag, apiKey, cmdID string, execErr error) {
	if cmdID == "" {
		return
	}

	ack := CommandAckRequest{
		ID:     cmdID,
		Status: "ok",
	}
	if execErr != nil {
		ack.Status = "error"
		ack.Error = execErr.Error()
	}

	payload, err := json.Marshal(ack)
	if err != nil {
		log.Printf("[ack] ошибка маршалинга JSON id=%s: %v", cmdID, err)
		return
	}

	url := fmt.Sprintf("%s/api/v1/agent/sites/%s/ack", serverURL, siteTag)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		log.Printf("[ack] ошибка создания запроса id=%s: %v", cmdID, err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", apiKey)

	resp, err := client.Do(req)
	if err != nil {
		log.Printf("[ack] ошибка отправки id=%s status=%s: %v", cmdID, ack.Status, err)
		return
	}
	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("[ack] relay вернул HTTP %d для id=%s status=%s", resp.StatusCode, cmdID, ack.Status)
	}
}

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)

	serverURL := strings.TrimRight(strings.TrimSpace(os.Getenv("RELAY_URL")), "/")
	siteTag := strings.TrimSpace(os.Getenv("SITE_TAG"))
	apiKey := strings.TrimSpace(os.Getenv("API_KEY"))
	cidrRaw := strings.TrimSpace(os.Getenv("SITE_CIDR"))

	if serverURL == "" || siteTag == "" || apiKey == "" || cidrRaw == "" {
		log.Fatal("задайте обязательные env: RELAY_URL, SITE_TAG, API_KEY, SITE_CIDR")
	}

	cidrs := splitCSV(cidrRaw)
	user := os.Getenv("ASIC_USER")
	pass := os.Getenv("ASIC_PASS")
	pollSec := envInt("POLL_SEC", 30, 5, 3600)
	scanMins := envInt("SCAN_MINS", 5, 1, 1440)
	concurrency := envInt("CONCURRENCY", 2, 1, 16)

	// Выборочная проверка режима белых списков (БС)
	checkWhitelistEnabled := envBool("CHECK_WHITELIST", false)
	wlProbes := splitCSV(os.Getenv("WL_PROBES"))
	if len(wlProbes) == 0 {
		wlProbes = []string{"1.1.1.1:443", "8.8.8.8:443"}
	}

	engine := scanner.NewEngine(nil)
	httpClient := &http.Client{Timeout: 15 * time.Second}

	log.Printf("asic-site-agent (asic-rs FFI) запущен: tag=%s cidrs=%v -> %s (опрос %dс, скан %dм, check_wl=%v)",
		siteTag, cidrs, serverURL, pollSec, scanMins, checkWhitelistEnabled)

	knownIPs := engine.ScanSubnetsWithProgress(cidrs, nil)
	log.Printf("первичный скан завершён, найдено устройств: %d", len(knownIPs))
	lastScan := time.Now()

	var lastWLActive bool
	var lastWLChanged time.Time

	for {
		if time.Since(lastScan) >= time.Duration(scanMins)*time.Minute || len(knownIPs) == 0 {
			found := engine.ScanSubnetsWithProgress(cidrs, nil)
			if len(found) > 0 {
				knownIPs = found
				log.Printf("обновлён список IP: %d устройств", len(knownIPs))
			}
			lastScan = time.Now()
		}

		miners := engine.PollBatch(siteTag, knownIPs, user, pass, concurrency)

		wlActive := false
		var wlCheckedUnix int64
		wlDetail := ""
		if checkWhitelistEnabled {
			now := time.Now()
			wlCheckedUnix = now.Unix()
			wlActive, wlDetail = checkWhitelist(wlProbes)

			// Фиксируем момент переключения БС (вкл <-> выкл)
			if lastWLChanged.IsZero() || wlActive != lastWLActive {
				lastWLActive = wlActive
				lastWLChanged = now
			}

			ts := lastWLChanged.Format("15:04:05")
			if wlActive {
				wlDetail = fmt.Sprintf("Включён с %s • %s", ts, wlDetail)
				log.Printf("[whitelist] ACTIVE: %s", wlDetail)
			} else {
				wlDetail = fmt.Sprintf("Выключен с %s • %s", ts, wlDetail)
			}
		}

		payload := PushPayload{
			SiteTag:               siteTag,
			Miners:                miners,
			WhitelistCheckEnabled: checkWhitelistEnabled,
			WhitelistActive:       wlActive,
			WhitelistCheckedUnix:  wlCheckedUnix,
			WhitelistDetail:       wlDetail,
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			log.Printf("ошибка маршалинга JSON: %v", err)
			time.Sleep(time.Duration(pollSec) * time.Second)
			continue
		}

		req, err := http.NewRequest(http.MethodPost, serverURL+"/api/v1/agent/push", bytes.NewReader(raw))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-API-Key", apiKey)

			resp, err := httpClient.Do(req)
			if err != nil {
				log.Printf("ошибка отправки на relay (%s): %v", serverURL, err)
			} else {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
				_ = resp.Body.Close()

				if resp.StatusCode != http.StatusOK {
					log.Printf("relay вернул HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
				} else {
					var pr PushResponse
					if json.Unmarshal(body, &pr) == nil && len(pr.Commands) > 0 {
						for _, cmd := range pr.Commands {
							if cmd.Action == "relay_action" {
								if cmd.Relay == nil {
									err := fmt.Errorf("пустой payload relay для команды %s", cmd.ID)
									log.Printf("[cmd:relay] FAIL id=%s err=%v", cmd.ID, err)
									sendCommandAck(httpClient, serverURL, siteTag, apiKey, cmd.ID, err)
									continue
								}

								r := cmd.Relay
								log.Printf("[cmd:relay] START id=%s proto=%s ip=%s dev=%s ch=%d action=%s cycle_delay=%ds",
									cmd.ID, r.Protocol, r.IP, r.DeviceID, r.Channel, r.Action, r.CycleDelaySec)

								startAct := time.Now()
								execErr := executeRelayAction(httpClient, *r)
								if execErr != nil {
									log.Printf("[cmd:relay] FAIL id=%s proto=%s ip=%s action=%s dur=%v err=%v",
										cmd.ID, r.Protocol, r.IP, r.Action, time.Since(startAct), execErr)
								} else {
									log.Printf("[cmd:relay] OK id=%s proto=%s ip=%s action=%s dur=%v",
										cmd.ID, r.Protocol, r.IP, r.Action, time.Since(startAct))
								}
								sendCommandAck(httpClient, serverURL, siteTag, apiKey, cmd.ID, execErr)
								continue
							}

							var (
								makeName, firmware, apiVer string
								found                      bool
								online, isMining           bool
								hashTH                     float64
							)
							for _, m := range miners {
								if m.IP == cmd.IP {
									makeName = m.Make
									firmware = m.Firmware
									apiVer = m.APIVersion
									online = m.Online
									isMining = m.IsMining
									hashTH = m.HashrateTH
									found = true
									break
								}
							}

							if cmd.Action == "set_pools" {
								log.Printf("[cmd] IN id=%s action=set_pools ip=%s restart=%v slots=%d found=%v make=%q fw=%q api=%q",
									cmd.ID, cmd.IP, cmd.Restart, len(cmd.Pools), found, makeName, firmware, apiVer)

								startAct := time.Now()
								if err := engine.SetPools(cmd.IP, user, pass, makeName, firmware, cmd.Pools); err != nil {
									log.Printf("[cmd] FAIL id=%s action=set_pools ip=%s dur=%v err=%v", cmd.ID, cmd.IP, time.Since(startAct), err)
									sendCommandAck(httpClient, serverURL, siteTag, apiKey, cmd.ID, err)
									continue
								}
								log.Printf("[cmd] OK id=%s action=set_pools ip=%s slots=%d dur=%v", cmd.ID, cmd.IP, len(cmd.Pools), time.Since(startAct))

								if cmd.Restart {
									log.Printf("[cmd:restart] START (after set_pools) id=%s ip=%s found=%v online=%v is_mining=%v make=%q fw=%q api=%q user=%q pass_set=%v",
										cmd.ID, cmd.IP, found, online, isMining, makeName, firmware, apiVer, user, pass != "")
									startRst := time.Now()
									if err := engine.ExecuteAction(cmd.IP, user, pass, makeName, firmware, "restart"); err != nil {
										log.Printf("[cmd:restart] FAIL (after set_pools) id=%s ip=%s dur=%v err=%v", cmd.ID, cmd.IP, time.Since(startRst), err)
										sendCommandAck(httpClient, serverURL, siteTag, apiKey, cmd.ID, fmt.Errorf("пулы обновлены, но ошибка перезагрузки: %w", err))
									} else {
										log.Printf("[cmd:restart] OK (after set_pools) id=%s ip=%s dur=%v", cmd.ID, cmd.IP, time.Since(startRst))
										sendCommandAck(httpClient, serverURL, siteTag, apiKey, cmd.ID, nil)
									}
								} else {
									sendCommandAck(httpClient, serverURL, siteTag, apiKey, cmd.ID, nil)
								}
								continue
							}

							// Детальное логирование для restart, resume (и pause)
							tag := "cmd:" + cmd.Action
							log.Printf("[%s] START id=%s ip=%s found=%v online=%v is_mining=%v hashrate=%.2fTH make=%q fw=%q api=%q user=%q pass_set=%v",
								tag, cmd.ID, cmd.IP, found, online, isMining, hashTH, makeName, firmware, apiVer, user, pass != "")

							startAct := time.Now()
							execErr := engine.ExecuteAction(cmd.IP, user, pass, makeName, firmware, cmd.Action)
							if execErr != nil {
								log.Printf("[%s] FAIL id=%s ip=%s make=%q fw=%q api=%q dur=%v err=%v",
									tag, cmd.ID, cmd.IP, makeName, firmware, apiVer, time.Since(startAct), execErr)
							} else {
								log.Printf("[%s] OK id=%s ip=%s make=%q fw=%q api=%q dur=%v",
									tag, cmd.ID, cmd.IP, makeName, firmware, apiVer, time.Since(startAct))
							}
							sendCommandAck(httpClient, serverURL, siteTag, apiKey, cmd.ID, execErr)
						}
					}
				}
			}
		}

		time.Sleep(time.Duration(pollSec) * time.Second)
	}
}

func executeRelayAction(client *http.Client, r RelayPayload) error {
	setState := func(on bool) error {
		switch strings.ToLower(strings.TrimSpace(r.Protocol)) {
		case "ewelink_lan":
			return ewelinkLANSwitch(client, r.IP, r.DeviceID, r.LocalKey, r.Channel, on)
		case "tuya_local":
			return tuyaLocalSwitch(r.IP, r.DeviceID, r.LocalKey, r.Channel, on)
		default:
			return fmt.Errorf("неизвестный протокол реле: %q", r.Protocol)
		}
	}

	switch strings.ToLower(strings.TrimSpace(r.Action)) {
	case "on":
		return setState(true)
	case "off":
		return setState(false)
	case "cycle":
		delay := r.CycleDelaySec
		if delay <= 0 {
			delay = 15
		}
		if err := setState(false); err != nil {
			return fmt.Errorf("ошибка отключения в cycle: %w", err)
		}
		log.Printf("[cmd:relay] cycle: ожидание %dс перед включением %s...", delay, r.IP)
		time.Sleep(time.Duration(delay) * time.Second)
		if err := setState(true); err != nil {
			return fmt.Errorf("ошибка повторного включения в cycle: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("неизвестное действие реле: %q", r.Action)
	}
}

// ewelinkLANSwitch отправляет команду включения/выключения по локальному HTTP API Sonoff (порт 8081).
// Для устройств в DIY-режиме работает без шифрования.
func ewelinkLANSwitch(client *http.Client, ip, deviceID, _ string, _ int, on bool) error {
	state := "off"
	if on {
		state = "on"
	}
	body, err := json.Marshal(map[string]any{
		"deviceid": deviceID,
		"data": map[string]string{
			"switch": state,
		},
	})
	if err != nil {
		return err
	}

	url := fmt.Sprintf("http://%s:8081/zeroconf/switch", strings.TrimSpace(ip))
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("ewelink_lan POST %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ewelink_lan HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

// tuyaLocalSwitch — точка подключения локального TCP-протокола Tuya (порт 6668, v3.3/v3.4).
func tuyaLocalSwitch(ip, deviceID, localKey string, channel int, on bool) error {
	if strings.TrimSpace(ip) == "" || strings.TrimSpace(deviceID) == "" || strings.TrimSpace(localKey) == "" {
		return fmt.Errorf("tuya_local: не заполнены ip, device_id или local_key")
	}
	return fmt.Errorf("tuya_local (ip=%s, dev=%s, ch=%d, on=%v): протокол v3.3/v3.4 ещё не подключён", ip, deviceID, channel, on)
}

func probeTCP(addr string, timeout time.Duration) bool {
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func checkWhitelist(probes []string) (bool, string) {
	for _, addr := range probes {
		if probeTCP(addr, 2500*time.Millisecond) {
			return false, "Обычный режим (внешний контур доступен)"
		}
	}
	return true, "Внешний контур недоступен, релей доступен"
}

func splitCSV(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func envBool(key string, def bool) bool {
	s := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch s {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

func envInt(key string, def, minVal, maxVal int) int {
	s := strings.TrimSpace(os.Getenv(key))
	if s == "" {
		return def
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}
