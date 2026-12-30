use crate::auth::{build_session_cookie, AdminAuth, PendingAuth, VerifiedAuth, SESSION_COOKIE_NAME};
use crate::crypto::{hash_password, hash_token, new_session_token, verify_password};
use crate::state::AppState;
use axum::{
    extract::{ConnectInfo, Path, State},
    http::{HeaderMap, StatusCode},
    response::IntoResponse,
    Json,
};
use axum_extra::extract::CookieJar;
use chrono::{DateTime, Duration, Utc};
use rand::RngCore;
use serde::Deserialize;
use serde_json::{json, Value};
use std::{net::SocketAddr, sync::Arc};
use totp_rs::{Algorithm, Secret, TOTP};

fn err_resp(status: StatusCode, msg: impl Into<String>) -> (StatusCode, Json<Value>) {
    (status, Json(json!({ "error": msg.into() })))
}

async fn user_2fa_methods(state: &AppState, user_id: i64) -> Vec<String> {
    let mut methods = Vec::new();
    if let Ok(Some((true,))) =
        sqlx::query_as::<_, (bool,)>("SELECT totp_enabled FROM users WHERE id = ?")
            .bind(user_id)
            .fetch_optional(&state.store.db)
            .await
    {
        methods.push("totp".to_string());
    }
    if let Ok((cnt,)) =
        sqlx::query_as::<_, (i64,)>("SELECT COUNT(*) FROM web_authn_credentials WHERE user_id = ?")
            .bind(user_id)
            .fetch_one(&state.store.db)
            .await
    {
        if cnt > 0 {
            methods.push("webauthn".to_string());
        }
    }
    methods
}

async fn promote_session_2fa(state: &AppState, raw_token: &str, ttl: Duration) -> Result<(), sqlx::Error> {
    let exp = Utc::now() + ttl;
    sqlx::query("UPDATE sessions SET is2_fa_verified = 1, expires_at = ? WHERE id = ?")
        .bind(exp)
        .bind(hash_token(raw_token))
        .execute(&state.store.db)
        .await?;
    Ok(())
}

async fn generate_recovery_codes(state: &AppState, user_id: i64, count: usize) -> Vec<String> {
    let _ = sqlx::query("DELETE FROM recovery_codes WHERE user_id = ?")
        .bind(user_id)
        .execute(&state.store.db)
        .await;

    let mut codes = Vec::with_capacity(count);
    for _ in 0..count {
        let mut raw = [0u8; 5];
        rand::thread_rng().fill_bytes(&mut raw);
        let hex_str = hex::encode(raw).to_uppercase();
        let formatted = format!("{}-{}", &hex_str[..5], &hex_str[5..]);
        let _ = sqlx::query("INSERT INTO recovery_codes (user_id, code_hash) VALUES (?, ?)")
            .bind(user_id)
            .bind(hash_token(&formatted))
            .execute(&state.store.db)
            .await;
        codes.push(formatted);
    }
    codes
}

// --- Login / Logout / Me ---

#[derive(Deserialize)]
pub struct LoginReq {
    pub username: String,
    pub password: String,
}

pub async fn handle_login(
    State(state): State<Arc<AppState>>,
    jar: CookieJar,
    headers: HeaderMap,
    ConnectInfo(addr): ConnectInfo<SocketAddr>,
    Json(body): Json<LoginReq>,
) -> Result<impl IntoResponse, (StatusCode, Json<Value>)> {
    let row: Option<(i64, String, bool, Option<DateTime<Utc>>)> = sqlx::query_as(
        "SELECT id, password_hash, is_active, expires_at FROM users WHERE username = ?",
    )
    .bind(&body.username)
    .fetch_optional(&state.store.db)
    .await
    .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?;

    let Some((uid, hash, is_active, expires_at)) = row else {
        return Err(err_resp(StatusCode::UNAUTHORIZED, "invalid credentials"));
    };
    if !verify_password(&body.password, &hash) {
        return Err(err_resp(StatusCode::UNAUTHORIZED, "invalid credentials"));
    }
    if !is_active || expires_at.is_some_and(|exp| Utc::now() > exp) {
        return Err(err_resp(StatusCode::FORBIDDEN, "account_expired"));
    }

    let methods = user_2fa_methods(&state, uid).await;
    let verified_2fa = methods.is_empty();
    let ttl_sec = if verified_2fa { 7 * 24 * 3600 } else { 5 * 60 };
    let token = new_session_token();
    let ua = headers
        .get(axum::http::header::USER_AGENT)
        .and_then(|v| v.to_str().ok())
        .unwrap_or("")
        .to_string();

    sqlx::query(
        "INSERT INTO sessions (id, user_id, is2_fa_verified, user_agent, ip, expires_at) VALUES (?, ?, ?, ?, ?, ?)",
    )
    .bind(hash_token(&token))
    .bind(uid)
    .bind(verified_2fa)
    .bind(ua)
    .bind(addr.ip().to_string())
    .bind(Utc::now() + Duration::seconds(ttl_sec))
    .execute(&state.store.db)
    .await
    .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?;

    let cookie = build_session_cookie(token, ttl_sec, state.secure_cookie);
    Ok((
        jar.add(cookie),
        Json(json!({
            "ok": true,
            "2fa_required": !verified_2fa,
            "methods": methods
        })),
    ))
}

