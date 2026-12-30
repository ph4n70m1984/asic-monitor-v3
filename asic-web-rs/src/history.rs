use crate::auth::VerifiedAuth;
use crate::state::AppState;
use axum::{
    extract::{Query, State},
    http::StatusCode,
    Json,
};
use chrono::Utc;
use serde::{Deserialize, Serialize};
use serde_json::json;
use std::{
    collections::{BTreeMap, HashMap},
    sync::{Arc, Mutex, OnceLock},
    time::Duration,
};
use tokio::time::interval;

const HISTORY_SAMPLE_INTERVAL_SEC: i64 = 60;
const HISTORY_RETENTION_SEC: i64 = 7 * 24 * 3600;
const HISTORY_CLEANUP_EVERY_SEC: u64 = 3600;

static HISTORY_LAST_SAVED: OnceLock<Mutex<HashMap<String, i64>>> = OnceLock::new();
static MINER_HIST_LAST_SAVED: OnceLock<Mutex<HashMap<String, i64>>> = OnceLock::new();

#[derive(Debug, Clone, Serialize)]
pub struct HistoryPoint {
    pub ts: i64,
    pub total_ph: f64,
    pub total_kw: f64,
    pub online: i32,
    pub alarm: i32,
    pub avg_temp: f64,
    pub max_temp: f64,
    pub avg_fan: f64,
}

#[derive(Debug, Clone, Serialize)]
pub struct MinerHistoryPoint {
    pub ts: i64,
    pub hashrate_th: f64,
    pub power_w: f64,
    pub max_temp_c: f64,
    pub avg_fan_rpm: f64,
    pub online: bool,
}

#[derive(Debug, Deserialize)]
pub struct HistoryQuery {
    pub site_id: Option<String>,
    pub range: Option<String>,
    pub ip: Option<String>,
}

/// Сохраняет агрегированную точку площадки не чаще раза в 60 сек.
#[allow(clippy::too_many_arguments)]
pub async fn record_history_sample(
    state: &AppState,
    user_id: i64,
    site_tag: &str,
    total_ph: f64,
    total_kw: f64,
    online_count: i32,
    alarm_count: i32,
    avg_temp_c: f64,
    max_temp_c: f64,
    avg_fan_rpm: f64,
) {
    if site_tag.is_empty() {
        return;
    }

    let now_unix = Utc::now().timestamp();
    let key = format!("{user_id}:{site_tag}");

    {
        let map_lock = HISTORY_LAST_SAVED.get_or_init(|| Mutex::new(HashMap::new()));
        let map = map_lock.lock().unwrap();
        if let Some(&last) = map.get(&key) {
            if now_unix - last < HISTORY_SAMPLE_INTERVAL_SEC {
                return;
            }
        }
    }

    let res = sqlx::query(
        r#"
        INSERT INTO telemetry_histories
            (user_id, site_tag, ts_unix, total_ph, total_kw, online_count, alarm_count, avg_temp_c, max_temp_c, avg_fan_rpm)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        "#,
    )
    .bind(user_id)
    .bind(site_tag)
    .bind(now_unix)
    .bind(total_ph)
    .bind(total_kw)
    .bind(online_count)
    .bind(alarm_count)
    .bind(avg_temp_c)
    .bind(max_temp_c)
    .bind(avg_fan_rpm)
    .execute(&state.store.db)
    .await;

    match res {
        Ok(_) => {
            let map_lock = HISTORY_LAST_SAVED.get_or_init(|| Mutex::new(HashMap::new()));
            let mut map = map_lock.lock().unwrap();
            map.insert(key, now_unix);
        }
        Err(err) => {
            tracing::warn!(%key, %err, "history insert failed");
        }
    }
}

