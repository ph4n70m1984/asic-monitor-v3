use crate::models::{CredPair, SiteConfig, VendorCredentials};
use crate::relay::{MinerOutput, PoolEntry as PoolConfig, RelaySiteSnapshot};
use aes::cipher::{generic_array::GenericArray, BlockDecrypt, BlockEncrypt, KeyInit};
use aes::Aes256;
use anyhow::{anyhow, Result};
use asic_rs::core::config::pools::{PoolConfig as AsicPoolConfig, PoolGroupConfig};
use asic_rs::core::data::hashrate::HashRateUnit;
use asic_rs::core::data::pool::PoolURL;
use asic_rs::core::traits::auth::MinerAuth;
use asic_rs::MinerFactory;
use base64::{engine::general_purpose::STANDARD as B64, Engine as _};
use ipnet::IpNet;
use md5::{Digest as _, Md5};
use serde_json::{json, Value};
use sha2::Sha256;
use std::collections::{HashMap, HashSet};
use std::net::{IpAddr, SocketAddr};
use std::sync::Arc;
use std::time::{Duration, SystemTime, UNIX_EPOCH};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::TcpStream;
use tokio::sync::{RwLock, Semaphore};
use tokio::task::JoinSet;
use tokio::time::{sleep, timeout};

#[derive(Debug, Clone, Default)]
pub struct PollTarget {
    pub ip: String,
    pub make: String,
    pub firmware: String,
}

#[derive(Clone)]
pub struct Engine {
    creds: Arc<RwLock<VendorCredentials>>,
    auth_cache: Arc<RwLock<HashMap<String, CredPair>>>,
}

impl Default for Engine {
    fn default() -> Self {
        Self::new()
    }
}

impl Engine {
    pub fn new() -> Self {
        Self {
            creds: Arc::new(RwLock::new(VendorCredentials::default())),
            auth_cache: Arc::new(RwLock::new(HashMap::new())),
        }
    }

    pub async fn set_vendor_credentials(&self, vc: VendorCredentials) {
        *self.creds.write().await = vc;
        self.auth_cache.write().await.clear();
    }

    pub async fn get_vendor_credentials(&self) -> VendorCredentials {
        self.creds.read().await.clone()
    }

    async fn get_cached_auth(&self, ip: &str) -> Option<CredPair> {
        self.auth_cache.read().await.get(ip).cloned()
    }

    async fn set_cached_auth(&self, ip: &str, cp: CredPair) {
        if ip.is_empty() || cp.user.is_empty() {
            return;
        }
        self.auth_cache.write().await.insert(ip.to_string(), cp);
    }

    async fn clear_cached_auth(&self, ip: &str) {
        self.auth_cache.write().await.remove(ip);
    }

    pub async fn build_auth_candidates(
        &self,
        ip: &str,
        user: &str,
        pass: &str,
        make_name: &str,
        firmware: &str,
    ) -> Vec<CredPair> {
        let vc = self.get_vendor_credentials().await;
        let mut list = Vec::new();
        let mut seen = HashSet::new();

        let mut add = |u: &str, p: &str| {
            if u.is_empty() {
                return;
            }
            let key = format!("{}\x00{}", u, p);
            if seen.insert(key) {
                list.push(CredPair {
                    user: u.to_string(),
                    pass: p.to_string(),
                });
            }
        };

        // 1. Кэшированная успешная пара для данного IP
        if let Some(cached) = self.get_cached_auth(ip).await {
            add(&cached.user, &cached.pass);
        }

        // 2. Явно заданные креды площадки
        if !user.is_empty() || !pass.is_empty() {
            add(user, pass);
        }

        // 3. Креды определённого вендора/прошивки
        let fw_low = firmware.to_lowercase();
        let make_low = make_name.to_lowercase();
        if fw_low.contains("vnish") {
            add(&vc.vnish.user, &vc.vnish.pass);
        }
        if make_low.contains("bitmain") || make_low.contains("antminer") {
            add(&vc.bitmain.user, &vc.bitmain.pass);
        }
        if make_low.contains("whatsminer") || make_low.contains("microbt") {
            add(&vc.whatsminer.user, &vc.whatsminer.pass);
        }

        // 4. Все сохранённые пользовательские пары по вендорам
        add(&vc.bitmain.user, &vc.bitmain.pass);
        add(&vc.vnish.user, &vc.vnish.pass);
        add(&vc.whatsminer.user, &vc.whatsminer.pass);

        // 5. Заводские значения по умолчанию
        add("root", "root");
        add("admin", "admin");
        if !pass.is_empty() {
            add("super", pass);
        }
        add("super", "super");

        list
    }

    // -----------------------------------------------------------------------
    // Обёртка под AppState (SiteConfig -> RelaySiteSnapshot)
    // -----------------------------------------------------------------------

