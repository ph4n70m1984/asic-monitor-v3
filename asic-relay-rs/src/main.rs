use axum::{
    body::Bytes,
    extract::{ConnectInfo, Path, State},
    http::{HeaderMap, StatusCode},
    response::IntoResponse,
    routing::{get, post},
    Json, Router,
};
use rand::RngCore;
use serde::{Deserialize, Serialize};
use serde_json::{json, value::RawValue, Value};
use std::{
    collections::HashMap,
    net::SocketAddr,
    path::Path as FsPath,
    sync::{Arc, RwLock},
    time::{Duration, SystemTime, UNIX_EPOCH},
};
use subtle::ConstantTimeEq;
use tokio::sync::Mutex as AsyncMutex;
use tower_http::trace::TraceLayer;
use tracing_subscriber::{layer::SubscriberExt, util::SubscriberInitExt};

const CMD_STATUS_TTL_SEC: i64 = 600; // хранить статусы выполненных команд 10 минут
const MAX_PUSH_BODY: usize = 8 << 20; // 8 MB
const MAX_SMALL_BODY: usize = 64 << 10; // 64 KB

fn now_unix() -> i64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or_default()
        .as_secs() as i64
}

fn random_id() -> String {
    let mut b = [0u8; 6];
    rand::thread_rng().fill_bytes(&mut b);
    hex::encode(b)
}

#[derive(Debug, Clone, Serialize, Deserialize)]
struct PendingCommand {
    id: String,
    ip: String,
    action: String, // pause | resume | restart | set_pools | relay_action
    #[serde(skip_serializing_if = "Option::is_none")]
    pools: Option<Box<RawValue>>,
    #[serde(skip_serializing_if = "is_false", default)]
    restart: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    relay: Option<Box<RawValue>>,
}

fn is_false(b: &bool) -> bool {
    !*b
}

#[derive(Debug, Clone, Serialize)]
struct CommandStatus {
    id: String,
    site_tag: String,
    ip: String,
    action: String,
    status: String, // queued | sent | ok | error
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
    created_unix: i64,
    updated_unix: i64,
}

#[derive(Debug, Deserialize)]
struct CommandAckRequest {
    id: String,
    status: String, // ok | error
    #[serde(default)]
    error: String,
}

#[derive(Debug, Deserialize)]
struct PushPayload {
    site_tag: String,
    #[serde(default)]
    miners: Vec<Box<RawValue>>,
    #[serde(default)]
    whitelist_check_enabled: bool,
    #[serde(default)]
    whitelist_active: bool,
    #[serde(default)]
    whitelist_checked_unix: i64,
    #[serde(default)]
    whitelist_detail: String,
}

#[derive(Debug, Serialize)]
struct PushResponse {
    ok: bool,
    commands: Vec<PendingCommand>,
}

#[derive(Debug, Serialize)]
struct SiteSnapshotResponse {
    ok: bool,
    site_tag: String,
    updated_unix: i64,
    miners: Vec<Box<RawValue>>,
    whitelist_check_enabled: bool,
    whitelist_active: bool,
    #[serde(skip_serializing_if = "is_zero_i64")]
    whitelist_checked_unix: i64,
    #[serde(skip_serializing_if = "String::is_empty")]
    whitelist_detail: String,
}

fn is_zero_i64(v: &i64) -> bool {
    *v == 0
}

