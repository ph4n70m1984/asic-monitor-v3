use crate::auth::{build_session_cookie, PendingAuth, VerifiedAuth};
use crate::crypto::hash_token;
use crate::state::AppState;
use axum::{
    extract::{Path, State},
    http::{HeaderMap, StatusCode},
    response::IntoResponse,
    Json,
};
use axum_extra::extract::CookieJar;
use chrono::{DateTime, Duration, Utc};
use serde_json::{json, Value};
use std::{
    collections::HashMap,
    sync::{Arc, Mutex},
};
use uuid::Uuid;
use webauthn_rs::prelude::*;

pub struct WaState {
    pub webauthn: Webauthn,
    pub reg_sessions: Mutex<HashMap<String, PasskeyRegistration>>,
    pub auth_sessions: Mutex<HashMap<String, PasskeyAuthentication>>,
}

impl WaState {
    pub fn new(rp_id: &str, rp_origin: &str) -> anyhow::Result<Self> {
        let origin = Url::parse(rp_origin)?;
        let builder = WebauthnBuilder::new(rp_id, &origin)?.rp_name("ASIC Monitor");
        Ok(Self {
            webauthn: builder.build()?,
            reg_sessions: Mutex::new(HashMap::new()),
            auth_sessions: Mutex::new(HashMap::new()),
        })
    }
}

fn user_uuid(uid: i64) -> Uuid {
    Uuid::from_u128(uid as u128)
}

async fn load_user_passkeys(state: &AppState, uid: i64) -> Vec<Passkey> {
    let rows: Vec<(Vec<u8>,)> =
        sqlx::query_as("SELECT public_key FROM web_authn_credentials WHERE user_id = ?")
            .bind(uid)
            .fetch_all(&state.store.db)
            .await
            .unwrap_or_default();

    rows.into_iter()
        .filter_map(|(blob,)| serde_json::from_slice::<Passkey>(&blob).ok())
        .collect()
}

pub async fn handle_wa_register_begin(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
) -> Result<Json<CreationChallengeResponse>, (StatusCode, Json<Value>)> {
    let (username,): (String,) = sqlx::query_as("SELECT username FROM users WHERE id = ?")
        .bind(auth.user_id)
        .fetch_one(&state.store.db)
        .await
        .map_err(|e| (StatusCode::INTERNAL_SERVER_ERROR, Json(json!({ "error": e.to_string() }))))?;

    let existing: Vec<CredentialID> = load_user_passkeys(&state, auth.user_id)
        .await
        .into_iter()
        .map(|p| p.cred_id().clone())
        .collect();

    let (ccr, reg_state) = state
        .wa
        .webauthn
        .start_passkey_registration(
            user_uuid(auth.user_id),
            &username,
            &username,
            Some(existing),
        )
        .map_err(|e| (StatusCode::INTERNAL_SERVER_ERROR, Json(json!({ "error": e.to_string() }))))?;

    state
        .wa
        .reg_sessions
        .lock()
        .unwrap()
        .insert(auth.session_token, reg_state);

    Ok(Json(ccr))
}

pub async fn handle_wa_register_finish(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
    headers: HeaderMap,
    Json(reg): Json<RegisterPublicKeyCredential>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let reg_state = state
        .wa
        .reg_sessions
        .lock()
        .unwrap()
        .remove(&auth.session_token)
        .ok_or_else(|| {
            (
                StatusCode::BAD_REQUEST,
                Json(json!({ "error": "registration session not found" })),
            )
        })?;

    let passkey = state
        .wa
        .webauthn
        .finish_passkey_registration(&reg, &reg_state)
        .map_err(|e| (StatusCode::BAD_REQUEST, Json(json!({ "error": e.to_string() }))))?;

    let cred_id_bytes = passkey.cred_id().as_slice().to_vec();
    let passkey_blob = serde_json::to_vec(&passkey)
        .map_err(|e| (StatusCode::INTERNAL_SERVER_ERROR, Json(json!({ "error": e.to_string() }))))?;

    let device_name = headers
        .get("x-device-name")
        .or_else(|| headers.get(axum::http::header::USER_AGENT))
        .and_then(|v| v.to_str().ok())
        .unwrap_or("Passkey")
        .to_string();

    let res = sqlx::query(
        r#"
        INSERT INTO web_authn_credentials (user_id, credential_id, public_key, sign_count, transports, device_name, created_at)
        VALUES (?, ?, ?, 0, '', ?, CURRENT_TIMESTAMP)
        "#,
    )
    .bind(auth.user_id)
    .bind(&cred_id_bytes)
    .bind(&passkey_blob)
    .bind(&device_name)
    .execute(&state.store.db)
    .await
    .map_err(|e| (StatusCode::INTERNAL_SERVER_ERROR, Json(json!({ "error": e.to_string() }))))?;

    Ok(Json(json!({ "ok": true, "id": res.last_insert_rowid() })))
}