pub async fn handle_logout(
    State(state): State<Arc<AppState>>,
    jar: CookieJar,
) -> impl IntoResponse {
    if let Some(c) = jar.get(SESSION_COOKIE_NAME) {
        let _ = sqlx::query("DELETE FROM sessions WHERE id = ?")
            .bind(hash_token(c.value()))
            .execute(&state.store.db)
            .await;
    }
    let cookie = build_session_cookie(String::new(), -1, state.secure_cookie);
    (jar.add(cookie), Json(json!({ "ok": true })))
}

pub async fn handle_me(
    State(state): State<Arc<AppState>>,
    PendingAuth(auth): PendingAuth,
) -> Json<Value> {
    let row: Option<(String, String, i32, i32, Option<DateTime<Utc>>)> = sqlx::query_as(
        "SELECT username, role, max_sites, max_miners, expires_at FROM users WHERE id = ?",
    )
    .bind(auth.user_id)
    .fetch_optional(&state.store.db)
    .await
    .ok()
    .flatten();

    let (username, role, max_sites, max_miners, expires_at) =
        row.unwrap_or_else(|| (String::new(), "user".into(), 0, 0, None));
    let methods = user_2fa_methods(&state, auth.user_id).await;

    Json(json!({
        "user_id": auth.user_id,
        "username": username,
        "role": role,
        "max_sites": max_sites,
        "max_miners": max_miners,
        "expires_at": expires_at,
        "2fa_verified": auth.is_2fa_verified,
        "methods": methods
    }))
}

// --- Profile: смена пароля и отключение TOTP ---

#[derive(Deserialize)]
pub struct ChangePasswordReq {
    pub current_password: String,
    pub new_password: String,
    #[serde(default)]
    pub revoke_others: bool,
}

pub async fn handle_change_password(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
    Json(body): Json<ChangePasswordReq>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    if body.new_password.len() < 8 {
        return Err(err_resp(
            StatusCode::BAD_REQUEST,
            "новый пароль должен быть не короче 8 символов",
        ));
    }
    let (hash,): (String,) = sqlx::query_as("SELECT password_hash FROM users WHERE id = ?")
        .bind(auth.user_id)
        .fetch_optional(&state.store.db)
        .await
        .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?
        .ok_or_else(|| err_resp(StatusCode::NOT_FOUND, "пользователь не найден"))?;

    if !verify_password(&body.current_password, &hash) {
        return Err(err_resp(StatusCode::UNAUTHORIZED, "текущий пароль неверен"));
    }

    let new_hash = hash_password(&body.new_password)
        .map_err(|_| err_resp(StatusCode::INTERNAL_SERVER_ERROR, "ошибка хеширования пароля"))?;

    sqlx::query("UPDATE users SET password_hash = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?")
        .bind(&new_hash)
        .bind(auth.user_id)
        .execute(&state.store.db)
        .await
        .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?;

    if body.revoke_others {
        let _ = sqlx::query("DELETE FROM sessions WHERE user_id = ? AND id <> ?")
            .bind(auth.user_id)
            .bind(hash_token(&auth.session_token))
            .execute(&state.store.db)
            .await;
    }

    Ok(Json(json!({ "ok": true })))
}

#[derive(Deserialize)]
pub struct PasswordOnlyReq {
    pub password: String,
}

