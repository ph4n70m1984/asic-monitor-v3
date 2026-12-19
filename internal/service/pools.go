package service

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"asic-monitor/internal/scanner"
)

// PoolEntry описывает один слот стратум-пула.
type PoolEntry struct {
	URL      string `json:"url"`
	User     string `json:"user"`
	Password string `json:"password"`
}

// BatchPoolRequest — запрос на массовую смену пулов.
type BatchPoolRequest struct {
	IPs         []string    `json:"ips"`
	Pools       []PoolEntry `json:"pools"`
	WorkerMode  string      `json:"worker_mode"` // "keep" | "template" | "exact"
	Concurrency int         `json:"concurrency"`
	Restart     bool        `json:"restart"`
}

// PoolChangeResult — результат смены пула для одного устройства.
type PoolChangeResult struct {
	IP      string `json:"ip"`
	Worker  string `json:"worker"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// BatchPoolTargetInfo — минимальные данные о майнере для подстановки шаблона и выбора адаптера.
type BatchPoolTargetInfo struct {
	IP       string
	SiteID   string
	Worker   string
	MAC      string
	Make     string
	Firmware string
}

// ExpandWorkerTemplate разворачивает плейсхолдеры в имени воркера.
func ExpandWorkerTemplate(tmpl string, info BatchPoolTargetInfo, mode string) string {
	switch mode {
	case "keep":
		return info.Worker
	case "exact":
		return strings.TrimSpace(tmpl)
	default: // "template"
		res := strings.TrimSpace(tmpl)
		lastOctet := ""
		if parts := strings.Split(info.IP, "."); len(parts) == 4 {
			lastOctet = parts[3]
		}
		macClean := strings.ReplaceAll(strings.ReplaceAll(info.MAC, ":", ""), "-", "")
		macLast4 := macClean
		if len(macClean) > 4 {
			macLast4 = macClean[len(macClean)-4:]
		}
		res = strings.ReplaceAll(res, "{worker}", info.Worker)
		res = strings.ReplaceAll(res, "{ip}", info.IP)
		res = strings.ReplaceAll(res, "{last_octet}", lastOctet)
		res = strings.ReplaceAll(res, "{mac_last4}", strings.ToLower(macLast4))
		return res
	}
}

// emitBatchProgress отправляет прогресс массовой операции во фронтенд.
func (s *FarmService) emitBatchProgress(action string, current, total int, worker string) {
	if s.app == nil {
		return
	}
	s.app.Event.Emit("farm:batch_progress", map[string]any{
		"action":  action,
		"current": current,
		"total":   total,
		"worker":  worker,
	})
}

// BatchUpdatePools применяет новые пулы к списку ASIC с ограничением параллелизма.
func (s *FarmService) BatchUpdatePools(req BatchPoolRequest) ([]PoolChangeResult, error) {
	if len(req.IPs) == 0 {
		return nil, fmt.Errorf("не выбрано ни одного устройства")
	}

	var validPools []PoolEntry
	for _, p := range req.Pools {
		u := strings.TrimSpace(p.URL)
		if u != "" {
			pass := strings.TrimSpace(p.Password)
			if pass == "" {
				pass = "x"
			}
			validPools = append(validPools, PoolEntry{
				URL:      u,
				User:     strings.TrimSpace(p.User),
				Password: pass,
			})
		}
	}
	if len(validPools) == 0 {
		return nil, fmt.Errorf("укажите хотя бы один URL пула")
	}

	concurrency := req.Concurrency
	if concurrency <= 0 {
		concurrency = 3
	}
	if concurrency > 10 {
		concurrency = 10
	}

	// Снимаем информацию о целях из текущей телеметрии и реестра воркеров
	targets := make(map[string]BatchPoolTargetInfo, len(req.IPs))
	s.mu.RLock()
	for ip, m := range s.telemetry {
		targets[ip] = BatchPoolTargetInfo{
			IP:       ip,
			SiteID:   m.SiteID,
			MAC:      m.MAC,
			Make:     m.Make,
			Firmware: m.Firmware,
		}
	}
	for _, rec := range s.registry {
		if rec.LastIP == "" {
			continue
		}
		info := targets[rec.LastIP]
		info.IP = rec.LastIP
		info.SiteID = rec.SiteID
		info.Worker = rec.Worker
		if info.MAC == "" {
			info.MAC = rec.MAC
		}
		if info.Make == "" {
			info.Make = rec.Make
		}
		if info.Firmware == "" {
			info.Firmware = rec.Firmware
		}
		targets[rec.LastIP] = info
	}
	s.mu.RUnlock()

	results := make([]PoolChangeResult, len(req.IPs))
	jobs := make(chan int, len(req.IPs))
	for i := range req.IPs {
		jobs <- i
	}
	close(jobs)

	var doneCount int64
	var okCount int64
	total := len(req.IPs)
	var wg sync.WaitGroup

	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				ip := req.IPs[idx]
				info, ok := targets[ip]
				if !ok {
					info = BatchPoolTargetInfo{IP: ip}
				}

				expanded := make([]PoolEntry, len(validPools))
				for i, p := range validPools {
					expanded[i] = PoolEntry{
						URL:      p.URL,
						User:     ExpandWorkerTemplate(p.User, info, req.WorkerMode),
						Password: p.Password,
					}
				}

				err := s.applyPoolsToMiner(ip, expanded, req.Restart)
				res := PoolChangeResult{
					IP:      ip,
					Worker:  info.Worker,
					Success: err == nil,
				}
				if err != nil {
					res.Error = err.Error()
				} else {
					atomic.AddInt64(&okCount, 1)
				}
				results[idx] = res

				cur := int(atomic.AddInt64(&doneCount, 1))
				s.emitBatchProgress("pools", cur, total, info.Worker)
			}
		}()
	}

	wg.Wait()
	s.addLog(fmt.Sprintf("Массовая смена пулов завершена: %d/%d успешно", okCount, total))
	s.emitStateForce()
	return results, nil
}

func (s *FarmService) applyPoolsToMiner(ip string, pools []PoolEntry, restart bool) error {
	site, hasSite, user, pass, makeName, firmware := s.findMinerContext(ip)
	if hasSite && site.VPNMode == "server" {
		return s.sendRelayPoolsCommand(site, ip, pools, restart)
	}

	cfgPools := make([]scanner.PoolConfig, len(pools))
	for i, p := range pools {
		cfgPools[i] = scanner.PoolConfig{
			URL:      p.URL,
			User:     p.User,
			Password: p.Password,
		}
	}

	if err := s.engine.SetPools(ip, user, pass, makeName, firmware, cfgPools); err != nil {
		return err
	}

	if restart {
		if err := s.engine.ExecuteAction(ip, user, pass, makeName, firmware, "restart"); err != nil {
			return fmt.Errorf("пулы обновлены, но ошибка перезагрузки: %w", err)
		}
	}
	return nil
}
