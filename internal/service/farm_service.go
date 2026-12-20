package service

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"asic-monitor/internal/notify"
	"asic-monitor/internal/plugins"
	"asic-monitor/internal/scanner"
	"asic-monitor/internal/vpn"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

type siteWhitelistState struct {
	CheckEnabled bool
	Active       bool
	CheckedUnix  int64
	Detail       string
	Seen         bool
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
	wlState             map[string]siteWhitelistState // key: site.ID
	logs                []string
	sitesPath           string
	vpnsPath            string
	thresholdsPath      string
	pushSettingsPath    string
	pollingSettingsPath string
	vendorCredsPath     string
	registryPath        string
	pluginsPath         string
	pluginStates        map[string]bool
	pluginConfigs       map[string]map[string]any
	pluginMgr           *plugins.Manager
	powerRelay          *plugins.PowerRelayPlugin
	lastEmitUnix        int64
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
		wlState:             make(map[string]siteWhitelistState),
		logs:                make([]string, 0),
		sitesPath:           filepath.Join(appDir, "sites.json"),
		vpnsPath:            filepath.Join(appDir, "vpns.json"),
		thresholdsPath:      filepath.Join(appDir, "thresholds.json"),
		pushSettingsPath:    filepath.Join(appDir, "push_settings.json"),
		pollingSettingsPath: filepath.Join(appDir, "polling_settings.json"),
		vendorCredsPath:     filepath.Join(appDir, "vendor_creds.json"),
		registryPath:        filepath.Join(appDir, "workers_registry.json"),
		pluginsPath:         filepath.Join(appDir, "plugins.json"),
		pluginStates:        make(map[string]bool),
		pluginConfigs:       make(map[string]map[string]any),
	}
	svc.addLog("Каталог конфигурации: " + appDir)
	svc.loadFromDisk()
	svc.engine.SetVendorCredentials(svc.vendorCreds)
	return svc
}

func workerKey(siteID, worker string) string {
	return siteID + "::" + worker
}

func (s *FarmService) emitStateNow() {
	if s.app == nil {
		return
	}
	now := time.Now().UnixMilli()
	s.mu.Lock()
	if now-s.lastEmitUnix < 1500 {
		s.mu.Unlock()
		return
	}
	s.lastEmitUnix = now
	s.mu.Unlock()

	s.app.Event.Emit("farm:state", s.GetDashboardState())
}

func (s *FarmService) emitStateForce() {
	if s.app == nil {
		return
	}
	s.mu.Lock()
	s.lastEmitUnix = time.Now().UnixMilli()
	s.mu.Unlock()

	s.app.Event.Emit("farm:state", s.GetDashboardState())
}

func (s *FarmService) addLog(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	line := fmt.Sprintf("[%s] %s", time.Now().UTC().Format("15:04:05"), msg)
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
		// Нативный десктопный пуш для Linux (на Android/Windows/macOS игнорируется)
		_ = notify.SendDesktopNotification(title, body, hexColor)
	}

	if err := s.applyNetworkConfig(); err != nil {
		s.addLog(fmt.Sprintf("Ошибка инициализации VPN: %v", err))
	}

	loopCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel

	// Инициализация и регистрация плагинов
	s.pluginMgr = plugins.NewManager(
		loopCtx,
		&pluginHostAdapter{svc: s},
		func(states map[string]bool, configs map[string]map[string]any) {
			s.mu.Lock()
			s.pluginStates = states
			s.pluginConfigs = configs
			s.savePluginsLocked()
			s.mu.Unlock()
		},
	)

	s.mu.RLock()
	psEnabled := s.pluginStates["power-scheduler"]
	psCfg := s.pluginConfigs["power-scheduler"]
	arEnabled := s.pluginStates["auto-reboot"]
	arCfg := s.pluginConfigs["auto-reboot"]
	pgEnabled := s.pluginStates["pool-guard"]
	pgCfg := s.pluginConfigs["pool-guard"]
	prEnabled := s.pluginStates["power-relay"]
	prCfg := s.pluginConfigs["power-relay"]
	s.mu.RUnlock()

	s.pluginMgr.Register(
		plugins.NewPowerScheduler(),
		psEnabled,
		psCfg,
	)
	s.pluginMgr.Register(
		plugins.NewAutoReboot(),
		arEnabled,
		arCfg,
	)
	s.pluginMgr.Register(
		plugins.NewPoolGuard(),
		pgEnabled,
		pgCfg,
	)

	s.powerRelay = plugins.NewPowerRelay()
	s.pluginMgr.Register(
		s.powerRelay,
		prEnabled,
		prCfg,
	)

	s.addLog(fmt.Sprintf("Плагинов зарегистрировано: %d", len(s.pluginMgr.ListManifests())))

	go s.backgroundLoop(loopCtx)
	return nil
}

func (s *FarmService) ServiceShutdown() error {
	if s.cancel != nil {
		s.cancel()
	}
	return nil
}
