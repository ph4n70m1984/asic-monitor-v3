package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"asic-monitor/internal/notify"
	"asic-monitor/internal/scanner"
)

type ConfigBackup struct {
	Version           int                       `json:"version"`
	Thresholds        MonitorThresholds         `json:"thresholds"`
	Polling           PollingSettings           `json:"polling"`
	PushSettings      notify.PushSettings       `json:"push_settings"`
	VendorCredentials scanner.VendorCredentials `json:"vendor_credentials"`
	VPNProfiles       []VPNProfileConfig        `json:"vpn_profiles"`
	Sites             []SiteConfig              `json:"sites"`
}

func (s *FarmService) ExportConfigJSON() (string, error) {
	s.mu.RLock()
	vpnsCopy := append([]VPNProfileConfig(nil), s.vpns...)
	sitesCopy := append([]SiteConfig(nil), s.sites...)
	backup := ConfigBackup{
		Version:           1,
		Thresholds:        s.thresholds,
		Polling:           s.pollingSettings,
		PushSettings:      s.pushSettings,
		VendorCredentials: s.vendorCreds,
		VPNProfiles:       vpnsCopy,
		Sites:             sitesCopy,
	}
	s.mu.RUnlock()

	raw, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return "", fmt.Errorf("ошибка сериализации конфига: %w", err)
	}
	return string(raw), nil
}

func (s *FarmService) ImportConfigJSON(rawJSON string) error {
	clean := bytes.TrimPrefix([]byte(rawJSON), []byte{0xEF, 0xBB, 0xBF})
	clean = bytes.TrimSpace(clean)
	if len(clean) == 0 {
		return errors.New("пустой JSON конфигурации")
	}

	var b ConfigBackup
	if err := json.Unmarshal(clean, &b); err != nil {
		return fmt.Errorf("некорректный JSON: %w", err)
	}

	if b.Sites == nil {
		b.Sites = make([]SiteConfig, 0)
	}
	if b.VPNProfiles == nil {
		b.VPNProfiles = make([]VPNProfileConfig, 0)
	}
	if b.Polling.PollIntervalSec < 5 {
		b.Polling.PollIntervalSec = 30
	}
	if b.Polling.ScanIntervalMins < 0 {
		b.Polling.ScanIntervalMins = 5
	}
	if b.PushSettings.CooldownMins <= 0 {
		b.PushSettings.CooldownMins = 15
	}
	if b.Thresholds.HotTempC <= 0 {
		b.Thresholds.HotTempC = 60
	}
	if b.Thresholds.AlarmTempC <= 0 {
		b.Thresholds.AlarmTempC = 62
	}
	if b.Thresholds.MinHashrateTH < 0 {
		b.Thresholds.MinHashrateTH = 0
	}

	s.mu.Lock()
	s.thresholds = b.Thresholds
	s.pollingSettings = b.Polling
	s.pushSettings = b.PushSettings
	s.vendorCreds = b.VendorCredentials
	s.vpns = b.VPNProfiles
	s.sites = b.Sites

	if err := s.writeJSONFile(s.thresholdsPath, s.thresholds); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("не удалось сохранить thresholds.json: %w", err)
	}
	if err := s.writeJSONFile(s.pollingSettingsPath, s.pollingSettings); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("не удалось сохранить polling_settings.json: %w", err)
	}
	if err := s.writeJSONFile(s.pushSettingsPath, s.pushSettings); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("не удалось сохранить push_settings.json: %w", err)
	}
	if err := s.writeJSONFile(s.vendorCredsPath, s.vendorCreds); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("не удалось сохранить vendor_creds.json: %w", err)
	}
	if err := s.writeJSONFile(s.vpnsPath, s.vpns); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("не удалось сохранить vpns.json: %w", err)
	}
	if err := s.writeJSONFile(s.sitesPath, s.sites); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("не удалось сохранить sites.json: %w", err)
	}
	s.mu.Unlock()

	if s.engine != nil {
		s.engine.SetVendorCredentials(b.VendorCredentials)
	}
	if s.push != nil {
		s.push.UpdateSettings(b.PushSettings)
	}

	// Переприменяем VPN-туннели и маршрутизацию сразу после импорта
	if err := s.applyNetworkConfig(); err != nil {
		s.addLog(fmt.Sprintf("Ошибка переинициализации VPN после импорта: %v", err))
	}

	select {
	case s.pollingUpdatedCh <- struct{}{}:
	default:
	}

	s.addLog(fmt.Sprintf("Импортирован бэкап настроек: площадок %d, VPN %d", len(b.Sites), len(b.VPNProfiles)))
	s.emitStateForce()
	return nil
}