#[derive(Debug, Deserialize)]
struct CommandRequest {
    #[serde(default)]
    ip: String,
    action: String,
    #[serde(default)]
    pools: Option<Box<RawValue>>,
    #[serde(default)]
    restart: bool,
    #[serde(default)]
    relay: Option<Box<RawValue>>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
struct PersistedSiteSnapshot {
    updated_unix: i64,
    #[serde(default)]
    miners: Vec<Box<RawValue>>,
    #[serde(default)]
    whitelist_check_enabled: bool,
    #[serde(default)]
    whitelist_active: bool,
    #[serde(default, skip_serializing_if = "is_zero_i64")]
    whitelist_checked_unix: i64,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    whitelist_detail: String,
}

#[derive(Debug, Default)]
struct SiteState {
    updated_unix: i64,
    miners: Vec<Box<RawValue>>,
    commands: Vec<PendingCommand>,
    cmd_statuses: HashMap<String, CommandStatus>,
    whitelist_check_enabled: bool,
    whitelist_active: bool,
    whitelist_checked_unix: i64,
    whitelist_detail: String,
}

struct InnerState {
    site_keys: HashMap<String, String>,
    sites: HashMap<String, SiteState>,
    last_mod: Option<SystemTime>,
}

struct RelayServer {
    inner: RwLock<InnerState>,
    save_mu: AsyncMutex<()>,
    file_path: String,
    snapshot_path: String,
}

impl RelayServer {
    fn new(file_path: String, snapshot_path: String, initial_keys: HashMap<String, String>) -> Arc<Self> {
        let srv = Arc::new(Self {
            inner: RwLock::new(InnerState {
                site_keys: initial_keys,
                sites: HashMap::new(),
                last_mod: None,
            }),
            save_mu: AsyncMutex::new(()),
            file_path,
            snapshot_path,
        });
        srv.load_snapshots();
        srv
    }

    fn load_snapshots(&self) {
        if self.snapshot_path.is_empty() {
            return;
        }
        let data = match std::fs::read(&self.snapshot_path) {
            Ok(d) => d,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => return,
            Err(e) => {
                tracing::warn!("ошибка чтения снапшотов {}: {}", self.snapshot_path, e);
                return;
            }
        };
        let raw: HashMap<String, PersistedSiteSnapshot> = match serde_json::from_slice(&data) {
            Ok(r) => r,
            Err(e) => {
                tracing::warn!("ошибка разбора снапшотов {}: {}", self.snapshot_path, e);
                return;
            }
        };

        let mut inner = self.inner.write().unwrap();
        for (tag, snap) in raw {
            let tag = tag.trim().to_string();
            if tag.is_empty() {
                continue;
            }
            inner.sites.insert(
                tag,
                SiteState {
                    updated_unix: snap.updated_unix,
                    miners: snap.miners,
                    cmd_statuses: HashMap::new(),
                    whitelist_check_enabled: snap.whitelist_check_enabled,
                    whitelist_active: snap.whitelist_active,
                    whitelist_checked_unix: snap.whitelist_checked_unix,
                    whitelist_detail: snap.whitelist_detail,
                    ..Default::default()
                },
            );
        }
        let count = inner.sites.len();
        drop(inner);
        tracing::info!("загружены снапшоты из {} (площадок: {})", self.snapshot_path, count);
    }

    async fn save_snapshots(self: Arc<Self>) {
        if self.snapshot_path.is_empty() {
            return;
        }
        let start = std::time::Instant::now();
        let _guard = self.save_mu.lock().await;

        let out: HashMap<String, PersistedSiteSnapshot> = {
            let inner = self.inner.read().unwrap();
            let mut map = HashMap::with_capacity(inner.sites.len());
            for (tag, st) in &inner.sites {
                if st.updated_unix <= 0 && st.miners.is_empty() {
                    continue;
                }
                map.insert(
                    tag.clone(),
                    PersistedSiteSnapshot {
                        updated_unix: st.updated_unix,
                        miners: st.miners.clone(),
                        whitelist_check_enabled: st.whitelist_check_enabled,
                        whitelist_active: st.whitelist_active,
                        whitelist_checked_unix: st.whitelist_checked_unix,
                        whitelist_detail: st.whitelist_detail.clone(),
                    },
                );
            }
            map
        };

        let data = match serde_json::to_vec_pretty(&out) {
            Ok(d) => d,
            Err(e) => {
                tracing::error!("snap: MARSHAL_ERR: {}", e);
                return;
            }
        };

        let path = self.snapshot_path.clone();
        let bytes_len = data.len();
        let res = tokio::task::spawn_blocking(move || -> std::io::Result<()> {
            if let Some(parent) = FsPath::new(&path).parent() {
                if !parent.as_os_str().is_empty() {
                    let _ = std::fs::create_dir_all(parent);
                }
            }
            let tmp_path = format!("{path}.tmp");
            std::fs::write(&tmp_path, &data)?;
            std::fs::rename(&tmp_path, &path)?;
            Ok(())
        })
        .await;

        match res {
            Ok(Ok(())) => tracing::info!("snap: OK bytes={} dur={:?}", bytes_len, start.elapsed()),
            Ok(Err(e)) => tracing::error!("snap: WRITE_ERR: {}", e),
            Err(e) => tracing::error!("snap: JOIN_ERR: {}", e),
        }
    }