    pub async fn scan_and_poll_site(
        &self,
        site: &SiteConfig,
        known_ips: &[String],
        concurrency: usize,
        progress_cb: Option<&(dyn Fn(&str, usize, usize) + Send + Sync)>,
    ) -> Result<RelaySiteSnapshot> {
        let cidrs: Vec<String> = site
            .cidr
            .split(',')
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(ToString::to_string)
            .collect();

        if cidrs.is_empty() {
            return Err(anyhow!("не указан CIDR для площадки {}", site.name));
        }

        let ips = if known_ips.is_empty() {
            self.scan_subnets(&cidrs, progress_cb).await
        } else {
            known_ips.to_vec()
        };

        let miners = self
            .poll_batch(
                &site.id,
                &ips,
                &site.user,
                &site.pass,
                concurrency,
                progress_cb,
            )
            .await;

        let now_unix = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .map(|d| d.as_secs() as i64)
            .unwrap_or(0);

        Ok(RelaySiteSnapshot {
            ok: true,
            site_tag: site.id.clone(),
            updated_unix: now_unix,
            whitelist_check_enabled: false,
            whitelist_active: false,
            whitelist_checked_unix: 0,
            whitelist_detail: String::new(),
            miners,
        })
    }

    // -----------------------------------------------------------------------
    // Сканирование подсетей
    // -----------------------------------------------------------------------

    pub fn expand_cidr(cidr: &str) -> Result<Vec<String>> {
        let net: IpNet = cidr.trim().parse()?;
        let mut ips = Vec::new();
        for addr in net.hosts() {
            if let IpAddr::V4(v4) = addr {
                let octets = v4.octets();
                if octets[3] == 0 || octets[3] == 255 {
                    continue;
                }
            }
            ips.push(addr.to_string());
        }
        Ok(ips)
    }

    async fn probe_miner_cmd(&self, target_ip: &str, cmd_json: &str) -> bool {
        let addr_str = format!("{}:4028", target_ip);
        let addr: SocketAddr = match addr_str.parse() {
            Ok(a) => a,
            Err(_) => return false,
        };

        let mut stream = match timeout(Duration::from_millis(2500), TcpStream::connect(addr)).await {
            Ok(Ok(s)) => s,
            _ => return false,
        };

        let msg = format!("{}\n", cmd_json);
        if timeout(Duration::from_millis(2500), stream.write_all(msg.as_bytes()))
            .await
            .is_err()
        {
            return false;
        }

        let mut buf = vec![0u8; 2048];
        let n = match timeout(Duration::from_millis(2500), stream.read(&mut buf)).await {
            Ok(Ok(n)) => n,
            _ => return false,
        };
        if n == 0 {
            return false;
        }

        let resp = String::from_utf8_lossy(&buf[..n]);
        resp.contains("\"STATUS\"")
            || resp.contains("\"SUMMARY\"")
            || resp.contains("\"Msg\"")
            || resp.contains("\"salt\"")
            || resp.contains("\"code\"")
    }