pub async fn handle_totp_disable(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
    Json(body): Json<PasswordOnlyReq>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let (hash,): (String,) = sqlx::query_as("SELECT password_hash FROM users WHERE id = ?")
        .bind(auth.user_id)
        .fetch_optional(&state.store.db)
        .await
        .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?
        .ok_or_else(|| err_resp(StatusCode::NOT_FOUND, "пользователь не найден"))?;

    if !verify_password(&body.password, &hash) {
        return Err(err_resp(StatusCode::UNAUTHORIZED, "неверный пароль"));
    }

    sqlx::query("UPDATE users SET totp_secret_enc = '', totp_enabled = 0 WHERE id = ?")
        .bind(auth.user_id)
        .execute(&state.store.db)
        .await
        .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?;

    let methods = user_2fa_methods(&state, auth.user_id).await;
    Ok(Json(json!({ "ok": true, "methods": methods })))
}

// --- TOTP & Recovery ---

pub async fn handle_totp_setup(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let (username,): (String,) = sqlx::query_as("SELECT username FROM users WHERE id = ?")
        .bind(auth.user_id)
        .fetch_optional(&state.store.db)
        .await
        .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?
        .ok_or_else(|| err_resp(StatusCode::NOT_FOUND, "user not found"))?;

    let mut secret_bytes = [0u8; 20];
    rand::thread_rng().fill_bytes(&mut secret_bytes);
    let secret = Secret::Raw(secret_bytes.to_vec());
    let secret_b32 = secret.to_encoded().to_string();
    let totp = TOTP::new(
        Algorithm::SHA1,
        6,
        1,
        30,
        secret_bytes.to_vec(),
        Some("ASIC Monitor".to_string()),
        username,
    )
    .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?;

    let enc = state
        .store
        .crypto
        .encrypt(&secret_b32)
        .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?;

    sqlx::query("UPDATE users SET totp_secret_enc = ?, totp_enabled = 0 WHERE id = ?")
        .bind(&enc)
        .bind(auth.user_id)
        .execute(&state.store.db)
        .await
        .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?;

    let qr_png_b64 = totp
        .get_qr_base64()
        .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e))?;

    Ok(Json(json!({
        "secret": secret_b32,
        "otpauth": totp.get_url(),
        "qr_png_b64": qr_png_b64
    })))
}

#[derive(Deserialize)]
pub struct CodeReq {
    pub code: String,
}

pub async fn handle_totp_verify(
    State(state): State<Arc<AppState>>,
    PendingAuth(auth): PendingAuth,
    jar: CookieJar,
    Json(body): Json<CodeReq>,
) -> Result<impl IntoResponse, (StatusCode, Json<Value>)> {
    let (secret_enc, totp_enabled): (String, bool) =
        sqlx::query_as("SELECT totp_secret_enc, totp_enabled FROM users WHERE id = ?")
            .bind(auth.user_id)
            .fetch_optional(&state.store.db)
            .await
            .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?
            .ok_or_else(|| err_resp(StatusCode::NOT_FOUND, "user not found"))?;

    let secret_b32 = state
        .store
        .crypto
        .decrypt(&secret_enc)
        .map_err(|_| err_resp(StatusCode::BAD_REQUEST, "totp not initialized"))?;
    if secret_b32.is_empty() {
        return Err(err_resp(StatusCode::BAD_REQUEST, "totp not initialized"));
    }

    let secret_bytes = Secret::Encoded(secret_b32)
        .to_bytes()
        .map_err(|_| err_resp(StatusCode::INTERNAL_SERVER_ERROR, "invalid secret"))?;
    let totp = TOTP::new(Algorithm::SHA1, 6, 1, 30, secret_bytes, None, String::new())
        .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?;

    if !totp.check_current(body.code.trim()).unwrap_or(false) {
        return Err(err_resp(StatusCode::UNAUTHORIZED, "invalid code"));
    }

    let mut recovery: Option<Vec<String>> = None;
    if !totp_enabled {
        let _ = sqlx::query("UPDATE users SET totp_enabled = 1 WHERE id = ?")
            .bind(auth.user_id)
            .execute(&state.store.db)
            .await;
        recovery = Some(generate_recovery_codes(&state, auth.user_id, 10).await);
    }

    let _ = promote_session_2fa(&state, &auth.session_token, Duration::days(7)).await;
    let cookie = build_session_cookie(auth.session_token, 7 * 24 * 3600, state.secure_cookie);

    Ok((
        jar.add(cookie),
        Json(json!({ "ok": true, "recovery_codes": recovery })),
    ))
}