    fn is_valid_key(&self, site_tag: &str, got_key: &str) -> bool {
        let inner = self.inner.read().unwrap();
        let Some(want_key) = inner.site_keys.get(site_tag) else {
            return false;
        };
        if want_key.is_empty() || got_key.is_empty() {
            return false;
        }
        want_key.as_bytes().ct_eq(got_key.as_bytes()).into()
    }

    fn start_keys_watcher(self: &Arc<Self>, interval: Duration) {
        if self.file_path.is_empty() {
            return;
        }
        if let Ok(meta) = std::fs::metadata(&self.file_path) {
            if let Ok(mod_time) = meta.modified() {
                self.inner.write().unwrap().last_mod = Some(mod_time);
            }
        }
        let srv = Arc::clone(self);
        tokio::spawn(async move {
            let mut ticker = tokio::time::interval(interval);
            loop {
                ticker.tick().await;
                let Ok(meta) = std::fs::metadata(&srv.file_path) else {
                    continue;
                };
                let Ok(mod_time) = meta.modified() else {
                    continue;
                };
                let unchanged = srv.inner.read().unwrap().last_mod == Some(mod_time);
                if unchanged {
                    continue;
                }
                match load_site_keys_from_file(&srv.file_path) {
                    Ok(keys) => {
                        let count = keys.len();
                        let mut inner = srv.inner.write().unwrap();
                        inner.site_keys = keys;
                        inner.last_mod = Some(mod_time);
                        tracing::info!("ключи обновлены из {} (площадок: {})", srv.file_path, count);
                    }
                    Err(e) => {
                        tracing::warn!(
                            "ошибка перечитывания {} (оставляю старые ключи): {}",
                            srv.file_path,
                            e
                        );
                    }
                }
            }
        });
    }

