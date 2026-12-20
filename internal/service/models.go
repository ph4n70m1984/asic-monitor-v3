package service

type MonitorThresholds struct {
	MinHashrateTH float64 `json:"min_hashrate_th"`
	HotTempC      float64 `json:"hot_temp_c"`
	AlarmTempC    float64 `json:"alarm_temp_c"`
}

type PollingSettings struct {
	PollIntervalSec  int  `json:"poll_interval_sec"`
	ScanIntervalMins int  `json:"scan_interval_mins"`
	DutyMode         bool `json:"duty_mode"`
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
	VPNMode      string `json:"vpn_mode"` // direct | auto | profile | server
	VPNProfileID string `json:"vpn_profile_id"`
	ServerURL    string `json:"server_url,omitempty"`
	SiteTag      string `json:"site_tag,omitempty"`
	APIKey       string `json:"api_key,omitempty"`
	UseVPN       bool   `json:"use_vpn,omitempty"`
	VPNLabel     string `json:"vpn_label,omitempty"`
	WgConfigRaw  string `json:"wg_config_raw,omitempty"`
}

type WorkerRecord struct {
	Key          string `json:"key"`
	SiteID       string `json:"site_id"`
	MAC          string `json:"mac,omitempty"`
	Worker       string `json:"worker"`
	LastIP       string `json:"last_ip"`
	Make         string `json:"make"`
	Model        string `json:"model"`
	Firmware     string `json:"firmware"`
	PoolURL      string `json:"pool_url,omitempty"`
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
	PoolURL       string  `json:"pool_url,omitempty"`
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
	ID                    string      `json:"id"`
	Name                  string      `json:"name"`
	VPNLabel              string      `json:"vpn_label"`
	VPNIP                 string      `json:"vpn_ip"`
	CIDR                  string      `json:"cidr"`
	VPNConnected          bool        `json:"vpn_connected"`
	UseVPN                bool        `json:"use_vpn"`
	UpdatedUnix           int64       `json:"updated_unix"`
	IsStale               bool        `json:"is_stale"`
	StaleReason           string      `json:"stale_reason,omitempty"`
	WhitelistCheckEnabled bool        `json:"whitelist_check_enabled"`
	WhitelistActive       bool        `json:"whitelist_active"`
	WhitelistCheckedUnix  int64       `json:"whitelist_checked_unix,omitempty"`
	WhitelistDetail       string      `json:"whitelist_detail,omitempty"`
	TotalCount            int         `json:"total_count"`
	ActiveCount           int         `json:"active_count"`
	AlarmCount            int         `json:"alarm_count"`
	OfflineCount          int         `json:"offline_count"`
	HotCount              int         `json:"hot_count"`
	PausedCount           int         `json:"paused_count"`
	TotalKW               float64     `json:"total_kw"`
	TotalPH               float64     `json:"total_ph"`
	Miners                []MinerView `json:"miners"`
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
	UpdatedUnix  int64             `json:"updated_unix"`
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
