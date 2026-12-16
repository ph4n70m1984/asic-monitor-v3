package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"asic-monitor/internal/notify"
	"asic-monitor/internal/scanner"
	"asic-monitor/internal/vpn"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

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

type MonitorThresholds struct {
	MinHashrateTH float64 `json:"min_hashrate_th"`
	HotTempC      float64 `json:"hot_temp_c"`
	AlarmTempC    float64 `json:"alarm_temp_c"`
}

type PollingSettings struct {
	PollIntervalSec  int `json:"poll_interval_sec"`
	ScanIntervalMins int `json:"scan_interval_mins"`
}

type VPNProfileConfig struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	WgConfigRaw string `json:"wg_config_raw"`
}

type SiteConfig struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	CIDR         string `json:"cidr"`
	User         string `json:"user"`
	Pass         string `json:"pass"`
	Enabled      bool   `json:"enabled"`
	VPNMode      string `json:"vpn_mode"`
	VPNProfileID string `json:"vpn_profile_id"`
	UseVPN       bool   `json:"use_vpn,omitempty"`
	VPNLabel     string `json:"vpn_label,omitempty"`
	WgConfigRaw  string `json:"wg_config_raw,omitempty"`
}

type WorkerRecord struct {
	Key          string `json:"key"`
	SiteID       string `json:"site_id"`
	Worker       string `json:"worker"`
	LastIP       string `json:"last_ip"`
	Make         string `json:"make"`
	Model        string `json:"model"`
	Firmware     string `json:"firmware"`
	LastSeenUnix int64  `json:"last_seen_unix"`
}

type MinerView struct {
	IP            string  `json:"ip"`
	SiteID        string  `json:"site_id"`
	Worker        string  `json:"worker"`
	Model         string  `json:"model"`
	Make          string  `json:"make"`
	Firmware      string  `json:"firmware"`
	APIVersion    string  `json:"api_version"`
	MAC           string  `json:"mac"`
	HashrateTH    float64 `json:"hashrate_th"`
	MinChipTemp   float64 `json:"min_chip_temp"`
	MaxChipTemp   float64 `json:"max_chip_temp"`
	PowerW        float64 `json:"power_w"`
	FanRPMs       []int   `json:"fan_rpms"`
	ActiveBoards  int     `json:"active_boards"`
	TotalBoards   int     `json:"total_boards"`
	BoardStatuses []bool  `json:"board_statuses"`
	UptimeSec     int64   `json:"uptime_sec"`
	LastSeenUnix  int64   `json:"last_seen_unix"`
	IsMining      bool    `json:"is_mining"`
	IsAlarm       bool    `json:"is_alarm"`
	IsHot         bool    `json:"is_hot"`
	Online        bool    `json:"online"`
	LastError     string  `json:"last_error,omitempty"`
}

type SiteGroupView struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	VPNLabel     string      `json:"vpn_label"`
	VPNIP        string      `json:"vpn_ip"`
	CIDR         string      `json:"cidr"`
	VPNConnected bool        `json:"vpn_connected"`
	UseVPN       bool        `json:"use_vpn"`
	TotalCount   int         `json:"total_count"`
	ActiveCount  int         `json:"active_count"`
	AlarmCount   int         `json:"alarm_count"`
	OfflineCount int         `json:"offline_count"`
	HotCount     int         `json:"hot_count"`
	PausedCount  int         `json:"paused_count"`
	TotalKW      float64     `json:"total_kw"`
	TotalPH      float64     `json:"total_ph"`
	Miners       []MinerView `json:"miners"`
}

type DashboardState struct {
	TotalCount   int               `json:"total_count"`
	ActiveCount  int               `json:"active_count"`
	AlarmCount   int               `json:"alarm_count"`
	OfflineCount int               `json:"offline_count"`
	HotCount     int               `json:"hot_count"`
	PausedCount  int               `json:"paused_count"`
	ActiveVPNs   int               `json:"active_vpns"`
	TotalHashTH  float64           `json:"total_hash_th"`
	TotalPowerKW float64           `json:"total_power_kw"`
	Efficiency   float64           `json:"efficiency_j_th"`
	UpdatedAt    string            `json:"updated_at"`
	Thresholds   MonitorThresholds `json:"thresholds"`
	Logs         []string          `json:"logs"`
	Sites        []SiteGroupView   `json:"sites"`
}

type ParsedVPNInfo struct {
	RawConfig string `json:"raw_config"`
	Address   string `json:"address"`
	Endpoint  string `json:"endpoint"`
	PublicKey string `json:"public_key"`
}

