use crate::models::{
    ConfigBackup, DashboardState, MinerOverride, MonitorThresholds, PollingSettings, PushSettings,
    SiteConfig, ThresholdProfile, VendorCredentials,
};
use crate::relay::{PoolEntry, RelayCommandRequest, RelayCommandStatus};
use crate::{storage, AppState};
use std::collections::HashMap;
use std::sync::Arc;
use tauri::{AppHandle, Emitter, State};

#[tauri::command]
pub async fn get_config(state: State<'_, Arc<AppState>>) -> Result<ConfigBackup, String> {
    Ok(state.config.read().await.clone())
}

#[tauri::command]
pub async fn export_config_json(state: State<'_, Arc<AppState>>) -> Result<String, String> {
    let cfg = state.config.read().await;
    storage::export_config_json(&cfg).map_err(|e| e.to_string())
}

#[tauri::command]
pub async fn import_config_json(
    state: State<'_, Arc<AppState>>,
    raw_json: String,
) -> Result<(), String> {
    let cfg = storage::import_config_json(&raw_json).map_err(|e| e.to_string())?;
    storage::write_json_file(&state.config_path, &cfg).map_err(|e| e.to_string())?;
    *state.config.write().await = cfg;
    state.known_ips.write().await.clear();
    Ok(())
}

#[tauri::command]
pub async fn get_dashboard_state(state: State<'_, Arc<AppState>>) -> Result<DashboardState, String> {
    Ok(state.build_dashboard_state().await)
}

#[tauri::command]
pub async fn trigger_poll_now(
    app: AppHandle,
    state: State<'_, Arc<AppState>>,
) -> Result<(), String> {
    let st = Arc::clone(&state);
    tokio::spawn(async move {
        st.poll_all_sites(&app).await;
    });
    Ok(())
}

#[tauri::command]
pub async fn rescan_site(
    app: AppHandle,
    state: State<'_, Arc<AppState>>,
    site_id: String,
) -> Result<(), String> {
    state.known_ips.write().await.remove(&site_id);
    state
        .add_log(format!("Запрошен принудительный перескан площадки {site_id}"))
        .await;
    let st = Arc::clone(&state);
    tokio::spawn(async move {
        st.poll_all_sites(&app).await;
    });
    Ok(())
}

#[tauri::command]
pub async fn clear_logs(
    app: AppHandle,
    state: State<'_, Arc<AppState>>,
) -> Result<(), String> {
    state.logs.write().await.clear();
    let dash = state.build_dashboard_state().await;
    let _ = app.emit("farm:state", &dash);
    Ok(())
}

#[tauri::command]
pub async fn save_sites(
    app: AppHandle,
    state: State<'_, Arc<AppState>>,
    sites: Vec<SiteConfig>,
) -> Result<(), String> {
    {
        let mut cfg = state.config.write().await;
        cfg.sites = sites;
        storage::write_json_file(&state.config_path, &*cfg).map_err(|e| e.to_string())?;
    }
    state.known_ips.write().await.clear();
    let st = Arc::clone(&state);
    tokio::spawn(async move {
        st.poll_all_sites(&app).await;
    });
    Ok(())
}

#[tauri::command]
pub async fn save_thresholds(
    app: AppHandle,
    state: State<'_, Arc<AppState>>,
    thresholds: MonitorThresholds,
) -> Result<(), String> {
    {
        let mut cfg = state.config.write().await;
        cfg.thresholds = thresholds;
        cfg.normalize();
        storage::write_json_file(&state.config_path, &*cfg).map_err(|e| e.to_string())?;
    }
    let dash = state.build_dashboard_state().await;
    let _ = app.emit("farm:state", &dash);
    Ok(())
}

#[tauri::command]
pub async fn save_threshold_profiles(
    app: AppHandle,
    state: State<'_, Arc<AppState>>,
    profiles: Vec<ThresholdProfile>,
) -> Result<(), String> {
    {
        let mut cfg = state.config.write().await;
        cfg.threshold_profiles = profiles;
        cfg.normalize();
        storage::write_json_file(&state.config_path, &*cfg).map_err(|e| e.to_string())?;
    }
    let dash = state.build_dashboard_state().await;
    let _ = app.emit("farm:state", &dash);
    Ok(())
}

