use crate::auth::VerifiedAuth;
use crate::state::AppState;
use aes_gcm::{
    aead::{Aead, KeyInit},
    Aes128Gcm, Nonce,
};
use anyhow::{anyhow, Result};
use axum::{
    extract::State,
    http::{HeaderMap, StatusCode},
    Json,
};
use base64::{engine::general_purpose::URL_SAFE_NO_PAD as B64_URL, Engine as _};
use chrono::Utc;
use hkdf::Hkdf;
use p256::{
    ecdh::EphemeralSecret,
    ecdsa::{signature::Signer, Signature, SigningKey},
    EncodedPoint, PublicKey,
};
use rand::RngCore;
use reqwest::Url;
use serde::{Deserialize, Serialize};
use serde_json::json;
use sha2::Sha256;
use std::sync::Arc;

#[derive(Debug, Serialize)]
pub struct PushEvent {
    pub title: String,
    pub body: String,
    pub url: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub tag: Option<String>,
}

#[derive(Debug, Deserialize)]
pub struct PushSubscribeReq {
    pub endpoint: String,
    pub keys: PushKeysReq,
}

#[derive(Debug, Deserialize)]
pub struct PushKeysReq {
    pub p256dh: String,
    pub auth: String,
}

#[derive(Debug, Deserialize)]
pub struct PushUnsubscribeReq {
    pub endpoint: String,
}

pub async fn handle_push_public_key(State(state): State<Arc<AppState>>) -> Json<serde_json::Value> {
    Json(json!({ "public_key": state.vapid_public }))
}

pub async fn handle_push_subscribe(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
    headers: HeaderMap,
    Json(body): Json<PushSubscribeReq>,
) -> Result<Json<serde_json::Value>, (StatusCode, Json<serde_json::Value>)> {
    if body.endpoint.is_empty() {
        return Err((
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": "invalid subscription" })),
        ));
    }
    let ua = headers
        .get(axum::http::header::USER_AGENT)
        .and_then(|v| v.to_str().ok())
        .unwrap_or("")
        .to_string();

    sqlx::query(
        r#"
        INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, user_agent, created_at)
        VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
        ON CONFLICT(endpoint) DO UPDATE SET
            user_id = excluded.user_id,
            p256dh = excluded.p256dh,
            auth = excluded.auth,
            user_agent = excluded.user_agent
        "#,
    )
    .bind(auth.user_id)
    .bind(&body.endpoint)
    .bind(&body.keys.p256dh)
    .bind(&body.keys.auth)
    .bind(&ua)
    .execute(&state.store.db)
    .await
    .map_err(|e| (StatusCode::INTERNAL_SERVER_ERROR, Json(json!({ "error": e.to_string() }))))?;

    Ok(Json(json!({ "ok": true })))
}

pub async fn handle_push_unsubscribe(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
    Json(body): Json<PushUnsubscribeReq>,
) -> Result<Json<serde_json::Value>, (StatusCode, Json<serde_json::Value>)> {
    if body.endpoint.is_empty() {
        return Err((
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": "invalid endpoint" })),
        ));
    }

    let _ = sqlx::query("DELETE FROM push_subscriptions WHERE user_id = ? AND endpoint = ?")
        .bind(auth.user_id)
        .bind(&body.endpoint)
        .execute(&state.store.db)
        .await;

    Ok(Json(json!({ "ok": true })))
}

/// Декодирует base64url без padding (допуская случайный '=' в конце)
fn b64url_decode(s: &str) -> Result<Vec<u8>> {
    let trimmed = s.trim().trim_end_matches('=');
    B64_URL.decode(trimmed).map_err(|e| anyhow!("base64url decode: {e}"))
}

