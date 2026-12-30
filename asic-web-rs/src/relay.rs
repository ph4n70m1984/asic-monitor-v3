use crate::state::AppState;
use anyhow::{anyhow, Result};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::time::{Duration, Instant};
use tokio::time::sleep;

#[derive(Debug, Clone, Deserialize, Serialize)]
pub struct SiteRelayConfig {
    pub server_url: String,
    pub api_key: String,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
pub struct RelaySnapshotDto {
    pub ok: bool,
    pub site_tag: String,
    pub updated_unix: i64,
    #[serde(default)]
    pub miners: Vec<Value>,
    #[serde(default)]
    pub whitelist_check_enabled: bool,
    #[serde(default)]
    pub whitelist_active: bool,
    #[serde(default)]
    pub whitelist_checked_unix: i64,
    #[serde(default)]
    pub whitelist_detail: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct RelayCommandReq {
    pub ip: String,
    pub action: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub pools: Option<Value>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub restart: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub relay: Option<Value>,
}

#[derive(Debug, Clone, Deserialize)]
pub struct RelayCommandResp {
    pub ok: bool,
    #[serde(default)]
    pub command_id: String,
    #[allow(dead_code)]
    #[serde(default)]
    pub status: String,
    #[serde(default)]
    pub error: String,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
pub struct RelayCommandStatusDto {
    pub id: String,
    pub site_tag: String,
    pub ip: String,
    pub action: String,
    pub status: String, // queued | sent | ok | error
    #[serde(default)]
    pub error: String,
    #[serde(default)]
    pub created_unix: i64,
    #[serde(default)]
    pub updated_unix: i64,
}

pub async fn get_site_relay_creds(state: &AppState, site_tag: &str) -> Result<(String, String)> {
    let row: Option<(Option<String>,)> =
        sqlx::query_as("SELECT config_enc FROM sites WHERE site_tag = ? LIMIT 1")
            .bind(site_tag)
            .fetch_optional(&state.store.db)
            .await?;

    if let Some((Some(enc),)) = row {
        if !enc.is_empty() {
            let plain = state
                .store
                .crypto
                .decrypt(&enc)
                .map_err(|e| anyhow!("ошибка расшифровки конфига площадки {site_tag}: {e}"))?;
            let cfg: SiteRelayConfig = serde_json::from_str(&plain)
                .map_err(|e| anyhow!("некорректный JSON в config_enc для {site_tag}: {e}"))?;
            if !cfg.server_url.is_empty() && !cfg.api_key.is_empty() {
                return Ok((cfg.server_url, cfg.api_key));
            }
        }
    }

    let env_url = std::env::var("RELAY_URL").unwrap_or_default();
    let env_key = std::env::var("RELAY_API_KEY").unwrap_or_default();
    if !env_url.is_empty() && !env_key.is_empty() {
        return Ok((env_url, env_key));
    }

    Err(anyhow!("не найдены server_url / api_key для площадки {site_tag}"))
}

pub async fn fetch_relay_snapshot(
    http: &reqwest::Client,
    server_url: &str,
    site_tag: &str,
    api_key: &str,
) -> Result<RelaySnapshotDto> {
    let base = server_url.trim().trim_end_matches('/');
    let tag = site_tag.trim();
    let key = api_key.trim();
    if base.is_empty() || tag.is_empty() || key.is_empty() {
        return Err(anyhow!("не заданы server_url, site_tag или api_key"));
    }

    let url = format!("{base}/api/v1/client/sites/{tag}");
    let resp = http
        .get(&url)
        .header("X-API-Key", key)
        .send()
        .await
        .map_err(|e| anyhow!("relay недоступен: {e}"))?;

    let status = resp.status();
    let text = resp.text().await.unwrap_or_default();
    if !status.is_success() {
        return Err(anyhow!("relay HTTP {}: {}", status.as_u16(), text.trim()));
    }

    Ok(serde_json::from_str(&text)?)
}

pub async fn send_relay_command(
    http: &reqwest::Client,
    server_url: &str,
    site_tag: &str,
    api_key: &str,
    cmd: &RelayCommandReq,
) -> Result<RelayCommandResp> {
    let base = server_url.trim().trim_end_matches('/');
    let tag = site_tag.trim();
    let key = api_key.trim();
    if base.is_empty() || tag.is_empty() || key.is_empty() {
        return Err(anyhow!("не заданы server_url, site_tag или api_key"));
    }

    let url = format!("{base}/api/v1/client/sites/{tag}/command");
    let resp = http
        .post(&url)
        .header("X-API-Key", key)
        .json(cmd)
        .send()
        .await
        .map_err(|e| anyhow!("ошибка отправки команды в relay: {e}"))?;

    let status = resp.status();
    let text = resp.text().await.unwrap_or_default();
    if !status.is_success() {
        return Err(anyhow!("relay HTTP {}: {}", status.as_u16(), text.trim()));
    }

    Ok(serde_json::from_str(&text)?)
}

pub async fn poll_relay_command_status<F>(
    http: reqwest::Client,
    server_url: String,
    site_tag: String,
    api_key: String,
    cmd_id: String,
    mut on_status: F,
) where
    F: FnMut(RelayCommandStatusDto) + Send,
{
    let base = server_url.trim().trim_end_matches('/');
    let url = format!(
        "{base}/api/v1/client/sites/{}/commands/{}",
        site_tag.trim(),
        cmd_id.trim()
    );
    let deadline = Instant::now() + Duration::from_secs(45);
    let mut last_status = "queued".to_string();

    while Instant::now() < deadline {
        sleep(Duration::from_millis(1500)).await;

        let Ok(resp) = http.get(&url).header("X-API-Key", api_key.trim()).send().await else {
            continue;
        };
        if !resp.status().is_success() {
            continue;
        }
        let Ok(st) = resp.json::<RelayCommandStatusDto>().await else {
            continue;
        };

        if st.status != last_status {
            last_status = st.status.clone();
            on_status(st.clone());
        }
        if st.status == "ok" || st.status == "error" {
            return;
        }
    }
}