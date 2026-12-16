package service

import (
	"context"
	"fmt"
	"time"

	"asic-monitor/internal/notify"
)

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
	if !site.Enabled || site.CIDR == "" {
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
	// Сохраняем ранее обнаруженные в текущей сессии IP, чтобы не терять медленные машины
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

func (s *FarmService) pollSiteStreaming(site SiteConfig, ips []string) {
	if len(ips) == 0 {
		return
	}

	const chunkSize = 2
	const maxConsecutiveFails = 3

	for start := 0; start < len(ips); start += chunkSize {
		end := start + chunkSize
		if end > len(ips) {
			end = len(ips)
		}
		chunk := ips[start:end]

		batch := s.engine.PollBatch(site.ID, chunk, site.User, site.Pass, 2)

		var retryIPs []string
		retryIdx := make(map[string]int)
		for i, item := range batch {
			if !item.Online {
				retryIPs = append(retryIPs, item.IP)
				retryIdx[item.IP] = i
			}
		}
		if len(retryIPs) > 0 {
			time.Sleep(350 * time.Millisecond)
			retried := s.engine.PollBatch(site.ID, retryIPs, site.User, site.Pass, 1)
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

				if wName != item.IP {
					ipKey := workerKey(site.ID, item.IP)
					if _, hasTemp := s.registry[ipKey]; hasTemp {
						delete(s.registry, ipKey)
						registryDirty = true
					}
				}

				k := workerKey(site.ID, wName)
				prevRec, exists := s.registry[k]
				if !exists || prevRec.LastIP != item.IP || prevRec.Model != item.Model || prevRec.Firmware != item.Firmware {
					registryDirty = true
				}
				s.registry[k] = WorkerRecord{
					Key:          k,
					SiteID:       site.ID,
					Worker:       wName,
					LastIP:       item.IP,
					Make:         item.Make,
					Model:        item.Model,
					Firmware:     item.Firmware,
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
		return
	}
	defer s.scanMu.Unlock()

	s.mu.RLock()
	sitesCopy := append([]SiteConfig(nil), s.sites...)
	s.mu.RUnlock()

	for _, site := range sitesCopy {
		s.scanSingleSiteLocked(site)
	}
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
	}()
}

func (s *FarmService) pollAllKnown() {
	if !s.scanMu.TryLock() {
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

	for _, site := range sitesCopy {
		if !site.Enabled {
			continue
		}
		ips := ipsMap[site.ID]
		if len(ips) == 0 {
			continue
		}
		s.pollSiteStreaming(site, ips)
	}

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

	s.emitStateNow()
}