/// Сохраняет точку конкретного ASIC не чаще раза в 60 сек.
#[allow(clippy::too_many_arguments)]
pub async fn record_miner_history_sample(
    state: &AppState,
    user_id: i64,
    site_tag: &str,
    ip: &str,
    hashrate_th: f64,
    power_w: f64,
    max_temp_c: f64,
    avg_fan_rpm: f64,
    online: bool,
) {
    if user_id == 0 || site_tag.is_empty() || ip.is_empty() {
        return;
    }

    let now_unix = Utc::now().timestamp();
    let key = format!("{user_id}:{site_tag}:{ip}");

    {
        let map_lock = MINER_HIST_LAST_SAVED.get_or_init(|| Mutex::new(HashMap::new()));
        let map = map_lock.lock().unwrap();
        if let Some(&last) = map.get(&key) {
            if now_unix - last < HISTORY_SAMPLE_INTERVAL_SEC {
                return;
            }
        }
    }

    let res = sqlx::query(
        r#"
        INSERT INTO miner_history_samples
            (user_id, site_tag, ip, ts_unix, hashrate_th, power_w, max_temp_c, avg_fan_rpm, online)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
        "#,
    )
    .bind(user_id)
    .bind(site_tag)
    .bind(ip)
    .bind(now_unix)
    .bind(hashrate_th)
    .bind(power_w)
    .bind(max_temp_c)
    .bind(avg_fan_rpm)
    .bind(if online { 1i32 } else { 0i32 })
    .execute(&state.store.db)
    .await;

    match res {
        Ok(_) => {
            let map_lock = MINER_HIST_LAST_SAVED.get_or_init(|| Mutex::new(HashMap::new()));
            let mut map = map_lock.lock().unwrap();
            map.insert(key, now_unix);
        }
        Err(err) => {
            tracing::warn!(%key, %err, "miner history insert failed");
        }
    }
}

/// Фоновая очистка записей старше 7 дней (сразу при старте и раз в час).
pub fn start_history_cleanup(state: Arc<AppState>) {
    tokio::spawn(async move {
        let mut tick = interval(Duration::from_secs(HISTORY_CLEANUP_EVERY_SEC));
        loop {
            tick.tick().await;
            let cutoff = Utc::now().timestamp() - HISTORY_RETENTION_SEC;
            match sqlx::query("DELETE FROM telemetry_histories WHERE ts_unix < ?")
                .bind(cutoff)
                .execute(&state.store.db)
                .await
            {
                Ok(res) if res.rows_affected() > 0 => {
                    tracing::info!(
                        rows = res.rows_affected(),
                        "history cleanup: removed rows older than 7d"
                    );
                }
                Err(err) => tracing::warn!(%err, "history cleanup error"),
                _ => {}
            }

            match sqlx::query("DELETE FROM miner_history_samples WHERE ts_unix < ?")
                .bind(cutoff)
                .execute(&state.store.db)
                .await
            {
                Ok(res) if res.rows_affected() > 0 => {
                    tracing::info!(
                        rows = res.rows_affected(),
                        "miner history cleanup: removed rows older than 7d"
                    );
                }
                Err(err) => tracing::warn!(%err, "miner history cleanup error"),
                _ => {}
            }
        }
    });
}

#[derive(Default)]
struct SiteBucket {
    total_ph_sum: f64,
    total_kw_sum: f64,
    online_sum: f64,
    alarm_sum: f64,
    avg_temp_sum: f64,
    max_temp: f64,
    fan_sum: f64,
    count: usize,
}

impl SiteBucket {
    fn push(&mut self, r: &Row) {
        self.total_ph_sum += r.total_ph;
        self.total_kw_sum += r.total_kw;
        self.online_sum += r.online_count as f64;
        self.alarm_sum += r.alarm_count as f64;
        self.avg_temp_sum += r.avg_temp_c;
        self.fan_sum += r.avg_fan_rpm;
        if r.max_temp_c > self.max_temp {
            self.max_temp = r.max_temp_c;
        }
        self.count += 1;
    }

    fn avg(&self) -> (f64, f64, i32, i32, f64, f64, f64) {
        let c = self.count.max(1) as f64;
        (
            self.total_ph_sum / c,
            self.total_kw_sum / c,
            (self.online_sum / c).round() as i32,
            (self.alarm_sum / c).round() as i32,
            self.avg_temp_sum / c,
            self.max_temp,
            self.fan_sum / c,
        )
    }
}

