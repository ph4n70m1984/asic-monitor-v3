use serde::{Deserialize, Serialize};
use std::collections::HashMap;

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct MetricPoint {
    pub ts: i64,
    pub hash_th: f64,
    pub power_kw: f64,
    pub max_temp_c: f64,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct ScanProgressEvent {
    pub site_id: String,
    pub site_name: String,
    /// "scanning" | "polling" | "done" | "error"
    pub phase: String,
    pub done: usize,
    pub total: usize,
    pub message: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct MonitorThresholds {
    pub min_hashrate_th: f64,
    pub hot_temp_c: f64,
    pub alarm_temp_c: f64,
}

impl Default for MonitorThresholds {
    fn default() -> Self {
        Self {
            min_hashrate_th: 75.0,
            hot_temp_c: 75.0,
            alarm_temp_c: 82.0,
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct ThresholdProfile {
    pub id: String,
    pub name: String,
    /// "air" | "hydro" | "immersion"
    pub cooling: String,
    /// Подстроки модели через запятую, например: "hydro,hyd,m53,m63"
    pub model_match: String,
    pub min_hashrate_th: f64,
    pub hot_temp_c: f64,
    pub alarm_temp_c: f64,
    pub alarm_on_missing_board: bool,
}

impl Default for ThresholdProfile {
    fn default() -> Self {
        Self {
            id: String::new(),
            name: String::new(),
            cooling: "air".into(),
            model_match: String::new(),
            min_hashrate_th: 75.0,
            hot_temp_c: 75.0,
            alarm_temp_c: 82.0,
            alarm_on_missing_board: true,
        }
    }
}

pub fn default_threshold_profiles() -> Vec<ThresholdProfile> {
    vec![
        ThresholdProfile {
            id: "hydro_default".into(),
            name: "Гидро (общий)".into(),
            cooling: "hydro".into(),
            model_match: "hydro,hyd,m53,m63,m33".into(),
            min_hashrate_th: 200.0,
            hot_temp_c: 62.0,
            alarm_temp_c: 70.0,
            alarm_on_missing_board: true,
        },
        ThresholdProfile {
            id: "air_default".into(),
            name: "Воздух (общий)".into(),
            cooling: "air".into(),
            model_match: "".into(),
            min_hashrate_th: 75.0,
            hot_temp_c: 75.0,
            alarm_temp_c: 82.0,
            alarm_on_missing_board: true,
        },
    ]
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct MinerOverride {
    /// mac (в нижнем регистре) или ip
    pub target: String,
    pub profile_id: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct PollingSettings {
    pub poll_interval_sec: u64,
    pub scan_interval_mins: u64,
    pub scan_concurrency: usize,
    pub update_check_mins: u64,
    pub duty_mode: bool,
}

impl Default for PollingSettings {
    fn default() -> Self {
        Self {
            poll_interval_sec: 30,
            scan_interval_mins: 5,
            scan_concurrency: 4,
            update_check_mins: 60,
            duty_mode: false,
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct PushSettings {
    pub enabled: bool,
    #[serde(alias = "offlineDelayMins")]
    pub offline_delay_mins: u64,
    #[serde(alias = "cooldownMins")]
    pub cooldown_mins: u64,
}

impl Default for PushSettings {
    fn default() -> Self {
        Self {
            enabled: true,
            offline_delay_mins: 5,
            cooldown_mins: 15,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct CredPair {
    pub user: String,
    pub pass: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct VendorCredentials {
    pub bitmain: CredPair,
    pub whatsminer: CredPair,
    pub vnish: CredPair,
}

impl Default for VendorCredentials {
    fn default() -> Self {
        Self {
            bitmain: CredPair {
                user: "root".into(),
                pass: "root".into(),
            },
            whatsminer: CredPair {
                user: "super".into(),
                pass: "super".into(),
            },
            vnish: CredPair {
                user: "admin".into(),
                pass: "admin".into(),
            },
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct VPNProfileConfig {
    pub id: String,
    pub name: String,
    pub enabled: bool,
    pub wg_config_raw: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct SiteConfig {
    pub id: String,
    pub name: String,
    pub cidr: String,
    pub user: String,
    pub pass: String,
    pub enabled: bool,
    /// server (agent + relay) | local (direct subnet scan)
    pub vpn_mode: String,
    pub vpn_profile_id: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub server_url: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub site_tag: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub api_key: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct WorkerRecord {
    pub key: String,
    pub site_id: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub mac: String,
    pub worker: String,
    pub last_ip: String,
    pub make: String,
    pub model: String,
    pub firmware: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub pool_url: String,
    pub last_seen_unix: i64,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct MinerView {
    pub ip: String,
    pub site_id: String,
    pub worker: String,
    pub model: String,
    pub make: String,
    pub firmware: String,
    pub api_version: String,
    pub mac: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub pool_url: String,
    pub hashrate_th: f64,
    pub min_chip_temp: f64,
    pub max_chip_temp: f64,
    pub power_w: f64,
    pub fan_rpms: Vec<i32>,
    pub active_boards: i32,
    pub total_boards: i32,
    pub board_statuses: Vec<bool>,
    pub uptime_sec: i64,
    pub last_seen_unix: i64,
    pub is_mining: bool,
    pub is_alarm: bool,
    pub is_hot: bool,
    pub online: bool,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub profile_id: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub profile_name: String,
    pub cooling: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub last_error: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct SiteGroupView {
    pub id: String,
    pub name: String,
    pub vpn_mode: String,
    pub updated_unix: i64,
    pub is_stale: bool,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub stale_reason: String,
    pub whitelist_check_enabled: bool,
    pub whitelist_active: bool,
    pub whitelist_checked_unix: i64,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub whitelist_detail: String,
    pub total_count: usize,
    pub active_count: usize,
    pub alarm_count: usize,
    pub offline_count: usize,
    pub hot_count: usize,
    pub paused_count: usize,
    pub total_kw: f64,
    pub total_ph: f64,
    pub history: Vec<MetricPoint>,
    pub miners: Vec<MinerView>,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct DashboardState {
    pub total_count: usize,
    pub active_count: usize,
    pub alarm_count: usize,
    pub offline_count: usize,
    pub hot_count: usize,
    pub paused_count: usize,
    pub total_hash_th: f64,
    pub total_power_kw: f64,
    pub efficiency_j_th: f64,
    pub updated_at: String,
    pub updated_unix: i64,
    pub thresholds: MonitorThresholds,
    pub threshold_profiles: Vec<ThresholdProfile>,
    pub history: Vec<MetricPoint>,
    pub logs: Vec<String>,
    pub sites: Vec<SiteGroupView>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct ConfigBackup {
    pub version: u32,
    pub thresholds: MonitorThresholds,
    pub threshold_profiles: Vec<ThresholdProfile>,
    pub miner_overrides: Vec<MinerOverride>,
    pub polling: PollingSettings,
    pub push_settings: PushSettings,
    pub vendor_credentials: VendorCredentials,
    pub vpn_profiles: Vec<VPNProfileConfig>,
    pub sites: Vec<SiteConfig>,
    #[serde(skip_serializing_if = "HashMap::is_empty")]
    pub plugin_states: HashMap<String, bool>,
    #[serde(skip_serializing_if = "HashMap::is_empty")]
    pub plugin_configs: HashMap<String, serde_json::Value>,
}

impl Default for ConfigBackup {
    fn default() -> Self {
        Self {
            version: 2,
            thresholds: MonitorThresholds::default(),
            threshold_profiles: default_threshold_profiles(),
            miner_overrides: Vec::new(),
            polling: PollingSettings::default(),
            push_settings: PushSettings::default(),
            vendor_credentials: VendorCredentials::default(),
            vpn_profiles: Vec::new(),
            sites: Vec::new(),
            plugin_states: HashMap::new(),
            plugin_configs: HashMap::new(),
        }
    }
}

impl ConfigBackup {
    pub fn normalize(&mut self) {
        if self.polling.poll_interval_sec < 5 {
            self.polling.poll_interval_sec = 30;
        }
        if self.polling.scan_interval_mins < 1 {
            self.polling.scan_interval_mins = 5;
        }
        if self.polling.scan_concurrency == 0 {
            self.polling.scan_concurrency = 4;
        }
        if self.polling.scan_concurrency > 64 {
            self.polling.scan_concurrency = 64;
        }
        if self.polling.update_check_mins < 5 {
            self.polling.update_check_mins = 60;
        }
        if self.push_settings.cooldown_mins == 0 {
            self.push_settings.cooldown_mins = 15;
        }
        if self.thresholds.hot_temp_c <= 0.0 {
            self.thresholds.hot_temp_c = 75.0;
        }
        if self.thresholds.alarm_temp_c <= 0.0 {
            self.thresholds.alarm_temp_c = 82.0;
        }
        if self.thresholds.min_hashrate_th < 0.0 {
            self.thresholds.min_hashrate_th = 0.0;
        }
        if self.threshold_profiles.is_empty() {
            self.threshold_profiles = default_threshold_profiles();
        }
    }
}