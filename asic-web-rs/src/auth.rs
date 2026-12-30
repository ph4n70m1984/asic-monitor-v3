use crate::crypto::hash_token;
use crate::state::AppState;
use axum::{
    extract::FromRequestParts,
    http::{request::Parts, StatusCode},
    response::{IntoResponse, Response},
    Json,
};
use axum_extra::extract::cookie::{Cookie, CookieJar, SameSite};
use chrono::{DateTime, Utc};
use serde_json::json;
use std::sync::Arc;

pub const SESSION_COOKIE_NAME: &str = "asic_session";

#[derive(Debug, Clone)]
pub struct AuthContext {
    pub user_id: i64,
    pub role: String,
    pub session_token: String,
    pub is_2fa_verified: bool,
}

/// Аналог RequireAuth(false) — для /me и прохождения 2FA
pub struct PendingAuth(pub AuthContext);

/// Аналог RequireAuth(true) — для всего /api/v1/*
pub struct VerifiedAuth(pub AuthContext);

/// Аналог requireAdmin() — для /api/v1/admin/*
pub struct AdminAuth(pub AuthContext);

fn json_err(status: StatusCode, code: &str) -> Response {
    (status, Json(json!({ "error": code }))).into_response()
}

pub fn build_session_cookie(token: String, max_age_sec: i64, secure: bool) -> Cookie<'static> {
    Cookie::build((SESSION_COOKIE_NAME, token))
        .path("/")
        .max_age(time::Duration::seconds(max_age_sec))
        .http_only(true)
        .secure(secure)
        .same_site(SameSite::Lax)
        .build()
}

async fn resolve_auth(parts: &mut Parts, state: &Arc<AppState>) -> Result<AuthContext, Response> {
    let jar = CookieJar::from_headers(&parts.headers);
    let raw = jar
        .get(SESSION_COOKIE_NAME)
        .map(|c| c.value().to_string())
        .unwrap_or_default();

    if raw.is_empty() {
        return Err(json_err(StatusCode::UNAUTHORIZED, "unauthorized"));
    }

    let token_hash = hash_token(&raw);

    let sess: Option<(i64, bool, DateTime<Utc>)> = sqlx::query_as(
        "SELECT user_id, is2_fa_verified, expires_at FROM sessions WHERE id = ?",
    )
    .bind(&token_hash)
    .fetch_optional(&state.store.db)
    .await
    .map_err(|_| json_err(StatusCode::INTERNAL_SERVER_ERROR, "db_error"))?;

    let Some((user_id, verified, expires_at)) = sess else {
        return Err(json_err(StatusCode::UNAUTHORIZED, "unauthorized"));
    };

    if Utc::now() > expires_at {
        let _ = sqlx::query("DELETE FROM sessions WHERE id = ?")
            .bind(&token_hash)
            .execute(&state.store.db)
            .await;
        return Err(json_err(StatusCode::UNAUTHORIZED, "unauthorized"));
    }

    let user: Option<(String, bool, Option<DateTime<Utc>>)> = sqlx::query_as(
        "SELECT role, is_active, expires_at FROM users WHERE id = ?",
    )
    .bind(user_id)
    .fetch_optional(&state.store.db)
    .await
    .map_err(|_| json_err(StatusCode::INTERNAL_SERVER_ERROR, "db_error"))?;

    let Some((role, is_active, user_exp)) = user else {
        return Err(json_err(StatusCode::UNAUTHORIZED, "unauthorized"));
    };

    if !is_active || user_exp.is_some_and(|exp| Utc::now() > exp) {
        let _ = sqlx::query("DELETE FROM sessions WHERE id = ?")
            .bind(&token_hash)
            .execute(&state.store.db)
            .await;
        return Err(json_err(StatusCode::FORBIDDEN, "account_expired"));
    }

    Ok(AuthContext {
        user_id,
        role,
        session_token: raw,
        is_2fa_verified: verified,
    })
}

impl FromRequestParts<Arc<AppState>> for PendingAuth {
    type Rejection = Response;
    async fn from_request_parts(parts: &mut Parts, state: &Arc<AppState>) -> Result<Self, Response> {
        Ok(PendingAuth(resolve_auth(parts, state).await?))
    }
}

impl FromRequestParts<Arc<AppState>> for VerifiedAuth {
    type Rejection = Response;
    async fn from_request_parts(parts: &mut Parts, state: &Arc<AppState>) -> Result<Self, Response> {
        let ctx = resolve_auth(parts, state).await?;
        if !ctx.is_2fa_verified {
            return Err(json_err(StatusCode::FORBIDDEN, "2fa_required"));
        }
        Ok(VerifiedAuth(ctx))
    }
}

impl FromRequestParts<Arc<AppState>> for AdminAuth {
    type Rejection = Response;
    async fn from_request_parts(parts: &mut Parts, state: &Arc<AppState>) -> Result<Self, Response> {
        let ctx = resolve_auth(parts, state).await?;
        if !ctx.is_2fa_verified {
            return Err(json_err(StatusCode::FORBIDDEN, "2fa_required"));
        }
        if ctx.role != "admin" {
            return Err(json_err(StatusCode::FORBIDDEN, "admin_required"));
        }
        Ok(AdminAuth(ctx))
    }
}