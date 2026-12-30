mod commands;
mod models;
mod plugins;
mod relay;
mod scanner;
mod storage;

use crate::models::{
    ConfigBackup, DashboardState, MetricPoint, MinerView, ScanProgressEvent, SiteGroupView,
    WorkerRecord,
};
use crate::relay::{MinerOutput, RelayClient, RelaySiteSnapshot};
use chrono::Local;
use std::collections::{HashMap, HashSet, VecDeque};
use std::path::PathBuf;
use std::sync::Arc;
use std::time::{Duration, SystemTime, UNIX_EPOCH};
use tauri::{AppHandle, Emitter, Manager};
use tauri_plugin_notification::NotificationExt;
use tokio::sync::RwLock;

const AGENT_STALE_SEC: i64 = 180;
const MAX_HISTORY_POINTS: usize = 240;

#[derive(Default, Clone)]
pub struct SiteWhitelistState {
    pub check_enabled: bool,
    pub active: bool,
    pub checked_unix: i64,
    pub detail: String,
}

#[derive(Default, Clone)]
pub struct MinerNotifyState {
    pub offline_since: Option<i64>,
    pub last_notified_unix: i64,
}

struct ResolvedThresholds {
    profile_id: String,
    profile_name: String,
    cooling: String,
    min_hashrate_th: f64,
    hot_temp_c: f64,
    alarm_temp_c: f64,
    alarm_on_missing_board: bool,
}

fn migrate_legacy_config_if_needed(target_path: &PathBuf) {
    if target_path.exists() {
        return;
    }

    let mut candidates: Vec<PathBuf> = Vec::new();

    if let Ok(appdata) = std::env::var("APPDATA") {
        let base = PathBuf::from(appdata);
        candidates.push(base.join("asic-monitor").join("config.json"));
        candidates.push(base.join("AsicMonitor").join("config.json"));
        candidates.push(base.join("AsicMonitorV3").join("config.json"));
    }

    if let Ok(exe) = std::env::current_exe() {
        if let Some(dir) = exe.parent() {
            candidates.push(dir.join("config.json"));
        }
    }

    for src in candidates {
        if src.exists() {
            if let Ok(raw) = std::fs::read_to_string(&src) {
                if let Ok(mut cfg) = serde_json::from_str::<ConfigBackup>(&raw) {
                    cfg.normalize();
                    let _ = storage::write_json_file(target_path, &cfg);
                    break;
                }
            }
        }
    }
}

fn resolve_profile(cfg: &ConfigBackup, rec: &WorkerRecord) -> ResolvedThresholds {
    // 1. Персональный override по MAC или IP
    if let Some(ov) = cfg.miner_overrides.iter().find(|o| {
        (!rec.mac.is_empty() && o.target.eq_ignore_ascii_case(&rec.mac))
            || (!rec.last_ip.is_empty() && o.target == rec.last_ip)
    }) {
        if let Some(p) = cfg.threshold_profiles.iter().find(|p| p.id == ov.profile_id) {
            return ResolvedThresholds {
                profile_id: p.id.clone(),
                profile_name: p.name.clone(),
                cooling: p.cooling.clone(),
                min_hashrate_th: p.min_hashrate_th,
                hot_temp_c: p.hot_temp_c,
                alarm_temp_c: p.alarm_temp_c,
                alarm_on_missing_board: p.alarm_on_missing_board,
            };
        }
    }

    // 2. Автоподбор по подстрокам модели (сначала специфичные/непустые model_match)
    let model_low = rec.model.to_lowercase();
    for p in &cfg.threshold_profiles {
        let matched = p
            .model_match
            .split(',')
            .map(|s| s.trim().to_lowercase())
            .filter(|s| !s.is_empty())
            .any(|pat| model_low.contains(&pat));
        if matched {
            return ResolvedThresholds {
                profile_id: p.id.clone(),
                profile_name: p.name.clone(),
                cooling: p.cooling.clone(),
                min_hashrate_th: p.min_hashrate_th,
                hot_temp_c: p.hot_temp_c,
                alarm_temp_c: p.alarm_temp_c,
                alarm_on_missing_board: p.alarm_on_missing_board,
            };
        }
    }

    // 3. Глобальный fallback
    ResolvedThresholds {
        profile_id: String::new(),
        profile_name: "По умолчанию".into(),
        cooling: "air".into(),
        min_hashrate_th: cfg.thresholds.min_hashrate_th,
        hot_temp_c: cfg.thresholds.hot_temp_c,
        alarm_temp_c: cfg.thresholds.alarm_temp_c,
        alarm_on_missing_board: true,
    }
}

