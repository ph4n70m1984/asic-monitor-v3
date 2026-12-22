package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"asic-monitor/internal/notify"
	"asic-monitor/internal/plugins"
	"asic-monitor/internal/scanner"
)

func normalizeMAC(mac string) string {
	return strings.ToLower(strings.TrimSpace(mac))
}

func deviceRegistryKey(siteID, mac, ip string) string {
	if m := normalizeMAC(mac); m != "" {
		return siteID + "::mac::" + m
	}
	return siteID + "::ip::" + strings.TrimSpace(ip)
}

func (s *FarmService) currentLoopDurations() (pollDur, scanDur time.Duration, scanEnabled bool) {
	s.mu.RLock()
	cfg := s.pollingSettings
	s.mu.RUnlock()

	pollSec := cfg.PollIntervalSec
	if pollSec < 5 {
		pollSec = 5
	}
	pollDur = time.Duration(pollSec) * time.Second

	if cfg.ScanIntervalMins > 0 {
		scanDur = time.Duration(cfg.ScanIntervalMins) * time.Minute
		scanEnabled = true
	} else {
		scanDur = 24 * time.Hour
		scanEnabled = false
	}
	return pollDur, scanDur, scanEnabled
}

// TriggerPollNow позволяет фронтенду (например, при возврате на экран Android)
// неблокирующе инициировать свежий опрос всех площадок.
func (s *FarmService) TriggerPollNow() {
	go s.pollAllKnown()
}

func (s *FarmService) backgroundLoop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(1500 * time.Millisecond):
	}

	s.discoverAllSites()
	s.pollAllKnown()

	s.mu.RLock()
	totalKnown := 0
	for _, list := range s.knownIPs {
		totalKnown += len(list)
	}
	s.mu.RUnlock()

	if totalKnown == 0 {
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
			s.healVPNIfStale()
			s.discoverAllSites()
			s.pollAllKnown()
		}
	}

	pollDur, scanDur, scanEnabled := s.currentLoopDurations()
	pollTicker := time.NewTicker(pollDur)
	scanTicker := time.NewTicker(scanDur)
	defer pollTicker.Stop()
	defer scanTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.pollingUpdatedCh:
			pollDur, scanDur, scanEnabled = s.currentLoopDurations()
			pollTicker.Reset(pollDur)
			scanTicker.Reset(scanDur)
		case <-scanTicker.C:
			if scanEnabled {
				s.healVPNIfStale()
				s.discoverAllSites()
			}
		case <-pollTicker.C:
			s.healVPNIfStale()
			s.pollAllKnown()
		}
	}
}

func (s *FarmService) scanSingleSiteLocked(site SiteConfig) {
	if !site.Enabled {
		return
	}
	if site.VPNMode == "server" {
		s.pollSiteFromRelay(site)
		return
	}
	if site.CIDR == "" {
		return
	}
	ips := s.engine.ScanSubnetsWithProgress([]string{site.CIDR}, func(done, total, found int) {
		if s.app != nil {
			pct := 0
			if total > 0 {
				pct = (done * 100) / total
			}
			s.app.Event.Emit("farm:scan_progress", map[string]any{
				"site_id":   site.ID,
				"site_name": site.Name,
				"done":      done,
				"total":     total,
				"found":     found,
				"percent":   pct,
				"active":    done < total,
			})
		}
	})

	s.mu.Lock()
	ipSet := make(map[string]bool, len(ips))
	merged := make([]string, 0, len(ips))
	for _, ip := range ips {
		if !ipSet[ip] {
			ipSet[ip] = true
			merged = append(merged, ip)
		}
	}
	for _, prevIP := range s.knownIPs[site.ID] {
		if prevIP != "" && !ipSet[prevIP] {
			ipSet[prevIP] = true
			merged = append(merged, prevIP)
		}
	}
	for _, rec := range s.registry {
		if rec.SiteID == site.ID && rec.LastIP != "" && !ipSet[rec.LastIP] {
			ipSet[rec.LastIP] = true
			merged = append(merged, rec.LastIP)
		}
	}
	s.knownIPs[site.ID] = merged
	s.mu.Unlock()

	s.emitStateNow()
}

func (s *FarmService) buildPollTargets(siteID string, ips []string) []scanner.PollTarget {
	s.mu.RLock()
	defer s.mu.RUnlock()

	byIP := make(map[string]WorkerRecord, len(s.registry))
	for _, rec := range s.registry {
		if rec.SiteID == siteID && rec.LastIP != "" {
			byIP[rec.LastIP] = rec
		}
	}

	targets := make([]scanner.PollTarget, len(ips))
	for i, ip := range ips {
		t := scanner.PollTarget{IP: ip}
		if tel, ok := s.telemetry[ip]; ok && (tel.Make != "" || tel.Firmware != "") {
			t.Make = tel.Make
			t.Firmware = tel.Firmware
		} else if rec, ok := byIP[ip]; ok {
			t.Make = rec.Make
			t.Firmware = rec.Firmware
		}
		targets[i] = t
	}
	return targets
}

