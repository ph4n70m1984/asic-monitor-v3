mod auth;
mod auth_routes;
mod backup;
mod crypto;
mod dashboard;
mod db;
mod history;
mod plugins;
mod push;
mod relay;
mod sse;
mod state;
#[cfg(feature = "webauthn")]
mod webauthn;
mod ws_control;

use crate::auth::VerifiedAuth;
use crate::crypto::hash_password;
use crate::db::Store;
use crate::sse::SseHub;
use crate::state::AppState;
#[cfg(feature = "webauthn")]
use axum::routing::delete;
use axum::{
    extract::{Path, State},
    http::{header, StatusCode},
    response::IntoResponse,
    routing::{get, post, put},
    Json, Router,
};
use base64::{engine::general_purpose::STANDARD as B64_STD, Engine as _};
use rand::RngCore;
use serde_json::{json, Value};
use std::{collections::HashMap, net::SocketAddr, sync::Arc, time::Duration};
use tower_http::{
    compression::CompressionLayer,
    services::{ServeDir, ServeFile},
    trace::TraceLayer,
};
use tracing_subscriber::{layer::SubscriberExt, util::SubscriberInitExt};

fn env_or(key: &str, def: &str) -> String {
    std::env::var(key)
        .ok()
        .filter(|v| !v.is_empty())
        .unwrap_or_else(|| def.to_string())
}

async fn handle_cli() -> anyhow::Result<bool> {
    let args: Vec<String> = std::env::args().collect();
    if args.len() < 2 {
        return Ok(false);
    }
    match args[1].as_str() {
        "gen-keys" => {
            let mut master = [0u8; 32];
            rand::thread_rng().fill_bytes(&mut master);
            println!("CONFIG_MASTER_KEY={}", B64_STD.encode(master));
            println!("# VAPID ключи можно сгенерировать через openssl ecparam -name prime256v1 -genkey");
            Ok(true)
        }
        "create-user" => {
            let mut username = String::new();
            let mut password = String::new();
            let mut role = "admin".to_string();
            let mut i = 2;
            while i + 1 < args.len() {
                match args[i].as_str() {
                    "-u" => username = args[i + 1].clone(),
                    "-p" => password = args[i + 1].clone(),
                    "-r" => role = args[i + 1].clone(),
                    _ => {}
                }
                i += 2;
            }
            if username.is_empty() || password.is_empty() {
                anyhow::bail!("usage: create-user -u <username> -p <password> [-r admin]");
            }
            let store = Store::new(
                &env_or("DB_PATH", "asic_web.db"),
                &env_or("CONFIG_MASTER_KEY", ""),
            )
            .await?;
            let hash = hash_password(&password)?;
            let res = sqlx::query(
                "INSERT INTO users (username, password_hash, role, is_active, created_at, updated_at) VALUES (?, ?, ?, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)",
            )
            .bind(&username)
            .bind(&hash)
            .bind(&role)
            .execute(&store.db)
            .await?;
            println!(
                "User {:?} created (id={}, role={})",
                username,
                res.last_insert_rowid(),
                role
            );
            Ok(true)
        }
        _ => Ok(false),
    }
}

// --- User Configs ---

async fn handle_get_configs(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
) -> Result<Json<HashMap<String, String>>, (StatusCode, Json<Value>)> {
    let rows: Vec<(String, String)> =
        sqlx::query_as("SELECT key, value_json FROM user_configs WHERE user_id = ?")
            .bind(auth.user_id)
            .fetch_all(&state.store.db)
            .await
            .map_err(|e| {
                (
                    StatusCode::INTERNAL_SERVER_ERROR,
                    Json(json!({ "error": e.to_string() })),
                )
            })?;

    Ok(Json(rows.into_iter().collect()))
}

async fn handle_get_config_by_key(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
    Path(key): Path<String>,
) -> impl IntoResponse {
    let row: Option<(String,)> =
        sqlx::query_as("SELECT value_json FROM user_configs WHERE user_id = ? AND key = ?")
            .bind(auth.user_id)
            .bind(&key)
            .fetch_optional(&state.store.db)
            .await
            .ok()
            .flatten();

    let body = row.map(|(v,)| v).unwrap_or_else(|| "{}".to_string());
    ([(header::CONTENT_TYPE, "application/json")], body)
}

async fn handle_put_config(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
    Path(key): Path<String>,
    body: String,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    sqlx::query(
        r#"
        INSERT INTO user_configs (user_id, key, value_json, updated_at)
        VALUES (?, ?, ?, CURRENT_TIMESTAMP)
        ON CONFLICT(user_id, key) DO UPDATE SET
            value_json = excluded.value_json,
            updated_at = CURRENT_TIMESTAMP
        "#,
    )
    .bind(auth.user_id)
    .bind(&key)
    .bind(&body)
    .execute(&state.store.db)
    .await
    .map_err(|e| {
        (
            StatusCode::INTERNAL_SERVER_ERROR,
            Json(json!({ "error": e.to_string() })),
        )
    })?;

    Ok(Json(json!({ "ok": true })))
}