pub async fn handle_recovery_verify(
    State(state): State<Arc<AppState>>,
    PendingAuth(auth): PendingAuth,
    jar: CookieJar,
    Json(body): Json<CodeReq>,
) -> Result<impl IntoResponse, (StatusCode, Json<Value>)> {
    let norm = body.code.trim().to_uppercase();
    let res = sqlx::query(
        "UPDATE recovery_codes SET used_at = CURRENT_TIMESTAMP WHERE user_id = ? AND code_hash = ? AND used_at IS NULL",
    )
    .bind(auth.user_id)
    .bind(hash_token(&norm))
    .execute(&state.store.db)
    .await
    .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?;

    if res.rows_affected() == 0 {
        return Err(err_resp(
            StatusCode::UNAUTHORIZED,
            "invalid or used recovery code",
        ));
    }

    let _ = promote_session_2fa(&state, &auth.session_token, Duration::days(7)).await;
    let cookie = build_session_cookie(auth.session_token, 7 * 24 * 3600, state.secure_cookie);
    Ok((jar.add(cookie), Json(json!({ "ok": true }))))
}

// --- Admin Users ---

fn parse_duration_preset(preset: &str) -> Option<Option<DateTime<Utc>>> {
    let p = preset.trim().to_lowercase();
    if p.is_empty() || p == "unlimited" || p == "never" || p == "0" {
        return Some(None);
    }
    let now = Utc::now();
    let dt = match p.as_str() {
        "1d" | "24h" | "day" => now + Duration::hours(24),
        "7d" | "1w" | "week" => now + Duration::days(7),
        "30d" | "1m" | "month" => now + Duration::days(30),
        "365d" | "1y" | "year" => now + Duration::days(365),
        _ => DateTime::parse_from_rfc3339(preset.trim())
            .ok()?
            .with_timezone(&Utc),
    };
    Some(Some(dt))
}

pub async fn handle_admin_list_users(
    State(state): State<Arc<AppState>>,
    AdminAuth(_): AdminAuth,
) -> Result<Json<Vec<Value>>, (StatusCode, Json<Value>)> {
    #[derive(sqlx::FromRow)]
    struct Row {
        id: i64,
        username: String,
        role: String,
        max_sites: i32,
        max_miners: i32,
        expires_at: Option<DateTime<Utc>>,
        is_active: bool,
        totp_enabled: bool,
        created_at: DateTime<Utc>,
    }

    let users: Vec<Row> = sqlx::query_as(
        "SELECT id, username, role, max_sites, max_miners, expires_at, is_active, totp_enabled, created_at FROM users ORDER BY id ASC",
    )
    .fetch_all(&state.store.db)
    .await
    .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?;

    let now = Utc::now();
    let mut out = Vec::with_capacity(users.len());
    for u in users {
        let (used_sites,): (i64,) =
            sqlx::query_as("SELECT COUNT(*) FROM sites WHERE user_id = ?")
                .bind(u.id)
                .fetch_one(&state.store.db)
                .await
                .unwrap_or((0,));
        let is_expired = u.expires_at.is_some_and(|exp| now > exp);
        out.push(json!({
            "id": u.id,
            "username": u.username,
            "role": u.role,
            "max_sites": u.max_sites,
            "max_miners": u.max_miners,
            "used_sites": used_sites,
            "expires_at": u.expires_at,
            "is_expired": is_expired,
            "is_active": u.is_active,
            "totp_enabled": u.totp_enabled,
            "created_at": u.created_at
        }));
    }
    Ok(Json(out))
}

#[derive(Deserialize)]
pub struct AdminCreateUserReq {
    pub username: String,
    pub password: String,
    #[serde(default)]
    pub role: String,
    #[serde(default)]
    pub max_sites: i32,
    #[serde(default)]
    pub max_miners: i32,
    #[serde(default)]
    pub duration: String,
}