type FarmService struct {
	app                 *application.App
	notifier            *notifications.NotificationService
	engine              *scanner.Engine
	router              *vpn.NetRouter
	push                *notify.PushManager
	mu                  sync.RWMutex
	scanMu              sync.Mutex
	vpns                []VPNProfileConfig
	sites               []SiteConfig
	thresholds          MonitorThresholds
	pushSettings        notify.PushSettings
	pollingSettings     PollingSettings
	vendorCreds         scanner.VendorCredentials
	pollingUpdatedCh    chan struct{}
	knownIPs            map[string][]string
	registry            map[string]WorkerRecord
	telemetry           map[string]scanner.MinerOutput
	failStreak          map[string]int
	lastLoggedPollErr   map[string]string
	logs                []string
	sitesPath           string
	vpnsPath            string
	thresholdsPath      string
	pushSettingsPath    string
	pollingSettingsPath string
	vendorCredsPath     string
	registryPath        string
	cancel              context.CancelFunc
}

func defaultVendorCredentials() scanner.VendorCredentials {
	return scanner.VendorCredentials{
		Bitmain:    scanner.CredPair{User: "root", Pass: "root"},
		Whatsminer: scanner.CredPair{User: "super", Pass: "super"},
		Vnish:      scanner.CredPair{User: "admin", Pass: "admin"},
	}
}

func NewFarmService(notifier *notifications.NotificationService) *FarmService {
	appDir := resolveAppDataDir()

	router := vpn.NewNetRouter()
	svc := &FarmService{
		notifier: notifier,
		engine:   scanner.NewEngine(router.DialForIP),
		router:   router,
		vpns:     make([]VPNProfileConfig, 0),
		sites:    make([]SiteConfig, 0),
		thresholds: MonitorThresholds{
			MinHashrateTH: 150,
			HotTempC:      60,
			AlarmTempC:    62,
		},
		pushSettings: notify.PushSettings{
			Enabled:          true,
			OfflineDelayMins: 5,
			CooldownMins:     15,
		},
		pollingSettings: PollingSettings{
			PollIntervalSec:  30,
			ScanIntervalMins: 5,
		},
		vendorCreds:         defaultVendorCredentials(),
		pollingUpdatedCh:    make(chan struct{}, 1),
		knownIPs:            make(map[string][]string),
		registry:            make(map[string]WorkerRecord),
		telemetry:           make(map[string]scanner.MinerOutput),
		failStreak:          make(map[string]int),
		lastLoggedPollErr:   make(map[string]string),
		logs:                make([]string, 0),
		sitesPath:           filepath.Join(appDir, "sites.json"),
		vpnsPath:            filepath.Join(appDir, "vpns.json"),
		thresholdsPath:      filepath.Join(appDir, "thresholds.json"),
		pushSettingsPath:    filepath.Join(appDir, "push_settings.json"),
		pollingSettingsPath: filepath.Join(appDir, "polling_settings.json"),
		vendorCredsPath:     filepath.Join(appDir, "vendor_creds.json"),
		registryPath:        filepath.Join(appDir, "workers_registry.json"),
	}
	svc.addLog("Каталог конфигурации: " + appDir)
	svc.loadFromDisk()
	svc.engine.SetVendorCredentials(svc.vendorCreds)
	return svc
}

func workerKey(siteID, worker string) string {
	return siteID + "::" + worker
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

func (s *FarmService) emitStateNow() {
	if s.app != nil {
		s.app.Event.Emit("farm:state", s.GetDashboardState())
	}
}

func (s *FarmService) addLog(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg)
	s.logs = append([]string{line}, s.logs...)
	if len(s.logs) > 200 {
		s.logs = s.logs[:200]
	}
}

func (s *FarmService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.app = application.Get()
	if s.notifier != nil {
		_, _ = s.notifier.RequestNotificationAuthorization()
	}

	s.mu.RLock()
	ps := s.pushSettings
	s.mu.RUnlock()

	cooldown := time.Duration(ps.CooldownMins) * time.Minute
	if cooldown <= 0 {
		cooldown = 15 * time.Minute
	}
	s.push = notify.NewPushManager(s.notifier, cooldown)
	s.push.UpdateSettings(ps)
	s.push.OnEmit = func(title, body, hexColor string) {
		if s.app != nil {
			s.app.Event.Emit("app:push_notification", map[string]string{
				"title": title,
				"body":  body,
				"color": hexColor,
			})
		}
	}

	if err := s.applyNetworkConfig(); err != nil {
		s.addLog(fmt.Sprintf("Ошибка инициализации VPN: %v", err))
	}

	loopCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel

	go s.backgroundLoop(loopCtx)
	return nil
}