#[tauri::command]
pub async fn set_miner_profile_override(
    app: AppHandle,
    state: State<'_, Arc<AppState>>,
    target: String,
    profile_id: String,
) -> Result<(), String> {
    let target_norm = target.trim().to_lowercase();
    if target_norm.is_empty() {
        return Err("не указан MAC или IP майнера".into());
    }

    {
        let mut cfg = state.config.write().await;
        cfg.miner_overrides
            .retain(|o| !o.target.eq_ignore_ascii_case(&target_norm));
        if !profile_id.trim().is_empty() {
            cfg.miner_overrides.push(MinerOverride {
                target: target_norm,
                profile_id: profile_id.trim().to_string(),
            });
        }
        storage::write_json_file(&state.config_path, &*cfg).map_err(|e| e.to_string())?;
    }

    let dash = state.build_dashboard_state().await;
    let _ = app.emit("farm:state", &dash);
    Ok(())
}

#[tauri::command]
pub async fn set_bulk_miner_profile_override(
    app: AppHandle,
    state: State<'_, Arc<AppState>>,
    targets: Vec<String>,
    profile_id: String,
) -> Result<usize, String> {
    let norm_targets: Vec<String> = targets
        .into_iter()
        .map(|t| t.trim().to_lowercase())
        .filter(|t| !t.is_empty())
        .collect();

    if norm_targets.is_empty() {
        return Ok(0);
    }

    let pid = profile_id.trim().to_string();
    let count = norm_targets.len();

    {
        let mut cfg = state.config.write().await;
        cfg.miner_overrides
            .retain(|o| !norm_targets.iter().any(|t| o.target.eq_ignore_ascii_case(t)));

        if !pid.is_empty() {
            for t in norm_targets {
                cfg.miner_overrides.push(MinerOverride {
                    target: t,
                    profile_id: pid.clone(),
                });
            }
        }
        storage::write_json_file(&state.config_path, &*cfg).map_err(|e| e.to_string())?;
    }

    let dash = state.build_dashboard_state().await;
    let _ = app.emit("farm:state", &dash);
    Ok(count)
}

#[tauri::command]
pub async fn save_polling_settings(
    state: State<'_, Arc<AppState>>,
    polling: PollingSettings,
) -> Result<(), String> {
    let mut cfg = state.config.write().await;
    cfg.polling = polling;
    cfg.normalize();
    storage::write_json_file(&state.config_path, &*cfg).map_err(|e| e.to_string())?;
    Ok(())
}

#[tauri::command]
pub async fn save_push_settings(
    state: State<'_, Arc<AppState>>,
    push_settings: PushSettings,
) -> Result<(), String> {
    let mut cfg = state.config.write().await;
    cfg.push_settings = push_settings;
    cfg.normalize();
    storage::write_json_file(&state.config_path, &*cfg).map_err(|e| e.to_string())?;
    Ok(())
}

#[tauri::command]
pub async fn save_vendor_credentials(
    state: State<'_, Arc<AppState>>,
    vendor_credentials: VendorCredentials,
) -> Result<(), String> {
    {
        let mut cfg = state.config.write().await;
        cfg.vendor_credentials = vendor_credentials.clone();
        storage::write_json_file(&state.config_path, &*cfg).map_err(|e| e.to_string())?;
    }
    state
        .engine
        .set_vendor_credentials(vendor_credentials)
        .await;
    Ok(())
}

#[tauri::command]
pub async fn list_plugins(
    state: State<'_, Arc<AppState>>,
) -> Result<Vec<crate::plugins::PluginManifest>, String> {
    let cfg = state.config.read().await;
    Ok(crate::plugins::PluginEngine::builtin_manifests(
        &cfg.plugin_states,
        &cfg.plugin_configs,
    ))
}

#[tauri::command]
pub async fn save_plugins(
    app: AppHandle,
    state: State<'_, Arc<AppState>>,
    plugin_states: HashMap<String, bool>,
    plugin_configs: HashMap<String, serde_json::Value>,
) -> Result<(), String> {
    {
        let mut cfg = state.config.write().await;
        cfg.plugin_states = plugin_states;
        cfg.plugin_configs = plugin_configs;
        storage::write_json_file(&state.config_path, &*cfg).map_err(|e| e.to_string())?;
    }
    let dash = state.build_dashboard_state().await;
    let _ = app.emit("farm:state", &dash);
    Ok(())
}