    async fn is_real_miner(&self, target_ip: &str) -> bool {
        if self
            .probe_miner_cmd(target_ip, r#"{"command":"summary"}"#)
            .await
        {
            return true;
        }
        self.probe_miner_cmd(target_ip, r#"{"cmd":"get.device.info"}"#)
            .await
    }

    pub async fn scan_subnets(
        &self,
        subnets: &[String],
        progress_cb: Option<&(dyn Fn(&str, usize, usize) + Send + Sync)>,
    ) -> Vec<String> {
        let mut all_ips = Vec::new();
        for s in subnets {
            if let Ok(ips) = Self::expand_cidr(s) {
                all_ips.extend(ips);
            }
        }
        if all_ips.is_empty() {
            return Vec::new();
        }

        let total = all_ips.len();
        if let Some(cb) = progress_cb {
            cb("scanning", 0, total);
        }

        let sem = Arc::new(Semaphore::new(32));
        let mut set = JoinSet::new();

        for ip in all_ips {
            let engine = self.clone();
            let sem_clone = sem.clone();
            set.spawn(async move {
                let _permit = sem_clone.acquire().await.ok()?;
                if engine.is_real_miner(&ip).await {
                    Some(ip)
                } else {
                    None
                }
            });
        }

        let mut seen = HashSet::new();
        let mut discovered = Vec::new();
        let mut done = 0usize;
        while let Some(res) = set.join_next().await {
            done += 1;
            if let Some(cb) = progress_cb {
                if done == total || done % 4 == 0 {
                    cb("scanning", done, total);
                }
            }
            if let Ok(Some(ip)) = res {
                if seen.insert(ip.clone()) {
                    discovered.push(ip);
                }
            }
        }
        discovered
    }

    // -----------------------------------------------------------------------
    // Опрос майнеров (нативный asic-rs)
    // -----------------------------------------------------------------------

    pub async fn probe_ports(&self, ip: &str) -> String {
        let ports = ["4028", "80", "443"];
        let mut parts = Vec::with_capacity(ports.len());
        for p in ports {
            let addr_str = format!("{}:{}", ip, p);
            let res = timeout(
                Duration::from_millis(1500),
                TcpStream::connect(&addr_str),
            )
            .await;
            match res {
                Ok(Ok(_)) => parts.push(format!("{}:ok", p)),
                Ok(Err(e)) => parts.push(format!("{}:fail({})", p, e)),
                Err(_) => parts.push(format!("{}:fail(timeout)", p)),
            }
        }
        parts.join(", ")
    }

    pub async fn poll_batch(
        &self,
        site_id: &str,
        ips: &[String],
        user: &str,
        pass: &str,
        concurrency: usize,
        progress_cb: Option<&(dyn Fn(&str, usize, usize) + Send + Sync)>,
    ) -> Vec<MinerOutput> {
        let targets: Vec<PollTarget> = ips
            .iter()
            .map(|ip| PollTarget {
                ip: ip.clone(),
                ..Default::default()
            })
            .collect();
        self.poll_batch_targets(site_id, &targets, user, pass, concurrency, progress_cb)
            .await
    }

    pub async fn poll_batch_targets(
        &self,
        site_id: &str,
        targets: &[PollTarget],
        user: &str,
        pass: &str,
        concurrency: usize,
        progress_cb: Option<&(dyn Fn(&str, usize, usize) + Send + Sync)>,
    ) -> Vec<MinerOutput> {
        if targets.is_empty() {
            return Vec::new();
        }
        let conc = if concurrency == 0 || concurrency > 64 {
            4
        } else {
            concurrency
        };

        let total = targets.len();
        if let Some(cb) = progress_cb {
            cb("polling", 0, total);
        }

        let sem = Arc::new(Semaphore::new(conc));
        let mut set = JoinSet::new();

        for (idx, target) in targets.iter().cloned().enumerate() {
            let engine = self.clone();
            let sem_clone = sem.clone();
            let site = site_id.to_string();
            let u = user.to_string();
            let p = pass.to_string();

            set.spawn(async move {
                let _permit = sem_clone.acquire().await.expect("semaphore closed");
                let out = engine.poll_single(&site, &target, &u, &p).await;
                (idx, out)
            });
        }

        let mut results = vec![MinerOutput::default(); total];
        let mut done = 0usize;
        while let Some(res) = set.join_next().await {
            done += 1;
            if let Some(cb) = progress_cb {
                cb("polling", done, total);
            }
            if let Ok((idx, out)) = res {
                results[idx] = out;
            }
        }
        results
    }

    async fn poll_single(
        &self,
        site_id: &str,
        target: &PollTarget,
        user: &str,
        pass: &str,
    ) -> MinerOutput {
        let ip_addr: IpAddr = match target.ip.parse() {
            Ok(ip) => ip,
            Err(e) => {
                return MinerOutput {
                    ip: target.ip.clone(),
                    site_id: site_id.to_string(),
                    online: false,
                    last_error: format!("невалидный IP: {}", e),
                    ..Default::default()
                };
            }
        };

        let factory = MinerFactory::new()
            .with_identification_timeout_secs(25)
            .with_connectivity_timeout_secs(6)
            .with_connectivity_retries(2)
            .with_port_check(true);

        let mut miner = match factory.get_miner(ip_addr).await {
            Ok(Some(m)) => m,
            Ok(None) | Err(_) => {
                sleep(Duration::from_millis(400)).await;
                match factory.get_miner(ip_addr).await {
                    Ok(Some(m)) => m,
                    Ok(None) => {
                        let probe = self.probe_ports(&target.ip).await;
                        return MinerOutput {
                            ip: target.ip.clone(),
                            site_id: site_id.to_string(),
                            online: false,
                            last_error: format!(
                                "идентификация (GetMiner): устройство не опознано | порты=[{}]",
                                probe
                            ),
                            ..Default::default()
                        };
                    }
                    Err(err) => {
                        let probe = self.probe_ports(&target.ip).await;
                        return MinerOutput {
                            ip: target.ip.clone(),
                            site_id: site_id.to_string(),
                            online: false,
                            last_error: format!(
                                "идентификация (GetMiner): {} | порты=[{}]",
                                err, probe
                            ),
                            ..Default::default()
                        };
                    }
                }
            }
        };

        let creds = self
            .build_auth_candidates(&target.ip, user, pass, &target.make, &target.firmware)
            .await;
        let cached_auth = self.get_cached_auth(&target.ip).await;

        let mut last_user = String::new();
        let mut last_err = String::new();
        let mut data_opt = None;

        for c in creds {
            miner.set_auth(MinerAuth::new(&c.user, &c.pass));
            match miner.get_data_checked().await {
                Ok(checked) => {
                    self.set_cached_auth(&target.ip, c).await;
                    data_opt = Some(checked.data);
                    break;
                }
                Err(err) => {
                    if cached_auth.as_ref() == Some(&c) {
                        self.clear_cached_auth(&target.ip).await;
                    }
                    last_user = c.user;
                    last_err = err.to_string();
                }
            }
        }

        let Some(data) = data_opt else {
            let probe = self.probe_ports(&target.ip).await;
            return MinerOutput {
                ip: target.ip.clone(),
                site_id: site_id.to_string(),
                online: false,
                last_error: format!(
                    "нет данных (GetData, последний логин '{}'): {} | порты=[{}]",
                    last_user, last_err, probe
                ),
                ..Default::default()
            };
        };

        let make = data.device_info.make.to_string();

        let mut min_temp: Option<f64> = None;
        let mut max_temp: Option<f64> = None;
        let mut active_boards = 0i32;
        let mut board_statuses = Vec::with_capacity(data.hashboards.len());

        for b in &data.hashboards {
            let mut board_alive = false;
            for chip in &b.chips {
                if let Some(t) = chip.temperature {
                    let val = t.as_celsius();
                    min_temp = Some(min_temp.map_or(val, |m| m.min(val)));
                    max_temp = Some(max_temp.map_or(val, |m| m.max(val)));
                    board_alive = true;
                }
            }
            if b.hashrate
                .as_ref()
                .map(|h| h.clone().as_unit(HashRateUnit::TeraHash).value)
                .unwrap_or(0.0)
                > 0.0
            {
                board_alive = true;
            }
            if board_alive {
                active_boards += 1;
            }
            board_statuses.push(board_alive);
        }

        if max_temp.is_none() {
            if let Some(avg_t) = data.average_temperature {
                let val = avg_t.as_celsius();
                min_temp = Some(val);
                max_temp = Some(val);
            }
        }

        let fan_rpms: Vec<i32> = data
            .fans
            .iter()
            .filter_map(|f| f.rpm.map(|r| r.as_rpm() as i32))
            .collect();

        let mut out = MinerOutput {
            ip: target.ip.clone(),
            site_id: site_id.to_string(),
            model: data.device_info.model.to_string(),
            make,
            firmware: data.device_info.firmware.to_string(),
            api_version: miner.get_api_version().await.unwrap_or_default(),
            mac: data.mac.map(|m| m.to_string()).unwrap_or_default(),
            is_mining: data.is_mining,
            hashrate_th: data
                .hashrate
                .map(|h| h.as_unit(HashRateUnit::TeraHash).value)
                .unwrap_or(0.0),
            wattage: data.wattage.map(|w| w.as_watts()),
            min_chip_temp: min_temp,
            max_chip_temp: max_temp,
            fan_rpms,
            active_boards,
            total_boards: data.hashboards.len() as i32,
            board_statuses,
            uptime_sec: data.uptime.map(|u| u.as_secs() as i64).unwrap_or(0),
            worker_short: target.ip.clone(),
            online: true,
            ..Default::default()
        };

        let pools = miner.get_pools().await;
        if let Some(p) = pools.iter().flat_map(|g| &g.pools).next() {
            if let Some(url) = &p.url {
                out.pool_url = url.to_string();
            }
            if let Some(u) = &p.user {
                if !u.trim().is_empty() {
                    out.worker_short = u.trim().to_string();
                }
            }
        }

        out
    }

    // -----------------------------------------------------------------------
    // Управление майнерами (asic-rs + fallback WhatsMiner v2/v3)
    // -----------------------------------------------------------------------

    pub async fn execute_action(
        &self,
        ip: &str,
        user: &str,
        pass: &str,
        make_name: &str,
        firmware: &str,
        action: &str,
    ) -> Result<()> {
        if self
            .try_asic_rs_action(ip, user, pass, make_name, firmware, action)
            .await
        {
            return Ok(());
        }

        if self
            .execute_whatsminer_v2_direct(ip, user, pass, action)
            .await
            .is_ok()
        {
            return Ok(());
        }

        self.execute_whatsminer_v3_direct(ip, user, pass, action)
            .await
    }

    async fn try_asic_rs_action(
        &self,
        ip: &str,
        user: &str,
        pass: &str,
        make_name: &str,
        firmware: &str,
        action: &str,
    ) -> bool {
        let Ok(ip_addr) = ip.parse::<IpAddr>() else {
            return false;
        };

        let factory = MinerFactory::new().with_identification_timeout_secs(5);
        let Ok(Some(mut miner)) = factory.get_miner(ip_addr).await else {
            return false;
        };

        let creds = self
            .build_auth_candidates(ip, user, pass, make_name, firmware)
            .await;

        for c in creds {
            miner.set_auth(MinerAuth::new(&c.user, &c.pass));

            let ok = match action {
                "pause" | "stop" => miner.pause(None).await.unwrap_or(false),
                "resume" | "start" => miner.resume(None).await.unwrap_or(false),
                "restart" | "reboot" => miner.restart().await.unwrap_or(false),
                _ => false,
            };

            if ok {
                self.set_cached_auth(ip, c).await;
                return true;
            }
        }

        false
    }

    async fn send_single_tcp(&self, ip: &str, payload: &Value) -> Result<(Value, String)> {
        let addr_str = format!("{}:4028", ip);
        let mut stream = timeout(Duration::from_secs(4), TcpStream::connect(&addr_str))
            .await
            .map_err(|_| anyhow!("tcp connect timeout {}", addr_str))??;

        let mut data = serde_json::to_vec(payload)?;
        data.push(b'\n');

        timeout(Duration::from_secs(6), stream.write_all(&data)).await??;

        let mut buf = vec![0u8; 8192];
        let n = timeout(Duration::from_secs(6), stream.read(&mut buf)).await??;
        if n == 0 {
            return Err(anyhow!("пустой ответ (сокет закрыт майнером)"));
        }

        let resp_text = String::from_utf8_lossy(&buf[..n])
            .trim_end_matches(|c: char| c == '\0' || c == '\r' || c == '\n' || c == ' ')
            .to_string();

        let val: Value = serde_json::from_str(&resp_text)
            .map_err(|_| anyhow!("невалидный JSON: {}", resp_text))?;
        Ok((val, resp_text))
    }

    async fn get_miner_token_v2(&self, ip: &str) -> Result<(String, String, String)> {
        let (resp, _raw) = self
            .send_single_tcp(ip, &json!({"cmd": "get_token"}))
            .await?;

        let msg = resp
            .get("Msg")
            .and_then(|v| v.as_object())
            .ok_or_else(|| anyhow!("нет Msg в ответе get_token"))?;

        let t_time = msg
            .get("time")
            .and_then(|v| v.as_str())
            .unwrap_or("")
            .to_string();
        let salt = msg
            .get("salt")
            .and_then(|v| v.as_str())
            .unwrap_or("")
            .to_string();
        let newsalt = msg
            .get("newsalt")
            .and_then(|v| v.as_str())
            .unwrap_or("")
            .to_string();

        if t_time.is_empty() || salt.is_empty() || newsalt.is_empty() {
            return Err(anyhow!("неполный токен v2"));
        }
        Ok((t_time, salt, newsalt))
    }

    async fn execute_whatsminer_v2_direct(
        &self,
        ip: &str,
        user: &str,
        password: &str,
        action: &str,
    ) -> Result<()> {
        let (t_time, salt, newsalt) = self.get_miner_token_v2(ip).await?;
        let cmd_name = match action {
            "pause" | "stop" => "power_off",
            "resume" | "start" => "power_on",
            "restart" | "reboot" => "reboot",
            _ => return Err(anyhow!("неизвестное действие: {}", action)),
        };

        let vc = self.get_vendor_credentials().await;
        let passwords = unique_non_empty(&[password, &vc.whatsminer.pass, "admin", "super"]);
        let mut last_err = None;

        for pwd in passwords {
            let key_str = md5_crypt_hash(&pwd, &salt);
            let aes_key = Sha256::digest(key_str.as_bytes());
            let sign = md5_crypt_hash(&format!("{}{}", key_str, t_time), &newsalt);

            let mut inner = serde_json::Map::new();
            inner.insert("cmd".into(), json!(cmd_name));
            inner.insert("token".into(), json!(sign));
            if cmd_name == "power_off" {
                inner.insert("respbefore".into(), json!("true"));
            }
            let inner_json = serde_json::to_vec(&Value::Object(inner))?;
            let enc_bytes = aes_encrypt_pkcs7(&inner_json, &aes_key)?;
            let payload = json!({
                "enc": 1,
                "data": B64.encode(&enc_bytes),
            });

            let (mut resp, _) = match self.send_single_tcp(ip, &payload).await {
                Ok(r) => r,
                Err(e) => {
                    last_err = Some(e);
                    continue;
                }
            };

            if let Some(enc_resp) = resp
                .get("enc")
                .and_then(|v| v.as_str())
                .filter(|s| !s.is_empty())
            {
                if let Ok(raw) = B64.decode(enc_resp) {
                    if let Ok(plain) = aes_decrypt_pkcs7(&raw, &aes_key) {
                        if let Ok(dec_val) = serde_json::from_slice::<Value>(&plain) {
                            resp = dec_val;
                        }
                    }
                }
            }

            if resp.get("STATUS").and_then(|v| v.as_str()) == Some("S") {
                self.set_cached_auth(
                    ip,
                    CredPair {
                        user: user.to_string(),
                        pass: pwd,
                    },
                )
                .await;
                return Ok(());
            }
            last_err = Some(anyhow!("ответ v2 {}: {:?}", cmd_name, resp.get("Msg")));
        }

        Err(last_err.unwrap_or_else(|| anyhow!("все пароли отклонены WhatsMiner v2 ({})", ip)))
    }

    async fn get_miner_salt(&self, ip: &str) -> Result<String> {
        let cmds = [
            json!({"cmd": "get.device.info"}),
            json!({"command": "get_token"}),
            json!({"cmd": "get_token"}),
        ];

        for c in cmds {
            let (resp, _) = match self.send_single_tcp(ip, &c).await {
                Ok(r) => r,
                Err(_) => continue,
            };
            if resp.get("STATUS").and_then(|v| v.as_str()) == Some("E") {
                continue;
            }
            if let Some(s) = resp
                .get("salt")
                .and_then(|v| v.as_str())
                .filter(|s| !s.is_empty())
            {
                return Ok(s.to_string());
            }
            if let Some(s) = resp
                .get("msg")
                .and_then(|m| m.get("salt"))
                .and_then(|v| v.as_str())
                .filter(|s| !s.is_empty())
            {
                return Ok(s.to_string());
            }
            if let Some(s) = resp
                .get("Msg")
                .and_then(|m| m.get("salt"))
                .and_then(|v| v.as_str())
                .filter(|s| !s.is_empty())
            {
                return Ok(s.to_string());
            }
        }
        Err(anyhow!("не удалось получить salt"))
    }

    async fn execute_whatsminer_v3_direct(
        &self,
        ip: &str,
        user: &str,
        password: &str,
        action: &str,
    ) -> Result<()> {
        let salt = self.get_miner_salt(ip).await?;
        let vc = self.get_vendor_credentials().await;
        let u = if user.is_empty() {
            &vc.whatsminer.user
        } else {
            user
        };
        let p = if password.is_empty() {
            &vc.whatsminer.pass
        } else {
            password
        };

        let cmd_name = "set.miner.service";
        let params_to_try: &[&str] = match action {
            "pause" | "stop" => &["stop", "disable"],
            "resume" | "start" => &["start", "enable"],
            _ => &["restart"],
        };

        let accounts = unique_non_empty(&[u, &vc.whatsminer.user, "super"]);
        let passwords = unique_non_empty(&[p, &vc.whatsminer.pass, "super"]);

        for acc in &accounts {
            for pwd in &passwords {
                for p_str in params_to_try {
                    for mode in 0..=2 {
                        let ts = SystemTime::now()
                            .duration_since(UNIX_EPOCH)
                            .map(|d| d.as_secs() as i64)
                            .unwrap_or(0);
                        let str_to_hash = format!("{}{}{}{}", cmd_name, pwd, salt, ts);
                        let sha256_data = Sha256::digest(str_to_hash.as_bytes());
                        let token = B64.encode(&sha256_data)[..8].to_string();

                        let final_param = match mode {
                            0 => p_str.to_string(),
                            1 => {
                                let enc = aes_encrypt_pkcs7(p_str.as_bytes(), &sha256_data)?;
                                B64.encode(&enc)
                            }
                            _ => {
                                let jb = serde_json::to_vec(p_str)?;
                                let enc = aes_encrypt_pkcs7(&jb, &sha256_data)?;
                                B64.encode(&enc)
                            }
                        };

                        let payload = json!({
                            "cmd": cmd_name,
                            "ts": ts,
                            "token": token,
                            "account": acc,
                            "param": final_param,
                        });

                        if let Ok((resp, _)) = self.send_single_tcp(ip, &payload).await {
                            let code_ok = resp.get("code").and_then(|v| v.as_f64()) == Some(0.0);
                            let status_ok =
                                resp.get("STATUS").and_then(|v| v.as_str()) == Some("S");
                            let msg_ok = resp
                                .get("msg")
                                .and_then(|v| v.as_str())
                                .map(|m| m.eq_ignore_ascii_case("ok"))
                                .unwrap_or(false);

                            if code_ok || status_ok || msg_ok {
                                return Ok(());
                            }
                        }
                        sleep(Duration::from_millis(150)).await;
                    }
                }
            }
        }
        Err(anyhow!("все комбинации set.miner.service отклонены майнером"))
    }

    // -----------------------------------------------------------------------
    // Смена пулов (asic-rs + fallback WhatsMiner v2/v3)
    // -----------------------------------------------------------------------

    pub async fn set_pools(
        &self,
        ip: &str,
        user: &str,
        pass: &str,
        make_name: &str,
        firmware: &str,
        pools: &[PoolConfig],
    ) -> Result<()> {
        if pools.is_empty() {
            return Err(anyhow!("пустой список пулов"));
        }

        if self
            .try_set_pools_asic_rs(ip, user, pass, make_name, firmware, pools)
            .await
            .is_ok()
        {
            return Ok(());
        }

        let make_low = make_name.to_lowercase();
        if make_low.contains("whatsminer") || make_low.contains("microbt") {
            if self
                .set_pools_whatsminer_v2_direct(ip, user, pass, pools)
                .await
                .is_ok()
            {
                return Ok(());
            }
            return self
                .set_pools_whatsminer_v3_direct(ip, user, pass, pools)
                .await;
        }

        Err(anyhow!(
            "смена пулов для {} ({} {}) не выполнена",
            ip,
            make_name,
            firmware
        ))
    }

    async fn try_set_pools_asic_rs(
        &self,
        ip: &str,
        user: &str,
        pass: &str,
        make_name: &str,
        firmware: &str,
        pools: &[PoolConfig],
    ) -> Result<()> {
        let ip_addr: IpAddr = ip.parse()?;
        let factory = MinerFactory::new().with_identification_timeout_secs(8);
        let mut miner = factory
            .get_miner(ip_addr)
            .await?
            .ok_or_else(|| anyhow!("устройство {} не опознано asic-rs", ip))?;

        if !miner.supports_pools_config() {
            return Err(anyhow!("asic-rs: {} не поддерживает смену пулов", ip));
        }

        let creds = self
            .build_auth_candidates(ip, user, pass, make_name, firmware)
            .await;

        let group = PoolGroupConfig {
            name: "default".to_string(),
            quota: 1,
            pools: pools
                .iter()
                .map(|p| AsicPoolConfig {
                    url: PoolURL::from(p.url.trim().to_string()),
                    username: p.user.trim().to_string(),
                    password: if p.password.trim().is_empty() {
                        "x".to_string()
                    } else {
                        p.password.trim().to_string()
                    },
                })
                .collect(),
        };

        let mut last_err = None;
        for c in creds {
            miner.set_auth(MinerAuth::new(&c.user, &c.pass));
            match miner.set_pools_config(vec![group.clone()]).await {
                Ok(_) => {
                    self.set_cached_auth(ip, c).await;
                    return Ok(());
                }
                Err(e) => last_err = Some(anyhow!("{}", e)),
            }
        }

        Err(last_err.unwrap_or_else(|| anyhow!("не удалось обновить пулы на {}", ip)))
    }

    async fn set_pools_whatsminer_v2_direct(
        &self,
        ip: &str,
        user: &str,
        password: &str,
        pools: &[PoolConfig],
    ) -> Result<()> {
        let (t_time, salt, newsalt) = self.get_miner_token_v2(ip).await?;
        let get_slot = |idx: usize| -> (String, String, String) {
            if let Some(p) = pools.get(idx) {
                let pw = p.password.trim();
                (
                    p.url.trim().to_string(),
                    p.user.trim().to_string(),
                    if pw.is_empty() {
                        "x".to_string()
                    } else {
                        pw.to_string()
                    },
                )
            } else {
                (String::new(), String::new(), String::new())
            }
        };

        let (p1, w1, pw1) = get_slot(0);
        let (p2, w2, pw2) = get_slot(1);
        let (p3, w3, pw3) = get_slot(2);

        let vc = self.get_vendor_credentials().await;
        let passwords = unique_non_empty(&[password, &vc.whatsminer.pass, "admin", "super"]);
        let mut last_err = None;

        for pwd in passwords {
            let key_str = md5_crypt_hash(&pwd, &salt);
            let aes_key = Sha256::digest(key_str.as_bytes());
            let sign = md5_crypt_hash(&format!("{}{}", key_str, t_time), &newsalt);

            let inner = json!({
                "cmd": "update_pools",
                "token": sign,
                "pool1": p1, "worker1": w1, "passwd1": pw1,
                "pool2": p2, "worker2": w2, "passwd2": pw2,
                "pool3": p3, "worker3": w3, "passwd3": pw3,
            });
            let inner_json = serde_json::to_vec(&inner)?;
            let enc_bytes = aes_encrypt_pkcs7(&inner_json, &aes_key)?;
            let payload = json!({
                "enc": 1,
                "data": B64.encode(&enc_bytes),
            });

            let (mut resp, _) = match self.send_single_tcp(ip, &payload).await {
                Ok(r) => r,
                Err(e) => {
                    last_err = Some(e);
                    continue;
                }
            };

            if let Some(enc_resp) = resp
                .get("enc")
                .and_then(|v| v.as_str())
                .filter(|s| !s.is_empty())
            {
                if let Ok(raw) = B64.decode(enc_resp) {
                    if let Ok(plain) = aes_decrypt_pkcs7(&raw, &aes_key) {
                        if let Ok(dec_val) = serde_json::from_slice::<Value>(&plain) {
                            resp = dec_val;
                        }
                    }
                }
            }

            if resp.get("STATUS").and_then(|v| v.as_str()) == Some("S") {
                self.set_cached_auth(
                    ip,
                    CredPair {
                        user: user.to_string(),
                        pass: pwd,
                    },
                )
                .await;
                return Ok(());
            }
            last_err = Some(anyhow!("ответ v2 update_pools: {:?}", resp.get("Msg")));
        }

        Err(last_err
            .unwrap_or_else(|| anyhow!("все пароли отклонены WhatsMiner v2 update_pools ({})", ip)))
    }

    async fn set_pools_whatsminer_v3_direct(
        &self,
        ip: &str,
        user: &str,
        password: &str,
        pools: &[PoolConfig],
    ) -> Result<()> {
        let salt = self.get_miner_salt(ip).await?;
        let vc = self.get_vendor_credentials().await;
        let u = if user.is_empty() {
            &vc.whatsminer.user
        } else {
            user
        };
        let p = if password.is_empty() {
            &vc.whatsminer.pass
        } else {
            password
        };

        let pool_payload: Vec<Value> = pools
            .iter()
            .map(|pl| {
                let pw = if pl.password.is_empty() {
                    "x"
                } else {
                    pl.password.as_str()
                };
                json!({
                    "url": pl.url.trim(),
                    "worker": pl.user.trim(),
                    "passwd": pw,
                })
            })
            .collect();
        let param_json = serde_json::to_vec(&pool_payload)?;

        let cmd_name = "set.miner.pools";
        let accounts = unique_non_empty(&[u, &vc.whatsminer.user, "super"]);
        let passwords = unique_non_empty(&[p, &vc.whatsminer.pass, "super"]);

        for acc in &accounts {
            for pwd in &passwords {
                for mode in 0..=1 {
                    let ts = SystemTime::now()
                        .duration_since(UNIX_EPOCH)
                        .map(|d| d.as_secs() as i64)
                        .unwrap_or(0);
                    let str_to_hash = format!("{}{}{}{}", cmd_name, pwd, salt, ts);
                    let sha256_data = Sha256::digest(str_to_hash.as_bytes());
                    let token = B64.encode(&sha256_data)[..8].to_string();

                    let final_param = if mode == 0 {
                        json!(pool_payload)
                    } else {
                        let enc = match aes_encrypt_pkcs7(&param_json, &sha256_data) {
                            Ok(e) => e,
                            Err(_) => continue,
                        };
                        json!(B64.encode(&enc))
                    };

                    let payload = json!({
                        "cmd": cmd_name,
                        "ts": ts,
                        "token": token,
                        "account": acc,
                        "param": final_param,
                    });

                    if let Ok((resp, _)) = self.send_single_tcp(ip, &payload).await {
                        let code_ok = resp.get("code").and_then(|v| v.as_f64()) == Some(0.0);
                        let status_ok =
                            resp.get("STATUS").and_then(|v| v.as_str()) == Some("S");
                        let msg_ok = resp
                            .get("msg")
                            .and_then(|v| v.as_str())
                            .map(|m| m.eq_ignore_ascii_case("ok"))
                            .unwrap_or(false);

                        if code_ok || status_ok || msg_ok {
                            self.set_cached_auth(
                                ip,
                                CredPair {
                                    user: acc.to_string(),
                                    pass: pwd.to_string(),
                                },
                            )
                            .await;
                            return Ok(());
                        }
                    }
                    sleep(Duration::from_millis(150)).await;
                }
            }
        }

        Err(anyhow!(
            "все комбинации set.miner.pools отклонены майнером {}",
            ip
        ))
    }
}

// ---------------------------------------------------------------------------
// Криптография (AES-256-ECB PKCS7 + MD5-crypt $1$)
// ---------------------------------------------------------------------------

fn aes_encrypt_pkcs7(plain: &[u8], key: &[u8]) -> Result<Vec<u8>> {
    let cipher = Aes256::new_from_slice(key).map_err(|e| anyhow!("aes key error: {}", e))?;
    let bs = 16;
    let pad_len = bs - (plain.len() % bs);
    let mut data = plain.to_vec();
    data.resize(plain.len() + pad_len, pad_len as u8);

    for chunk in data.chunks_mut(bs) {
        cipher.encrypt_block(GenericArray::from_mut_slice(chunk));
    }
    Ok(data)
}

fn aes_decrypt_pkcs7(cipher_text: &[u8], key: &[u8]) -> Result<Vec<u8>> {
    let bs = 16;
    if cipher_text.is_empty() || cipher_text.len() % bs != 0 {
        return Err(anyhow!("invalid ciphertext size"));
    }
    let cipher = Aes256::new_from_slice(key).map_err(|e| anyhow!("aes key error: {}", e))?;
    let mut plain = cipher_text.to_vec();
    for chunk in plain.chunks_mut(bs) {
        cipher.decrypt_block(GenericArray::from_mut_slice(chunk));
    }
    let pad_len = *plain.last().unwrap_or(&0) as usize;
    if pad_len > 0 && pad_len <= bs && pad_len <= plain.len() {
        plain.truncate(plain.len() - pad_len);
    }
    Ok(plain)
}

fn md5_crypt_hash(password: &str, salt: &str) -> String {
    const ITOA64: &[u8] = b"./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz";
    let salt_trimmed = &salt[..salt.len().min(8)];
    let pw = password.as_bytes();
    let sb = salt_trimmed.as_bytes();
    let magic = b"$1$";

    let mut alt = Md5::new();
    alt.update(pw);
    alt.update(sb);
    alt.update(pw);
    let alt_sum = alt.finalize();

    let mut ctx = Md5::new();
    ctx.update(pw);
    ctx.update(magic);
    ctx.update(sb);

    let mut i = pw.len();
    while i > 0 {
        let n = i.min(16);
        ctx.update(&alt_sum[..n]);
        i = i.saturating_sub(16);
    }

    let mut j = pw.len();
    while j != 0 {
        if j & 1 != 0 {
            ctx.update([0u8]);
        } else if let Some(&b) = pw.first() {
            ctx.update([b]);
        }
        j >>= 1;
    }

    let mut final_hash = ctx.finalize();

    for round in 0..1000 {
        let mut c = Md5::new();
        if round & 1 != 0 {
            c.update(pw);
        } else {
            c.update(final_hash);
        }
        if round % 3 != 0 {
            c.update(sb);
        }
        if round % 7 != 0 {
            c.update(pw);
        }
        if round & 1 != 0 {
            c.update(final_hash);
        } else {
            c.update(pw);
        }
        final_hash = c.finalize();
    }

    let b64 = |b2: u8, b1: u8, b0: u8, n: usize| -> String {
        let mut v = ((b2 as u32) << 16) | ((b1 as u32) << 8) | (b0 as u32);
        let mut out = String::with_capacity(n);
        for _ in 0..n {
            out.push(ITOA64[(v & 0x3f) as usize] as char);
            v >>= 6;
        }
        out
    };

    format!(
        "{}{}{}{}{}{}",
        b64(final_hash[0], final_hash[6], final_hash[12], 4),
        b64(final_hash[1], final_hash[7], final_hash[13], 4),
        b64(final_hash[2], final_hash[8], final_hash[14], 4),
        b64(final_hash[3], final_hash[9], final_hash[15], 4),
        b64(final_hash[4], final_hash[10], final_hash[5], 4),
        b64(0, 0, final_hash[11], 2),
    )
}

fn unique_non_empty(items: &[&str]) -> Vec<String> {
    let mut seen = HashSet::new();
    let mut out = Vec::new();
    for &s in items {
        if !s.is_empty() && seen.insert(s.to_string()) {
            out.push(s.to_string());
        }
    }
    out
}