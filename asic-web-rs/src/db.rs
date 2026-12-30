use crate::crypto::CryptoBox;
use anyhow::Result;
use sqlx::{sqlite::SqlitePoolOptions, SqlitePool};

#[derive(Clone)]
pub struct Store {
    pub db: SqlitePool,
    pub crypto: CryptoBox,
}

impl Store {
    pub async fn new(db_path: &str, master_key_b64: &str) -> Result<Self> {
        let crypto = CryptoBox::from_base64(master_key_b64)?;
        let dsn = format!("sqlite://{db_path}?mode=rwc");

        let db = SqlitePoolOptions::new()
            .max_connections(16)
            .connect(&dsn)
            .await?;

        sqlx::query("PRAGMA journal_mode = WAL;").execute(&db).await?;
        sqlx::query("PRAGMA synchronous = NORMAL;").execute(&db).await?;
        sqlx::query("PRAGMA busy_timeout = 5000;").execute(&db).await?;
        sqlx::query("PRAGMA foreign_keys = ON;").execute(&db).await?;

        ensure_schema(&db).await?;

        Ok(Self { db, crypto })
    }
}

async fn ensure_schema(db: &SqlitePool) -> Result<()> {
    // 1. Пользователи (совместимо с auth_routes.rs и main.rs)
    sqlx::query(
        r#"
        CREATE TABLE IF NOT EXISTS users (
            id integer PRIMARY KEY AUTOINCREMENT,
            username text NOT NULL UNIQUE,
            password_hash text NOT NULL,
            role text NOT NULL DEFAULT 'user',
            max_sites integer NOT NULL DEFAULT 0,
            max_miners integer NOT NULL DEFAULT 0,
            expires_at datetime,
            is_active integer NOT NULL DEFAULT 1,
            created_by integer,
            totp_secret_enc text NOT NULL DEFAULT '',
            totp_enabled integer NOT NULL DEFAULT 0,
            created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
            updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
        )
        "#,
    )
    .execute(db)
    .await?;

    // 2. Сессии (id = SHA-256 хеш токена, is2_fa_verified, ip)
    sqlx::query(
        r#"
        CREATE TABLE IF NOT EXISTS sessions (
            id text PRIMARY KEY,
            user_id integer NOT NULL,
            is2_fa_verified integer NOT NULL DEFAULT 0,
            user_agent text NOT NULL DEFAULT '',
            ip text NOT NULL DEFAULT '',
            expires_at datetime NOT NULL,
            created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
            FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
        )
        "#,
    )
    .execute(db)
    .await?;

    sqlx::query(
        r#"
        CREATE INDEX IF NOT EXISTS idx_sessions_user_id
        ON sessions (user_id)
        "#,
    )
    .execute(db)
    .await?;

    // 3. Пользовательские настройки (JSON по ключу)
    sqlx::query(
        r#"
        CREATE TABLE IF NOT EXISTS user_configs (
            id integer PRIMARY KEY AUTOINCREMENT,
            user_id integer NOT NULL,
            key text NOT NULL,
            value_json text NOT NULL DEFAULT '{}',
            updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
            UNIQUE (user_id, key),
            FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
        )
        "#,
    )
    .execute(db)
    .await?;

    // 4. Площадки
    sqlx::query(
        r#"
        CREATE TABLE IF NOT EXISTS sites (
            id integer PRIMARY KEY AUTOINCREMENT,
            user_id integer NOT NULL,
            site_tag text NOT NULL,
            name text NOT NULL DEFAULT '',
            config_enc text NOT NULL DEFAULT '',
            whitelist_active integer NOT NULL DEFAULT 0,
            whitelist_changed_unix integer NOT NULL DEFAULT 0,
            whitelist_detail text NOT NULL DEFAULT '',
            updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
            UNIQUE (user_id, site_tag),
            FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
        )
        "#,
    )
    .execute(db)
    .await?;

    // 5. WebAuthn / Passkeys (таблица web_authn_credentials под webauthn.rs и auth_routes.rs)
    sqlx::query(
        r#"
        CREATE TABLE IF NOT EXISTS web_authn_credentials (
            id integer PRIMARY KEY AUTOINCREMENT,
            user_id integer NOT NULL,
            credential_id blob NOT NULL UNIQUE,
            public_key blob NOT NULL,
            sign_count integer NOT NULL DEFAULT 0,
            transports text NOT NULL DEFAULT '',
            device_name text NOT NULL DEFAULT 'Passkey',
            created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
            FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
        )
        "#,
    )
    .execute(db)
    .await?;

    sqlx::query(
        r#"
        CREATE INDEX IF NOT EXISTS idx_web_authn_credentials_user_id
        ON web_authn_credentials (user_id)
        "#,
    )
    .execute(db)
    .await?;

    // 6. Резервные коды восстановления 2FA (проверка по used_at IS NULL)
    sqlx::query(
        r#"
        CREATE TABLE IF NOT EXISTS recovery_codes (
            id integer PRIMARY KEY AUTOINCREMENT,
            user_id integer NOT NULL,
            code_hash text NOT NULL,
            used_at datetime,
            created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
            FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
        )
        "#,
    )
    .execute(db)
    .await?;

    sqlx::query(
        r#"
        CREATE INDEX IF NOT EXISTS idx_recovery_codes_user_id
        ON recovery_codes (user_id)
        "#,
    )
    .execute(db)
    .await?;

    // 7. Подписки Web Push
    sqlx::query(
        r#"
        CREATE TABLE IF NOT EXISTS push_subscriptions (
            id integer PRIMARY KEY AUTOINCREMENT,
            user_id integer NOT NULL,
            endpoint text NOT NULL UNIQUE,
            p256dh text NOT NULL,
            auth text NOT NULL,
            user_agent text NOT NULL DEFAULT '',
            created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
            FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
        )
        "#,
    )
    .execute(db)
    .await?;

    sqlx::query(
        r#"
        CREATE INDEX IF NOT EXISTS idx_push_subs_user_id
        ON push_subscriptions (user_id)
        "#,
    )
    .execute(db)
    .await?;

    // 8. Плагины пользователя
    sqlx::query(
        r#"
        CREATE TABLE IF NOT EXISTS user_plugins (
            id integer PRIMARY KEY AUTOINCREMENT,
            user_id integer NOT NULL,
            plugin_id text NOT NULL,
            enabled integer NOT NULL DEFAULT 0,
            config_json text NOT NULL DEFAULT '{}',
            updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
            UNIQUE (user_id, plugin_id),
            FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
        )
        "#,
    )
    .execute(db)
    .await?;

    // 9. Агрегированная история площадок
    sqlx::query(
        r#"
        CREATE TABLE IF NOT EXISTS telemetry_histories (
            id integer PRIMARY KEY AUTOINCREMENT,
            user_id integer NOT NULL,
            site_tag text NOT NULL,
            ts_unix integer NOT NULL,
            total_ph real NOT NULL DEFAULT 0,
            total_kw real NOT NULL DEFAULT 0,
            online_count integer NOT NULL DEFAULT 0,
            alarm_count integer NOT NULL DEFAULT 0,
            avg_temp_c real NOT NULL DEFAULT 0,
            max_temp_c real NOT NULL DEFAULT 0,
            avg_fan_rpm real NOT NULL DEFAULT 0
        )
        "#,
    )
    .execute(db)
    .await?;

    sqlx::query(
        r#"
        CREATE INDEX IF NOT EXISTS idx_telemetry_hist
        ON telemetry_histories (user_id, site_tag, ts_unix)
        "#,
    )
    .execute(db)
    .await?;

    sqlx::query(
        r#"
        CREATE INDEX IF NOT EXISTS idx_telemetry_hist_user_ts
        ON telemetry_histories (user_id, ts_unix)
        "#,
    )
    .execute(db)
    .await?;

    sqlx::query(
        r#"
        CREATE INDEX IF NOT EXISTS idx_telemetry_hist_ts
        ON telemetry_histories (ts_unix)
        "#,
    )
    .execute(db)
    .await?;

    // 10. История по каждому ASIC
    sqlx::query(
        r#"
        CREATE TABLE IF NOT EXISTS miner_history_samples (
            id integer PRIMARY KEY AUTOINCREMENT,
            user_id integer NOT NULL,
            site_tag text NOT NULL,
            ip text NOT NULL,
            ts_unix integer NOT NULL,
            hashrate_th real NOT NULL DEFAULT 0,
            power_w real NOT NULL DEFAULT 0,
            max_temp_c real NOT NULL DEFAULT 0,
            avg_fan_rpm real NOT NULL DEFAULT 0,
            online integer NOT NULL DEFAULT 0
        )
        "#,
    )
    .execute(db)
    .await?;

    sqlx::query(
        r#"
        CREATE INDEX IF NOT EXISTS idx_miner_hist
        ON miner_history_samples (user_id, site_tag, ip, ts_unix)
        "#,
    )
    .execute(db)
    .await?;

    sqlx::query(
        r#"
        CREATE INDEX IF NOT EXISTS idx_miner_hist_ts
        ON miner_history_samples (ts_unix)
        "#,
    )
    .execute(db)
    .await?;

    Ok(())
}