func (s *FarmService) ServiceShutdown() error {
	if s.cancel != nil {
		s.cancel()
	}
	return nil
}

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

func (s *FarmService) healVPNIfStale() {
	healed := s.router.CheckAndHeal(15 * time.Second)
	if len(healed) > 0 {
		s.addLog(fmt.Sprintf("Авто-перепривязка UDP-сокета WG (LastHandshake > 15с): %v", healed))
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

func (s *FarmService) RemoveWorker(siteID, worker string) {
	s.mu.Lock()
	k := workerKey(siteID, worker)
	targetIP := worker
	if rec, ok := s.registry[k]; ok {
		if rec.LastIP != "" {
			targetIP = rec.LastIP
		}
		delete(s.telemetry, rec.LastIP)
		delete(s.failStreak, rec.LastIP)
		delete(s.lastLoggedPollErr, rec.LastIP)
		delete(s.registry, k)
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

func (s *FarmService) GetDashboardState() DashboardState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	th := s.thresholds
	dash := DashboardState{
		UpdatedAt:  time.Now().Format("15:04:05"),
		Thresholds: th,
		Logs:       make([]string, 0, len(s.logs)),
		Sites:      make([]SiteGroupView, 0, len(s.sites)),
	}
	dash.Logs = append(dash.Logs, s.logs...)

	for _, vp := range s.vpns {
		if vp.Enabled && s.router.GetProfileStatus(vp.ID).Connected {
			dash.ActiveVPNs++
		}
	}

	for _, site := range s.sites {
		if !site.Enabled {
			continue
		}

		vpnConn, vpnLabel, vpnIP := s.router.ResolveSiteVPN(vpn.SiteRoute{
			ID:           site.ID,
			Name:         site.Name,
			CIDR:         site.CIDR,
			Enabled:      site.Enabled,
			VPNMode:      site.VPNMode,
			VPNProfileID: site.VPNProfileID,
		})

		group := SiteGroupView{
			ID:           site.ID,
			Name:         site.Name,
			VPNLabel:     vpnLabel,
			VPNIP:        vpnIP,
			CIDR:         site.CIDR,
			VPNConnected: vpnConn,
			UseVPN:       site.VPNMode != "direct" && (vpnLabel != "" || site.VPNMode == "profile"),
			Miners:       make([]MinerView, 0),
		}

		seenWorkers := make(map[string]bool)
		seenIPs := make(map[string]bool)

		for _, rec := range s.registry {
			if rec.SiteID != site.ID {
				continue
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
			var apiVer, macStr, lastErrStr string

			makeName := rec.Make
			modelName := rec.Model
			fwName := rec.Firmware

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
				macStr = t.MAC
				if t.Make != "" {
					makeName = t.Make
				}
				if t.Model != "" {
					modelName = t.Model
				}
				if t.Firmware != "" {
					fwName = t.Firmware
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

			seenWorkers[rec.Worker] = true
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
			if seenWorkers[wName] {
				continue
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
	return dash
}

func (s *FarmService) ControlMiner(ip string, action string) error {
	user, pass, makeName, fw := s.findMinerContext(ip)
	s.addLog(fmt.Sprintf("Команда %s -> %s", action, ip))
	if err := s.engine.ExecuteAction(ip, user, pass, makeName, fw, action); err != nil {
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
			user, pass, makeName, fw := s.findMinerContext(ip)
			_ = s.engine.ExecuteAction(ip, user, pass, makeName, fw, action)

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
			user, pass, makeName, fw := s.findMinerContext(m.IP)
			_ = s.engine.ExecuteAction(m.IP, user, pass, makeName, fw, action)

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

func (s *FarmService) findMinerContext(ip string) (user, pass, makeName, firmware string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if t, ok := s.telemetry[ip]; ok {
		makeName = t.Make
		firmware = t.Firmware
		for _, st := range s.sites {
			if st.ID == t.SiteID {
				return st.User, st.Pass, makeName, firmware
			}
		}
	}
	for _, rec := range s.registry {
		if rec.LastIP == ip {
			makeName = rec.Make
			firmware = rec.Firmware
			for _, st := range s.sites {
				if st.ID == rec.SiteID {
					return st.User, st.Pass, makeName, firmware
				}
			}
		}
	}
	return "", "", makeName, firmware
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