pub struct AppState {
    pub config_path: PathBuf,
    pub registry_path: PathBuf,
    pub relay: RelayClient,
    pub engine: scanner::Engine,
    pub plugins: plugins::PluginEngine,
    pub config: RwLock<ConfigBackup>,
    pub registry: RwLock<HashMap<String, WorkerRecord>>,
    pub telemetry: RwLock<HashMap<String, MinerOutput>>,
    pub wl_state: RwLock<HashMap<String, SiteWhitelistState>>,
    pub known_ips: RwLock<HashMap<String, (i64, Vec<String>)>>,
    pub notify_state: RwLock<HashMap<String, MinerNotifyState>>,
    pub fleet_history: RwLock<VecDeque<MetricPoint>>,
    pub site_history: RwLock<HashMap<String, VecDeque<MetricPoint>>>,
    pub logs: RwLock<Vec<String>>,
}

impl AppState {
    pub fn load(app_dir: PathBuf) -> Self {
        let config_path = app_dir.join("config.json");
        let registry_path = app_dir.join("workers_registry.json");

        migrate_legacy_config_if_needed(&config_path);

        let mut config = storage::load_config(&config_path).unwrap_or_default();
        config.normalize();
        let registry = storage::load_registry(&registry_path);

        Self {
            config_path,
            registry_path,
            relay: RelayClient::new(),
            engine: scanner::Engine::new(),
            plugins: plugins::PluginEngine::new(),
            config: RwLock::new(config),
            registry: RwLock::new(registry),
            telemetry: RwLock::new(HashMap::new()),
            wl_state: RwLock::new(HashMap::new()),
            known_ips: RwLock::new(HashMap::new()),
            notify_state: RwLock::new(HashMap::new()),
            fleet_history: RwLock::new(VecDeque::with_capacity(MAX_HISTORY_POINTS)),
            site_history: RwLock::new(HashMap::new()),
            logs: RwLock::new(Vec::new()),
        }
    }

    pub async fn add_log(&self, msg: String) {
        let ts = Local::now().format("%H:%M:%S");
        let mut logs = self.logs.write().await;
        logs.insert(0, format!("[{ts}] {msg}"));
        if logs.len() > 200 {
            logs.truncate(200);
        }
    }

    pub async fn control_miner_internal(
        &self,
        site_id: &str,
        ip: &str,
        action: &str,
    ) -> Result<(), String> {
        let site = {
            let cfg = self.config.read().await;
            cfg.sites
                .iter()
                .find(|s| s.id == site_id)
                .cloned()
                .ok_or_else(|| format!("Площадка {site_id} не найдена"))?
        };

        if site.vpn_mode == "local" {
            let (make_name, firmware) = {
                let tel = self.telemetry.read().await;
                tel.get(ip)
                    .map(|m| (m.make.clone(), m.firmware.clone()))
                    .unwrap_or_default()
            };
            self.engine
                .execute_action(ip, &site.user, &site.pass, &make_name, &firmware, action)
                .await
                .map_err(|e| e.to_string())
        } else {
            let req = crate::relay::RelayCommandRequest {
                ip: ip.to_string(),
                action: action.to_string(),
                pools: None,
                restart: None,
                relay: None,
            };
            self.relay
                .send_command(&site, &req)
                .await
                .map(|_| ())
                .map_err(|e| e.to_string())
        }
    }

