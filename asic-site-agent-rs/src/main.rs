mod scanner;

use anyhow::{anyhow, Result};
use chrono::Local;
use reqwest::Client;
use scanner::{Engine, MinerOutput, PoolConfig};
use serde::{Deserialize, Serialize};
use serde_json::json;
use std::env;
use std::net::SocketAddr;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};
use tokio::net::TcpStream;
use tokio::time::{sleep, timeout};

#[derive(Debug, Clone, Deserialize)]
struct RelayPayload {
    protocol: String, // ewelink_lan | tuya_local
    ip: String,       // локальный IP автомата
    device_id: String,
    #[serde(default)]
    local_key: String,
    #[serde(default)]
    channel: i32,
    action: String, // on | off | cycle
    #[serde(default)]
    cycle_delay_sec: u64,
}

#[derive(Debug, Clone, Deserialize)]
struct PendingCommand {
    id: String,
    #[serde(default)]
    ip: String,
    action: String, // pause | resume | restart | set_pools | relay_action
    #[serde(default)]
    pools: Vec<PoolConfig>,
    #[serde(default)]
    restart: bool,
    #[serde(default)]
    relay: Option<RelayPayload>,
}

#[derive(Debug, Serialize)]
struct PushPayload {
    site_tag: String,
    miners: Vec<MinerOutput>,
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
struct PushResponse {
    #[serde(default)]
    #[allow(dead_code)]
    ok: bool,
    #[serde(default)]
    commands: Vec<PendingCommand>,
}

#[derive(Debug, Serialize)]
struct CommandAckRequest {
    id: String,
    status: String, // ok | error
    #[serde(skip_serializing_if = "Option::is_none")]
    error: Option<String>,
}

fn log_line(msg: impl AsRef<str>) {
    let ts = Local::now().format("%Y/%m/%d %H:%M:%S%.6f");
    eprintln!("{} {}", ts, msg.as_ref());
}

async fn send_command_ack(
    client: &Client,
    server_url: &str,
    site_tag: &str,
    api_key: &str,
    cmd_id: &str,
    exec_err: Option<&anyhow::Error>,
) {
    if cmd_id.is_empty() {
        return;
    }

    let ack = match exec_err {
        Some(err) => CommandAckRequest {
            id: cmd_id.to_string(),
            status: "error".to_string(),
            error: Some(err.to_string()),
        },
        None => CommandAckRequest {
            id: cmd_id.to_string(),
            status: "ok".to_string(),
            error: None,
        },
    };

    let url = format!("{}/api/v1/agent/sites/{}/ack", server_url, site_tag);
    match client
        .post(&url)
        .header("X-API-Key", api_key)
        .json(&ack)
        .send()
        .await
    {
        Ok(resp) => {
            let status = resp.status();
            if status != reqwest::StatusCode::OK {
                log_line(format!(
                    "[ack] relay вернул HTTP {} для id={} status={}",
                    status.as_u16(),
                    cmd_id,
                    ack.status
                ));
            }
        }
        Err(err) => {
            log_line(format!(
                "[ack] ошибка отправки id={} status={}: {}",
                cmd_id, ack.status, err
            ));
        }
    }
}

#[tokio::main]
async fn main() {
    let server_url = env::var("RELAY_URL")
        .unwrap_or_default()
        .trim()
        .trim_end_matches('/')
        .to_string();
    let site_tag = env::var("SITE_TAG").unwrap_or_default().trim().to_string();
    let api_key = env::var("API_KEY").unwrap_or_default().trim().to_string();
    let cidr_raw = env::var("SITE_CIDR").unwrap_or_default().trim().to_string();

    if server_url.is_empty() || site_tag.is_empty() || api_key.is_empty() || cidr_raw.is_empty() {
        log_line("задайте обязательные env: RELAY_URL, SITE_TAG, API_KEY, SITE_CIDR");
        std::process::exit(1);
    }

    let cidrs = split_csv(&cidr_raw);
    let user = env::var("ASIC_USER").unwrap_or_default();
    let pass = env::var("ASIC_PASS").unwrap_or_default();
    let poll_sec = env_int("POLL_SEC", 30, 5, 3600);
    let scan_mins = env_int("SCAN_MINS", 5, 1, 1440);
    let concurrency = env_int("CONCURRENCY", 2, 1, 16) as usize;

    let check_whitelist_enabled = env_bool("CHECK_WHITELIST", false);
    let mut wl_probes = split_csv(&env::var("WL_PROBES").unwrap_or_default());
    if wl_probes.is_empty() {
        wl_probes = vec!["1.1.1.1:443".to_string(), "8.8.8.8:443".to_string()];
    }

    let engine = Engine::new();
    let http_client = Client::builder()
        .timeout(Duration::from_secs(15))
        .build()
        .expect("не удалось инициализировать HTTP-клиент");

    log_line(format!(
        "asic-site-agent (rust) запущен: tag={} cidrs={:?} -> {} (опрос {}с, скан {}м, check_wl={})",
        site_tag, cidrs, server_url, poll_sec, scan_mins, check_whitelist_enabled
    ));

    let mut known_ips = engine.scan_subnets(&cidrs).await;
    log_line(format!(
        "первичный скан завершён, найдено устройств: {}",
        known_ips.len()
    ));
    let mut last_scan = Instant::now();

    let mut last_wl_active = false;
    let mut last_wl_changed: Option<chrono::DateTime<Local>> = None;

    loop {
        if last_scan.elapsed() >= Duration::from_secs((scan_mins as u64) * 60)
            || known_ips.is_empty()
        {
            let found = engine.scan_subnets(&cidrs).await;
            if !found.is_empty() {
                known_ips = found;
                log_line(format!("обновлён список IP: {} устройств", known_ips.len()));
            }
            last_scan = Instant::now();
        }

        let miners = engine
            .poll_batch(&site_tag, &known_ips, &user, &pass, concurrency)
            .await;

        let mut wl_active = false;
        let mut wl_checked_unix = 0i64;
        let mut wl_detail = String::new();

        if check_whitelist_enabled {
            let now_local = Local::now();
            wl_checked_unix = SystemTime::now()
                .duration_since(UNIX_EPOCH)
                .map(|d| d.as_secs() as i64)
                .unwrap_or(0);

            let (active, detail) = check_whitelist(&wl_probes).await;
            wl_active = active;

            if last_wl_changed.is_none() || wl_active != last_wl_active {
                last_wl_active = wl_active;
                last_wl_changed = Some(now_local);
            }

            let ts = last_wl_changed
                .unwrap_or(now_local)
                .format("%H:%M:%S")
                .to_string();

            if wl_active {
                wl_detail = format!("Включён с {} • {}", ts, detail);
                log_line(format!("[whitelist] ACTIVE: {}", wl_detail));
            } else {
                wl_detail = format!("Выключен с {} • {}", ts, detail);
            }
        }

        let payload = PushPayload {
            site_tag: site_tag.clone(),
            miners: miners.clone(),
            whitelist_check_enabled: check_whitelist_enabled,
            whitelist_active: wl_active,
            whitelist_checked_unix: wl_checked_unix,
            whitelist_detail: wl_detail,
        };

        let push_url = format!("{}/api/v1/agent/push", server_url);
        match http_client
            .post(&push_url)
            .header("X-API-Key", &api_key)
            .json(&payload)
            .send()
            .await
        {
            Err(err) => {
                log_line(format!("ошибка отправки на relay ({}): {}", server_url, err));
            }
            Ok(resp) => {
                let status = resp.status();
                let body = resp.bytes().await.unwrap_or_default();
                let limit = body.len().min(1 << 20);
                let body_slice = &body[..limit];

                if status != reqwest::StatusCode::OK {
                    let text = String::from_utf8_lossy(body_slice).trim().to_string();
                    log_line(format!("relay вернул HTTP {}: {}", status.as_u16(), text));
                } else if let Ok(pr) = serde_json::from_slice::<PushResponse>(body_slice) {
                    for cmd in pr.commands {
                        handle_command(
                            &http_client,
                            &engine,
                            &server_url,
                            &site_tag,
                            &api_key,
                            &user,
                            &pass,
                            &miners,
                            cmd,
                        )
                        .await;
                    }
                }
            }
        }

        sleep(Duration::from_secs(poll_sec as u64)).await;
    }
}

#[allow(clippy::too_many_arguments)]
async fn handle_command(
    http_client: &Client,
    engine: &Engine,
    server_url: &str,
    site_tag: &str,
    api_key: &str,
    user: &str,
    pass: &str,
    miners: &[MinerOutput],
    cmd: PendingCommand,
) {
    if cmd.action == "relay_action" {
        let Some(r) = cmd.relay else {
            let err = anyhow!("пустой payload relay для команды {}", cmd.id);
            log_line(format!("[cmd:relay] FAIL id={} err={}", cmd.id, err));
            send_command_ack(http_client, server_url, site_tag, api_key, &cmd.id, Some(&err)).await;
            return;
        };

        log_line(format!(
            "[cmd:relay] START id={} proto={} ip={} dev={} ch={} action={} cycle_delay={}s",
            cmd.id, r.protocol, r.ip, r.device_id, r.channel, r.action, r.cycle_delay_sec
        ));

        let start = Instant::now();
        let res = execute_relay_action(http_client, &r).await;
        match &res {
            Ok(()) => log_line(format!(
                "[cmd:relay] OK id={} proto={} ip={} action={} dur={:?}",
                cmd.id,
                r.protocol,
                r.ip,
                r.action,
                start.elapsed()
            )),
            Err(err) => log_line(format!(
                "[cmd:relay] FAIL id={} proto={} ip={} action={} dur={:?} err={}",
                cmd.id,
                r.protocol,
                r.ip,
                r.action,
                start.elapsed(),
                err
            )),
        }
        send_command_ack(
            http_client,
            server_url,
            site_tag,
            api_key,
            &cmd.id,
            res.as_ref().err(),
        )
        .await;
        return;
    }

    let miner = miners.iter().find(|m| m.ip == cmd.ip);
    let found = miner.is_some();
    let make_name = miner.map(|m| m.make.as_str()).unwrap_or("");
    let firmware = miner.map(|m| m.firmware.as_str()).unwrap_or("");
    let api_ver = miner.map(|m| m.api_version.as_str()).unwrap_or("");
    let online = miner.map(|m| m.online).unwrap_or(false);
    let is_mining = miner.map(|m| m.is_mining).unwrap_or(false);
    let hash_th = miner.map(|m| m.hashrate_th).unwrap_or(0.0);

    if cmd.action == "set_pools" {
        log_line(format!(
            "[cmd] IN id={} action=set_pools ip={} restart={} slots={} found={} make={:?} fw={:?} api={:?}",
            cmd.id, cmd.ip, cmd.restart, cmd.pools.len(), found, make_name, firmware, api_ver
        ));

        let start = Instant::now();
        if let Err(err) = engine
            .set_pools(&cmd.ip, user, pass, make_name, firmware, &cmd.pools)
            .await
        {
            log_line(format!(
                "[cmd] FAIL id={} action=set_pools ip={} dur={:?} err={}",
                cmd.id,
                cmd.ip,
                start.elapsed(),
                err
            ));
            send_command_ack(http_client, server_url, site_tag, api_key, &cmd.id, Some(&err)).await;
            return;
        }
        log_line(format!(
            "[cmd] OK id={} action=set_pools ip={} slots={} dur={:?}",
            cmd.id,
            cmd.ip,
            cmd.pools.len(),
            start.elapsed()
        ));

        if cmd.restart {
            log_line(format!(
                "[cmd:restart] START (after set_pools) id={} ip={} found={} online={} is_mining={} make={:?} fw={:?} api={:?} user={:?} pass_set={}",
                cmd.id, cmd.ip, found, online, is_mining, make_name, firmware, api_ver, user, !pass.is_empty()
            ));
            let start_rst = Instant::now();
            match engine
                .execute_action(&cmd.ip, user, pass, make_name, firmware, "restart")
                .await
            {
                Ok(()) => {
                    log_line(format!(
                        "[cmd:restart] OK (after set_pools) id={} ip={} dur={:?}",
                        cmd.id,
                        cmd.ip,
                        start_rst.elapsed()
                    ));
                    send_command_ack(http_client, server_url, site_tag, api_key, &cmd.id, None).await;
                }
                Err(err) => {
                    let wrapped = anyhow!("пулы обновлены, но ошибка перезагрузки: {}", err);
                    log_line(format!(
                        "[cmd:restart] FAIL (after set_pools) id={} ip={} dur={:?} err={}",
                        cmd.id,
                        cmd.ip,
                        start_rst.elapsed(),
                        err
                    ));
                    send_command_ack(
                        http_client,
                        server_url,
                        site_tag,
                        api_key,
                        &cmd.id,
                        Some(&wrapped),
                    )
                    .await;
                }
            }
        } else {
            send_command_ack(http_client, server_url, site_tag, api_key, &cmd.id, None).await;
        }
        return;
    }

    let tag = format!("cmd:{}", cmd.action);
    log_line(format!(
        "[{}] START id={} ip={} found={} online={} is_mining={} hashrate={:.2}TH make={:?} fw={:?} api={:?} user={:?} pass_set={}",
        tag, cmd.id, cmd.ip, found, online, is_mining, hash_th, make_name, firmware, api_ver, user, !pass.is_empty()
    ));

    let start = Instant::now();
    let res = engine
        .execute_action(&cmd.ip, user, pass, make_name, firmware, &cmd.action)
        .await;
    match &res {
        Ok(()) => log_line(format!(
            "[{}] OK id={} ip={} make={:?} fw={:?} api={:?} dur={:?}",
            tag,
            cmd.id,
            cmd.ip,
            make_name,
            firmware,
            api_ver,
            start.elapsed()
        )),
        Err(err) => log_line(format!(
            "[{}] FAIL id={} ip={} make={:?} fw={:?} api={:?} dur={:?} err={}",
            tag,
            cmd.id,
            cmd.ip,
            make_name,
            firmware,
            api_ver,
            start.elapsed(),
            err
        )),
    }
    send_command_ack(
        http_client,
        server_url,
        site_tag,
        api_key,
        &cmd.id,
        res.as_ref().err(),
    )
    .await;
}

async fn execute_relay_action(client: &Client, r: &RelayPayload) -> Result<()> {
    let proto = r.protocol.trim().to_lowercase();
    let action = r.action.trim().to_lowercase();

    let set_state = |on: bool| {
        let proto = proto.clone();
        async move {
            match proto.as_str() {
                "ewelink_lan" => {
                    ewelink_lan_switch(client, &r.ip, &r.device_id, &r.local_key, r.channel, on)
                        .await
                }
                "tuya_local" => {
                    tuya_local_switch(&r.ip, &r.device_id, &r.local_key, r.channel, on)
                }
                _ => Err(anyhow!("неизвестный протокол реле: {:?}", r.protocol)),
            }
        }
    };

    match action.as_str() {
        "on" => set_state(true).await,
        "off" => set_state(false).await,
        "cycle" => {
            let delay = if r.cycle_delay_sec == 0 {
                15
            } else {
                r.cycle_delay_sec
            };
            set_state(false)
                .await
                .map_err(|e| anyhow!("ошибка отключения в cycle: {}", e))?;
            log_line(format!(
                "[cmd:relay] cycle: ожидание {}с перед включением {}...",
                delay, r.ip
            ));
            sleep(Duration::from_secs(delay)).await;
            set_state(true)
                .await
                .map_err(|e| anyhow!("ошибка повторного включения в cycle: {}", e))?;
            Ok(())
        }
        _ => Err(anyhow!("неизвестное действие реле: {:?}", r.action)),
    }
}

async fn ewelink_lan_switch(
    client: &Client,
    ip: &str,
    device_id: &str,
    _local_key: &str,
    _channel: i32,
    on: bool,
) -> Result<()> {
    let state = if on { "on" } else { "off" };
    let body = json!({
        "deviceid": device_id,
        "data": {
            "switch": state,
        }
    });

    let url = format!("http://{}:8081/zeroconf/switch", ip.trim());
    let resp = client
        .post(&url)
        .json(&body)
        .send()
        .await
        .map_err(|e| anyhow!("ewelink_lan POST {}: {}", url, e))?;

    let status = resp.status();
    let resp_bytes = resp.bytes().await.unwrap_or_default();
    let limit = resp_bytes.len().min(4096);
    if status != reqwest::StatusCode::OK {
        let text = String::from_utf8_lossy(&resp_bytes[..limit])
            .trim()
            .to_string();
        return Err(anyhow!("ewelink_lan HTTP {}: {}", status.as_u16(), text));
    }
    Ok(())
}

fn tuya_local_switch(
    ip: &str,
    device_id: &str,
    local_key: &str,
    channel: i32,
    on: bool,
) -> Result<()> {
    if ip.trim().is_empty() || device_id.trim().is_empty() || local_key.trim().is_empty() {
        return Err(anyhow!(
            "tuya_local: не заполнены ip, device_id или local_key"
        ));
    }
    Err(anyhow!(
        "tuya_local (ip={}, dev={}, ch={}, on={}): протокол v3.3/v3.4 ещё не подключён",
        ip,
        device_id,
        channel,
        on
    ))
}

async fn probe_tcp(addr: &str, dur: Duration) -> bool {
    if let Ok(sock_addr) = addr.parse::<SocketAddr>() {
        return matches!(timeout(dur, TcpStream::connect(sock_addr)).await, Ok(Ok(_)));
    }
    matches!(timeout(dur, TcpStream::connect(addr)).await, Ok(Ok(_)))
}

async fn check_whitelist(probes: &[String]) -> (bool, String) {
    for addr in probes {
        if probe_tcp(addr, Duration::from_millis(2500)).await {
            return (false, "Обычный режим (внешний контур доступен)".to_string());
        }
    }
    (true, "Внешний контур недоступен, релей доступен".to_string())
}

fn split_csv(raw: &str) -> Vec<String> {
    raw.split(',')
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(ToString::to_string)
        .collect()
}

fn env_bool(key: &str, def: bool) -> bool {
    let s = env::var(key).unwrap_or_default().trim().to_lowercase();
    match s.as_str() {
        "1" | "true" | "yes" | "on" => true,
        "0" | "false" | "no" | "off" => false,
        _ => def,
    }
}

fn env_int(key: &str, def: i64, min_val: i64, max_val: i64) -> i64 {
    let s = env::var(key).unwrap_or_default().trim().to_string();
    if s.is_empty() {
        return def;
    }
    match s.parse::<i64>() {
        Ok(v) => v.clamp(min_val, max_val),
        Err(_) => def,
    }
}