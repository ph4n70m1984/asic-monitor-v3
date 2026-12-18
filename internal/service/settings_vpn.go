package service

import (
	"fmt"
	"time"

	"asic-monitor/internal/notify"
	"asic-monitor/internal/scanner"
	"asic-monitor/internal/vpn"
)

func (s *FarmService) GetVendorCredentials() scanner.VendorCredentials {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.vendorCreds
}

func (s *FarmService) SaveVendorCredentials(vc scanner.VendorCredentials) error {
	s.mu.Lock()
	s.vendorCreds = vc
	writeErr := s.writeJSONFile(s.vendorCredsPath, vc)
	s.mu.Unlock()

	s.engine.SetVendorCredentials(vc)

	if writeErr != nil {
		s.addLog(fmt.Sprintf("Ошибка записи паролей ASIC: %v", writeErr))
		return writeErr
	}

	s.addLog(fmt.Sprintf("Пароли ASIC обновлены (Bitmain: %s, Whatsminer: %s, Vnish: %s)", vc.Bitmain.User, vc.Whatsminer.User, vc.Vnish.User))
	go s.pollAllKnown()
	return nil
}

func (s *FarmService) GetPollingSettings() PollingSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.pollingSettings
}

func (s *FarmService) SavePollingSettings(cfg PollingSettings) error {
	if cfg.PollIntervalSec < 5 {
		cfg.PollIntervalSec = 5
	}
	if cfg.PollIntervalSec > 3600 {
		cfg.PollIntervalSec = 3600
	}
	if cfg.ScanIntervalMins < 0 {
		cfg.ScanIntervalMins = 0
	}
	if cfg.ScanIntervalMins > 1440 {
		cfg.ScanIntervalMins = 1440
	}

	s.mu.Lock()
	s.pollingSettings = cfg
	writeErr := s.writeJSONFile(s.pollingSettingsPath, cfg)
	s.mu.Unlock()

	if writeErr != nil {
		s.addLog(fmt.Sprintf("Ошибка записи интервалов опроса: %v", writeErr))
		return writeErr
	}

	select {
	case s.pollingUpdatedCh <- struct{}{}:
	default:
	}

	scanLabel := "выключено"
	if cfg.ScanIntervalMins > 0 {
		scanLabel = fmt.Sprintf("каждые %d мин", cfg.ScanIntervalMins)
	}
	s.addLog(fmt.Sprintf("Интервалы обновлены: опрос ASIC каждые %d сек, скан подсети — %s", cfg.PollIntervalSec, scanLabel))
	return nil
}

func (s *FarmService) GetPushSettings() notify.PushSettings {
	s.mu.RLock()
	ps := s.pushSettings
	s.mu.RUnlock()
	if s.push != nil {
		return s.push.GetSettings()
	}
	return ps
}

func (s *FarmService) SavePushSettings(ps notify.PushSettings) error {
	if ps.OfflineDelayMins < 0 {
		ps.OfflineDelayMins = 0
	}
	if ps.CooldownMins <= 0 {
		ps.CooldownMins = 15
	}

	s.mu.Lock()
	s.pushSettings = ps
	writeErr := s.writeJSONFile(s.pushSettingsPath, ps)
	s.mu.Unlock()

	if s.push != nil {
		s.push.UpdateSettings(ps)
	}

	if writeErr != nil {
		s.addLog(fmt.Sprintf("Ошибка записи настроек push-уведомлений: %v", writeErr))
		return writeErr
	}

	stateLabel := "включены"
	if !ps.Enabled {
		stateLabel = "выключены"
	}
	s.addLog(fmt.Sprintf("Настройки пушей обновлены: %s, порог проблемы %d мин, повтор не чаще %d мин", stateLabel, ps.OfflineDelayMins, ps.CooldownMins))
	return nil
}