    pub async fn poll_all_sites(self: &Arc<Self>, app: &AppHandle) {
        let (sites, creds, scan_interval_sec, scan_concurrency) = {
            let cfg = self.config.read().await;
            let sites = cfg
                .sites
                .iter()
                .filter(|s| s.enabled)
                .cloned()
                .collect::<Vec<_>>();
            let scan_secs = (cfg.polling.scan_interval_mins.max(1) * 60) as i64;
            let conc = cfg.polling.scan_concurrency.clamp(1, 64);
            (sites, cfg.vendor_credentials.clone(), scan_secs, conc)
        };

        self.engine.set_vendor_credentials(creds).await;

        let now_unix = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .map(|d| d.as_secs() as i64)
            .unwrap_or(0);

        let known_snapshot = self.known_ips.read().await.clone();

        let mut handles = Vec::with_capacity(sites.len());
        for site in sites {
            let client = self.relay.clone();
            let engine = self.engine.clone();
            let cached_entry = known_snapshot.get(&site.id).cloned();
            let app_clone = app.clone();

            handles.push(tokio::spawn(async move {
                if site.vpn_mode == "local" {
                    let (need_scan, cached_ips) = match cached_entry {
                        Some((last_ts, ips))
                            if !ips.is_empty() && (now_unix - last_ts) < scan_interval_sec =>
                        {
                            (false, ips)
                        }
                        _ => (true, Vec::new()),
                    };

                    let cb_site_id = site.id.clone();
                    let cb_site_name = site.name.clone();
                    let cb_cidr = site.cidr.clone();
                    let cb_app = app_clone.clone();
                    let progress_cb = move |phase: &str, done: usize, total: usize| {
                        let message = if phase == "scanning" {
                            format!("Сканирование {}...", cb_cidr)
                        } else {
                            format!("Опрос устройств...")
                        };
                        let _ = cb_app.emit(
                            "farm:scan_progress",
                            ScanProgressEvent {
                                site_id: cb_site_id.clone(),
                                site_name: cb_site_name.clone(),
                                phase: phase.to_string(),
                                done,
                                total,
                                message,
                            },
                        );
                    };

                    let res = engine
                        .scan_and_poll_site(&site, &cached_ips, scan_concurrency, Some(&progress_cb))
                        .await;

                    let (phase, found) = match &res {
                        Ok(snap) => ("done", snap.miners.len()),
                        Err(_) => ("error", 0),
                    };
                    let _ = app_clone.emit(
                        "farm:scan_progress",
                        ScanProgressEvent {
                            site_id: site.id.clone(),
                            site_name: site.name.clone(),
                            phase: phase.into(),
                            done: found,
                            total: found,
                            message: if phase == "done" {
                                format!("Готово: {found} устр.")
                            } else {
                                "Ошибка сканирования".into()
                            },
                        },
                    );

                    (site, res, need_scan)
                } else {
                    let res = client.fetch_snapshot(&site).await;
                    (site, res, false)
                }
            }));
        }

        let mut registry_dirty = false;

        for h in handles {
            let Ok((site, res, did_scan)) = h.await else {
                continue;
            };
            match res {
                Ok(snap) => {
                    if site.vpn_mode == "local" && did_scan {
                        let discovered: Vec<String> = snap
                            .miners
                            .iter()
                            .filter(|m| !m.ip.is_empty())
                            .map(|m| m.ip.clone())
                            .collect();
                        if !discovered.is_empty() {
                            self.known_ips
                                .write()
                                .await
                                .insert(site.id.clone(), (now_unix, discovered.clone()));
                            self.add_log(format!(
                                "[{}] Local Scan: найдено устройств {}",
                                site.name,
                                discovered.len()
                            ))
                            .await;
                        }
                    }

                    if self.apply_snapshot(&site.id, snap, now_unix).await {
                        registry_dirty = true;
                    }
                }
                Err(e) => {
                    let src = if site.vpn_mode == "local" {
                        "Local Scan"
                    } else {
                        "Relay API"
                    };
                    self.add_log(format!("[{}] {src}: {e}", site.name)).await;
                }
            }
        }

        if registry_dirty {
            let reg = self.registry.read().await.clone();
            let _ = storage::write_json_file(&self.registry_path, &reg);
        }

        let dash = self.build_dashboard_state().await;
        self.record_history(&dash).await;
        let dash = self.build_dashboard_state().await;
        self.check_offline_notifications(app, &dash).await;
        self.plugins.on_dashboard_update(app, self, &dash).await;
        let _ = app.emit("farm:state", &dash);
    }