#[tokio::main]
async fn main() -> anyhow::Result<()> {
    if handle_cli().await? {
        return Ok(());
    }

    tracing_subscriber::registry()
        .with(
            tracing_subscriber::EnvFilter::try_from_default_env()
                .unwrap_or_else(|_| "asic_web_rs=info,tower_http=info".into()),
        )
        .with(tracing_subscriber::fmt::layer())
        .init();

    let store = Store::new(
        &env_or("DB_PATH", "asic_web.db"),
        &env_or("CONFIG_MASTER_KEY", ""),
    )
    .await?;

    let plugins = plugins::PluginManager::load(&store.db).await;

    #[cfg(feature = "webauthn")]
    let wa = webauthn::WaState::new(
        &env_or("WEBAUTHN_RP_ID", "localhost"),
        &env_or("WEBAUTHN_RP_ORIGIN", "https://localhost:8443"),
    )?;

    let http = reqwest::Client::builder()
        .timeout(Duration::from_secs(10))
        .pool_max_idle_per_host(8)
        .build()?;

    let state = Arc::new(AppState {
        store,
        sse: SseHub::new(),
        http,
        plugins,
        #[cfg(feature = "webauthn")]
        wa,
        secure_cookie: env_or("COOKIE_SECURE", "true") == "true",
        vapid_public: std::env::var("VAPID_PUBLIC_KEY").unwrap_or_default(),
        vapid_private: std::env::var("VAPID_PRIVATE_KEY").unwrap_or_default(),
        vapid_subject: env_or("VAPID_SUBJECT", "mailto:admin@example.com"),
    });

    // Фоновые задачи: очистка истории (>7d) и опрос relay-server каждые 15 сек
    history::start_history_cleanup(Arc::clone(&state));
    dashboard::start_dashboard_poller(Arc::clone(&state), 15);

    let spa_dir = ServeDir::new("./frontend/dist")
        .not_found_service(ServeFile::new("./frontend/dist/index.html"));

    #[allow(unused_mut)]
    let mut app = Router::new()
        // Auth
        .route("/api/auth/login", post(auth_routes::handle_login))
        .route("/api/auth/logout", post(auth_routes::handle_logout))
        .route("/api/auth/me", get(auth_routes::handle_me))
        .route("/api/auth/totp/verify", post(auth_routes::handle_totp_verify))
        .route(
            "/api/auth/recovery/verify",
            post(auth_routes::handle_recovery_verify),
        )
        .route("/api/auth/totp/setup", post(auth_routes::handle_totp_setup))
        .route(
            "/api/auth/totp/disable",
            post(auth_routes::handle_totp_disable),
        )
        .route(
            "/api/auth/password",
            post(auth_routes::handle_change_password),
        )
        // Configs & Stream & History
        .route("/api/v1/configs", get(handle_get_configs))
        .route(
            "/api/v1/configs/{key}",
            get(handle_get_config_by_key).put(handle_put_config),
        )
        .route("/api/v1/stream", get(sse::handle_sse_stream))
        .route("/api/v1/history", get(history::handle_get_history))
        // Backup
        .route("/api/v1/backup/export", get(backup::handle_export_backup))
        .route("/api/v1/backup/import", post(backup::handle_import_backup))
        // Plugins & Power Relay
        .route("/api/v1/plugins", get(plugins::handle_list_plugins))
        .route(
            "/api/v1/plugins/{plugin_id}",
            put(plugins::handle_save_plugin),
        )
        .route(
            "/api/v1/plugins/{plugin_id}/toggle",
            post(plugins::handle_toggle_plugin),
        )
        .route(
            "/api/v1/plugins/{plugin_id}/test",
            post(plugins::handle_test_plugin),
        )
        .route(
            "/api/v1/sites/{id}/power-relay",
            get(plugins::handle_has_site_power_relay)
                .post(plugins::handle_control_site_power_relay),
        )
        // Admin Users
        .route(
            "/api/v1/admin/users",
            get(auth_routes::handle_admin_list_users).post(auth_routes::handle_admin_create_user),
        )
        .route(
            "/api/v1/admin/users/{id}",
            put(auth_routes::handle_admin_update_user)
                .delete(auth_routes::handle_admin_delete_user),
        )
        // Dashboard, Sites, Polling, WS Control
        .route("/api/v1/dashboard", get(dashboard::handle_get_dashboard))
        .route(
            "/api/v1/sites",
            get(dashboard::handle_get_sites).put(dashboard::handle_save_sites),
        )
        .route("/api/v1/poll", post(dashboard::handle_poll_now))
        .route("/api/v1/sites/{id}/rescan", post(dashboard::handle_poll_now))
        .route("/api/v1/ws/control", get(ws_control::handle_ws_control))
        // Web Push
        .route("/api/push/public-key", get(push::handle_push_public_key))
        .route("/api/push/subscribe", post(push::handle_push_subscribe))
        .route("/api/push/unsubscribe", post(push::handle_push_unsubscribe));

    #[cfg(feature = "webauthn")]
    {
        app = app
            .route(
                "/api/auth/webauthn/login/begin",
                post(webauthn::handle_wa_login_begin),
            )
            .route(
                "/api/auth/webauthn/login/finish",
                post(webauthn::handle_wa_login_finish),
            )
            .route(
                "/api/auth/webauthn/register/begin",
                post(webauthn::handle_wa_register_begin),
            )
            .route(
                "/api/auth/webauthn/register/finish",
                post(webauthn::handle_wa_register_finish),
            )
            .route(
                "/api/auth/webauthn/credentials",
                get(webauthn::handle_wa_list),
            )
            .route(
                "/api/auth/webauthn/credentials/{id}",
                delete(webauthn::handle_wa_delete),
            );
    }

    let app = app
        .fallback_service(spa_dir)
        .layer(CompressionLayer::new())
        .layer(TraceLayer::new_for_http())
        .with_state(state);

    let listen = env_or("LISTEN_ADDR", "0.0.0.0:8443");
    let addr: SocketAddr = if listen.starts_with(':') {
        format!("0.0.0.0{listen}").parse()?
    } else {
        listen.parse()?
    };

    tracing::info!("asic-web-rs listening on http://{addr}");
    let listener = tokio::net::TcpListener::bind(addr).await?;
    axum::serve(
        listener,
        app.into_make_service_with_connect_info::<SocketAddr>(),
    )
    .await?;

    Ok(())
}