func (s *FarmService) pollSiteStreaming(site SiteConfig, ips []string) {
	if len(ips) == 0 {
		return
	}

	const chunkSize = 2
	const maxConsecutiveFails = 3

	allTargets := s.buildPollTargets(site.ID, ips)

	for start := 0; start < len(allTargets); start += chunkSize {
		end := start + chunkSize
		if end > len(allTargets) {
			end = len(allTargets)
		}
		chunk := allTargets[start:end]

		batch := s.engine.PollBatchTargets(site.ID, chunk, site.User, site.Pass, 2)

		var retryTargets []scanner.PollTarget
		retryIdx := make(map[string]int)
		for i, item := range batch {
			if !item.Online {
				retryTargets = append(retryTargets, chunk[i])
				retryIdx[item.IP] = i
			}
		}
		if len(retryTargets) > 0 {
			time.Sleep(350 * time.Millisecond)
			retried := s.engine.PollBatchTargets(site.ID, retryTargets, site.User, site.Pass, 1)
			for _, rItem := range retried {
				if rItem.Online {
					if idx, ok := retryIdx[rItem.IP]; ok {
						batch[idx] = rItem
					}
				} else if rItem.LastError != "" {
					if idx, ok := retryIdx[rItem.IP]; ok {
						batch[idx].LastError = rItem.LastError
					}
				}
			}
		}

		registryDirty := false
		nowUnix := time.Now().Unix()
		var diagLogs []string

		s.mu.Lock()
		for _, item := range batch {
			if item.Online {
				s.failStreak[item.IP] = 0
				delete(s.lastLoggedPollErr, item.IP)
				s.telemetry[item.IP] = item

				wName := item.WorkerShort
				if wName == "" {
					wName = item.IP
				}

				macNorm := normalizeMAC(item.MAC)
				k := deviceRegistryKey(site.ID, macNorm, item.IP)

				// Удаляем устаревшие ключи (старый формат siteID::worker или временный siteID::ip::<ip> при появлении MAC)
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
				poolURL := item.PoolURL
				if poolURL == "" {
					poolURL = prevRec.PoolURL
				}
				if !exists || prevRec.LastIP != item.IP || prevRec.Worker != wName || prevRec.MAC != macNorm || prevRec.Model != item.Model || prevRec.Firmware != item.Firmware || prevRec.PoolURL != poolURL {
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
					PoolURL:      poolURL,
					LastSeenUnix: nowUnix,
				}
			} else {
				s.failStreak[item.IP]++
				prev, hasPrev := s.telemetry[item.IP]
				if !hasPrev || !prev.Online || s.failStreak[item.IP] >= maxConsecutiveFails {
					if hasPrev && prev.WorkerShort != "" {
						item.WorkerShort = prev.WorkerShort
						item.Make = prev.Make
						item.Model = prev.Model
						item.Firmware = prev.Firmware
						item.MAC = prev.MAC
						item.PoolURL = prev.PoolURL
					}
					s.telemetry[item.IP] = item

					if item.LastError != "" && s.lastLoggedPollErr[item.IP] != item.LastError {
						s.lastLoggedPollErr[item.IP] = item.LastError
						diagLogs = append(diagLogs, fmt.Sprintf("[%s] %s: %s", site.Name, item.IP, item.LastError))
					}
				}
			}
		}
		if registryDirty {
			s.saveRegistryLocked()
		}
		s.mu.Unlock()

		for _, msg := range diagLogs {
			s.addLog(msg)
		}

		s.emitStateNow()
	}
}

func (s *FarmService) discoverAllSites() {
	if !s.scanMu.TryLock() {
		s.addLog("Пропуск планового скана: предыдущая операция ещё выполняется")
		return
	}
	defer s.scanMu.Unlock()

	s.mu.RLock()
	sitesCopy := append([]SiteConfig(nil), s.sites...)
	s.mu.RUnlock()

	var wg sync.WaitGroup
	for _, site := range sitesCopy {
		if !site.Enabled {
			continue
		}
		if site.VPNMode == "server" {
			wg.Add(1)
			go func(st SiteConfig) {
				defer wg.Done()
				s.pollSiteFromRelay(st)
			}(site)
			continue
		}
		s.scanSingleSiteLocked(site)
	}
	wg.Wait()
}