    async fn record_history(&self, dash: &DashboardState) {
        let mut max_fleet_temp = 0.0_f64;
        let mut sh = self.site_history.write().await;

        for s in &dash.sites {
            let max_t = s
                .miners
                .iter()
                .filter(|m| m.online)
                .map(|m| m.max_chip_temp)
                .fold(0.0_f64, f64::max);

            if max_t > max_fleet_temp {
                max_fleet_temp = max_t;
            }

            let buf = sh
                .entry(s.id.clone())
                .or_insert_with(|| VecDeque::with_capacity(MAX_HISTORY_POINTS));
            buf.push_back(MetricPoint {
                ts: dash.updated_unix,
                hash_th: s.total_ph * 1000.0,
                power_kw: s.total_kw,
                max_temp_c: max_t,
            });
            if buf.len() > MAX_HISTORY_POINTS {
                buf.pop_front();
            }
        }
        drop(sh);

        let mut fh = self.fleet_history.write().await;
        fh.push_back(MetricPoint {
            ts: dash.updated_unix,
            hash_th: dash.total_hash_th,
            power_kw: dash.total_power_kw,
            max_temp_c: max_fleet_temp,
        });
        if fh.len() > MAX_HISTORY_POINTS {
            fh.pop_front();
        }
    }

    async fn check_offline_notifications(&self, app: &AppHandle, dash: &DashboardState) {
        let push = self.config.read().await.push_settings.clone();
        if !push.enabled {
            return;
        }

        let delay_sec = (push.offline_delay_mins as i64) * 60;
        let cooldown_sec = (push.cooldown_mins.max(1) as i64) * 60;
        let now_unix = dash.updated_unix;

        let mut ns = self.notify_state.write().await;
        let mut to_notify: Vec<(String, String, i64)> = Vec::new();

        for site in &dash.sites {
            for m in &site.miners {
                let key = format!("{}::{}", site.id, m.ip);
                let entry = ns.entry(key).or_default();

                if !m.online {
                    let since = *entry.offline_since.get_or_insert(now_unix);
                    let down_for = now_unix - since;
                    let since_last = now_unix - entry.last_notified_unix;

                    if down_for >= delay_sec && since_last >= cooldown_sec {
                        entry.last_notified_unix = now_unix;
                        let label = if m.worker.is_empty() {
                            m.ip.clone()
                        } else {
                            format!("{} ({})", m.worker, m.ip)
                        };
                        to_notify.push((site.name.clone(), label, down_for / 60));
                    }
                } else {
                    entry.offline_since = None;
                }
            }
        }
        drop(ns);

        for (site_name, miner_label, mins) in to_notify {
            let title = format!("ASIC оффлайн: {site_name}");
            let body = if mins > 0 {
                format!("{miner_label} недоступен уже {mins} мин")
            } else {
                format!("{miner_label} ушёл в оффлайн")
            };
            let _ = app.notification().builder().title(title).body(body).show();
        }
    }

    async fn apply_snapshot(
        &self,
        site_id: &str,
        snap: RelaySiteSnapshot,
        fallback_unix: i64,
    ) -> bool {
        let ts = if snap.updated_unix > 0 {
            snap.updated_unix
        } else {
            fallback_unix
        };

        let mut dirty = false;
        {
            let mut tel = self.telemetry.write().await;
            let mut reg = self.registry.write().await;

            for mut m in snap.miners {
                if m.ip.is_empty() {
                    continue;
                }
                m.site_id = site_id.to_string();

                if m.online {
                    let worker = if m.worker_short.is_empty() {
                        m.ip.clone()
                    } else {
                        m.worker_short.clone()
                    };
                    let mac_norm = m.mac.trim().to_lowercase();
                    let ip_key = format!("{site_id}::ip::{}", m.ip);
                    let key = if !mac_norm.is_empty() {
                        reg.remove(&ip_key);
                        format!("{site_id}::mac::{mac_norm}")
                    } else {
                        ip_key
                    };

                    reg.insert(
                        key.clone(),
                        WorkerRecord {
                            key,
                            site_id: site_id.to_string(),
                            mac: mac_norm,
                            worker,
                            last_ip: m.ip.clone(),
                            make: m.make.clone(),
                            model: m.model.clone(),
                            firmware: m.firmware.clone(),
                            pool_url: m.pool_url.clone(),
                            last_seen_unix: ts,
                        },
                    );
                    dirty = true;
                }

                tel.insert(m.ip.clone(), m);
            }
        }

        let mut wl = self.wl_state.write().await;
        wl.insert(
            site_id.to_string(),
            SiteWhitelistState {
                check_enabled: snap.whitelist_check_enabled,
                active: snap.whitelist_active,
                checked_unix: snap.whitelist_checked_unix,
                detail: snap.whitelist_detail,
            },
        );
        dirty
    }

