package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"asic-monitor/internal/notify"
)

func newTestFarmService(t *testing.T) *FarmService {
	t.Helper()
	dir := t.TempDir()

	return &FarmService{
		thresholdsPath:      filepath.Join(dir, "thresholds.json"),
		pollingSettingsPath: filepath.Join(dir, "polling_settings.json"),
		pushSettingsPath:    filepath.Join(dir, "push_settings.json"),
		vendorCredsPath:     filepath.Join(dir, "vendor_creds.json"),
		vpnsPath:            filepath.Join(dir, "vpns.json"),
		sitesPath:           filepath.Join(dir, "sites.json"),
		pollingUpdatedCh:    make(chan struct{}, 1),
	}
}

func TestExportAndImportConfigJSON(t *testing.T) {
	s := newTestFarmService(t)
	s.thresholds = MonitorThresholds{MinHashrateTH: 100, HotTempC: 75, AlarmTempC: 85}
	s.pollingSettings = PollingSettings{PollIntervalSec: 20, ScanIntervalMins: 10, DutyMode: true}
	s.pushSettings = notify.PushSettings{Enabled: true, OfflineDelayMins: 3, CooldownMins: 20}

	if err := json.Unmarshal([]byte(`{
		"bitmain": {"user": "root", "pass": "secret1"},
		"whatsminer": {"user": "super", "pass": "secret2"},
		"vnish": {"user": "admin", "pass": "secret3"}
	}`), &s.vendorCreds); err != nil {
		t.Fatalf("failed to init vendorCreds: %v", err)
	}

	s.vpns = []VPNProfileConfig{
		{ID: "vpn-1", Name: "WG-Main", Enabled: true, WgConfigRaw: "[Interface]\nPrivateKey = test"},
	}
	s.sites = []SiteConfig{
		{ID: "site-1", Name: "122", CIDR: "192.168.122.0/24", Enabled: true, VPNMode: "direct"},
	}

	exported, err := s.ExportConfigJSON()
	if err != nil {
		t.Fatalf("ExportConfigJSON failed: %v", err)
	}

	// Импортируем в чистый экземпляр сервиса
	s2 := newTestFarmService(t)
	if err := s2.ImportConfigJSON(exported); err != nil {
		t.Fatalf("ImportConfigJSON failed: %v", err)
	}

	if s2.thresholds.HotTempC != 75 || s2.thresholds.AlarmTempC != 85 {
		t.Errorf("unexpected thresholds: %+v", s2.thresholds)
	}
	if s2.pollingSettings.PollIntervalSec != 20 || !s2.pollingSettings.DutyMode {
		t.Errorf("unexpected polling settings: %+v", s2.pollingSettings)
	}
	if len(s2.vpns) != 1 || s2.vpns[0].Name != "WG-Main" {
		t.Errorf("unexpected vpns: %+v", s2.vpns)
	}
	if len(s2.sites) != 1 || s2.sites[0].Name != "122" {
		t.Errorf("unexpected sites: %+v", s2.sites)
	}

	// Проверяем, что файлы реально записаны на диск
	if _, err := os.Stat(s2.sitesPath); err != nil {
		t.Errorf("sites.json was not written: %v", err)
	}
	if _, err := os.Stat(s2.vpnsPath); err != nil {
		t.Errorf("vpns.json was not written: %v", err)
	}
}

func TestImportConfigJSON_StripsUTF8BOMAndWhitespace(t *testing.T) {
	s := newTestFarmService(t)
	bom := "\xEF\xBB\xBF"
	raw := bom + "  \n" + `{
		"version": 1,
		"thresholds": {"min_hashrate_th": 80, "hot_temp_c": 70, "alarm_temp_c": 80},
		"polling": {"poll_interval_sec": 15, "scan_interval_mins": 5},
		"push_settings": {"enabled": true, "cooldown_mins": 10},
		"sites": [{"id": "s1", "name": "123", "cidr": "10.0.0.0/24", "enabled": true}]
	}` + "\n  "

	if err := s.ImportConfigJSON(raw); err != nil {
		t.Fatalf("expected BOM JSON to import cleanly, got error: %v", err)
	}
	if len(s.sites) != 1 || s.sites[0].ID != "s1" {
		t.Errorf("expected 1 site with id 's1', got %+v", s.sites)
	}
}

func TestImportConfigJSON_NormalizesDefaults(t *testing.T) {
	s := newTestFarmService(t)
	// Пустые/невалидные числовые пороги должны заменяться на дефолтные
	raw := `{
		"version": 1,
		"thresholds": {"min_hashrate_th": -10, "hot_temp_c": 0, "alarm_temp_c": -5},
		"polling": {"poll_interval_sec": 1, "scan_interval_mins": -3},
		"push_settings": {"enabled": false, "cooldown_mins": 0}
	}`

	if err := s.ImportConfigJSON(raw); err != nil {
		t.Fatalf("ImportConfigJSON failed: %v", err)
	}

	if s.thresholds.MinHashrateTH != 0 {
		t.Errorf("expected MinHashrateTH=0, got %v", s.thresholds.MinHashrateTH)
	}
	if s.thresholds.HotTempC != 60 {
		t.Errorf("expected HotTempC=60, got %v", s.thresholds.HotTempC)
	}
	if s.thresholds.AlarmTempC != 62 {
		t.Errorf("expected AlarmTempC=62, got %v", s.thresholds.AlarmTempC)
	}
	if s.pollingSettings.PollIntervalSec != 30 {
		t.Errorf("expected PollIntervalSec=30, got %v", s.pollingSettings.PollIntervalSec)
	}
	if s.pollingSettings.ScanIntervalMins != 5 {
		t.Errorf("expected ScanIntervalMins=5, got %v", s.pollingSettings.ScanIntervalMins)
	}
	if s.pushSettings.CooldownMins != 15 {
		t.Errorf("expected CooldownMins=15, got %v", s.pushSettings.CooldownMins)
	}
	if s.sites == nil || s.vpns == nil {
		t.Errorf("expected non-nil empty slices for sites and vpns")
	}
}

func TestImportConfigJSON_InvalidInputs(t *testing.T) {
	s := newTestFarmService(t)

	cases := []struct {
		name  string
		input string
	}{
		{"empty string", ""},
		{"only whitespace", "   \n\t "},
		{"only BOM", "\xEF\xBB\xBF"},
		{"broken json", "{invalid"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.ImportConfigJSON(tc.input); err == nil {
				t.Errorf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestExportConfigJSON_ValidJSON(t *testing.T) {
	s := newTestFarmService(t)
	raw, err := s.ExportConfigJSON()
	if err != nil {
		t.Fatalf("ExportConfigJSON failed: %v", err)
	}
	if !json.Valid([]byte(raw)) {
		t.Errorf("exported config is not valid JSON: %s", raw)
	}
}
