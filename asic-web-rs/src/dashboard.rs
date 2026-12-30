use crate::auth::VerifiedAuth;
use crate::history::{record_history_sample, record_miner_history_sample};
use crate::push::{broadcast_push, PushEvent};
use crate::relay::{fetch_relay_snapshot, get_site_relay_creds, SiteRelayConfig};
use crate::state::AppState;
use axum::{
    extract::{Query, State},
    http::StatusCode,
    Json,
};
use chrono::{Local, Utc};
use futures_util::future::join_all;
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use std::{
    collections::HashMap,
    sync::{Arc, OnceLock, RwLock},
    time::Duration,
};
use tokio::time::interval;

const WEB_AGENT_STALE_THRESHOLD_SEC: i64 = 180;

static DASH_CACHE: OnceLock<RwLock<HashMap<i64, WebDashboardState>>> = OnceLock::new();

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct WebThresholds {
    pub min_hashrate_th: f64,
    pub hot_temp_c: f64,
    pub alarm_temp_c: f64,
}

impl Default for WebThresholds {
    fn default() -> Self {
        Self {
            min_hashrate_th: 150.0,
            hot_temp_c: 60.0,
            alarm_temp_c: 62.0,
        }
    }
}

#[derive(Debug, Deserialize)]
struct WebMinerRaw {
    #[serde(default)]
    ip: String,
    #[serde(default)]
    worker_short: String,
    #[serde(default)]
    worker: String,
    #[serde(default)]
    model: String,
    #[serde(default)]
    make: String,
    #[serde(default)]
    firmware: String,
    #[serde(default)]
    api_version: String,
    #[serde(default)]
    mac: String,
    #[serde(default)]
    pool_url: String,
    #[serde(default)]
    hashrate_th: f64,
    min_chip_temp: Option<f64>,
    max_chip_temp: Option<f64>,
    wattage: Option<f64>,
    #[serde(default)]
    fan_rpms: Vec<i32>,
    #[serde(default)]
    active_boards: i32,
    #[serde(default)]
    total_boards: i32,
    #[serde(default)]
    board_statuses: Vec<bool>,
    #[serde(default)]
    uptime_sec: i64,
    #[serde(default)]
    is_mining: bool,
    #[serde(default)]
    online: bool,
    #[serde(default)]
    last_error: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct WebMinerView {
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
    pub last_error: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct WebSiteGroupView {
    pub id: String,
    pub name: String,
    pub vpn_label: String,
    pub vpn_ip: String,
    pub cidr: String,
    pub vpn_connected: bool,
    pub use_vpn: bool,
    pub updated_unix: i64,
    pub is_stale: bool,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub stale_reason: String,
    pub whitelist_check_enabled: bool,
    pub whitelist_active: bool,
    #[serde(skip_serializing_if = "is_zero_i64")]
    pub whitelist_checked_unix: i64,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub whitelist_detail: String,
    pub total_count: i32,
    pub active_count: i32,
    pub alarm_count: i32,
    pub offline_count: i32,
    pub hot_count: i32,
    pub paused_count: i32,
    pub total_kw: f64,
    pub total_ph: f64,
    pub miners: Vec<WebMinerView>,
}

fn is_zero_i64(v: &i64) -> bool {
    *v == 0
}

#[derive(Debug, Clone, Serialize)]
pub struct WebDashboardState {
    pub total_count: i32,
    pub active_count: i32,
    pub alarm_count: i32,
    pub offline_count: i32,
    pub hot_count: i32,
    pub paused_count: i32,
    pub active_vpns: i32,
    pub total_hash_th: f64,
    pub total_power_kw: f64,
    pub efficiency_j_th: f64,
    pub max_sites: i32,
    pub max_miners: i32,
    pub quota_exceeded: bool,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub quota_warning: String,
    pub updated_at: String,
    pub updated_unix: i64,
    pub thresholds: WebThresholds,
    pub logs: Vec<String>,
    pub sites: Vec<WebSiteGroupView>,
}

pub fn set_cached_dashboard(user_id: i64, state: WebDashboardState) {
    let lock = DASH_CACHE.get_or_init(|| RwLock::new(HashMap::new()));
    lock.write().unwrap().insert(user_id, state);
}

pub fn get_cached_dashboard(user_id: i64) -> Option<WebDashboardState> {
    let lock = DASH_CACHE.get_or_init(|| RwLock::new(HashMap::new()));
    lock.read().unwrap().get(&user_id).cloned()
}

async fn load_user_limits(state: &AppState, user_id: i64) -> (String, i32, i32) {
    let row: Option<(String, i32, i32)> =
        sqlx::query_as("SELECT role, max_sites, max_miners FROM users WHERE id = ?")
            .bind(user_id)
            .fetch_optional(&state.store.db)
            .await
            .ok()
            .flatten();
    row.unwrap_or_else(|| ("user".to_string(), 0, 0))
}

async fn load_user_thresholds(state: &AppState, user_id: i64) -> WebThresholds {
    let mut th = WebThresholds::default();
    let row: Option<(String,)> =
        sqlx::query_as("SELECT value_json FROM user_configs WHERE user_id = ? AND key = 'thresholds'")
            .bind(user_id)
            .fetch_optional(&state.store.db)
            .await
            .ok()
            .flatten();

    if let Some((raw,)) = row {
        if let Ok(parsed) = serde_json::from_str::<WebThresholds>(&raw) {
            th = parsed;
        }
    }
    if th.hot_temp_c <= 0.0 {
        th.hot_temp_c = 60.0;
    }
    if th.alarm_temp_c <= 0.0 {
        th.alarm_temp_c = 62.0;
    }
    th
}

#[derive(sqlx::FromRow)]
struct SiteRow {
    id: i64,
    user_id: i64,
    site_tag: String,
    name: String,
    config_enc: Option<String>,
    whitelist_active: bool,
}

pub async fn build_dashboard_state(state: &Arc<AppState>, user_id: i64) -> WebDashboardState {
    let now_local = Local::now();
    let now_unix = Utc::now().timestamp();
    let th = load_user_thresholds(state, user_id).await;
    let (role, max_sites, max_miners) = load_user_limits(state, user_id).await;

    let mut dash = WebDashboardState {
        total_count: 0,
        active_count: 0,
        alarm_count: 0,
        offline_count: 0,
        hot_count: 0,
        paused_count: 0,
        active_vpns: 0,
        total_hash_th: 0.0,
        total_power_kw: 0.0,
        efficiency_j_th: 0.0,
        max_sites,
        max_miners,
        quota_exceeded: false,
        quota_warning: String::new(),
        updated_at: now_local.format("%H:%M:%S").to_string(),
        updated_unix: now_unix,
        thresholds: th.clone(),
        logs: Vec::new(),
        sites: Vec::new(),
    };

    let sites: Vec<SiteRow> = if role == "admin" {
        sqlx::query_as("SELECT id, user_id, site_tag, name, config_enc, whitelist_active FROM sites ORDER BY id ASC")
            .fetch_all(&state.store.db)
            .await
            .unwrap_or_default()
    } else {
        sqlx::query_as("SELECT id, user_id, site_tag, name, config_enc, whitelist_active FROM sites WHERE user_id = ? ORDER BY id ASC")
            .bind(user_id)
            .fetch_all(&state.store.db)
            .await
            .unwrap_or_default()
    };

    if sites.is_empty() {
        set_cached_dashboard(user_id, dash.clone());
        return dash;
    }

    let futs = sites.into_iter().map(|s| {
        let state = Arc::clone(state);
        let th = th.clone();
        async move {
            let mut group = WebSiteGroupView {
                id: s.site_tag.clone(),
                name: s.name.clone(),
                vpn_label: "Агент".to_string(),
                vpn_ip: String::new(),
                cidr: String::new(),
                vpn_connected: false,
                use_vpn: false,
                updated_unix: 0,
                is_stale: false,
                stale_reason: String::new(),
                whitelist_check_enabled: false,
                whitelist_active: false,
                whitelist_checked_unix: 0,
                whitelist_detail: String::new(),
                total_count: 0,
                active_count: 0,
                alarm_count: 0,
                offline_count: 0,
                hot_count: 0,
                paused_count: 0,
                total_kw: 0.0,
                total_ph: 0.0,
                miners: Vec::new(),
            };

            let (server_url, api_key) = match get_site_relay_creds(&state, &s.site_tag).await {
                Ok(v) => v,
                Err(e) => {
                    group.is_stale = true;
                    group.stale_reason = e.to_string();
                    return group;
                }
            };

            let snap = match fetch_relay_snapshot(&state.http, &server_url, &s.site_tag, &api_key).await {
                Ok(v) => v,
                Err(e) => {
                    group.is_stale = true;
                    group.stale_reason = e.to_string();
                    return group;
                }
            };

            group.updated_unix = snap.updated_unix;
            group.whitelist_check_enabled = snap.whitelist_check_enabled;
            group.whitelist_active = snap.whitelist_active;
            group.whitelist_checked_unix = snap.whitelist_checked_unix;
            group.whitelist_detail = snap.whitelist_detail.clone();

            if snap.updated_unix <= 0 {
                group.is_stale = true;
                group.stale_reason = "нет данных на сервере".to_string();
            } else {
                let age = now_unix - snap.updated_unix;
                if age > WEB_AGENT_STALE_THRESHOLD_SEC {
                    group.is_stale = true;
                    group.stale_reason = format!("данные устарели ({} мин назад)", age / 60);
                }
            }

            // Отслеживание смены режима БС -> БД + SSE + Web Push
            if snap.whitelist_check_enabled && s.whitelist_active != snap.whitelist_active {
                let _ = sqlx::query(
                    "UPDATE sites SET whitelist_active = ?, whitelist_changed_unix = ?, whitelist_detail = ? WHERE id = ?",
                )
                .bind(snap.whitelist_active)
                .bind(now_unix)
                .bind(&snap.whitelist_detail)
                .bind(s.id)
                .execute(&state.store.db)
                .await;

                let (title, body, color) = if snap.whitelist_active {
                    (
                        format!("🛡 Режим БС: {}", s.name),
                        format!("Площадка {}: провайдер ограничил доступ. {}", s.site_tag, snap.whitelist_detail),
                        "#7C3AED",
                    )
                } else {
                    (
                        format!("🟢 БС снят: {}", s.name),
                        format!("Площадка {}: внешний доступ восстановлен.", s.site_tag),
                        "#16A34A",
                    )
                };

                state.sse.publish(
                    s.user_id,
                    "alert",
                    &json!({ "title": title, "body": body, "color": color }),
                );
                broadcast_push(
                    &state,
                    s.user_id,
                    &PushEvent {
                        title,
                        body,
                        url: "/".to_string(),
                        tag: Some(format!("whitelist-{}", s.site_tag)),
                    },
                )
                .await;
            }

            let mut temp_sum = 0.0;
            let mut max_temp_site = 0.0;
            let mut temp_count = 0;
            let mut fan_sum = 0.0;
            let mut fan_count = 0;

            for raw_miner in snap.miners {
                let Ok(m) = serde_json::from_value::<WebMinerRaw>(raw_miner) else {
                    continue;
                };
                if m.ip.is_empty() {
                    continue;
                }

                let max_temp = m.max_chip_temp.unwrap_or(0.0);
                let min_temp = m.min_chip_temp.filter(|&v| v != 0.0).unwrap_or(max_temp);
                let pwr_w = m.wattage.unwrap_or(0.0);

                if m.online && max_temp > 0.0 {
                    temp_sum += max_temp;
                    temp_count += 1;
                    if max_temp > max_temp_site {
                        max_temp_site = max_temp;
                    }
                }
                let mut m_fan_sum = 0.0;
                let mut m_fan_count = 0;
                if m.online {
                    for &rpm in &m.fan_rpms {
                        if rpm > 0 {
                            fan_sum += rpm as f64;
                            fan_count += 1;
                            m_fan_sum += rpm as f64;
                            m_fan_count += 1;
                        }
                    }
                }
                let avg_fan_miner = if m_fan_count > 0 {
                    m_fan_sum / m_fan_count as f64
                } else {
                    0.0
                };

                let worker = if !m.worker_short.is_empty() {
                    m.worker_short
                } else if !m.worker.is_empty() {
                    m.worker
                } else {
                    m.ip.clone()
                };

                let is_alarm = !m.online
                    || (m.is_mining && m.hashrate_th < th.min_hashrate_th)
                    || max_temp > th.alarm_temp_c;
                let is_hot = m.online && max_temp >= th.hot_temp_c;

                group.total_count += 1;
                if !m.online {
                    group.offline_count += 1;
                } else if m.is_mining && m.hashrate_th > 0.5 {
                    group.active_count += 1;
                    group.total_ph += m.hashrate_th / 1000.0;
                    group.total_kw += pwr_w / 1000.0;
                } else {
                    group.paused_count += 1;
                }
                if is_alarm {
                    group.alarm_count += 1;
                }
                if is_hot {
                    group.hot_count += 1;
                }

                // Сохраняем историю по конкретному ASIC (не чаще раза в 60 сек)
                record_miner_history_sample(
                    &state,
                    s.user_id,
                    &s.site_tag,
                    &m.ip,
                    m.hashrate_th,
                    pwr_w,
                    max_temp,
                    avg_fan_miner,
                    m.online,
                )
                .await;

                group.miners.push(WebMinerView {
                    ip: m.ip,
                    site_id: s.site_tag.clone(),
                    worker,
                    model: m.model,
                    make: m.make,
                    firmware: m.firmware,
                    api_version: m.api_version,
                    mac: m.mac,
                    pool_url: m.pool_url,
                    hashrate_th: m.hashrate_th,
                    min_chip_temp: min_temp,
                    max_chip_temp: max_temp,
                    power_w: pwr_w,
                    fan_rpms: m.fan_rpms,
                    active_boards: m.active_boards,
                    total_boards: m.total_boards,
                    board_statuses: m.board_statuses,
                    uptime_sec: m.uptime_sec,
                    last_seen_unix: snap.updated_unix,
                    is_mining: m.is_mining,
                    is_alarm,
                    is_hot,
                    online: m.online,
                    last_error: m.last_error,
                });
            }

            group.miners.sort_by(|a, b| {
                a.online
                    .cmp(&b.online)
                    .then_with(|| b.is_alarm.cmp(&a.is_alarm))
                    .then_with(|| b.is_hot.cmp(&a.is_hot))
                    .then_with(|| a.hashrate_th.total_cmp(&b.hashrate_th))
            });

            let avg_temp_site = if temp_count > 0 { temp_sum / temp_count as f64 } else { 0.0 };
            let avg_fan_site = if fan_count > 0 { fan_sum / fan_count as f64 } else { 0.0 };

            record_history_sample(
                &state,
                s.user_id,
                &s.site_tag,
                group.total_ph,
                group.total_kw,
                group.active_count,
                group.alarm_count,
                avg_temp_site,
                max_temp_site,
                avg_fan_site,
            )
            .await;

            group
        }
    });

    let groups = join_all(futs).await;
    for g in groups {
        dash.total_count += g.total_count;
        dash.active_count += g.active_count;
        dash.alarm_count += g.alarm_count;
        dash.offline_count += g.offline_count;
        dash.hot_count += g.hot_count;
        dash.paused_count += g.paused_count;
        dash.total_hash_th += g.total_ph * 1000.0;
        dash.total_power_kw += g.total_kw;
        dash.sites.push(g);
    }

    if dash.total_hash_th > 0.0 {
        dash.efficiency_j_th = (dash.total_power_kw * 1000.0) / dash.total_hash_th;
    }

    if role != "admin" && max_miners > 0 && dash.total_count > max_miners {
        dash.quota_exceeded = true;
        dash.quota_warning = format!(
            "Превышена квота ASIC: {} из {}. Обратитесь к администратору для увеличения лимита.",
            dash.total_count, max_miners
        );
    }

    set_cached_dashboard(user_id, dash.clone());
    dash
}

pub fn start_dashboard_poller(state: Arc<AppState>, period_sec: u64) {
    tokio::spawn(async move {
        let mut tick = interval(Duration::from_secs(period_sec.max(5)));
        loop {
            tick.tick().await;
            let user_ids: Vec<(i64,)> = sqlx::query_as("SELECT id FROM users")
                .fetch_all(&state.store.db)
                .await
                .unwrap_or_default();

            for (uid,) in user_ids {
                let dash = build_dashboard_state(&state, uid).await;
                state.sse.publish(uid, "telemetry", &dash);
            }
        }
    });
}

// --- HTTP Handlers ---

pub async fn handle_get_dashboard(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
) -> Json<WebDashboardState> {
    if let Some(cached) = get_cached_dashboard(auth.user_id) {
        if !cached.sites.is_empty() {
            return Json(cached);
        }
    }
    Json(build_dashboard_state(&state, auth.user_id).await)
}

pub async fn handle_poll_now(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
) -> Json<Value> {
    let dash = build_dashboard_state(&state, auth.user_id).await;
    state.sse.publish(auth.user_id, "telemetry", &dash);
    Json(json!({ "ok": true }))
}

#[derive(Deserialize)]
pub struct SitesQuery {
    pub user_id: Option<i64>,
}

pub async fn handle_get_sites(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
    Query(q): Query<SitesQuery>,
) -> Result<Json<Vec<Value>>, (StatusCode, Json<Value>)> {
    let (role, _, _) = load_user_limits(&state, auth.user_id).await;

    let rows: Vec<SiteRow> = if role != "admin" {
        sqlx::query_as("SELECT id, user_id, site_tag, name, config_enc, whitelist_active FROM sites WHERE user_id = ? ORDER BY id ASC")
            .bind(auth.user_id)
            .fetch_all(&state.store.db)
            .await
    } else if let Some(filter_uid) = q.user_id {
        sqlx::query_as("SELECT id, user_id, site_tag, name, config_enc, whitelist_active FROM sites WHERE user_id = ? ORDER BY id ASC")
            .bind(filter_uid)
            .fetch_all(&state.store.db)
            .await
    } else {
        sqlx::query_as("SELECT id, user_id, site_tag, name, config_enc, whitelist_active FROM sites ORDER BY id ASC")
            .fetch_all(&state.store.db)
            .await
    }
    .map_err(|e| (StatusCode::INTERNAL_SERVER_ERROR, Json(json!({ "error": e.to_string() }))))?;

    let mut out = Vec::with_capacity(rows.len());
    for s in rows {
        let mut server_url = String::new();
        let mut api_key = String::new();
        if let Some(enc) = s.config_enc.as_deref().filter(|v| !v.is_empty()) {
            if let Ok(plain) = state.store.crypto.decrypt(enc) {
                if let Ok(rc) = serde_json::from_str::<SiteRelayConfig>(&plain) {
                    server_url = rc.server_url;
                    api_key = rc.api_key;
                }
            }
        }
        out.push(json!({
            "id": s.site_tag,
            "user_id": s.user_id,
            "name": s.name,
            "site_tag": s.site_tag,
            "server_url": server_url,
            "api_key": api_key,
            "vpn_mode": "server",
            "enabled": true
        }));
    }
    Ok(Json(out))
}

#[derive(Deserialize)]
pub struct SaveSiteItem {
    #[serde(default)]
    pub id: String,
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub site_tag: String,
    #[serde(default)]
    pub server_url: String,
    #[serde(default)]
    pub api_key: String,
}

pub async fn handle_save_sites(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
    Json(list): Json<Vec<SaveSiteItem>>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let (role, max_sites, _) = load_user_limits(&state, auth.user_id).await;

    let valid: Vec<_> = list
        .into_iter()
        .filter_map(|s| {
            let tag = if !s.site_tag.trim().is_empty() {
                s.site_tag.trim().to_string()
            } else {
                s.id.trim().to_string()
            };
            if tag.is_empty() {
                None
            } else {
                Some((tag, s))
            }
        })
        .collect();

    if role != "admin" && max_sites > 0 && valid.len() as i32 > max_sites {
        return Err((
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": format!("превышен лимит площадок: максимум {max_sites}") })),
        ));
    }

    let mut keep_tags = Vec::with_capacity(valid.len());
    let mut saved = 0usize;

    for (tag, s) in valid {
        let creds_json = serde_json::to_string(&SiteRelayConfig {
            server_url: s.server_url.trim().to_string(),
            api_key: s.api_key.trim().to_string(),
        })
        .unwrap_or_default();

        let Ok(enc) = state.store.crypto.encrypt(&creds_json) else {
            continue;
        };
        let name = if s.name.trim().is_empty() {
            tag.clone()
        } else {
            s.name.trim().to_string()
        };

        let res = sqlx::query(
            r#"
            INSERT INTO sites (user_id, site_tag, name, config_enc, updated_at)
            VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
            ON CONFLICT(user_id, site_tag) DO UPDATE SET
                name = excluded.name,
                config_enc = excluded.config_enc,
                updated_at = CURRENT_TIMESTAMP
            "#,
        )
        .bind(auth.user_id)
        .bind(&tag)
        .bind(&name)
        .bind(&enc)
        .execute(&state.store.db)
        .await;

        if res.is_ok() {
            keep_tags.push(tag);
            saved += 1;
        }
    }

    // Удаляем площадки текущего пользователя, которых больше нет в списке
    if keep_tags.is_empty() {
        let _ = sqlx::query("DELETE FROM sites WHERE user_id = ?")
            .bind(auth.user_id)
            .execute(&state.store.db)
            .await;
    } else {
        let placeholders = vec!["?"; keep_tags.len()].join(",");
        let sql = format!("DELETE FROM sites WHERE user_id = ? AND site_tag NOT IN ({placeholders})");
        let mut q = sqlx::query(&sql).bind(auth.user_id);
        for t in &keep_tags {
            q = q.bind(t);
        }
        let _ = q.execute(&state.store.db).await;
    }

    let dash = build_dashboard_state(&state, auth.user_id).await;
    state.sse.publish(auth.user_id, "telemetry", &dash);

    Ok(Json(json!({ "ok": true, "saved": saved })))
}