    pub async fn build_dashboard_state(&self) -> DashboardState {
        let cfg = self.config.read().await;
        let reg = self.registry.read().await;
        let tel = self.telemetry.read().await;
        let wl_map = self.wl_state.read().await;
        let fh = self.fleet_history.read().await;
        let sh = self.site_history.read().await;
        let logs = self.logs.read().await.clone();

        let now = Local::now();
        let now_unix = now.timestamp();

        let mut dash = DashboardState {
            updated_at: now.format("%H:%M:%S").to_string(),
            updated_unix: now_unix,
            thresholds: cfg.thresholds.clone(),
            threshold_profiles: cfg.threshold_profiles.clone(),
            history: fh.iter().cloned().collect(),
            logs,
            ..Default::default()
        };

        for site in cfg.sites.iter().filter(|s| s.enabled) {
            let mut group = SiteGroupView {
                id: site.id.clone(),
                name: site.name.clone(),
                vpn_mode: if site.vpn_mode == "local" {
                    "local".to_string()
                } else {
                    "server".to_string()
                },
                ..Default::default()
            };

            let mut seen_ips = HashSet::new();
            let mut last_updated = 0i64;

            for rec in reg.values().filter(|r| r.site_id == site.id) {
                if rec.last_seen_unix > last_updated {
                    last_updated = rec.last_seen_unix;
                }
                let t_opt = tel.get(&rec.last_ip);
                let online = t_opt.map(|t| t.online).unwrap_or(false);

                let (
                    min_t,
                    max_t,
                    pwr,
                    fans,
                    boards,
                    active_b,
                    total_b,
                    uptime,
                    hr,
                    is_mining,
                    api_ver,
                    last_err,
                ) = if let Some(t) = t_opt {
                    if online {
                        let max_t = t.max_chip_temp.unwrap_or(0.0);
                        let min_t = t.min_chip_temp.unwrap_or(max_t);
                        (
                            min_t,
                            max_t,
                            t.wattage.unwrap_or(0.0),
                            t.fan_rpms.clone(),
                            t.board_statuses.clone(),
                            t.active_boards,
                            t.total_boards,
                            t.uptime_sec,
                            t.hashrate_th,
                            t.is_mining,
                            t.api_version.clone(),
                            String::new(),
                        )
                    } else {
                        (
                            0.0,
                            0.0,
                            0.0,
                            vec![],
                            vec![],
                            0,
                            0,
                            0,
                            0.0,
                            false,
                            String::new(),
                            t.last_error.clone(),
                        )
                    }
                } else {
                    (
                        0.0,
                        0.0,
                        0.0,
                        vec![],
                        vec![],
                        0,
                        0,
                        0,
                        0.0,
                        false,
                        String::new(),
                        String::new(),
                    )
                };

                let th = resolve_profile(&cfg, rec);
                let missing_board =
                    th.alarm_on_missing_board && total_b > 0 && active_b < total_b;
                let is_alarm = !online
                    || (is_mining && hr < th.min_hashrate_th)
                    || max_t > th.alarm_temp_c
                    || missing_board;
                let is_hot = online && max_t >= th.hot_temp_c;

                if !rec.last_ip.is_empty() {
                    seen_ips.insert(rec.last_ip.clone());
                }

                group.total_count += 1;
                dash.total_count += 1;
                if !online {
                    group.offline_count += 1;
                    dash.offline_count += 1;
                } else if is_mining && hr > 0.5 {
                    group.active_count += 1;
                    dash.active_count += 1;
                    group.total_ph += hr / 1000.0;
                    group.total_kw += pwr / 1000.0;
                    dash.total_hash_th += hr;
                    dash.total_power_kw += pwr / 1000.0;
                } else {
                    group.paused_count += 1;
                    dash.paused_count += 1;
                }
                if is_alarm {
                    group.alarm_count += 1;
                    dash.alarm_count += 1;
                }
                if is_hot {
                    group.hot_count += 1;
                    dash.hot_count += 1;
                }

                group.miners.push(MinerView {
                    ip: rec.last_ip.clone(),
                    site_id: site.id.clone(),
                    worker: rec.worker.clone(),
                    model: rec.model.clone(),
                    make: rec.make.clone(),
                    firmware: rec.firmware.clone(),
                    api_version: api_ver,
                    mac: rec.mac.clone(),
                    pool_url: rec.pool_url.clone(),
                    hashrate_th: hr,
                    min_chip_temp: min_t,
                    max_chip_temp: max_t,
                    power_w: pwr,
                    fan_rpms: fans,
                    active_boards: active_b,
                    total_boards: total_b,
                    board_statuses: boards,
                    uptime_sec: uptime,
                    last_seen_unix: rec.last_seen_unix,
                    is_mining,
                    is_alarm,
                    is_hot,
                    online,
                    profile_id: th.profile_id,
                    profile_name: th.profile_name,
                    cooling: th.cooling,
                    last_error: last_err,
                });
            }

            group.updated_unix = last_updated;
            if last_updated <= 0 {
                group.is_stale = true;
                group.stale_reason = if site.vpn_mode == "local" {
                    "нет данных (скан)".into()
                } else {
                    "нет данных на сервере".into()
                };
            } else if now_unix - last_updated > AGENT_STALE_SEC {
                group.is_stale = true;
                group.stale_reason =
                    format!("устарело ({} мин)", (now_unix - last_updated) / 60);
            }

            if let Some(wl) = wl_map.get(&site.id) {
                group.whitelist_check_enabled = wl.check_enabled;
                group.whitelist_active = wl.active;
                group.whitelist_checked_unix = wl.checked_unix;
                group.whitelist_detail = wl.detail.clone();
            }

            if let Some(buf) = sh.get(&site.id) {
                group.history = buf.iter().cloned().collect();
            }

            group.miners.sort_by(|a, b| {
                a.online
                    .cmp(&b.online)
                    .then_with(|| b.is_alarm.cmp(&a.is_alarm))
                    .then_with(|| b.is_hot.cmp(&a.is_hot))
                    .then_with(|| {
                        a.hashrate_th
                            .partial_cmp(&b.hashrate_th)
                            .unwrap_or(std::cmp::Ordering::Equal)
                    })
            });

            dash.sites.push(group);
        }

        if dash.total_hash_th > 0.0 {
            dash.efficiency_j_th = (dash.total_power_kw * 1000.0) / dash.total_hash_th;
        }
        dash
    }
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_opener::init())
        .plugin(tauri_plugin_notification::init())
        .plugin(tauri_plugin_updater::Builder::new().build())
        .plugin(tauri_plugin_process::init())
        .setup(|app| {
            let app_dir = app
                .path()
                .app_config_dir()
                .unwrap_or_else(|_| std::env::temp_dir().join("AsicMonitorV3"));
            let _ = std::fs::create_dir_all(&app_dir);

            let state = Arc::new(AppState::load(app_dir));
            app.manage(Arc::clone(&state));

            let handle = app.handle().clone();
            let bg_state = Arc::clone(&state);
            tauri::async_runtime::spawn(async move {
                loop {
                    bg_state.poll_all_sites(&handle).await;
                    let secs = bg_state.config.read().await.polling.poll_interval_sec.max(5);
                    tokio::time::sleep(Duration::from_secs(secs)).await;
                }
            });

            let sched_handle = app.handle().clone();
            let sched_state = Arc::clone(&state);
            tauri::async_runtime::spawn(async move {
                loop {
                    sched_state
                        .plugins
                        .tick_scheduler(&sched_handle, &sched_state)
                        .await;
                    tokio::time::sleep(Duration::from_secs(30)).await;
                }
            });

            Ok(())
        })
        .invoke_handler(tauri::generate_handler![
            commands::get_config,
            commands::export_config_json,
            commands::import_config_json,
            commands::get_dashboard_state,
            commands::trigger_poll_now,
            commands::rescan_site,
            commands::clear_logs,
            commands::save_sites,
            commands::save_thresholds,
            commands::save_threshold_profiles,
            commands::set_miner_profile_override,
            commands::set_bulk_miner_profile_override,
            commands::save_polling_settings,
            commands::save_push_settings,
            commands::save_vendor_credentials,
            commands::list_plugins,
            commands::save_plugins,
            commands::control_miner,
            commands::set_miner_pools,
            commands::get_command_status,
        ])
        .run(tauri::generate_context!())
        .expect("error while running tauri application");
}