/// Формирует заголовок `Authorization: vapid t=<jwt>, k=<pub>` по RFC 8292 (ES256)
fn build_vapid_auth_header(
    endpoint: &str,
    subject: &str,
    vapid_priv_b64: &str,
    vapid_pub_b64: &str,
) -> Result<String> {
    let url = Url::parse(endpoint)?;
    let origin = url.origin().ascii_serialization();
    let exp = Utc::now().timestamp() + 12 * 3600;

    let header = B64_URL.encode(br#"{"typ":"JWT","alg":"ES256"}"#);
    let claims = json!({
        "aud": origin,
        "exp": exp,
        "sub": subject,
    });
    let payload = B64_URL.encode(serde_json::to_vec(&claims)?);
    let signing_input = format!("{header}.{payload}");

    let priv_bytes = b64url_decode(vapid_priv_b64)?;
    let signing_key =
        SigningKey::from_slice(&priv_bytes).map_err(|e| anyhow!("invalid VAPID private key: {e}"))?;
    let sig: Signature = signing_key.sign(signing_input.as_bytes());
    let sig_b64 = B64_URL.encode(sig.to_bytes());

    let pub_clean = vapid_pub_b64.trim().trim_end_matches('=');
    Ok(format!("vapid t={signing_input}.{sig_b64}, k={pub_clean}"))
}

/// Шифрует payload по RFC 8291 (`aes128gcm`) с ECDH P-256 + HKDF-SHA256 + AES-128-GCM
fn encrypt_web_push_payload(
    plaintext: &[u8],
    ua_public_b64: &str,
    auth_secret_b64: &str,
) -> Result<Vec<u8>> {
    let ua_pub_bytes = b64url_decode(ua_public_b64)?;
    let ua_pub = PublicKey::from_sec1_bytes(&ua_pub_bytes)
        .map_err(|e| anyhow!("invalid p256dh key: {e}"))?;
    let auth_secret = b64url_decode(auth_secret_b64)?;
    if auth_secret.len() != 16 {
        return Err(anyhow!("auth secret must be 16 bytes"));
    }

    // Эфемерный ключ сервера (as)
    let as_secret = EphemeralSecret::random(&mut rand::thread_rng());
    let as_pub_bytes = EncodedPoint::from(as_secret.public_key()).as_bytes().to_vec(); // 65 bytes uncompressed
    let shared = as_secret.diffie_hellman(&ua_pub);

    // 1. IKM = HKDF(salt=auth_secret, ikm=ecdh_secret, info="WebPush: info\0" || ua_pub || as_pub, len=32)
    let mut key_info = Vec::with_capacity(14 + ua_pub_bytes.len() + as_pub_bytes.len());
    key_info.extend_from_slice(b"WebPush: info\0");
    key_info.extend_from_slice(&ua_pub_bytes);
    key_info.extend_from_slice(&as_pub_bytes);

    let hkdf_auth = Hkdf::<Sha256>::new(Some(&auth_secret), shared.raw_secret_bytes());
    let mut ikm = [0u8; 32];
    hkdf_auth
        .expand(&key_info, &mut ikm)
        .map_err(|_| anyhow!("hkdf expand ikm failed"))?;

    // 2. Случайный 16-байтовый salt
    let mut salt = [0u8; 16];
    rand::thread_rng().fill_bytes(&mut salt);

    // 3. CEK (16 bytes) и Nonce (12 bytes)
    let hkdf_msg = Hkdf::<Sha256>::new(Some(&salt), &ikm);
    let mut cek = [0u8; 16];
    let mut nonce_bytes = [0u8; 12];
    hkdf_msg
        .expand(b"Content-Encoding: aes128gcm\0", &mut cek)
        .map_err(|_| anyhow!("hkdf expand cek failed"))?;
    hkdf_msg
        .expand(b"Content-Encoding: nonce\0", &mut nonce_bytes)
        .map_err(|_| anyhow!("hkdf expand nonce failed"))?;

    // 4. Добавляем delimiter 0x02 (последний рекорд)
    let mut padded = Vec::with_capacity(plaintext.len() + 1);
    padded.extend_from_slice(plaintext);
    padded.push(0x02);

    // 5. AES-128-GCM шифрование
    let cipher = Aes128Gcm::new_from_slice(&cek).map_err(|e| anyhow!("aes128 init: {e}"))?;
    let ciphertext = cipher
        .encrypt(Nonce::from_slice(&nonce_bytes), padded.as_ref())
        .map_err(|e| anyhow!("aes128 encrypt: {e}"))?;

    // 6. Заголовок RFC 8188: salt(16) || rs(4, BE=4096) || idlen(1, =65) || as_pub(65) || ciphertext
    let mut out = Vec::with_capacity(16 + 4 + 1 + as_pub_bytes.len() + ciphertext.len());
    out.extend_from_slice(&salt);
    out.extend_from_slice(&4096u32.to_be_bytes());
    out.push(as_pub_bytes.len() as u8);
    out.extend_from_slice(&as_pub_bytes);
    out.extend_from_slice(&ciphertext);
    Ok(out)
}

pub async fn broadcast_push(state: &AppState, user_id: i64, evt: &PushEvent) {
    if state.vapid_public.is_empty() || state.vapid_private.is_empty() {
        return;
    }
    let Ok(payload) = serde_json::to_vec(evt) else {
        return;
    };

    let subs: Vec<(i64, String, String, String)> = if user_id > 0 {
        sqlx::query_as(
            "SELECT id, endpoint, p256dh, auth FROM push_subscriptions WHERE user_id = ?",
        )
        .bind(user_id)
        .fetch_all(&state.store.db)
        .await
        .unwrap_or_default()
    } else {
        sqlx::query_as("SELECT id, endpoint, p256dh, auth FROM push_subscriptions")
            .fetch_all(&state.store.db)
            .await
            .unwrap_or_default()
    };

    for (id, endpoint, p256dh, auth) in subs {
        let encrypted = match encrypt_web_push_payload(&payload, &p256dh, &auth) {
            Ok(b) => b,
            Err(err) => {
                tracing::warn!(sub_id = id, %err, "web push encrypt failed");
                continue;
            }
        };

        let auth_header = match build_vapid_auth_header(
            &endpoint,
            &state.vapid_subject,
            &state.vapid_private,
            &state.vapid_public,
        ) {
            Ok(h) => h,
            Err(err) => {
                tracing::warn!(sub_id = id, %err, "vapid sign failed");
                continue;
            }
        };

        let resp = state
            .http
            .post(&endpoint)
            .header("Authorization", auth_header)
            .header("Content-Encoding", "aes128gcm")
            .header("Content-Type", "application/octet-stream")
            .header("TTL", "60")
            .body(encrypted)
            .send()
            .await;

        match resp {
            Ok(r) => {
                let code = r.status();
                if code == StatusCode::NOT_FOUND || code == StatusCode::GONE {
                    tracing::info!(sub_id = id, %code, "removing expired push subscription");
                    let _ = sqlx::query("DELETE FROM push_subscriptions WHERE id = ?")
                        .bind(id)
                        .execute(&state.store.db)
                        .await;
                } else if !code.is_success() {
                    tracing::warn!(sub_id = id, %code, "push service rejected notification");
                }
            }
            Err(err) => {
                tracing::warn!(sub_id = id, %err, "web push send failed");
            }
        }
    }
}