#[derive(sqlx::FromRow)]
struct Row {
    site_tag: String,
    ts_unix: i64,
    total_ph: f64,
    total_kw: f64,
    online_count: i32,
    alarm_count: i32,
    avg_temp_c: f64,
    max_temp_c: f64,
    avg_fan_rpm: f64,
}

#[derive(sqlx::FromRow)]
struct MinerRow {
    ts_unix: i64,
    hashrate_th: f64,
    power_w: f64,
    max_temp_c: f64,
    avg_fan_rpm: f64,
    online: i32,
}

/// GET /api/v1/history?site_id=<siteTag|all>&range=<5m|30m|1h|3h|6h|24h|3d|7d>[&ip=<minerIP>]
pub async fn handle_get_history(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
    Query(q): Query<HistoryQuery>,
) -> Result<Json<serde_json::Value>, (StatusCode, Json<serde_json::Value>)> {
    let site_tag = q
        .site_id
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .unwrap_or("all");

    let ip = q
        .ip
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty());

    let raw_range = q
        .range
        .as_deref()
        .map(|s| s.trim().to_lowercase())
        .unwrap_or_else(|| "24h".to_string());

    let (rng, dur_sec, bucket_sec): (&str, i64, i64) = match raw_range.as_str() {
        "5m" => ("5m", 5 * 60, 60),
        "30m" => ("30m", 30 * 60, 60),
        "1h" => ("1h", 3600, 60),
        "3h" => ("3h", 3 * 3600, 120),
        "6h" => ("6h", 6 * 3600, 180),
        "24h" | "1d" => ("24h", 24 * 3600, 300),
        "3d" => ("3d", 3 * 24 * 3600, 900),
        "7d" | "1w" => ("7d", 7 * 24 * 3600, 1800),
        _ => ("24h", 24 * 3600, 300),
    };

    let since = Utc::now().timestamp() - dur_sec;

    // Если передан ip — отдаём историю конкретной машинки (TH/s, W, temp, fan)
    if let Some(ip_str) = ip {
        let rows: Vec<MinerRow> = if site_tag == "all" {
            sqlx::query_as(
                r#"
                SELECT ts_unix, hashrate_th, power_w, max_temp_c, avg_fan_rpm, online
                FROM miner_history_samples
                WHERE user_id = ? AND ip = ? AND ts_unix >= ?
                ORDER BY ts_unix ASC
                "#,
            )
            .bind(auth.user_id)
            .bind(ip_str)
            .bind(since)
            .fetch_all(&state.store.db)
            .await
        } else {
            sqlx::query_as(
                r#"
                SELECT ts_unix, hashrate_th, power_w, max_temp_c, avg_fan_rpm, online
                FROM miner_history_samples
                WHERE user_id = ? AND site_tag = ? AND ip = ? AND ts_unix >= ?
                ORDER BY ts_unix ASC
                "#,
            )
            .bind(auth.user_id)
            .bind(site_tag)
            .bind(ip_str)
            .bind(since)
            .fetch_all(&state.store.db)
            .await
        }
        .map_err(|e| (StatusCode::INTERNAL_SERVER_ERROR, Json(json!({ "error": e.to_string() }))))?;

        let points: Vec<MinerHistoryPoint> = rows
            .into_iter()
            .map(|r| MinerHistoryPoint {
                ts: r.ts_unix,
                hashrate_th: r.hashrate_th,
                power_w: r.power_w,
                max_temp_c: r.max_temp_c,
                avg_fan_rpm: r.avg_fan_rpm,
                online: r.online != 0,
            })
            .collect();

        return Ok(Json(json!({
            "site_id": site_tag,
            "ip": ip_str,
            "range": rng,
            "unit": "TH/s",
            "points": points
        })));
    }

    let rows: Vec<Row> = if site_tag == "all" {
        sqlx::query_as(
            r#"
            SELECT site_tag, ts_unix, total_ph, total_kw, online_count, alarm_count, avg_temp_c, max_temp_c, avg_fan_rpm
            FROM telemetry_histories
            WHERE user_id = ? AND ts_unix >= ?
            ORDER BY ts_unix ASC
            "#,
        )
        .bind(auth.user_id)
        .bind(since)
        .fetch_all(&state.store.db)
        .await
    } else {
        sqlx::query_as(
            r#"
            SELECT site_tag, ts_unix, total_ph, total_kw, online_count, alarm_count, avg_temp_c, max_temp_c, avg_fan_rpm
            FROM telemetry_histories
            WHERE user_id = ? AND site_tag = ? AND ts_unix >= ?
            ORDER BY ts_unix ASC
            "#,
        )
        .bind(auth.user_id)
        .bind(site_tag)
        .bind(since)
        .fetch_all(&state.store.db)
        .await
    }
    .map_err(|e| (StatusCode::INTERNAL_SERVER_ERROR, Json(json!({ "error": e.to_string() }))))?;

    if site_tag == "all" {
        let mut buckets: BTreeMap<i64, HashMap<String, SiteBucket>> = BTreeMap::new();
        for r in &rows {
            let b_ts = (r.ts_unix / bucket_sec) * bucket_sec;
            let site_map = buckets.entry(b_ts).or_default();
            site_map.entry(r.site_tag.clone()).or_default().push(r);
        }

        let points: Vec<HistoryPoint> = buckets
            .into_iter()
            .map(|(ts, site_map)| {
                let mut total_ph = 0.0;
                let mut total_kw = 0.0;
                let mut online = 0i32;
                let mut alarm = 0i32;
                let mut avg_temp_sum = 0.0;
                let mut max_temp = 0.0f64;
                let mut fan_sum = 0.0;
                let site_count = site_map.len().max(1) as f64;

                for sb in site_map.values() {
                    let (ph, kw, on, al, t_avg, t_max, f_avg) = sb.avg();
                    total_ph += ph;
                    total_kw += kw;
                    online += on;
                    alarm += al;
                    avg_temp_sum += t_avg;
                    fan_sum += f_avg;
                    if t_max > max_temp {
                        max_temp = t_max;
                    }
                }

                HistoryPoint {
                    ts,
                    total_ph,
                    total_kw,
                    online,
                    alarm,
                    avg_temp: avg_temp_sum / site_count,
                    max_temp,
                    avg_fan: fan_sum / site_count,
                }
            })
            .collect();

        return Ok(Json(json!({
            "site_id": "all",
            "range": rng,
            "unit": "PH/s",
            "points": points
        })));
    }

    let points: Vec<HistoryPoint> = if bucket_sec <= 60 {
        rows.into_iter()
            .map(|r| HistoryPoint {
                ts: r.ts_unix,
                total_ph: r.total_ph,
                total_kw: r.total_kw,
                online: r.online_count,
                alarm: r.alarm_count,
                avg_temp: r.avg_temp_c,
                max_temp: r.max_temp_c,
                avg_fan: r.avg_fan_rpm,
            })
            .collect()
    } else {
        let mut buckets: BTreeMap<i64, SiteBucket> = BTreeMap::new();
        for r in &rows {
            let b_ts = (r.ts_unix / bucket_sec) * bucket_sec;
            buckets.entry(b_ts).or_default().push(r);
        }
        buckets
            .into_iter()
            .map(|(ts, sb)| {
                let (total_ph, total_kw, online, alarm, avg_temp, max_temp, avg_fan) = sb.avg();
                HistoryPoint {
                    ts,
                    total_ph,
                    total_kw,
                    online,
                    alarm,
                    avg_temp,
                    max_temp,
                    avg_fan,
                }
            })
            .collect()
    };

    Ok(Json(json!({
        "site_id": site_tag,
        "range": rng,
        "unit": "PH/s",
        "points": points
    })))
}