func (s *FarmService) TestPushNotifications() string {
	if s.push == nil {
		return "PushManager не инициализирован"
	}

	s.addLog("Тест push-уведомлений: отправка красного (проблема) и зелёного (восстановление)...")

	prevSettings := s.push.GetSettings()
	s.push.UpdateSettings(notify.PushSettings{
		Enabled:          true,
		OfflineDelayMins: 0,
		CooldownMins:     prevSettings.CooldownMins,
	})

	s.push.Check([]notify.AlertItem{
		{
			IP:          "192.168.1.254",
			SiteID:      "test-site",
			SiteName:    "Тест",
			Worker:      "TEST-ASIC.01",
			HashrateTH:  0,
			MaxChipTemp: 45,
			MinHashrate: 150,
			AlarmTemp:   62,
			IsMining:    true,
			Online:      false,
		},
	})

	go func() {
		time.Sleep(3 * time.Second)
		s.push.Check([]notify.AlertItem{
			{
				IP:          "192.168.1.254",
				SiteID:      "test-site",
				SiteName:    "Тест",
				Worker:      "TEST-ASIC.01",
				HashrateTH:  110,
				MaxChipTemp: 54.5,
				MinHashrate: 100,
				AlarmTemp:   62,
				IsMining:    true,
				Online:      true,
			},
		})
		s.push.UpdateSettings(prevSettings)
	}()

	return "Отправлен красный пуш, через 3 сек придёт зелёный"
}

func (s *FarmService) GetThresholds() MonitorThresholds {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.thresholds
}

func (s *FarmService) SaveThresholds(th MonitorThresholds) error {
	if th.MinHashrateTH < 0 {
		th.MinHashrateTH = 0
	}
	if th.HotTempC <= 0 {
		th.HotTempC = 60
	}
	if th.AlarmTempC <= 0 {
		th.AlarmTempC = 62
	}

	s.mu.Lock()
	s.thresholds = th
	writeErr := s.writeJSONFile(s.thresholdsPath, th)
	s.mu.Unlock()

	if writeErr != nil {
		s.addLog(fmt.Sprintf("Ошибка записи уставок: %v", writeErr))
		return writeErr
	}

	s.addLog(fmt.Sprintf("Уставки обновлены: мин. хешрейт %.0f TH/s, нагрев %.0f°C, авария %.0f°C", th.MinHashrateTH, th.HotTempC, th.AlarmTempC))
	s.emitStateNow()
	return nil
}

func (s *FarmService) GetVPNProfiles() []VPNProfileConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	res := make([]VPNProfileConfig, len(s.vpns))
	copy(res, s.vpns)
	return res
}

func (s *FarmService) SaveVPNProfiles(vpns []VPNProfileConfig) error {
	s.mu.Lock()
	if vpns == nil {
		vpns = make([]VPNProfileConfig, 0)
	}
	s.vpns = vpns
	writeErr := s.writeJSONFile(s.vpnsPath, vpns)
	s.mu.Unlock()

	if writeErr != nil {
		s.addLog(fmt.Sprintf("Ошибка записи VPN: %v", writeErr))
		return writeErr
	}

	go func() {
		if err := s.applyNetworkConfig(); err != nil {
			s.addLog(fmt.Sprintf("Ошибка VPN: %v", err))
		} else {
			s.addLog("Профили VPN сохранены и применены")
		}
		s.discoverAllSites()
		s.pollAllKnown()
	}()
	return nil
}

func (s *FarmService) GetSites() []SiteConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	res := make([]SiteConfig, len(s.sites))
	copy(res, s.sites)
	return res
}

func (s *FarmService) SaveSites(sites []SiteConfig) error {
	s.mu.Lock()
	if sites == nil {
		sites = make([]SiteConfig, 0)
	}
	for i := range sites {
		if sites[i].VPNMode == "server" {
			sites[i].CIDR = ""
		}
	}
	s.sites = sites
	writeErr := s.writeJSONFile(s.sitesPath, sites)
	s.mu.Unlock()

	if writeErr != nil {
		s.addLog(fmt.Sprintf("Ошибка записи площадок: %v", writeErr))
		return writeErr
	}

	go func() {
		if err := s.applyNetworkConfig(); err != nil {
			s.addLog(fmt.Sprintf("Ошибка маршрутизации: %v", err))
		} else {
			s.addLog("Площадки сохранены и обновлены")
		}
		s.discoverAllSites()
		s.pollAllKnown()
	}()
	return nil
}

func (s *FarmService) healVPNIfStale() {
	healed := s.router.CheckAndHeal(180 * time.Second)
	if len(healed) > 0 {
		s.addLog(fmt.Sprintf("Авто-перепривязка UDP-сокета WG (LastHandshake > 180с): %v", healed))
		s.emitStateNow()
	}
}

