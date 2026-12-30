use crate::auth::VerifiedAuth;
use crate::push::{broadcast_push, PushEvent};
use crate::relay::{get_site_relay_creds, send_relay_command, RelayCommandReq};
use crate::state::AppState;
use axum::{
    extract::{Path, State},
    http::StatusCode,
    Json,
};
use serde::{Deserialize, Serialize};
use serde_json::{json, Map, Value};
use std::{
    collections::HashMap,
    sync::{Arc, RwLock},
};

const WEB_PLUGINS_CONFIG_KEY: &str = "web_plugins_state";

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct SavedPluginsState {
    #[serde(default)]
    pub states: HashMap<String, bool>,
    #[serde(default)]
    pub configs: HashMap<String, Map<String, Value>>,
}

#[derive(Debug, Clone, Serialize)]
pub struct PluginManifest {
    pub id: String,
    pub name: String,
    pub description: String,
    pub enabled: bool,
    pub config: Map<String, Value>,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
pub struct RelayRule {
    pub site_id: String,
    #[serde(default)]
    pub protocol: String,
    #[serde(default)]
    pub ip: String,
    #[serde(default)]
    pub device_id: String,
    #[serde(default)]
    pub local_key: String,
    #[serde(default = "default_channel")]
    pub channel: i32,
    #[serde(default = "default_cycle_delay")]
    pub cycle_delay_sec: i32,
}

fn default_channel() -> i32 {
    1
}
fn default_cycle_delay() -> i32 {
    10
}

pub struct PluginManager {
    inner: RwLock<SavedPluginsState>,
}

impl PluginManager {
    pub async fn load(db: &sqlx::SqlitePool) -> Self {
        let row: Option<(String,)> = sqlx::query_as(
            "SELECT value_json FROM user_configs WHERE user_id = 0 AND key = ?",
        )
        .bind(WEB_PLUGINS_CONFIG_KEY)
        .fetch_optional(db)
        .await
        .ok()
        .flatten();

        let saved = row
            .and_then(|(raw,)| serde_json::from_str::<SavedPluginsState>(&raw).ok())
            .unwrap_or_default();

        Self {
            inner: RwLock::new(saved),
        }
    }

    async fn persist(&self, db: &sqlx::SqlitePool) {
        let snapshot = self.inner.read().unwrap().clone();
        let Ok(raw) = serde_json::to_string(&snapshot) else {
            return;
        };
        let _ = sqlx::query(
            r#"
            INSERT INTO user_configs (user_id, key, value_json, updated_at)
            VALUES (0, ?, ?, CURRENT_TIMESTAMP)
            ON CONFLICT(user_id, key) DO UPDATE SET
                value_json = excluded.value_json,
                updated_at = CURRENT_TIMESTAMP
            "#,
        )
        .bind(WEB_PLUGINS_CONFIG_KEY)
        .bind(&raw)
        .execute(db)
        .await;
    }

    pub fn list_manifests(&self) -> Vec<PluginManifest> {
        let st = self.inner.read().unwrap();
        let defs = [
            (
                "auto-reboot",
                "Auto Reboot",
                "Автоперезагрузка ASIC при падении хэшрейта или отвале плат",
            ),
            (
                "pool-guard",
                "Pool Guard",
                "Контроль пула и оповещение при несанкционированной смене URL",
            ),
            (
                "power-scheduler",
                "Power Scheduler",
                "Расписание паузы и возобновления майнинга по часам",
            ),
            (
                "power-relay",
                "Power Relay",
                "Управление вводными автоматами и умными реле (on / off / cycle)",
            ),
        ];

        defs.into_iter()
            .map(|(id, name, desc)| PluginManifest {
                id: id.to_string(),
                name: name.to_string(),
                description: desc.to_string(),
                enabled: *st.states.get(id).unwrap_or(&false),
                config: st.configs.get(id).cloned().unwrap_or_default(),
            })
            .collect()
    }

    pub async fn set_enabled(
        &self,
        db: &sqlx::SqlitePool,
        plugin_id: &str,
        enabled: bool,
    ) -> Result<(), String> {
        if !matches!(
            plugin_id,
            "auto-reboot" | "pool-guard" | "power-scheduler" | "power-relay"
        ) {
            return Err(format!("неизвестный плагин: {plugin_id}"));
        }
        self.inner
            .write()
            .unwrap()
            .states
            .insert(plugin_id.to_string(), enabled);
        self.persist(db).await;
        Ok(())
    }

    pub async fn update_config(
        &self,
        db: &sqlx::SqlitePool,
        plugin_id: &str,
        cfg: Map<String, Value>,
    ) -> Result<(), String> {
        if !matches!(
            plugin_id,
            "auto-reboot" | "pool-guard" | "power-scheduler" | "power-relay"
        ) {
            return Err(format!("неизвестный плагин: {plugin_id}"));
        }
        self.inner
            .write()
            .unwrap()
            .configs
            .insert(plugin_id.to_string(), cfg);
        self.persist(db).await;
        Ok(())
    }

