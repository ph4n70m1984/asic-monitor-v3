use crate::models::{ConfigBackup, WorkerRecord};
use anyhow::{anyhow, Result};
use std::collections::HashMap;
use std::fs;
use std::path::Path;

pub fn write_json_file<T: serde::Serialize>(path: &Path, val: &T) -> Result<()> {
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent)?;
    }
    let raw = serde_json::to_string_pretty(val)?;
    fs::write(path, raw)?;
    Ok(())
}

pub fn load_config(path: &Path) -> Result<ConfigBackup> {
    if !path.exists() {
        return Ok(ConfigBackup::default());
    }
    let raw = fs::read_to_string(path)?;
    import_config_json(&raw)
}

pub fn export_config_json(cfg: &ConfigBackup) -> Result<String> {
    Ok(serde_json::to_string_pretty(cfg)?)
}

pub fn import_config_json(raw_json: &str) -> Result<ConfigBackup> {
    let clean = raw_json.trim_start_matches('\u{feff}').trim();
    if clean.is_empty() {
        return Err(anyhow!("пустой JSON конфигурации"));
    }
    let mut cfg: ConfigBackup =
        serde_json::from_str(clean).map_err(|e| anyhow!("некорректный JSON: {e}"))?;
    cfg.normalize();
    Ok(cfg)
}

pub fn load_registry(path: &Path) -> HashMap<String, WorkerRecord> {
    let Ok(raw) = fs::read_to_string(path) else {
        return HashMap::new();
    };
    serde_json::from_str(&raw).unwrap_or_default()
}