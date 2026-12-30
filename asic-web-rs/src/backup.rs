use crate::auth::VerifiedAuth;
use crate::dashboard::build_dashboard_state;
use crate::relay::SiteRelayConfig;
use crate::state::AppState;
use axum::{
    extract::State,
    http::StatusCode,
    Json,
};
use serde::Deserialize;
use serde_json::{json, Value};
use std::{collections::HashMap, sync::Arc};

pub async fn handle_export_backup(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let cfgs: Vec<(String, String)> =
        sqlx::query_as("SELECT key, value_json FROM user_configs WHERE user_id = ?")
            .bind(auth.user_id)
            .fetch_all(&state.store.db)
            .await
            .unwrap_or_default();

    let mut cfg_map: HashMap<String, Value> = HashMap::with_capacity(cfgs.len());
    for (k, v) in cfgs {
        if let Ok(parsed) = serde_json::from_str::<Value>(&v) {
            cfg_map.insert(k, parsed);
        }
    }

    let sites: Vec<(String, String, Option<String>)> = if auth.role == "admin" {
        sqlx::query_as("SELECT site_tag, name, config_enc FROM sites ORDER BY id ASC")
            .fetch_all(&state.store.db)
            .await
            .unwrap_or_default()
    } else {
        sqlx::query_as("SELECT site_tag, name, config_enc FROM sites WHERE user_id = ? ORDER BY id ASC")
            .bind(auth.user_id)
            .fetch_all(&state.store.db)
            .await
            .unwrap_or_default()
    };

    let mut sites_out = Vec::with_capacity(sites.len());
    for (site_tag, name, config_enc) in sites {
        let (mut server_url, mut api_key) = (String::new(), String::new());
        if let Some(enc) = config_enc.as_deref().filter(|s| !s.is_empty()) {
            if let Ok(plain) = state.store.crypto.decrypt(enc) {
                if let Ok(rc) = serde_json::from_str::<SiteRelayConfig>(&plain) {
                    server_url = rc.server_url;
                    api_key = rc.api_key;
                }
            }
        }
        sites_out.push(json!({
            "id": site_tag,
            "name": name,
            "site_tag": site_tag,
            "server_url": server_url,
            "api_key": api_key,
            "vpn_mode": "server",
            "enabled": true
        }));
    }

    let push_raw = cfg_map
        .get("push")
        .or_else(|| cfg_map.get("push_settings"))
        .cloned()
        .unwrap_or(Value::Null);

    Ok(Json(json!({
        "version": 2,
        "thresholds": cfg_map.get("thresholds").cloned().unwrap_or(Value::Null),
        "polling": cfg_map.get("polling").cloned().unwrap_or(Value::Null),
        "push_settings": push_raw,
        "vendor_credentials": cfg_map.get("vendor_creds").cloned().unwrap_or(Value::Null),
        "vpn_profiles": [],
        "sites": sites_out
    })))
}

#[derive(Deserialize)]
pub struct ImportBackupReq {
    pub thresholds: Option<Value>,
    pub polling: Option<Value>,
    pub push_settings: Option<Value>,
    pub vendor_credentials: Option<Value>,
    #[serde(default)]
    pub sites: Vec<ImportSiteItem>,
}

#[derive(Deserialize)]
pub struct ImportSiteItem {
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

async fn save_cfg(state: &AppState, user_id: i64, key: &str, val: &Option<Value>) {
    let Some(v) = val else { return };
    if v.is_null() {
        return;
    }
    let Ok(raw) = serde_json::to_string(v) else { return };
    let _ = sqlx::query(
        r#"
        INSERT INTO user_configs (user_id, key, value_json, updated_at)
        VALUES (?, ?, ?, CURRENT_TIMESTAMP)
        ON CONFLICT(user_id, key) DO UPDATE SET
            value_json = excluded.value_json,
            updated_at = CURRENT_TIMESTAMP
        "#,
    )
    .bind(user_id)
    .bind(key)
    .bind(&raw)
    .execute(&state.store.db)
    .await;
}

pub async fn handle_import_backup(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
    Json(body): Json<ImportBackupReq>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let (max_sites,): (i32,) = sqlx::query_as("SELECT max_sites FROM users WHERE id = ?")
        .bind(auth.user_id)
        .fetch_optional(&state.store.db)
        .await
        .ok()
        .flatten()
        .unwrap_or((0,));

    save_cfg(&state, auth.user_id, "thresholds", &body.thresholds).await;
    save_cfg(&state, auth.user_id, "polling", &body.polling).await;
    save_cfg(&state, auth.user_id, "push", &body.push_settings).await;
    save_cfg(&state, auth.user_id, "push_settings", &body.push_settings).await;
    save_cfg(&state, auth.user_id, "vendor_creds", &body.vendor_credentials).await;

    let mut imported_sites = 0usize;
    for s in body.sites {
        if auth.role != "admin" && max_sites > 0 && imported_sites as i32 >= max_sites {
            break;
        }
        let tag = if !s.site_tag.trim().is_empty() {
            s.site_tag.trim().to_string()
        } else {
            s.id.trim().to_string()
        };
        if tag.is_empty() {
            continue;
        }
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
            imported_sites += 1;
        }
    }

    tracing::info!(user_id = auth.user_id, imported_sites, "backup imported");
    let dash = build_dashboard_state(&state, auth.user_id).await;
    state.sse.publish(auth.user_id, "telemetry", &dash);

    Ok(Json(json!({
        "ok": true,
        "imported_sites": imported_sites
    })))
}