#[tauri::command]
pub async fn control_miner(
    app: AppHandle,
    state: State<'_, Arc<AppState>>,
    site_id: String,
    ip: String,
    action: String,
) -> Result<String, String> {
    let site = {
        let cfg = state.config.read().await;
        cfg.sites
            .iter()
            .find(|s| s.id == site_id)
            .cloned()
            .ok_or_else(|| format!("Площадка {site_id} не найдена"))?
    };

    if site.vpn_mode == "local" {
        let (make_name, firmware) = {
            let tel = state.telemetry.read().await;
            tel.get(&ip)
                .map(|m| (m.make.clone(), m.firmware.clone()))
                .unwrap_or_default()
        };

        let res = state
            .engine
            .execute_action(&ip, &site.user, &site.pass, &make_name, &firmware, &action)
            .await;

        let (status, error) = match &res {
            Ok(()) => ("ok", String::new()),
            Err(e) => ("error", e.to_string()),
        };

        let _ = app.emit(
            "farm:command_status",
            serde_json::json!({
                "site_id": site_id,
                "command_id": "local",
                "ip": ip,
                "action": action,
                "status": status,
                "error": error,
            }),
        );

        res.map_err(|e| e.to_string())?;
        return Ok("local".to_string());
    }

    let req = RelayCommandRequest {
        ip: ip.clone(),
        action: action.clone(),
        pools: None,
        restart: None,
        relay: None,
    };

    let resp = state
        .relay
        .send_command(&site, &req)
        .await
        .map_err(|e| e.to_string())?;

    let _ = app.emit(
        "farm:command_status",
        serde_json::json!({
            "site_id": site_id,
            "command_id": resp.command_id,
            "ip": ip,
            "action": action,
            "status": if resp.status.is_empty() { "queued".to_string() } else { resp.status },
            "error": resp.error,
        }),
    );

    Ok(resp.command_id)
}

#[tauri::command]
pub async fn set_miner_pools(
    app: AppHandle,
    state: State<'_, Arc<AppState>>,
    site_id: String,
    ip: String,
    pools: Vec<PoolEntry>,
    restart: Option<bool>,
) -> Result<String, String> {
    let site = {
        let cfg = state.config.read().await;
        cfg.sites
            .iter()
            .find(|s| s.id == site_id)
            .cloned()
            .ok_or_else(|| format!("Площадка {site_id} не найдена"))?
    };

    if site.vpn_mode == "local" {
        let (make_name, firmware) = {
            let tel = state.telemetry.read().await;
            tel.get(&ip)
                .map(|m| (m.make.clone(), m.firmware.clone()))
                .unwrap_or_default()
        };

        state
            .engine
            .set_pools(&ip, &site.user, &site.pass, &make_name, &firmware, &pools)
            .await
            .map_err(|e| e.to_string())?;

        if restart.unwrap_or(true) {
            let _ = state
                .engine
                .execute_action(&ip, &site.user, &site.pass, &make_name, &firmware, "restart")
                .await;
        }

        let _ = app.emit(
            "farm:command_status",
            serde_json::json!({
                "site_id": site_id,
                "command_id": "local",
                "ip": ip,
                "action": "set_pools",
                "status": "ok",
                "error": "",
            }),
        );

        return Ok("local".to_string());
    }

    let req = RelayCommandRequest {
        ip: ip.clone(),
        action: "set_pools".to_string(),
        pools: Some(pools),
        restart,
        relay: None,
    };

    let resp = state
        .relay
        .send_command(&site, &req)
        .await
        .map_err(|e| e.to_string())?;

    let _ = app.emit(
        "farm:command_status",
        serde_json::json!({
            "site_id": site_id,
            "command_id": resp.command_id,
            "ip": ip,
            "action": "set_pools",
            "status": if resp.status.is_empty() { "queued".to_string() } else { resp.status },
            "error": resp.error,
        }),
    );

    Ok(resp.command_id)
}

#[tauri::command]
pub async fn get_command_status(
    state: State<'_, Arc<AppState>>,
    site_id: String,
    command_id: String,
) -> Result<RelayCommandStatus, String> {
    if command_id == "local" {
        return Ok(RelayCommandStatus {
            id: "local".to_string(),
            site_tag: site_id,
            ip: String::new(),
            action: String::new(),
            status: "ok".to_string(),
            error: String::new(),
        });
    }

    let site = {
        let cfg = state.config.read().await;
        cfg.sites
            .iter()
            .find(|s| s.id == site_id)
            .cloned()
            .ok_or_else(|| format!("Площадка {site_id} не найдена"))?
    };

    state
        .relay
        .fetch_command_status(&site, &command_id)
        .await
        .map_err(|e| e.to_string())
}