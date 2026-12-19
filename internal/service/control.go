package service

import (
	"fmt"
	"time"
)

func (s *FarmService) RemoveWorker(siteID, worker string) {
	s.mu.Lock()
	targetIP := worker
	var keysToDelete []string

	if rec, ok := s.registry[worker]; ok && rec.SiteID == siteID {
		keysToDelete = append(keysToDelete, worker)
		if rec.LastIP != "" {
			targetIP = rec.LastIP
		}
	} else {
		for k, rec := range s.registry {
			if rec.SiteID != siteID {
				continue
			}
			if rec.Worker == worker || rec.LastIP == worker || (rec.MAC != "" && normalizeMAC(rec.MAC) == normalizeMAC(worker)) {
				keysToDelete = append(keysToDelete, k)
				if rec.LastIP != "" {
					targetIP = rec.LastIP
				}
			}
		}
	}

	if len(keysToDelete) > 0 {
		for _, k := range keysToDelete {
			delete(s.registry, k)
		}
		s.saveRegistryLocked()
	}

	delete(s.telemetry, targetIP)
	delete(s.failStreak, targetIP)
	delete(s.lastLoggedPollErr, targetIP)

	if list, ok := s.knownIPs[siteID]; ok {
		filtered := list[:0]
		for _, ip := range list {
			if ip != targetIP && ip != worker {
				filtered = append(filtered, ip)
			}
		}
		s.knownIPs[siteID] = filtered
	}
	s.mu.Unlock()
	s.addLog(fmt.Sprintf("Воркер %s удалён из реестра мониторинга", worker))
	s.emitStateNow()
}

// executeMinerAction маршрутизирует команду либо в Relay API (site-agent), либо напрямую в scanner.
func (s *FarmService) executeMinerAction(ip, action string) error {
	site, hasSite, user, pass, makeName, fw := s.findMinerContext(ip)
	if hasSite && site.VPNMode == "server" {
		return s.sendRelayCommand(site, ip, action)
	}
	return s.engine.ExecuteAction(ip, user, pass, makeName, fw, action)
}

func (s *FarmService) ControlMiner(ip string, action string) error {
	s.addLog(fmt.Sprintf("Команда %s -> %s", action, ip))
	if err := s.executeMinerAction(ip, action); err != nil {
		s.addLog(fmt.Sprintf("Ошибка %s (%s): %v", action, ip, err))
		return err
	}
	go s.pollAllKnown()
	return nil
}

func (s *FarmService) BatchActionByIPs(ips []string, action string, delaySec int) {
	if len(ips) == 0 {
		return
	}
	if delaySec <= 0 {
		delaySec = 2
	}
	go func() {
		total := len(ips)
		s.addLog(fmt.Sprintf("Пакетная команда %s для %d выбранных ASIC", action, total))
		for i, ip := range ips {
			if err := s.executeMinerAction(ip, action); err != nil {
				s.addLog(fmt.Sprintf("Ошибка %s (%s): %v", action, ip, err))
			}

			if s.app != nil {
				s.app.Event.Emit("farm:batch_progress", map[string]any{
					"action":  action,
					"current": i + 1,
					"total":   total,
					"worker":  ip,
				})
			}
			if i < total-1 {
				time.Sleep(time.Duration(delaySec) * time.Second)
			}
		}
		s.addLog(fmt.Sprintf("Пакетная команда %s завершена", action))
		s.pollAllKnown()
	}()
}

func (s *FarmService) SmoothBatchAction(siteID string, action string, delaySec int) {
	if delaySec <= 0 {
		delaySec = 3
	}
	state := s.GetDashboardState()

	var targets []MinerView
	for _, sg := range state.Sites {
		if siteID != "" && sg.ID != siteID {
			continue
		}
		for _, m := range sg.Miners {
			if !m.Online {
				continue
			}
			if action == "pause" && m.IsMining {
				targets = append(targets, m)
			} else if action == "resume" && (!m.IsMining || m.HashrateTH <= 1.0) {
				targets = append(targets, m)
			}
		}
	}

	go func() {
		total := len(targets)
		s.addLog(fmt.Sprintf("Групповая операция %s: %d устройств (шаг %dс)", action, total, delaySec))
		for i, m := range targets {
			if err := s.executeMinerAction(m.IP, action); err != nil {
				s.addLog(fmt.Sprintf("Ошибка %s (%s): %v", action, m.Worker, err))
			}

			if s.app != nil {
				s.app.Event.Emit("farm:batch_progress", map[string]any{
					"action":  action,
					"current": i + 1,
					"total":   total,
					"worker":  m.Worker,
				})
			}
			if i < total-1 {
				time.Sleep(time.Duration(delaySec) * time.Second)
			}
		}
		s.addLog(fmt.Sprintf("Групповая операция %s завершена", action))
		s.pollAllKnown()
	}()
}

func (s *FarmService) findMinerContext(ip string) (site SiteConfig, hasSite bool, user, pass, makeName, firmware string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if t, ok := s.telemetry[ip]; ok {
		makeName = t.Make
		firmware = t.Firmware
		for _, st := range s.sites {
			if st.ID == t.SiteID {
				return st, true, st.User, st.Pass, makeName, firmware
			}
		}
	}
	for _, rec := range s.registry {
		if rec.LastIP == ip {
			makeName = rec.Make
			firmware = rec.Firmware
			for _, st := range s.sites {
				if st.ID == rec.SiteID {
					return st, true, st.User, st.Pass, makeName, firmware
				}
			}
		}
	}
	return SiteConfig{}, false, "", "", makeName, firmware
}