    fn start_heartbeat(self: &Arc<Self>, interval: Duration) {
        let srv = Arc::clone(self);
        tokio::spawn(async move {
            let mut ticker = tokio::time::interval(interval);
            loop {
                ticker.tick().await;
                let now = now_unix();
                let mut parts = Vec::new();
                {
                    let mut inner = srv.inner.write().unwrap();
                    for (tag, st) in inner.sites.iter_mut() {
                        st.cmd_statuses
                            .retain(|_, cs| now - cs.updated_unix <= CMD_STATUS_TTL_SEC);
                        let age = if st.updated_unix > 0 {
                            now - st.updated_unix
                        } else {
                            -1
                        };
                        let wl = if st.whitelist_check_enabled {
                            if st.whitelist_active {
                                ",wl=ON"
                            } else {
                                ",wl=off"
                            }
                        } else {
                            ""
                        };
                        parts.push(format!(
                            "{}:{{miners={},cmds={},age={}s{}}}",
                            tag,
                            st.miners.len(),
                            st.commands.len(),
                            age,
                            wl
                        ));
                    }
                }
                tracing::info!("hb: sites=[{}]", parts.join(" "));
            }
        });
    }
}

fn api_key_header(headers: &HeaderMap) -> &str {
    headers
        .get("x-api-key")
        .and_then(|v| v.to_str().ok())
        .map(str::trim)
        .unwrap_or("")
}

fn err_json(code: StatusCode, msg: &str) -> (StatusCode, Json<Value>) {
    (code, Json(json!({ "ok": false, "error": msg })))
}

async fn handle_healthz(State(srv): State<Arc<RelayServer>>) -> Json<Value> {
    let inner = srv.inner.read().unwrap();
    Json(json!({
        "ok": true,
        "time": now_unix(),
        "sites_keys": inner.site_keys.len(),
        "snapshots": inner.sites.len()
    }))
}

// POST /api/v1/agent/push
async fn handle_agent_push(
    State(srv): State<Arc<RelayServer>>,
    ConnectInfo(addr): ConnectInfo<SocketAddr>,
    headers: HeaderMap,
    body: Bytes,
) -> Result<Json<PushResponse>, (StatusCode, Json<Value>)> {
    if body.len() > MAX_PUSH_BODY {
        return Err(err_json(StatusCode::PAYLOAD_TOO_LARGE, "body too large"));
    }
    let start = std::time::Instant::now();
    let payload: PushPayload = serde_json::from_slice(&body)
        .map_err(|_| err_json(StatusCode::BAD_REQUEST, "invalid json"))?;

    let site_tag = payload.site_tag.trim().to_string();
    let api_key = api_key_header(&headers);
    if site_tag.is_empty() || !srv.is_valid_key(&site_tag, api_key) {
        tracing::warn!("push: UNAUTH from={} site={:?}", addr, site_tag);
        return Err(err_json(StatusCode::UNAUTHORIZED, "unauthorized"));
    }

    let now = now_unix();
    let miners_count = payload.miners.len();
    let cmds = {
        let mut inner = srv.inner.write().unwrap();
        let st = inner.sites.entry(site_tag.clone()).or_default();
        st.updated_unix = now;
        st.miners = payload.miners;
        st.whitelist_check_enabled = payload.whitelist_check_enabled;
        st.whitelist_active = payload.whitelist_active;
        st.whitelist_checked_unix = payload.whitelist_checked_unix;
        st.whitelist_detail = payload.whitelist_detail;

        let cmds = std::mem::take(&mut st.commands);
        for c in &cmds {
            if let Some(cs) = st.cmd_statuses.get_mut(&c.id) {
                cs.status = "sent".to_string();
                cs.updated_unix = now;
            } else {
                st.cmd_statuses.insert(
                    c.id.clone(),
                    CommandStatus {
                        id: c.id.clone(),
                        site_tag: site_tag.clone(),
                        ip: c.ip.clone(),
                        action: c.action.clone(),
                        status: "sent".to_string(),
                        error: String::new(),
                        created_unix: now,
                        updated_unix: now,
                    },
                );
            }
        }
        cmds
    };

    tokio::spawn(Arc::clone(&srv).save_snapshots());

    for c in &cmds {
        tracing::info!(
            "push: DISPATCH site={} id={} action={} ip={} restart={} status=sent",
            site_tag,
            c.id,
            c.action,
            c.ip,
            c.restart
        );
    }

    tracing::info!(
        "push: OK site={} miners={} dispatched_cmds={} wl_enabled={} wl_active={} dur={:?}",
        site_tag,
        miners_count,
        cmds.len(),
        payload.whitelist_check_enabled,
        payload.whitelist_active,
        start.elapsed()
    );

    Ok(Json(PushResponse {
        ok: true,
        commands: cmds,
    }))
}

// POST /api/v1/agent/sites/{site_tag}/ack
async fn handle_agent_ack(
    State(srv): State<Arc<RelayServer>>,
    ConnectInfo(addr): ConnectInfo<SocketAddr>,
    Path(site_tag): Path<String>,
    headers: HeaderMap,
    body: Bytes,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    if body.len() > MAX_SMALL_BODY {
        return Err(err_json(StatusCode::PAYLOAD_TOO_LARGE, "body too large"));
    }
    let site_tag = site_tag.trim().to_string();
    let api_key = api_key_header(&headers);
    if site_tag.is_empty() || !srv.is_valid_key(&site_tag, api_key) {
        tracing::warn!("ack: UNAUTH from={} site={:?}", addr, site_tag);
        return Err(err_json(StatusCode::UNAUTHORIZED, "unauthorized"));
    }

    let req: CommandAckRequest = serde_json::from_slice(&body)
        .map_err(|_| err_json(StatusCode::BAD_REQUEST, "invalid json"))?;

    let cmd_id = req.id.trim().to_string();
    let status = req.status.trim().to_lowercase();
    if cmd_id.is_empty() || (status != "ok" && status != "error") {
        return Err(err_json(
            StatusCode::BAD_REQUEST,
            "invalid id or status (ok|error)",
        ));
    }

    let err_msg = req.error.trim().to_string();
    let now = now_unix();
    {
        let mut inner = srv.inner.write().unwrap();
        let st = inner.sites.entry(site_tag.clone()).or_default();
        if let Some(cs) = st.cmd_statuses.get_mut(&cmd_id) {
            cs.status = status.clone();
            cs.error = err_msg.clone();
            cs.updated_unix = now;
        } else {
            st.cmd_statuses.insert(
                cmd_id.clone(),
                CommandStatus {
                    id: cmd_id.clone(),
                    site_tag: site_tag.clone(),
                    ip: String::new(),
                    action: String::new(),
                    status: status.clone(),
                    error: err_msg.clone(),
                    created_unix: now,
                    updated_unix: now,
                },
            );
        }
    }

    tracing::info!(
        "ack: site={} id={} status={} err={:?}",
        site_tag,
        cmd_id,
        status,
        err_msg
    );
    Ok(Json(json!({ "ok": true })))
}

// GET /api/v1/client/sites/{site_tag}
async fn handle_client_get_site(
    State(srv): State<Arc<RelayServer>>,
    ConnectInfo(addr): ConnectInfo<SocketAddr>,
    Path(site_tag): Path<String>,
    headers: HeaderMap,
) -> Result<Json<SiteSnapshotResponse>, (StatusCode, Json<Value>)> {
    let site_tag = site_tag.trim().to_string();
    let api_key = api_key_header(&headers);
    if !srv.is_valid_key(&site_tag, api_key) {
        tracing::warn!("client: UNAUTH from={} site={:?} method=GET", addr, site_tag);
        return Err(err_json(StatusCode::UNAUTHORIZED, "unauthorized"));
    }

    let inner = srv.inner.read().unwrap();
    let resp = if let Some(st) = inner.sites.get(&site_tag) {
        SiteSnapshotResponse {
            ok: true,
            site_tag,
            updated_unix: st.updated_unix,
            miners: st.miners.clone(),
            whitelist_check_enabled: st.whitelist_check_enabled,
            whitelist_active: st.whitelist_active,
            whitelist_checked_unix: st.whitelist_checked_unix,
            whitelist_detail: st.whitelist_detail.clone(),
        }
    } else {
        SiteSnapshotResponse {
            ok: true,
            site_tag,
            updated_unix: 0,
            miners: Vec::new(),
            whitelist_check_enabled: false,
            whitelist_active: false,
            whitelist_checked_unix: 0,
            whitelist_detail: String::new(),
        }
    };

    Ok(Json(resp))
}

// GET /api/v1/client/sites/{site_tag}/commands/{command_id}
async fn handle_client_get_cmd(
    State(srv): State<Arc<RelayServer>>,
    Path((site_tag, cmd_id)): Path<(String, String)>,
    headers: HeaderMap,
) -> Result<impl IntoResponse, (StatusCode, Json<Value>)> {
    let site_tag = site_tag.trim();
    let api_key = api_key_header(&headers);
    if !srv.is_valid_key(site_tag, api_key) {
        return Err(err_json(StatusCode::UNAUTHORIZED, "unauthorized"));
    }

    let inner = srv.inner.read().unwrap();
    let found = inner
        .sites
        .get(site_tag)
        .and_then(|st| st.cmd_statuses.get(cmd_id.trim()))
        .cloned();

    match found {
        Some(cs) => Ok(Json(cs)),
        None => Err(err_json(StatusCode::NOT_FOUND, "command not found")),
    }
}

// POST /api/v1/client/sites/{site_tag}/command
async fn handle_client_post_cmd(
    State(srv): State<Arc<RelayServer>>,
    ConnectInfo(addr): ConnectInfo<SocketAddr>,
    Path(site_tag): Path<String>,
    headers: HeaderMap,
    body: Bytes,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    if body.len() > MAX_SMALL_BODY {
        return Err(err_json(StatusCode::PAYLOAD_TOO_LARGE, "body too large"));
    }
    let site_tag = site_tag.trim().to_string();
    let api_key = api_key_header(&headers);
    if !srv.is_valid_key(&site_tag, api_key) {
        tracing::warn!("client: UNAUTH from={} site={:?} method=POST", addr, site_tag);
        return Err(err_json(StatusCode::UNAUTHORIZED, "unauthorized"));
    }

    let req: CommandRequest = serde_json::from_slice(&body)
        .map_err(|_| err_json(StatusCode::BAD_REQUEST, "invalid json"))?;

    let ip = req.ip.trim().to_string();
    let action = req.action.trim().to_lowercase();
    let valid_action = matches!(
        action.as_str(),
        "pause" | "resume" | "restart" | "set_pools" | "relay_action"
    );
    if !valid_action || (action != "relay_action" && ip.is_empty()) {
        return Err(err_json(
            StatusCode::BAD_REQUEST,
            "invalid ip or action (pause|resume|restart|set_pools|relay_action)",
        ));
    }
    if action == "set_pools" {
        let s = req.pools.as_deref().map(|v| v.get().trim()).unwrap_or("");
        if s.is_empty() || s == "null" || s == "[]" {
            return Err(err_json(
                StatusCode::BAD_REQUEST,
                "pools array is required for set_pools",
            ));
        }
    }
    if action == "relay_action" {
        let s = req.relay.as_deref().map(|v| v.get().trim()).unwrap_or("");
        if s.is_empty() || s == "null" {
            return Err(err_json(
                StatusCode::BAD_REQUEST,
                "relay payload is required for relay_action",
            ));
        }
    }

    let now = now_unix();
    let cmd = PendingCommand {
        id: random_id(),
        ip,
        action,
        pools: req.pools,
        restart: req.restart,
        relay: req.relay,
    };

    let q_len = {
        let mut inner = srv.inner.write().unwrap();
        let st = inner.sites.entry(site_tag.clone()).or_default();
        if st.commands.len() >= 100 {
            let drain = st.commands.len() - 99;
            st.commands.drain(0..drain);
        }
        st.commands.push(cmd.clone());
        st.cmd_statuses.insert(
            cmd.id.clone(),
            CommandStatus {
                id: cmd.id.clone(),
                site_tag: site_tag.clone(),
                ip: cmd.ip.clone(),
                action: cmd.action.clone(),
                status: "queued".to_string(),
                error: String::new(),
                created_unix: now,
                updated_unix: now,
            },
        );
        st.commands.len()
    };

    tracing::info!(
        "cmd: QUEUED site={} id={} action={} ip={} restart={} queue_len={}",
        site_tag,
        cmd.id,
        cmd.action,
        cmd.ip,
        cmd.restart,
        q_len
    );

    Ok(Json(json!({
        "ok": true,
        "command_id": cmd.id,
        "status": "queued",
        "command": cmd
    })))
}

fn load_site_keys_from_file(path: &str) -> Result<HashMap<String, String>, String> {
    let data = std::fs::read(path).map_err(|e| e.to_string())?;
    let raw: HashMap<String, String> = serde_json::from_slice(&data).map_err(|e| e.to_string())?;
    let mut out = HashMap::with_capacity(raw.len());
    for (tag, key) in raw {
        let t = tag.trim();
        let k = key.trim();
        if !t.is_empty() && !k.is_empty() {
            out.insert(t.to_string(), k.to_string());
        }
    }
    Ok(out)
}

fn parse_site_keys(raw: &str) -> HashMap<String, String> {
    let mut out = HashMap::new();
    for pair in raw.split(',') {
        let pair = pair.trim();
        if let Some((tag, key)) = pair.split_once(':') {
            let t = tag.trim();
            let k = key.trim();
            if !t.is_empty() && !k.is_empty() {
                out.insert(t.to_string(), k.to_string());
            }
        }
    }
    out
}

#[tokio::main]
async fn main() {
    tracing_subscriber::registry()
        .with(
            tracing_subscriber::EnvFilter::try_from_default_env()
                .unwrap_or_else(|_| "asic_relay_rs=info,tower_http=info".into()),
        )
        .with(tracing_subscriber::fmt::layer())
        .init();

    let addr_raw = std::env::var("RELAY_ADDR")
        .ok()
        .map(|s| s.trim().to_string())
        .filter(|s| !s.is_empty())
        .unwrap_or_else(|| ":8090".to_string());

    let mut sites_file = std::env::var("RELAY_SITES_FILE")
        .ok()
        .map(|s| s.trim().to_string())
        .unwrap_or_default();

    let site_keys = if !sites_file.is_empty() {
        load_site_keys_from_file(&sites_file).unwrap_or_else(|e| {
            eprintln!("не удалось загрузить {}: {}", sites_file, e);
            std::process::exit(1);
        })
    } else if let Ok(raw) = std::env::var("RELAY_SITE_KEYS") {
        let raw = raw.trim();
        if !raw.is_empty() {
            parse_site_keys(raw)
        } else {
            HashMap::new()
        }
    } else if FsPath::new("sites.json").exists() {
        sites_file = "sites.json".to_string();
        load_site_keys_from_file(&sites_file).unwrap_or_else(|e| {
            eprintln!("не удалось загрузить sites.json: {}", e);
            std::process::exit(1);
        })
    } else {
        HashMap::new()
    };

    if site_keys.is_empty() {
        eprintln!("задайте RELAY_SITES_FILE (sites.json) или RELAY_SITE_KEYS (TAG1:KEY1,TAG2:KEY2)");
        std::process::exit(1);
    }

    let snapshots_file = std::env::var("RELAY_SNAPSHOTS_FILE")
        .ok()
        .map(|s| s.trim().to_string())
        .filter(|s| !s.is_empty())
        .unwrap_or_else(|| "snapshots.json".to_string());

    let srv = RelayServer::new(sites_file.clone(), snapshots_file.clone(), site_keys);
    let keys_count = srv.inner.read().unwrap().site_keys.len();

    srv.start_keys_watcher(Duration::from_secs(5));
    srv.start_heartbeat(Duration::from_secs(30));

    let app = Router::new()
        .route("/healthz", get(handle_healthz))
        .route("/api/v1/agent/push", post(handle_agent_push))
        .route("/api/v1/agent/sites/{site_tag}/ack", post(handle_agent_ack))
        .route("/api/v1/client/sites/{site_tag}", get(handle_client_get_site))
        .route(
            "/api/v1/client/sites/{site_tag}/command",
            post(handle_client_post_cmd),
        )
        .route(
            "/api/v1/client/sites/{site_tag}/commands/{command_id}",
            get(handle_client_get_cmd),
        )
        .layer(TraceLayer::new_for_http())
        .with_state(srv);

    let bind_addr: SocketAddr = if addr_raw.starts_with(':') {
        format!("0.0.0.0{addr_raw}")
    } else {
        addr_raw
    }
    .parse()
    .expect("invalid RELAY_ADDR");

    tracing::info!(
        "asic-relay-rs запущен на {} (площадок: {}, файл ключей: {:?}, снапшоты: {:?})",
        bind_addr,
        keys_count,
        sites_file,
        snapshots_file
    );

    let listener = tokio::net::TcpListener::bind(bind_addr).await.unwrap();
    axum::serve(
        listener,
        app.into_make_service_with_connect_info::<SocketAddr>(),
    )
    .await
    .unwrap();
}