    pub fn get_relay_rule(&self, site_id: &str) -> Option<RelayRule> {
        let st = self.inner.read().unwrap();
        if !st.states.get("power-relay").copied().unwrap_or(false) {
            return None;
        }
        let cfg = st.configs.get("power-relay")?;
        let rules_val = cfg.get("rules")?;
        let rules: Vec<RelayRule> = serde_json::from_value(rules_val.clone()).ok()?;
        rules.into_iter().find(|r| r.site_id == site_id)
    }
}

// --- HTTP Handlers ---

pub async fn handle_list_plugins(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(_): VerifiedAuth,
) -> Json<Vec<PluginManifest>> {
    Json(state.plugins.list_manifests())
}

#[derive(Deserialize)]
pub struct TogglePluginReq {
    pub enabled: bool,
}

pub async fn handle_toggle_plugin(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(_): VerifiedAuth,
    Path(plugin_id): Path<String>,
    Json(body): Json<TogglePluginReq>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    state
        .plugins
        .set_enabled(&state.store.db, &plugin_id, body.enabled)
        .await
        .map_err(|e| (StatusCode::BAD_REQUEST, Json(json!({ "error": e }))))?;
    Ok(Json(json!({ "ok": true })))
}

pub async fn handle_save_plugin(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(_): VerifiedAuth,
    Path(plugin_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let cfg = body.as_object().cloned().ok_or_else(|| {
        (
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": "config must be a JSON object" })),
        )
    })?;
    state
        .plugins
        .update_config(&state.store.db, &plugin_id, cfg)
        .await
        .map_err(|e| (StatusCode::BAD_REQUEST, Json(json!({ "error": e }))))?;
    Ok(Json(json!({ "ok": true })))
}

pub async fn handle_test_plugin(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
    Path(plugin_id): Path<String>,
) -> Json<Value> {
    let title = format!("Тест плагина: {plugin_id}");
    let body = "Проверка доставки уведомлений (SSE + Web Push)".to_string();
    state.sse.publish(
        auth.user_id,
        "alert",
        &json!({ "title": title, "body": body, "color": "#2563EB" }),
    );
    broadcast_push(
        &state,
        auth.user_id,
        &PushEvent {
            title,
            body,
            url: "/".to_string(),
            tag: Some(format!("plugin-test-{plugin_id}")),
        },
    )
    .await;

    Json(json!({
        "ok": true,
        "plugin_id": plugin_id,
        "message": "test triggered"
    }))
}

pub async fn handle_has_site_power_relay(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(_): VerifiedAuth,
    Path(site_id): Path<String>,
) -> Json<Value> {
    let has = state.plugins.get_relay_rule(&site_id).is_some();
    Json(json!({ "has_relay": has }))
}

#[derive(Deserialize)]
pub struct PowerRelayActionReq {
    pub action: String,
}

pub async fn handle_control_site_power_relay(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(_): VerifiedAuth,
    Path(site_id): Path<String>,
    Json(body): Json<PowerRelayActionReq>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let act = body.action.trim().to_lowercase();
    if !matches!(act.as_str(), "on" | "off" | "cycle") {
        return Err((
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": "недопустимое действие: on | off | cycle" })),
        ));
    }

    let Some(rule) = state.plugins.get_relay_rule(&site_id) else {
        return Err((
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": format!("для площадки {site_id} не настроено реле") })),
        ));
    };

    let (server_url, api_key) = get_site_relay_creds(&state, &site_id)
        .await
        .map_err(|e| (StatusCode::BAD_REQUEST, Json(json!({ "error": e.to_string() }))))?;

    let cmd = RelayCommandReq {
        ip: rule.ip.clone(),
        action: "relay_action".to_string(),
        pools: None,
        restart: None,
        relay: Some(json!({
            "protocol": rule.protocol,
            "ip": rule.ip,
            "device_id": rule.device_id,
            "local_key": rule.local_key,
            "channel": rule.channel,
            "action": act,
            "cycle_delay_sec": rule.cycle_delay_sec
        })),
    };

    let resp = send_relay_command(&state.http, &server_url, &site_id, &api_key, &cmd)
        .await
        .map_err(|e| (StatusCode::BAD_REQUEST, Json(json!({ "error": e.to_string() }))))?;

    if !resp.ok {
        return Err((
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": resp.error })),
        ));
    }

    if !resp.command_id.is_empty() {
        state.sse.publish_all(
            "command_status",
            &json!({
                "site_id": site_id,
                "command_id": resp.command_id,
                "ip": rule.ip,
                "action": format!("relay_{act}"),
                "status": if resp.status.is_empty() { "queued" } else { &resp.status }
            }),
        );
    }

    Ok(Json(json!({ "ok": true })))
}