pub async fn handle_admin_create_user(
    State(state): State<Arc<AppState>>,
    AdminAuth(admin): AdminAuth,
    Json(body): Json<AdminCreateUserReq>,
) -> Result<(StatusCode, Json<Value>), (StatusCode, Json<Value>)> {
    let username = body.username.trim();
    if username.len() < 3 {
        return Err(err_resp(
            StatusCode::BAD_REQUEST,
            "логин должен быть не короче 3 символов",
        ));
    }
    if body.password.len() < 6 {
        return Err(err_resp(
            StatusCode::BAD_REQUEST,
            "пароль должен быть не короче 6 символов",
        ));
    }
    let role = if body.role == "admin" { "admin" } else { "user" };
    let expires_at = parse_duration_preset(&body.duration)
        .ok_or_else(|| err_resp(StatusCode::BAD_REQUEST, "некорректный срок доступа"))?;
    let hash = hash_password(&body.password)
        .map_err(|_| err_resp(StatusCode::INTERNAL_SERVER_ERROR, "ошибка хеширования пароля"))?;

    let res = sqlx::query(
        r#"
        INSERT INTO users (username, password_hash, role, max_sites, max_miners, expires_at, is_active, created_by, created_at, updated_at)
        VALUES (?, ?, ?, ?, ?, ?, 1, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
        "#,
    )
    .bind(username)
    .bind(&hash)
    .bind(role)
    .bind(body.max_sites.max(0))
    .bind(body.max_miners.max(0))
    .bind(expires_at)
    .bind(admin.user_id)
    .execute(&state.store.db)
    .await
    .map_err(|_| {
        err_resp(
            StatusCode::BAD_REQUEST,
            "пользователь с таким логином уже существует",
        )
    })?;

    Ok((
        StatusCode::CREATED,
        Json(json!({ "ok": true, "id": res.last_insert_rowid() })),
    ))
}

#[derive(Deserialize)]
pub struct AdminUpdateUserReq {
    pub role: Option<String>,
    pub max_sites: Option<i32>,
    pub max_miners: Option<i32>,
    pub is_active: Option<bool>,
    pub duration: Option<String>,
    pub password: Option<String>,
}

pub async fn handle_admin_update_user(
    State(state): State<Arc<AppState>>,
    AdminAuth(_): AdminAuth,
    Path(id): Path<i64>,
    Json(body): Json<AdminUpdateUserReq>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    if id <= 0 {
        return Err(err_resp(StatusCode::BAD_REQUEST, "некорректный id"));
    }

    if let Some(role) = body.role.as_deref().filter(|r| *r == "admin" || *r == "user") {
        let _ = sqlx::query("UPDATE users SET role = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?")
            .bind(role)
            .bind(id)
            .execute(&state.store.db)
            .await;
    }
    if let Some(v) = body.max_sites {
        let _ = sqlx::query("UPDATE users SET max_sites = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?")
            .bind(v.max(0))
            .bind(id)
            .execute(&state.store.db)
            .await;
    }
    if let Some(v) = body.max_miners {
        let _ = sqlx::query("UPDATE users SET max_miners = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?")
            .bind(v.max(0))
            .bind(id)
            .execute(&state.store.db)
            .await;
    }
    if let Some(active) = body.is_active {
        let _ = sqlx::query("UPDATE users SET is_active = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?")
            .bind(active)
            .bind(id)
            .execute(&state.store.db)
            .await;
        if !active {
            let _ = sqlx::query("DELETE FROM sessions WHERE user_id = ?")
                .bind(id)
                .execute(&state.store.db)
                .await;
        }
    }
    if let Some(dur) = &body.duration {
        let exp = parse_duration_preset(dur)
            .ok_or_else(|| err_resp(StatusCode::BAD_REQUEST, "некорректный срок доступа"))?;
        let _ = sqlx::query("UPDATE users SET expires_at = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?")
            .bind(exp)
            .bind(id)
            .execute(&state.store.db)
            .await;
    }
    if let Some(pwd) = body.password.as_deref().filter(|p| !p.trim().is_empty()) {
        if pwd.len() < 6 {
            return Err(err_resp(
                StatusCode::BAD_REQUEST,
                "пароль должен быть не короче 6 символов",
            ));
        }
        let hash = hash_password(pwd)
            .map_err(|_| err_resp(StatusCode::INTERNAL_SERVER_ERROR, "ошибка хеширования пароля"))?;
        let _ = sqlx::query("UPDATE users SET password_hash = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?")
            .bind(&hash)
            .bind(id)
            .execute(&state.store.db)
            .await;
    }

    Ok(Json(json!({ "ok": true })))
}

pub async fn handle_admin_delete_user(
    State(state): State<Arc<AppState>>,
    AdminAuth(admin): AdminAuth,
    Path(id): Path<i64>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    if id <= 0 {
        return Err(err_resp(StatusCode::BAD_REQUEST, "некорректный id"));
    }
    if id == admin.user_id {
        return Err(err_resp(StatusCode::BAD_REQUEST, "нельзя удалить самого себя"));
    }
    sqlx::query("DELETE FROM users WHERE id = ?")
        .bind(id)
        .execute(&state.store.db)
        .await
        .map_err(|e| err_resp(StatusCode::INTERNAL_SERVER_ERROR, e.to_string()))?;

    Ok(Json(json!({ "ok": true })))
}