func (s *FarmService) ReconnectVPN() (string, error) {
	s.addLog("Ручное переподключение WireGuard VPN (перепривязка сокета)...")
	count, err := s.router.ReconnectAll()
	if err != nil {
		s.addLog(fmt.Sprintf("Ошибка переподключения VPN: %v", err))
		s.emitStateNow()
		return "", err
	}

	s.addLog(fmt.Sprintf("Переподключено VPN-туннелей: %d. Запуск сканирования...", count))
	s.emitStateNow()

	go func() {
		time.Sleep(800 * time.Millisecond)
		s.discoverAllSites()
		s.pollAllKnown()
	}()

	return fmt.Sprintf("Переподключено туннелей: %d", count), nil
}

func (s *FarmService) applyNetworkConfig() error {
	s.mu.RLock()
	var profiles []vpn.VPNProfile
	for _, vp := range s.vpns {
		profiles = append(profiles, vpn.VPNProfile{
			ID:          vp.ID,
			Name:        vp.Name,
			Enabled:     vp.Enabled,
			WgConfigRaw: vp.WgConfigRaw,
		})
	}
	var routes []vpn.SiteRoute
	for _, st := range s.sites {
		if st.VPNMode == "server" {
			continue
		}
		mode := st.VPNMode
		if mode == "" {
			mode = "auto"
		}
		routes = append(routes, vpn.SiteRoute{
			ID:           st.ID,
			Name:         st.Name,
			CIDR:         st.CIDR,
			Enabled:      st.Enabled,
			VPNMode:      mode,
			VPNProfileID: st.VPNProfileID,
		})
	}
	s.mu.RUnlock()
	return s.router.Sync(profiles, routes)
}

func (s *FarmService) ParseVPNQRCode(base64Img string) (ParsedVPNInfo, error) {
	raw, err := vpn.DecodeQRFromBase64(base64Img)
	if err != nil {
		return ParsedVPNInfo{}, err
	}
	return s.InspectVPNConfig(raw)
}

func (s *FarmService) BuildManualVPNConfig(in vpn.ManualVPNInput) (ParsedVPNInfo, error) {
	raw := vpn.BuildConfigFromManual(in)
	return s.InspectVPNConfig(raw)
}

func (s *FarmService) InspectVPNConfig(raw string) (ParsedVPNInfo, error) {
	cfg, err := vpn.ParseWgConfig(raw)
	if err != nil {
		return ParsedVPNInfo{}, err
	}
	pubShort := cfg.PublicKeyB64
	if len(pubShort) > 10 {
		pubShort = pubShort[:4] + "..." + pubShort[len(pubShort)-4:]
	}
	return ParsedVPNInfo{
		RawConfig: raw,
		Address:   cfg.LocalIP.String(),
		Endpoint:  cfg.EndpointRaw,
		PublicKey: pubShort,
	}, nil
}

func (s *FarmService) TestVPNProfile(vp VPNProfileConfig) (string, error) {
	tempMgr := vpn.NewManager()
	defer tempMgr.Disconnect()

	start := time.Now()
	if err := tempMgr.Connect(vp.WgConfigRaw); err != nil {
		return "", fmt.Errorf("ошибка WireGuard: %w", err)
	}
	hsMs := time.Since(start).Milliseconds()
	st := tempMgr.GetStatus()
	return fmt.Sprintf("Успешно: Туннель активен (%d ms) • IP клиента: %s • Endpoint: %s", hsMs, st.Address, st.Endpoint), nil
}

func (s *FarmService) TestSiteConnection(site SiteConfig) (string, error) {
	var dial scanner.DialFunc = s.router.DialForIP
	var tempMgr *vpn.Manager

	if site.VPNMode == "direct" {
		dial = nil
	} else if site.VPNMode == "profile" && site.VPNProfileID != "" {
		s.mu.RLock()
		var targetRaw string
		for _, vp := range s.vpns {
			if vp.ID == site.VPNProfileID {
				targetRaw = vp.WgConfigRaw
				break
			}
		}
		s.mu.RUnlock()

		if targetRaw != "" {
			tempMgr = vpn.NewManager()
			defer tempMgr.Disconnect()
			if err := tempMgr.Connect(targetRaw); err != nil {
				return "", fmt.Errorf("ошибка WireGuard: %w", err)
			}
			dial = tempMgr.DialContext
		}
	}

	tempEngine := scanner.NewEngine(dial)
	tempEngine.SetVendorCredentials(s.GetVendorCredentials())
	found := tempEngine.ScanSubnets([]string{site.CIDR})
	return fmt.Sprintf("Успешно: Найдено %d ASIC в %s", len(found), site.CIDR), nil
}
