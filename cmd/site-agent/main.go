package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"asic-monitor/internal/scanner"
)

type PendingCommand struct {
	ID      string               `json:"id"`
	IP      string               `json:"ip"`
	Action  string               `json:"action"`            // pause | resume | restart | set_pools
	Pools   []scanner.PoolConfig `json:"pools,omitempty"`   // заполняется для set_pools
	Restart bool                 `json:"restart,omitempty"` // перезагрузка после смены пулов
}

type PushPayload struct {
	SiteTag string                `json:"site_tag"`
	Miners  []scanner.MinerOutput `json:"miners"`
}

type PushResponse struct {
	OK       bool             `json:"ok"`
	Commands []PendingCommand `json:"commands"`
}

func main() {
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

	engine := scanner.NewEngine(nil)
	httpClient := &http.Client{Timeout: 15 * time.Second}

	log.Printf("asic-site-agent (asic-rs FFI) запущен: tag=%s cidrs=%v -> %s (опрос %dс, скан %dм)",
		siteTag, cidrs, serverURL, pollSec, scanMins)

	knownIPs := engine.ScanSubnetsWithProgress(cidrs, nil)
	log.Printf("первичный скан завершён, найдено устройств: %d", len(knownIPs))
	lastScan := time.Now()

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
		payload := PushPayload{
			SiteTag: siteTag,
			Miners:  miners,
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
							log.Printf("команда от сервера: %s -> %s", cmd.Action, cmd.IP)
							var makeName, firmware string
							for _, m := range miners {
								if m.IP == cmd.IP {
									makeName = m.Make
									firmware = m.Firmware
									break
								}
							}

							if cmd.Action == "set_pools" {
								if err := engine.SetPools(cmd.IP, user, pass, makeName, firmware, cmd.Pools); err != nil {
									log.Printf("ошибка set_pools (%s): %v", cmd.IP, err)
									continue
								}
								log.Printf("пулы обновлены для %s (%d слотов)", cmd.IP, len(cmd.Pools))
								if cmd.Restart {
									if err := engine.ExecuteAction(cmd.IP, user, pass, makeName, firmware, "restart"); err != nil {
										log.Printf("пулы обновлены, но ошибка restart (%s): %v", cmd.IP, err)
									}
								}
								continue
							}

							if err := engine.ExecuteAction(cmd.IP, user, pass, makeName, firmware, cmd.Action); err != nil {
								log.Printf("ошибка команды %s (%s): %v", cmd.Action, cmd.IP, err)
							}
						}
					}
				}
			}
		}

		time.Sleep(time.Duration(pollSec) * time.Second)
	}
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