pub async fn handle_wa_login_begin(
    State(state): State<Arc<AppState>>,
    PendingAuth(auth): PendingAuth,
) -> Result<Json<RequestChallengeResponse>, (StatusCode, Json<Value>)> {
    let passkeys = load_user_passkeys(&state, auth.user_id).await;
    if passkeys.is_empty() {
        return Err((
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": "no passkeys registered" })),
        ));
    }

    let (rcr, auth_state) = state
        .wa
        .webauthn
        .start_passkey_authentication(&passkeys)
        .map_err(|e| (StatusCode::INTERNAL_SERVER_ERROR, Json(json!({ "error": e.to_string() }))))?;

    state
        .wa
        .auth_sessions
        .lock()
        .unwrap()
        .insert(auth.session_token, auth_state);

    Ok(Json(rcr))
}

pub async fn handle_wa_login_finish(
    State(state): State<Arc<AppState>>,
    PendingAuth(auth): PendingAuth,
    jar: CookieJar,
    Json(cred): Json<PublicKeyCredential>,
) -> Result<impl IntoResponse, (StatusCode, Json<Value>)> {
    let auth_state = state
        .wa
        .auth_sessions
        .lock()
        .unwrap()
        .remove(&auth.session_token)
        .ok_or_else(|| {
            (
                StatusCode::BAD_REQUEST,
                Json(json!({ "error": "login session not found" })),
            )
        })?;

    let auth_result = state
        .wa
        .webauthn
        .finish_passkey_authentication(&cred, &auth_state)
        .map_err(|e| (StatusCode::UNAUTHORIZED, Json(json!({ "error": e.to_string() }))))?;

    let _ = sqlx::query("UPDATE web_authn_credentials SET sign_count = ? WHERE credential_id = ?")
        .bind(auth_result.counter() as i64)
        .bind(auth_result.cred_id().as_slice())
        .execute(&state.store.db)
        .await;

    let exp = Utc::now() + Duration::days(7);
    let _ = sqlx::query("UPDATE sessions SET is2_fa_verified = 1, expires_at = ? WHERE id = ?")
        .bind(exp)
        .bind(hash_token(&auth.session_token))
        .execute(&state.store.db)
        .await;

    let cookie = build_session_cookie(auth.session_token, 7 * 24 * 3600, state.secure_cookie);
    Ok((jar.add(cookie), Json(json!({ "ok": true }))))
}

pub async fn handle_wa_list(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
) -> Result<Json<Vec<Value>>, (StatusCode, Json<Value>)> {
    #[derive(sqlx::FromRow)]
    struct Row {
        id: i64,
        device_name: String,
        transports: String,
        sign_count: i64,
        created_at: DateTime<Utc>,
    }

    let rows: Vec<Row> = sqlx::query_as(
        "SELECT id, device_name, transports, sign_count, created_at FROM web_authn_credentials WHERE user_id = ? ORDER BY created_at DESC",
    )
    .bind(auth.user_id)
    .fetch_all(&state.store.db)
    .await
    .map_err(|e| (StatusCode::INTERNAL_SERVER_ERROR, Json(json!({ "error": e.to_string() }))))?;

    let out = rows
        .into_iter()
        .map(|r| {
            json!({
                "id": r.id,
                "device_name": r.device_name,
                "transports": r.transports,
                "sign_count": r.sign_count,
                "created_at": r.created_at
            })
        })
        .collect();
    Ok(Json(out))
}

pub async fn handle_wa_delete(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
    Path(id): Path<i64>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let res = sqlx::query("DELETE FROM web_authn_credentials WHERE user_id = ? AND id = ?")
        .bind(auth.user_id)
        .bind(id)
        .execute(&state.store.db)
        .await
        .map_err(|e| (StatusCode::INTERNAL_SERVER_ERROR, Json(json!({ "error": e.to_string() }))))?;

    if res.rows_affected() == 0 {
        return Err((
            StatusCode::NOT_FOUND,
            Json(json!({ "error": "credential not found" })),
        ));
    }
    Ok(Json(json!({ "ok": true })))
}