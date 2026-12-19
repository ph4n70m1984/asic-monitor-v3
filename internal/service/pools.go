package service

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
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

// BatchPoolTargetInfo — минимальные данные о майнере для подстановки шаблона.
type BatchPoolTargetInfo struct {
	IP     string
	Worker string
	MAC    string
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
			IP:  ip,
			MAC: m.MAC,
		}
	}
	for _, rec := range s.registry {
		if rec.LastIP == "" {
			continue
		}
		info := targets[rec.LastIP]
		info.IP = rec.LastIP
		info.Worker = rec.Worker
		if info.MAC == "" {
			info.MAC = rec.MAC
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
				}
				results[idx] = res

				cur := int(atomic.AddInt64(&doneCount, 1))
				s.emitBatchProgress("pools", cur, total, info.Worker)
			}
		}()
	}

	wg.Wait()
	s.emitStateForce()
	return results, nil
}

// applyPoolsToMiner — точка интеграции с asic-rs-ffi / scanner / site-agent.
// Замените тело функции на вызов вашего FFI-метода или REST-клиента для нужного вендора.
func (s *FarmService) applyPoolsToMiner(ip string, pools []PoolEntry, restart bool) error {
	// TODO: вызвать scanner/FFI setPools(ip, creds, pools) или пробросить команду в site-agent
	_ = ip
	_ = pools
	_ = restart
	return fmt.Errorf("applyPoolsToMiner: подключите вызов FFI / scanner для IP %s", ip)
}
