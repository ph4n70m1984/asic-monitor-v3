package service

import (
	"encoding/json"
	"os"
	"path/filepath"

	"asic-monitor/internal/notify"
	"asic-monitor/internal/scanner"
)

type PluginsStorage struct {
	States  map[string]bool           `json:"states"`
	Configs map[string]map[string]any `json:"configs"`
}

func resolveAppDataDir() string {
	base := os.Getenv("WAILS_APP_DATA_DIR")

	if base == "" {
		if rawCmd, err := os.ReadFile("/proc/self/cmdline"); err == nil && len(rawCmd) > 0 {
			for i, b := range rawCmd {
				if b == 0 {
					rawCmd = rawCmd[:i]
					break
				}
			}
			pkg := string(rawCmd)
			if pkg != "" && !filepath.IsAbs(pkg) {
				candidate := filepath.Join("/data/data", pkg, "files")
				if st, err := os.Stat(candidate); err == nil && st.IsDir() {
					base = candidate
				}
			}
		}
	}

	if base == "" {
		if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
			base = cfgDir
		} else if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
			base = cacheDir
		} else {
			base = os.TempDir()
		}
	}

	appDir := filepath.Join(base, "AsicMonitorV3")
	_ = os.MkdirAll(appDir, 0755)
	return appDir
}

func (s *FarmService) writeJSONFile(path string, v any) error {
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0600)
}

func (s *FarmService) saveRegistryLocked() {
	_ = s.writeJSONFile(s.registryPath, s.registry)
}

func (s *FarmService) savePluginsLocked() {
	if s.pluginsPath == "" {
		return
	}
	_ = s.writeJSONFile(s.pluginsPath, PluginsStorage{
		States:  s.pluginStates,
		Configs: s.pluginConfigs,
	})
}

func (s *FarmService) loadFromDisk() {
	if rawTh, err := os.ReadFile(s.thresholdsPath); err == nil {
		var loadedTh MonitorThresholds
		if json.Unmarshal(rawTh, &loadedTh) == nil {
			if loadedTh.HotTempC > 0 {
				s.thresholds.HotTempC = loadedTh.HotTempC
			}
			if loadedTh.AlarmTempC > 0 {
				s.thresholds.AlarmTempC = loadedTh.AlarmTempC
			}
			if loadedTh.MinHashrateTH >= 0 {
				s.thresholds.MinHashrateTH = loadedTh.MinHashrateTH
			}
		}
	}

	if rawPs, err := os.ReadFile(s.pushSettingsPath); err == nil {
		var loadedPs notify.PushSettings
		if json.Unmarshal(rawPs, &loadedPs) == nil {
			s.pushSettings.Enabled = loadedPs.Enabled
			if loadedPs.OfflineDelayMins >= 0 {
				s.pushSettings.OfflineDelayMins = loadedPs.OfflineDelayMins
			}
			if loadedPs.CooldownMins > 0 {
				s.pushSettings.CooldownMins = loadedPs.CooldownMins
			}
		}
	}

	if rawPoll, err := os.ReadFile(s.pollingSettingsPath); err == nil {
		var loadedPoll PollingSettings
		if json.Unmarshal(rawPoll, &loadedPoll) == nil {
			if loadedPoll.PollIntervalSec >= 5 {
				s.pollingSettings.PollIntervalSec = loadedPoll.PollIntervalSec
			}
			if loadedPoll.ScanIntervalMins >= 0 {
				s.pollingSettings.ScanIntervalMins = loadedPoll.ScanIntervalMins
			}
			s.pollingSettings.DutyMode = loadedPoll.DutyMode
		}
	}

	if rawVc, err := os.ReadFile(s.vendorCredsPath); err == nil {
		var loadedVc scanner.VendorCredentials
		if json.Unmarshal(rawVc, &loadedVc) == nil {
			s.vendorCreds = loadedVc
		}
	}

	if rawVpn, err := os.ReadFile(s.vpnsPath); err == nil {
		var loadedVpns []VPNProfileConfig
		if json.Unmarshal(rawVpn, &loadedVpns) == nil && loadedVpns != nil {
			s.vpns = loadedVpns
		}
	}

	if rawSites, err := os.ReadFile(s.sitesPath); err == nil {
		var loadedSites []SiteConfig
		if json.Unmarshal(rawSites, &loadedSites) == nil && loadedSites != nil {
			migrated := false
			for i := range loadedSites {
				if loadedSites[i].WgConfigRaw != "" {
					vpID := "vpn-migrated-" + loadedSites[i].ID
					label := loadedSites[i].VPNLabel
					if label == "" {
						label = "WG (" + loadedSites[i].Name + ")"
					}
					s.vpns = append(s.vpns, VPNProfileConfig{
						ID:          vpID,
						Name:        label,
						Enabled:     true,
						WgConfigRaw: loadedSites[i].WgConfigRaw,
					})
					if loadedSites[i].UseVPN {
						loadedSites[i].VPNMode = "profile"
						loadedSites[i].VPNProfileID = vpID
					} else {
						loadedSites[i].VPNMode = "direct"
					}
					loadedSites[i].WgConfigRaw = ""
					migrated = true
				} else if loadedSites[i].VPNMode == "" {
					if loadedSites[i].UseVPN {
						loadedSites[i].VPNMode = "auto"
					} else {
						loadedSites[i].VPNMode = "direct"
					}
				}
			}
			s.sites = loadedSites
			if migrated {
				_ = s.writeJSONFile(s.vpnsPath, s.vpns)
				_ = s.writeJSONFile(s.sitesPath, s.sites)
			}
		}
	}

	if rawReg, err := os.ReadFile(s.registryPath); err == nil {
		var loadedReg map[string]WorkerRecord
		if json.Unmarshal(rawReg, &loadedReg) == nil && loadedReg != nil {
			s.registry = loadedReg
			for _, rec := range loadedReg {
				if rec.LastIP != "" {
					s.knownIPs[rec.SiteID] = append(s.knownIPs[rec.SiteID], rec.LastIP)
				}
			}
		}
	}

	if s.pluginsPath != "" {
		if rawPl, err := os.ReadFile(s.pluginsPath); err == nil {
			var loadedPl PluginsStorage
			if json.Unmarshal(rawPl, &loadedPl) == nil {
				if loadedPl.States != nil {
					s.pluginStates = loadedPl.States
				}
				if loadedPl.Configs != nil {
					s.pluginConfigs = loadedPl.Configs
				}
			}
		}
	}
}