func (s *FarmService) RescanSite(siteID string) {
	go func() {
		s.scanMu.Lock()
		defer s.scanMu.Unlock()

		s.mu.RLock()
		var target *SiteConfig
		for _, st := range s.sites {
			if st.ID == siteID {
				cp := st
				target = &cp
				break
			}
		}
		s.mu.RUnlock()

		if target == nil {
			return
		}
		if target.VPNMode == "server" {
			s.addLog(fmt.Sprintf("Запрос снапшота «%s» с relay-сервера (%s)...", target.Name, target.ServerURL))
			s.pollSiteFromRelay(*target)
			s.emitStateForce()
			return
		}
		s.healVPNIfStale()
		s.addLog(fmt.Sprintf("Сканирование подсети площадки «%s» (%s)...", target.Name, target.CIDR))
		s.scanSingleSiteLocked(*target)

		s.mu.RLock()
		ips := append([]string(nil), s.knownIPs[target.ID]...)
		s.mu.RUnlock()

		s.addLog(fmt.Sprintf("Сканирование «%s» завершено: опрос %d адресов", target.Name, len(ips)))
		if len(ips) > 0 {
			s.pollSiteStreaming(*target, ips)
		}
		s.emitStateForce()
	}()
}

func (s *FarmService) pollAllKnown() {
	if !s.scanMu.TryLock() {
		s.addLog("Пропуск тика опроса: предыдущий опрос или скан ещё выполняется")
		return
	}
	defer s.scanMu.Unlock()

	s.mu.RLock()
	sitesCopy := append([]SiteConfig(nil), s.sites...)
	ipsMap := make(map[string][]string, len(s.knownIPs))
	for k, v := range s.knownIPs {
		ipsMap[k] = append([]string(nil), v...)
	}
	for _, rec := range s.registry {
		if rec.LastIP == "" {
			continue
		}
		found := false
		for _, existing := range ipsMap[rec.SiteID] {
			if existing == rec.LastIP {
				found = true
				break
			}
		}
		if !found {
			ipsMap[rec.SiteID] = append(ipsMap[rec.SiteID], rec.LastIP)
		}
	}
	s.mu.RUnlock()

	var wg sync.WaitGroup
	for _, site := range sitesCopy {
		if !site.Enabled {
			continue
		}
		if site.VPNMode == "server" {
			wg.Add(1)
			go func(st SiteConfig) {
				defer wg.Done()
				s.pollSiteFromRelay(st)
			}(site)
			continue
		}
		ips := ipsMap[site.ID]
		if len(ips) == 0 {
			continue
		}
		s.pollSiteStreaming(site, ips)
	}
	wg.Wait()

	state := s.GetDashboardState()
	if s.push != nil {
		th := state.Thresholds
		var alertItems []notify.AlertItem
		for _, sg := range state.Sites {
			for _, m := range sg.Miners {
				if !m.Online && m.LastSeenUnix == 0 {
					continue
				}
				alertItems = append(alertItems, notify.AlertItem{
					IP:          m.IP,
					SiteID:      sg.ID,
					SiteName:    sg.Name,
					Worker:      m.Worker,
					HashrateTH:  m.HashrateTH,
					MaxChipTemp: m.MaxChipTemp,
					MinHashrate: th.MinHashrateTH,
					AlarmTemp:   th.AlarmTempC,
					IsMining:    m.IsMining,
					Online:      m.Online,
				})
			}
		}
		s.push.Check(alertItems)
	}

	if s.pluginMgr != nil {
		nowUnix := time.Now().Unix()
		for _, sg := range state.Sites {
			for _, m := range sg.Miners {
				if !m.Online && m.LastSeenUnix == 0 {
					continue
				}

				evType := plugins.EventTelemetryUpdate
				if !m.Online {
					evType = plugins.EventMinerOffline
				}

				s.pluginMgr.Emit(plugins.Event{
					Type:     evType,
					SiteID:   sg.ID,
					SiteName: sg.Name,
					MinerIP:  m.IP,
					Worker:   m.Worker,
					Data: map[string]any{
						"hashrate_th":         m.HashrateTH,
						"nominal_hashrate_th": state.Thresholds.MinHashrateTH,
						"active_boards":       m.ActiveBoards,
						"expected_boards":     m.TotalBoards,
						"max_temp_c":          m.MaxChipTemp,
						"is_mining":           m.IsMining,
						"online":              m.Online,
						"pool_url":            m.PoolURL,
					},
					UnixTime: nowUnix,
				})
			}
		}
	}

	s.emitStateForce()
}
