package service

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"asic-monitor/internal/vpn"
)

const agentStaleThresholdSec int64 = 180 // 3 минуты без свежих данных

var (
	agentStalePushMu sync.Mutex
	agentStalePushAt = make(map[string]int64)
)

func evaluateAgentStaleness(updatedUnix int64, nowUnix int64) (bool, string) {
	if updatedUnix <= 0 {
		return true, "нет данных на сервере"
	}
	age := nowUnix - updatedUnix
	if age > agentStaleThresholdSec {
		return true, fmt.Sprintf("данные устарели (%d мин назад)", age/60)
	}
	return false, ""
}

type pendingStaleAlert struct {
	siteID  string
	name    string
	siteTag string
	reason  string
	stale   bool
}

func (s *FarmService) GetDashboardState() DashboardState {
	s.mu.RLock()

	now := time.Now().Local()
	nowUnix := now.Unix()
	th := s.thresholds
	ps := s.pushSettings

	dash := DashboardState{
		UpdatedAt:   now.Format("15:04:05"),
		UpdatedUnix: nowUnix,
		Thresholds:  th,
		Logs:        make([]string, 0, len(s.logs)),
		Sites:       make([]SiteGroupView, 0, len(s.sites)),
	}
	dash.Logs = append(dash.Logs, s.logs...)

	for _, vp := range s.vpns {
		if vp.Enabled && s.router.GetProfileStatus(vp.ID).Connected {
			dash.ActiveVPNs++
		}
	}

	var staleChecks []pendingStaleAlert

	for _, site := range s.sites {
		if !site.Enabled {
			continue
		}

		isAgentMode := site.VPNMode == "server"
		var vpnConn bool
		var vpnLabel, vpnIP, cidr string
		useVPN := false

		if isAgentMode {
			vpnLabel = "Агент"
			cidr = ""
			vpnConn = false
			useVPN = false
		} else {
			vpnConn, vpnLabel, vpnIP = s.router.ResolveSiteVPN(vpn.SiteRoute{
				ID:           site.ID,
				Name:         site.Name,
				CIDR:         site.CIDR,
				Enabled:      site.Enabled,
				VPNMode:      site.VPNMode,
				VPNProfileID: site.VPNProfileID,
			})
			cidr = site.CIDR
			useVPN = site.VPNMode != "direct" && (vpnLabel != "" || site.VPNMode == "profile")
		}

		group := SiteGroupView{
			ID:           site.ID,
			Name:         site.Name,
			VPNLabel:     vpnLabel,
			VPNIP:        vpnIP,
			CIDR:         cidr,
			VPNConnected: vpnConn,
			UseVPN:       useVPN,
			Miners:       make([]MinerView, 0),
		}

		seenIPs := make(map[string]bool)
		var lastUpdated int64

		for _, rec := range s.registry {
			if rec.SiteID != site.ID {
				continue
			}
			if rec.LastSeenUnix > lastUpdated {
				lastUpdated = rec.LastSeenUnix
			}
			t, hasTel := s.telemetry[rec.LastIP]
			isOnline := hasTel && t.Online

			var minTempVal, tempVal, pwrVal float64
			var fans []int
			var boards []bool
			var activeBoards, totalBoards int
			var uptimeSec int64
			var hashrate float64
			var isMining bool
			var apiVer, lastErrStr string

			makeName := rec.Make
			modelName := rec.Model
			fwName := rec.Firmware
			macStr := rec.MAC
			poolURL := rec.PoolURL

			if isOnline {
				if t.MinChipTemp != nil {
					minTempVal = *t.MinChipTemp
				}
				if t.MaxChipTemp != nil {
					tempVal = *t.MaxChipTemp
				}
				if minTempVal == 0 {
					minTempVal = tempVal
				}
				if t.Wattage != nil {
					pwrVal = *t.Wattage
				}
				fans = append(fans, t.FanRPMs...)
				boards = append(boards, t.BoardStatuses...)
				activeBoards = t.ActiveBoards
				totalBoards = t.TotalBoards
				uptimeSec = t.UptimeSec
				hashrate = t.HashrateTH
				isMining = t.IsMining
				apiVer = t.APIVersion
				if t.MAC != "" {
					macStr = t.MAC
				}
				if t.Make != "" {
					makeName = t.Make
				}
				if t.Model != "" {
					modelName = t.Model
				}
				if t.Firmware != "" {
					fwName = t.Firmware
				}
				if t.PoolURL != "" {
					poolURL = t.PoolURL
				}
			} else if hasTel {
				lastErrStr = t.LastError
			}

			isAlarm := !isOnline || (isMining && hashrate < th.MinHashrateTH) || tempVal > th.AlarmTempC
			isHot := isOnline && tempVal >= th.HotTempC

			mv := MinerView{
				IP:            rec.LastIP,
				SiteID:        site.ID,
				Worker:        rec.Worker,
				Model:         modelName,
				Make:          makeName,
				Firmware:      fwName,
				APIVersion:    apiVer,
				MAC:           macStr,
				PoolURL:       poolURL,
				HashrateTH:    hashrate,
				MinChipTemp:   minTempVal,
				MaxChipTemp:   tempVal,
				PowerW:        pwrVal,
				FanRPMs:       fans,
				ActiveBoards:  activeBoards,
				TotalBoards:   totalBoards,
				BoardStatuses: boards,
				UptimeSec:     uptimeSec,
				LastSeenUnix:  rec.LastSeenUnix,
				IsMining:      isMining,
				IsAlarm:       isAlarm,
				IsHot:         isHot,
				Online:        isOnline,
				LastError:     lastErrStr,
			}

			if rec.LastIP != "" {
				seenIPs[rec.LastIP] = true
			}

			group.TotalCount++
			dash.TotalCount++

			if !isOnline {
				group.OfflineCount++
				dash.OfflineCount++
			} else if isMining && hashrate > 0.5 {
				group.ActiveCount++
				dash.ActiveCount++
				group.TotalPH += hashrate / 1000.0
				group.TotalKW += pwrVal / 1000.0
				dash.TotalHashTH += hashrate
				dash.TotalPowerKW += pwrVal / 1000.0
			} else {
				group.PausedCount++
				dash.PausedCount++
			}

			if isAlarm {
				group.AlarmCount++
				dash.AlarmCount++
			}
			if isHot {
				group.HotCount++
				dash.HotCount++
			}

			group.Miners = append(group.Miners, mv)
		}

		for _, ip := range s.knownIPs[site.ID] {
			if seenIPs[ip] {
				continue
			}
			t, ok := s.telemetry[ip]
			wName := t.WorkerShort
			if wName == "" {
				wName = ip
			}

			var minTempVal, tempVal, pwrVal float64
			if t.MinChipTemp != nil {
				minTempVal = *t.MinChipTemp
			}
			if t.MaxChipTemp != nil {
				tempVal = *t.MaxChipTemp
			}
			if minTempVal == 0 {
				minTempVal = tempVal
			}
			if t.Wattage != nil {
				pwrVal = *t.Wattage
			}

			isOnline := ok && t.Online
			isAlarm := !isOnline || (t.IsMining && t.HashrateTH < th.MinHashrateTH) || tempVal > th.AlarmTempC
			isHot := isOnline && tempVal >= th.HotTempC

			mv := MinerView{
				IP:          ip,
				SiteID:      site.ID,
				Worker:      wName,
				Model:       t.Model,
				Make:        t.Make,
				Firmware:    t.Firmware,
				MAC:         t.MAC,
				PoolURL:     t.PoolURL,
				HashrateTH:  t.HashrateTH,
				MinChipTemp: minTempVal,
				MaxChipTemp: tempVal,
				PowerW:      pwrVal,
				IsMining:    t.IsMining,
				IsAlarm:     isAlarm,
				IsHot:       isHot,
				Online:      isOnline,
				LastError:   t.LastError,
			}

			group.TotalCount++
			dash.TotalCount++
			if !isOnline {
				group.OfflineCount++
				dash.OfflineCount++
			} else if mv.IsMining && mv.HashrateTH > 0.5 {
				group.ActiveCount++
				dash.ActiveCount++
				group.TotalPH += mv.HashrateTH / 1000.0
				group.TotalKW += pwrVal / 1000.0
				dash.TotalHashTH += mv.HashrateTH
				dash.TotalPowerKW += pwrVal / 1000.0
			} else {
				group.PausedCount++
				dash.PausedCount++
			}
			if isAlarm {
				group.AlarmCount++
				dash.AlarmCount++
			}
			if isHot {
				group.HotCount++
				dash.HotCount++
			}
			group.Miners = append(group.Miners, mv)
		}

		group.UpdatedUnix = lastUpdated

		if isAgentMode {
			stale, reason := evaluateAgentStaleness(group.UpdatedUnix, nowUnix)
			group.IsStale = stale
			group.StaleReason = reason
			if wl, ok := s.wlState[site.ID]; ok {
				group.WhitelistCheckEnabled = wl.CheckEnabled
				group.WhitelistActive = wl.Active
				group.WhitelistCheckedUnix = wl.CheckedUnix
				group.WhitelistDetail = wl.Detail
			}
			staleChecks = append(staleChecks, pendingStaleAlert{
				siteID:  site.ID,
				name:    site.Name,
				siteTag: site.SiteTag,
				reason:  reason,
				stale:   stale,
			})
		}

		sort.Slice(group.Miners, func(i, j int) bool {
			if group.Miners[i].Online != group.Miners[j].Online {
				return !group.Miners[i].Online
			}
			if group.Miners[i].IsAlarm != group.Miners[j].IsAlarm {
				return group.Miners[i].IsAlarm
			}
			if group.Miners[i].IsHot != group.Miners[j].IsHot {
				return group.Miners[i].IsHot
			}
			return group.Miners[i].HashrateTH < group.Miners[j].HashrateTH
		})

		dash.Sites = append(dash.Sites, group)
	}

	if dash.TotalHashTH > 0 {
		dash.Efficiency = (dash.TotalPowerKW * 1000.0) / dash.TotalHashTH
	}

	s.mu.RUnlock()

	cooldownSec := int64(ps.CooldownMins) * 60
	if cooldownSec <= 0 {
		cooldownSec = 1800 // 30 минут по умолчанию
	}

	// Логирование и Push с учётом CooldownMins и без спама при смене цифр "(X мин назад)"
	for _, chk := range staleChecks {
		key := "agent_stale::" + chk.siteID
		if chk.stale {
			stateKey := "stale"
			if chk.reason == "нет данных на сервере" {
				stateKey = "no_data"
			}

			s.mu.Lock()
			loggedChanged := s.lastLoggedPollErr[key] != stateKey
			if loggedChanged {
				s.lastLoggedPollErr[key] = stateKey
			}
			s.mu.Unlock()

			tag := chk.siteTag
			if tag == "" {
				tag = chk.name
			}
			if loggedChanged {
				s.addLog(fmt.Sprintf("Агент %s (%s): %s", chk.name, tag, chk.reason))
			}

			if !ps.Enabled || s.push == nil || s.push.OnEmit == nil {
				continue
			}

			agentStalePushMu.Lock()
			lastPush := agentStalePushAt[chk.siteID]
			shouldPush := lastPush == 0 || (nowUnix-lastPush) >= cooldownSec
			if shouldPush {
				agentStalePushAt[chk.siteID] = nowUnix
			}
			agentStalePushMu.Unlock()

			if shouldPush {
				s.push.OnEmit(
					fmt.Sprintf("🟠 Агент не отвечает: %s", chk.name),
					fmt.Sprintf("Площадка %s: %s", tag, chk.reason),
					"#D97706",
				)
			}
		} else {
			s.mu.Lock()
			delete(s.lastLoggedPollErr, key)
			s.mu.Unlock()

			agentStalePushMu.Lock()
			delete(agentStalePushAt, chk.siteID)
			agentStalePushMu.Unlock()
		}
	}

	return dash
}
