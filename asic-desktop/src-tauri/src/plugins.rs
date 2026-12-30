use crate::models::DashboardState;
use crate::AppState;
use chrono::{FixedOffset, Utc};
use regex::Regex;
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use std::collections::HashMap;
use std::sync::Arc;
use std::time::{Duration, Instant};
use tauri::AppHandle;
use tauri_plugin_notification::NotificationExt;
use tokio::sync::RwLock;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct FieldOption {
    pub label: String,
    pub value: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct FieldSchema {
    pub key: String,
    pub label: String,
    /// "string" | "password" | "number" | "bool" | "select" | "textarea"
    #[serde(rename = "type")]
    pub field_type: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub default: Option<Value>,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub placeholder: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub help: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub options: Vec<FieldOption>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct PluginManifest {
    pub id: String,
    pub name: String,
    pub version: String,
    pub description: String,
    pub enabled: bool,
    pub fields: Vec<FieldSchema>,
    pub config: Value,
}

#[derive(Default)]
struct AutoRebootState {
    attempts: u32,
    last_action: Option<Instant>,
    locked: bool,
    notified: bool,
}

#[derive(Default)]
struct PoolAlertState {
    last_alert: Option<Instant>,
    last_reason: String,
}

struct AutoRebootRule {
    min_hash_pct: f64,
    min_active_boards: i32,
    low_hash_action: String,
    overheat_temp: f64,
    overheat_action: String,
    max_attempts: u32,
    cooldown: Duration,
    reset_after: Duration,
}

struct SchedulerRule {
    pause_time: String,
    resume_time: String,
    tz_offset: i32,
}

#[derive(Clone)]
pub struct PluginEngine {
    auto_reboot: Arc<RwLock<HashMap<String, AutoRebootState>>>,
    pool_alerts: Arc<RwLock<HashMap<String, PoolAlertState>>>,
    scheduler_last_keys: Arc<RwLock<HashMap<String, String>>>,
}

impl Default for PluginEngine {
    fn default() -> Self {
        Self::new()
    }
}

impl PluginEngine {
    pub fn new() -> Self {
        Self {
            auto_reboot: Arc::new(RwLock::new(HashMap::new())),
            pool_alerts: Arc::new(RwLock::new(HashMap::new())),
            scheduler_last_keys: Arc::new(RwLock::new(HashMap::new())),
        }
    }

    pub fn builtin_manifests(
        states: &HashMap<String, bool>,
        configs: &HashMap<String, Value>,
    ) -> Vec<PluginManifest> {
        let mut list = vec![
            manifest_auto_reboot(),
            manifest_pool_guard(),
            manifest_power_relay(),
            manifest_power_scheduler(),
        ];

        for mf in &mut list {
            mf.enabled = *states.get(&mf.id).unwrap_or(&false);
            let mut obj = configs
                .get(&mf.id)
                .and_then(|v| v.as_object())
                .cloned()
                .unwrap_or_default();

            for f in &mf.fields {
                if !obj.contains_key(&f.key) {
                    if let Some(def) = &f.default {
                        obj.insert(f.key.clone(), def.clone());
                    }
                }
            }
            mf.config = Value::Object(obj);
        }

        list
    }

    /// Вызывается из poll_all_sites после сборки DashboardState.
    pub async fn on_dashboard_update(
        &self,
        app: &AppHandle,
        state: &Arc<AppState>,
        dash: &DashboardState,
    ) {
        let (states, configs) = {
            let cfg = state.config.read().await;
            (cfg.plugin_states.clone(), cfg.plugin_configs.clone())
        };

        if *states.get("auto-reboot").unwrap_or(&false) {
            let cfg = configs.get("auto-reboot").cloned().unwrap_or_else(|| json!({}));
            self.run_auto_reboot(app, state, dash, &cfg).await;
        }

        if *states.get("pool-guard").unwrap_or(&false) {
            let cfg = configs.get("pool-guard").cloned().unwrap_or_else(|| json!({}));
            self.run_pool_guard(app, state, dash, &cfg).await;
        }
    }

    /// Вызывается раз в 30 секунд из фонового таска планировщика.
    pub async fn tick_scheduler(&self, app: &AppHandle, state: &Arc<AppState>) {
        let (enabled, cfg) = {
            let c = state.config.read().await;
            let en = *c.plugin_states.get("power-scheduler").unwrap_or(&false);
            let cfg = c
                .plugin_configs
                .get("power-scheduler")
                .cloned()
                .unwrap_or_else(|| json!({}));
            (en, cfg)
        };
        if !enabled {
            return;
        }

        let rules_raw = as_str(&cfg, "rules", "");
        let default_pause = as_str(&cfg, "pause_time", "17:00");
        let default_resume = as_str(&cfg, "resume_time", "23:00");
        let default_tz = as_f64(&cfg, "tz_offset_hours", 3.0) as i32;
        let legacy_site_ids = parse_csv(&as_str(&cfg, "site_ids", ""));
        let notify_push = as_bool(&cfg, "notify_push", true);

        let all_sites: Vec<(String, String)> = state
            .config
            .read()
            .await
            .sites
            .iter()
            .filter(|s| s.enabled)
            .map(|s| (s.id.clone(), s.name.clone()))
            .collect();

        let mut to_trigger: Vec<(String, String, String, String)> = Vec::new();
        {
            let mut last_keys = self.scheduler_last_keys.write().await;

            for (site_id, site_name) in &all_sites {
                let rule = if !rules_raw.trim().is_empty() {
                    match find_scheduler_rule(&rules_raw, site_id, &default_pause, &default_resume, default_tz) {
                        Some(r) => r,
                        None => continue,
                    }
                } else if legacy_site_ids.is_empty() || legacy_site_ids.iter().any(|id| id == site_id) {
                    SchedulerRule {
                        pause_time: default_pause.clone(),
                        resume_time: default_resume.clone(),
                        tz_offset: default_tz,
                    }
                } else {
                    continue;
                };

                let Some(tz) = FixedOffset::east_opt(rule.tz_offset * 3600) else {
                    continue;
                };
                let now = Utc::now().with_timezone(&tz);
                let hhmm = now.format("%H:%M").to_string();
                let key = now.format("%Y-%m-%d %H:%M").to_string();

                let action = if rule.pause_time == hhmm {
                    "pause"
                } else if rule.resume_time == hhmm {
                    "resume"
                } else {
                    continue;
                };

                if last_keys.get(site_id).map(|k| k == &key).unwrap_or(false) {
                    continue;
                }
                last_keys.insert(site_id.clone(), key);
                to_trigger.push((site_id.clone(), site_name.clone(), action.to_string(), hhmm));
            }
        }

        for (site_id, site_name, action, hhmm) in to_trigger {
            let ips: Vec<String> = state
                .registry
                .read()
                .await
                .values()
                .filter(|r| r.site_id == site_id)
                .map(|r| r.last_ip.clone())
                .collect();

            for ip in ips {
                let _ = state.control_miner_internal(&site_id, &ip, &action).await;
            }

            let msg = if action == "pause" {
                format!("[power-scheduler] площадка {site_name} поставлена на паузу ({hhmm})")
            } else {
                format!("[power-scheduler] площадка {site_name} запущена ({hhmm})")
            };
            state.add_log(msg.clone()).await;
            if notify_push {
                let _ = app
                    .notification()
                    .builder()
                    .title("Расписание мощности")
                    .body(msg)
                    .show();
            }
        }
    }

    async fn run_auto_reboot(
        &self,
        app: &AppHandle,
        state: &Arc<AppState>,
        dash: &DashboardState,
        cfg: &Value,
    ) {
        let rules_raw = as_str(cfg, "rules", "");
        let allowed_sites = parse_csv(&as_str(cfg, "site_ids", ""));
        let ignore_missing = as_bool(cfg, "ignore_missing_board", true);
        let default_rule = AutoRebootRule {
            min_hash_pct: as_f64(cfg, "min_hashrate_pct", 80.0),
            min_active_boards: as_f64(cfg, "min_active_boards", 2.0) as i32,
            low_hash_action: as_str(cfg, "low_hash_action", "restart"),
            overheat_temp: as_f64(cfg, "overheat_temp_c", 85.0),
            overheat_action: as_str(cfg, "overheat_action", "pause"),
            max_attempts: (as_f64(cfg, "max_attempts", 3.0) as u32).max(1),
            cooldown: Duration::from_secs((as_f64(cfg, "cooldown_min", 10.0) * 60.0) as u64),
            reset_after: Duration::from_secs((as_f64(cfg, "reset_after_min", 30.0) * 60.0) as u64),
        };
        let notify_push = as_bool(cfg, "notify_push", true);

        let now = Instant::now();
        let mut actions_to_run: Vec<(String, String, String, String, String, u32, u32)> = Vec::new();
        let mut notifications: Vec<(String, String)> = Vec::new();

        {
            let mut map = self.auto_reboot.write().await;
            for site in &dash.sites {
                let rule = if !rules_raw.trim().is_empty() {
                    match find_auto_reboot_rule(&rules_raw, &site.id, &default_rule) {
                        Some(r) => r,
                        None => continue,
                    }
                } else if allowed_sites.is_empty() || allowed_sites.iter().any(|id| id == &site.id) {
                    AutoRebootRule {
                        min_hash_pct: default_rule.min_hash_pct,
                        min_active_boards: default_rule.min_active_boards,
                        low_hash_action: default_rule.low_hash_action.clone(),
                        overheat_temp: default_rule.overheat_temp,
                        overheat_action: default_rule.overheat_action.clone(),
                        max_attempts: default_rule.max_attempts,
                        cooldown: default_rule.cooldown,
                        reset_after: default_rule.reset_after,
                    }
                } else {
                    continue;
                };

                for m in &site.miners {
                    let key = format!("{}|{}", site.id, m.ip);
                    let st = map.entry(key).or_default();

                    if ignore_missing && m.total_boards > 0 && m.active_boards < m.total_boards {
                        if !st.notified {
                            st.notified = true;
                            let msg = format!(
                                "Не активна плата ({}/{}) на {} ({}) — авто-перезапуск пропущен",
                                m.active_boards, m.total_boards, m.ip, site.name
                            );
                            notifications.push(("Проблема с платой".into(), msg));
                        }
                        continue;
                    }

                    let mut action = "";
                    let mut reason = String::new();

                    if rule.overheat_temp > 0.0 && m.online && m.max_chip_temp >= rule.overheat_temp {
                        action = rule.overheat_action.as_str();
                        reason = format!("перегрев {:.1}°C ≥ {:.1}°C", m.max_chip_temp, rule.overheat_temp);
                    } else if !m.online {
                        action = rule.low_hash_action.as_str();
                        reason = "асик оффлайн".into();
                    } else if rule.min_active_boards > 0
                        && m.total_boards > 0
                        && m.active_boards < rule.min_active_boards
                    {
                        action = rule.low_hash_action.as_str();
                        reason = format!(
                            "активных плат {} < {} (из {})",
                            m.active_boards, rule.min_active_boards, m.total_boards
                        );
                    } else if rule.min_hash_pct > 0.0 && m.is_mining {
                        let min_hr = dash
                            .threshold_profiles
                            .iter()
                            .find(|p| p.id == m.profile_id)
                            .map(|p| p.min_hashrate_th)
                            .unwrap_or(dash.thresholds.min_hashrate_th);
                        if min_hr > 0.0 && m.hashrate_th < min_hr * (rule.min_hash_pct / 100.0) {
                            action = rule.low_hash_action.as_str();
                            reason = format!(
                                "хешрейт {:.1} TH/s < {:.1} TH/s",
                                m.hashrate_th,
                                min_hr * (rule.min_hash_pct / 100.0)
                            );
                        }
                    }

                    if reason.is_empty() {
                        if !st.locked
                            && st.attempts > 0
                            && st
                                .last_action
                                .map(|t| now.duration_since(t) > rule.reset_after)
                                .unwrap_or(false)
                        {
                            st.attempts = 0;
                            st.notified = false;
                        }
                        continue;
                    }

                    if st.locked {
                        continue;
                    }

                    if st.attempts >= rule.max_attempts {
                        st.locked = true;
                        let msg = format!(
                            "Асик {} ({}): было {} попыток ({}), проблема не решена. Авто-управление остановлено.",
                            m.ip, site.name, st.attempts, reason
                        );
                        notifications.push(("Лимит перезапусков".into(), msg));
                        continue;
                    }

                    if st
                        .last_action
                        .map(|t| now.duration_since(t) < rule.cooldown)
                        .unwrap_or(false)
                    {
                        continue;
                    }

                    st.attempts += 1;
                    st.last_action = Some(now);
                    actions_to_run.push((
                        site.id.clone(),
                        site.name.clone(),
                        m.ip.clone(),
                        action.to_string(),
                        reason,
                        st.attempts,
                        rule.max_attempts,
                    ));
                }
            }
        }

        for (title, msg) in notifications {
            state.add_log(format!("[auto-reboot] {msg}")).await;
            if notify_push {
                let _ = app.notification().builder().title(title).body(msg).show();
            }
        }

        for (site_id, site_name, ip, action, reason, attempt, max_attempts) in actions_to_run {
            let res = state.control_miner_internal(&site_id, &ip, &action).await;
            let label = if action == "pause" { "Пауза" } else { "Перезапуск" };
            match res {
                Ok(_) => {
                    let msg = format!(
                        "{label} {ip} ({site_name}), попытка {attempt}/{max_attempts} ({reason})"
                    );
                    state.add_log(format!("[auto-reboot] {msg}")).await;
                    if notify_push {
                        let _ = app
                            .notification()
                            .builder()
                            .title("Авто-защита")
                            .body(msg)
                            .show();
                    }
                }
                Err(e) => {
                    let msg = format!("Ошибка {action} для {ip} ({site_name}): {e}");
                    state.add_log(format!("[auto-reboot] {msg}")).await;
                    if notify_push {
                        let _ = app
                            .notification()
                            .builder()
                            .title("Ошибка авто-управления")
                            .body(msg)
                            .show();
                    }
                }
            }
        }
    }

    async fn run_pool_guard(
        &self,
        app: &AppHandle,
        state: &Arc<AppState>,
        dash: &DashboardState,
        cfg: &Value,
    ) {
        let rules_raw = as_str(cfg, "rules", "");
        let use_regex = as_bool(cfg, "use_regex", false);
        let action = as_str(cfg, "action_on_mismatch", "alert");
        let cooldown = Duration::from_secs((as_f64(cfg, "cooldown_min", 5.0) * 60.0) as u64);
        let now = Instant::now();

        let mut alerts: Vec<(String, String, String, String)> = Vec::new();

        {
            let mut map = self.pool_alerts.write().await;
            for site in &dash.sites {
                let Some((stratums, worker_pat)) = find_pool_rule(&rules_raw, &site.id) else {
                    continue;
                };

                for m in &site.miners {
                    if !m.online {
                        continue;
                    }
                    let mut reasons = Vec::new();

                    if !stratums.is_empty() && !m.pool_url.is_empty() {
                        if !stratums.iter().any(|pat| match_one(&m.pool_url, pat, use_regex)) {
                            reasons.push(format!("чужой пул: {}", m.pool_url));
                        }
                    }

                    if !worker_pat.is_empty() && !m.worker.is_empty() && m.worker != m.ip {
                        if !match_one(&m.worker, &worker_pat, use_regex) {
                            reasons.push(format!("чужой воркер: {}", m.worker));
                        }
                    }

                    let key = format!("{}|{}", site.id, m.ip);
                    if reasons.is_empty() {
                        map.remove(&key);
                        continue;
                    }

                    let reason_text = reasons.join(", ");
                    if let Some(st) = map.get(&key) {
                        if st.last_reason == reason_text
                            && st
                                .last_alert
                                .map(|t| now.duration_since(t) < cooldown)
                                .unwrap_or(false)
                        {
                            continue;
                        }
                    }

                    map.insert(
                        key,
                        PoolAlertState {
                            last_alert: Some(now),
                            last_reason: reason_text.clone(),
                        },
                    );
                    alerts.push((site.id.clone(), site.name.clone(), m.ip.clone(), reason_text));
                }
            }
        }

        for (site_id, site_name, ip, reason_text) in alerts {
            let msg = format!("ВНИМАНИЕ! {ip} ({site_name}): {reason_text}");
            state.add_log(format!("[pool-guard] {msg}")).await;
            let _ = app
                .notification()
                .builder()
                .title("🚨 ПОДМЕНА ПУЛА / ВОРКЕРА")
                .body(msg)
                .show();

            if action == "pause" {
                match state.control_miner_internal(&site_id, &ip, "pause").await {
                    Ok(_) => {
                        state
                            .add_log(format!("[pool-guard] Асик {ip} ({site_name}) остановлен"))
                            .await;
                    }
                    Err(e) => {
                        state
                            .add_log(format!(
                                "[pool-guard] Не удалось поставить на паузу {ip} ({site_name}): {e}"
                            ))
                            .await;
                    }
                }
            }
        }
    }
}

// ---------------------------------------------------------------------------
// Манифесты плагинов
// ---------------------------------------------------------------------------

fn manifest_auto_reboot() -> PluginManifest {
    PluginManifest {
        id: "auto-reboot".into(),
        name: "Авто-перезапуск и защита от перегрева".into(),
        version: "1.1.0".into(),
        description: "Индивидуальные правила перезапуска и паузы асиков для каждой площадки".into(),
        enabled: false,
        config: json!({}),
        fields: vec![
            FieldSchema {
                key: "rules".into(),
                label: "Правила по площадкам".into(),
                field_type: "textarea".into(),
                default: Some(json!("")),
                placeholder: String::new(),
                help: String::new(),
                options: vec![],
            },
            FieldSchema {
                key: "ignore_missing_board".into(),
                label: "Не перезагружать, если не активна хотя бы одна плата".into(),
                field_type: "bool".into(),
                default: Some(json!(true)),
                placeholder: String::new(),
                help: String::new(),
                options: vec![],
            },
            FieldSchema {
                key: "notify_push".into(),
                label: "Отправлять Push при срабатывании".into(),
                field_type: "bool".into(),
                default: Some(json!(true)),
                placeholder: String::new(),
                help: String::new(),
                options: vec![],
            },
        ],
    }
}

fn manifest_pool_guard() -> PluginManifest {
    PluginManifest {
        id: "pool-guard".into(),
        name: "Защита пула и воркера (анти-взлом)".into(),
        version: "1.0.0".into(),
        description: "Моментальное уведомление при подмене Stratum URL или имени воркера".into(),
        enabled: false,
        config: json!({}),
        fields: vec![
            FieldSchema {
                key: "rules".into(),
                label: "Правила по площадкам".into(),
                field_type: "textarea".into(),
                default: Some(json!("")),
                placeholder: "site-1 | trustpool.cc, emcd.io | Nosdrya.\nsite-2 | k8x.com | Angelina05.".into(),
                help: "Формат: ID площадки | разрешённые пулы через запятую | префикс воркера.".into(),
                options: vec![],
            },
            FieldSchema {
                key: "use_regex".into(),
                label: "Режим Regex (для продвинутых)".into(),
                field_type: "bool".into(),
                default: Some(json!(false)),
                placeholder: String::new(),
                help: "Если включено, стратумы и воркер проверяются как регулярные выражения.".into(),
                options: vec![],
            },
            FieldSchema {
                key: "action_on_mismatch".into(),
                label: "Действие при подмене".into(),
                field_type: "select".into(),
                default: Some(json!("alert")),
                placeholder: String::new(),
                help: String::new(),
                options: vec![
                    FieldOption { label: "Только уведомление (Push + лог)".into(), value: "alert".into() },
                    FieldOption { label: "Уведомление + поставить на паузу".into(), value: "pause".into() },
                ],
            },
            FieldSchema {
                key: "cooldown_min".into(),
                label: "Пауза между повторными алертами (мин)".into(),
                field_type: "number".into(),
                default: Some(json!(5)),
                placeholder: String::new(),
                help: "Первое срабатывание всегда отправляется моментально.".into(),
                options: vec![],
            },
        ],
    }
}

fn manifest_power_relay() -> PluginManifest {
    PluginManifest {
        id: "power-relay".into(),
        name: "Питание площадки (eWeLink / Smart Life)".into(),
        version: "1.0.0".into(),
        description: "Конфигурация вводных умных автоматов площадок (tuya_local / ewelink_lan)".into(),
        enabled: false,
        config: json!({}),
        fields: vec![
            FieldSchema {
                key: "rules".into(),
                label: "Автоматы по площадкам".into(),
                field_type: "textarea".into(),
                default: Some(json!("")),
                placeholder: "site-1 | tuya_local | 192.168.1.50 | bf123456 | localkey123 | 1".into(),
                help: "Формат: ID площадки | протокол | IP | device_id | local_key | канал".into(),
                options: vec![],
            },
            FieldSchema {
                key: "graceful_pause".into(),
                label: "Ставить майнеры на паузу перед отключением".into(),
                field_type: "bool".into(),
                default: Some(json!(true)),
                placeholder: String::new(),
                help: String::new(),
                options: vec![],
            },
            FieldSchema {
                key: "pause_delay_sec".into(),
                label: "Пауза после остановки майнеров (сек)".into(),
                field_type: "number".into(),
                default: Some(json!(20)),
                placeholder: String::new(),
                help: String::new(),
                options: vec![],
            },
            FieldSchema {
                key: "cycle_delay_sec".into(),
                label: "Время в выключенном состоянии для cycle (сек)".into(),
                field_type: "number".into(),
                default: Some(json!(15)),
                placeholder: String::new(),
                help: String::new(),
                options: vec![],
            },
            FieldSchema {
                key: "cooldown_sec".into(),
                label: "Кулдаун между командами (сек)".into(),
                field_type: "number".into(),
                default: Some(json!(120)),
                placeholder: String::new(),
                help: String::new(),
                options: vec![],
            },
            FieldSchema {
                key: "notify_push".into(),
                label: "Отправлять Push при переключении питания".into(),
                field_type: "bool".into(),
                default: Some(json!(true)),
                placeholder: String::new(),
                help: String::new(),
                options: vec![],
            },
        ],
    }
}

fn manifest_power_scheduler() -> PluginManifest {
    PluginManifest {
        id: "power-scheduler".into(),
        name: "Расписание и лимиты мощности".into(),
        version: "1.1.0".into(),
        description: "Индивидуальное расписание паузы и запуска для каждой площадки".into(),
        enabled: false,
        config: json!({}),
        fields: vec![
            FieldSchema {
                key: "rules".into(),
                label: "Расписания по площадкам".into(),
                field_type: "textarea".into(),
                default: Some(json!("")),
                placeholder: String::new(),
                help: String::new(),
                options: vec![],
            },
            FieldSchema {
                key: "notify_push".into(),
                label: "Отправлять Push при переключении".into(),
                field_type: "bool".into(),
                default: Some(json!(true)),
                placeholder: String::new(),
                help: String::new(),
                options: vec![],
            },
        ],
    }
}

// ---------------------------------------------------------------------------
// Хелперы
// ---------------------------------------------------------------------------

fn find_pool_rule(raw: &str, site_id: &str) -> Option<(Vec<String>, String)> {
    let target = site_id.trim();
    for line in raw.lines() {
        let line = line.trim();
        if line.is_empty() || line.starts_with('#') {
            continue;
        }
        let parts: Vec<&str> = line.split('|').collect();
        if parts.len() < 2 {
            continue;
        }
        let id = parts[0].trim();
        if id != target && id != "*" {
            continue;
        }
        let stratums = parse_csv(parts[1]);
        let worker = parts.get(2).map(|s| s.trim().to_string()).unwrap_or_default();
        return Some((stratums, worker));
    }
    None
}

fn find_auto_reboot_rule(raw: &str, site_id: &str, def: &AutoRebootRule) -> Option<AutoRebootRule> {
    let target = site_id.trim();
    for line in raw.lines() {
        let line = line.trim();
        if line.is_empty() || line.starts_with('#') {
            continue;
        }
        let p: Vec<&str> = line.split('|').map(str::trim).collect();
        if p.is_empty() {
            continue;
        }
        let id = p[0];
        if id != target && id != "*" {
            continue;
        }
        let parse_f = |idx: usize, fallback: f64| {
            p.get(idx)
                .and_then(|s| s.parse::<f64>().ok())
                .unwrap_or(fallback)
        };
        let parse_s = |idx: usize, fallback: &str| {
            p.get(idx)
                .filter(|s| !s.is_empty())
                .map(|s| s.to_string())
                .unwrap_or_else(|| fallback.to_string())
        };
        return Some(AutoRebootRule {
            min_hash_pct: parse_f(1, def.min_hash_pct),
            min_active_boards: parse_f(2, def.min_active_boards as f64) as i32,
            low_hash_action: parse_s(3, &def.low_hash_action),
            overheat_temp: parse_f(4, def.overheat_temp),
            overheat_action: parse_s(5, &def.overheat_action),
            max_attempts: (parse_f(6, def.max_attempts as f64) as u32).max(1),
            cooldown: Duration::from_secs((parse_f(7, def.cooldown.as_secs_f64() / 60.0) * 60.0) as u64),
            reset_after: Duration::from_secs((parse_f(8, def.reset_after.as_secs_f64() / 60.0) * 60.0) as u64),
        });
    }
    None
}

fn find_scheduler_rule(
    raw: &str,
    site_id: &str,
    def_pause: &str,
    def_resume: &str,
    def_tz: i32,
) -> Option<SchedulerRule> {
    let target = site_id.trim();
    for line in raw.lines() {
        let line = line.trim();
        if line.is_empty() || line.starts_with('#') {
            continue;
        }
        let p: Vec<&str> = line.split('|').map(str::trim).collect();
        if p.is_empty() {
            continue;
        }
        let id = p[0];
        if id != target && id != "*" {
            continue;
        }
        let pause_time = p
            .get(1)
            .filter(|s| !s.is_empty())
            .map(|s| s.to_string())
            .unwrap_or_else(|| def_pause.to_string());
        let resume_time = p
            .get(2)
            .filter(|s| !s.is_empty())
            .map(|s| s.to_string())
            .unwrap_or_else(|| def_resume.to_string());
        let tz_offset = p
            .get(3)
            .and_then(|s| s.parse::<i32>().ok())
            .unwrap_or(def_tz);
        return Some(SchedulerRule {
            pause_time,
            resume_time,
            tz_offset,
        });
    }
    None
}

fn match_one(value: &str, pattern: &str, use_regex: bool) -> bool {
    if use_regex {
        Regex::new(pattern)
            .map(|re| re.is_match(value))
            .unwrap_or(false)
    } else {
        value.to_lowercase().contains(&pattern.to_lowercase())
    }
}

fn parse_csv(raw: &str) -> Vec<String> {
    raw.split(',')
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(ToString::to_string)
        .collect()
}

fn as_bool(v: &Value, key: &str, def: bool) -> bool {
    v.get(key).and_then(|x| x.as_bool()).unwrap_or(def)
}

fn as_str(v: &Value, key: &str, def: &str) -> String {
    v.get(key)
        .and_then(|x| x.as_str())
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .unwrap_or(def)
        .to_string()
}

fn as_f64(v: &Value, key: &str, def: f64) -> f64 {
    match v.get(key) {
        Some(Value::Number(n)) => n.as_f64().unwrap_or(def),
        Some(Value::String(s)) => s.trim().parse::<f64>().unwrap_or(def),
        _ => def,
    }
}