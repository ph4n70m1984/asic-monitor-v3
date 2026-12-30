use crate::models::SiteConfig;
use anyhow::{anyhow, Result};
use reqwest::Client;
use serde::{Deserialize, Serialize};
use std::time::Duration;

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct MinerOutput {
    pub ip: String,
    pub site_id: String,
    pub worker_short: String,
    pub make: String,
    pub model: String,
    pub firmware: String,
    pub api_version: String,
    pub mac: String,
    pub pool_url: String,
    pub hashrate_th: f64,
    pub min_chip_temp: Option<f64>,
    pub max_chip_temp: Option<f64>,
    pub wattage: Option<f64>,
    pub fan_rpms: Vec<i32>,
    pub active_boards: i32,
    pub total_boards: i32,
    pub board_statuses: Vec<bool>,
    pub uptime_sec: i64,
    pub is_mining: bool,
    pub online: bool,
    pub last_error: String,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(default)]
pub struct RelaySiteSnapshot {
    pub ok: bool,
    pub site_tag: String,
    pub updated_unix: i64,
    pub whitelist_check_enabled: bool,
    pub whitelist_active: bool,
    pub whitelist_checked_unix: i64,
    pub whitelist_detail: String,
    pub miners: Vec<MinerOutput>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct PoolEntry {
    pub url: String,
    pub user: String,
    pub password: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct RelayCommandRequest {
    pub ip: String,
    /// pause | resume | restart | set_pools | relay_action
    pub action: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub pools: Option<Vec<PoolEntry>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub restart: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub relay: Option<serde_json::Value>,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(default)]
pub struct RelayCommandResponse {
    pub ok: bool,
    pub command_id: String,
    pub status: String,
    pub error: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct RelayCommandStatus {
    pub id: String,
    pub site_tag: String,
    pub ip: String,
    pub action: String,
    /// queued | sent | ok | error
    pub status: String,
    pub error: String,
}

#[derive(Clone)]
pub struct RelayClient {
    http: Client,
}

impl Default for RelayClient {
    fn default() -> Self {
        Self::new()
    }
}

impl RelayClient {
    pub fn new() -> Self {
        let http = Client::builder()
            .timeout(Duration::from_secs(10))
            .pool_max_idle_per_host(8)
            .build()
            .expect("reqwest client");
        Self { http }
    }

    pub async fn fetch_snapshot(&self, site: &SiteConfig) -> Result<RelaySiteSnapshot> {
        let base = site.server_url.trim().trim_end_matches('/');
        let tag = site.site_tag.trim();
        let key = site.api_key.trim();
        if base.is_empty() || tag.is_empty() || key.is_empty() {
            return Err(anyhow!("не заполнены server_url, site_tag или api_key"));
        }

        let url = format!("{base}/api/v1/client/sites/{tag}");
        let resp = self
            .http
            .get(&url)
            .header("X-API-Key", key)
            .send()
            .await?;

        let status = resp.status();
        let body = resp.text().await?;
        if !status.is_success() {
            return Err(anyhow!("HTTP {status}: {}", body.trim()));
        }

        let snap: RelaySiteSnapshot = serde_json::from_str(&body)?;
        Ok(snap)
    }

    pub async fn send_command(
        &self,
        site: &SiteConfig,
        req: &RelayCommandRequest,
    ) -> Result<RelayCommandResponse> {
        let base = site.server_url.trim().trim_end_matches('/');
        let tag = site.site_tag.trim();
        let key = site.api_key.trim();
        if base.is_empty() || tag.is_empty() || key.is_empty() {
            return Err(anyhow!("не настроены параметры relay для {}", site.name));
        }

        let url = format!("{base}/api/v1/client/sites/{tag}/command");
        let resp = self
            .http
            .post(&url)
            .header("X-API-Key", key)
            .json(req)
            .send()
            .await?;

        let status = resp.status();
        let body = resp.text().await?;
        if !status.is_success() {
            return Err(anyhow!("HTTP {status}: {}", body.trim()));
        }

        let parsed: RelayCommandResponse = serde_json::from_str(&body)?;
        if !parsed.ok && !parsed.error.is_empty() {
            return Err(anyhow!("relay отклонил команду: {}", parsed.error));
        }
        Ok(parsed)
    }

    pub async fn fetch_command_status(
        &self,
        site: &SiteConfig,
        cmd_id: &str,
    ) -> Result<RelayCommandStatus> {
        let base = site.server_url.trim().trim_end_matches('/');
        let tag = site.site_tag.trim();
        let key = site.api_key.trim();
        if base.is_empty() || tag.is_empty() || key.is_empty() {
            return Err(anyhow!("не настроены параметры relay для {}", site.name));
        }

        let url = format!("{base}/api/v1/client/sites/{tag}/commands/{cmd_id}");
        let resp = self
            .http
            .get(&url)
            .header("X-API-Key", key)
            .send()
            .await?;

        let status = resp.status();
        let body = resp.text().await?;
        if !status.is_success() {
            return Err(anyhow!("HTTP {status}: {}", body.trim()));
        }

        let parsed: RelayCommandStatus = serde_json::from_str(&body)?;
        Ok(parsed)
    }
}