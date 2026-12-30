# Архитектура и технологический стек

## Стек технологий

- **Языки:** Rust (edition 2024 / stable), TypeScript, Vue 3 SFC
- **Десктопный клиент (`asic-desktop`):** Tauri 2, Vue 3, Vite, Tailwind CSS, `lucide-vue-next`
- **Плагины Tauri:** `tauri-plugin-updater`, `tauri-plugin-process`, `tauri-plugin-notification`, `tauri-plugin-opener`
- **Ядро опроса ASIC:** нативный Rust-крейт `asic-rs` (подключён напрямую через Cargo, без cgo/FFI)
- **Бэкенд-сервисы (Rust):**
  - `asic-site-agent-rs` — агент площадок (сборка под `linux/amd64`, `windows/amd64` и статическая `aarch64-unknown-linux-musl` через `cargo-zigbuild` + UPX для OpenWrt)
  - `asic-relay-rs` — relay-сервер (сборка под `linux/amd64`, `windows/amd64` и статическая `aarch64-unknown-linux-musl` через `cargo-zigbuild` + UPX для OpenWrt)
  - `asic-web-rs` — веб-сервер (`linux/amd64`)
- **CI/CD:** GitHub Actions (`.github/workflows/release.yml`) — сборка Tauri 2 с подписью `minisign` и генерацией `latest.json`, кросс-компиляция всех Rust-бинарников, публикация bridge-файла `asic-monitor.exe` для миграции со старых Go-клиентов.

## Архитектура `asic-desktop`

### Бэкенд (`src-tauri/src/`)

- **`lib.rs` (`AppState`):** хранит состояние в `tokio::sync::RwLock`:
  - `config` (`ConfigBackup`), `registry` (`workers_registry.json`), `telemetry`, `wl_state`, `known_ips`, `notify_state`
  - история метрик `fleet_history` и `site_history` (кольцевой буфер `MAX_HISTORY_POINTS = 240`)
  - фоновые задачи `tokio`: периодический опрос всех площадок (`poll_all_sites`) и тикер планировщика плагинов (`tick_scheduler` каждые 30 сек)
  - `migrate_legacy_config_if_needed` — автоматический поиск и миграция старого `config.json` при первом запуске
- **`models.rs`:** структуры данных и конфига (`ConfigBackup`, `SiteConfig`, `ThresholdProfile`, `MinerOverride`, `PollingSettings`, `PushSettings`, `VendorCredentials`). Использует `#[serde(default)]` и `#[serde(alias = "...")]` (`offlineDelayMins`, `cooldownMins`) для обратной совместимости с Go/веб-версией.
- **`plugins.rs` (`PluginEngine`):** декларативный движок плагинов на базе `PluginManifest` и `FieldSchema`. Реализует:
  - `auto-reboot` (счётчик попыток, cooldown, reset_after, защита от пропуска при неактивной плате)
  - `pool-guard` (подстроки и Regex, алерт или автопауза)
  - `power-relay` (схема правил для `tuya_local` / `ewelink_lan`)
  - `power-scheduler` (индивидуальные правила `pause_time` / `resume_time` / `tz_offset_hours` на площадку)
- **`relay.rs` / `scanner.rs` / `storage.rs` / `commands.rs`:** работа с Relay REST API, локальное сканирование подсетей, сохранение JSON на диск и Tauri IPC-команды.

### Фронтенд (`src/`)

- **`App.vue`:** корневой контейнер, подписки на события `farm:state`, `farm:command_status`, `farm:scan_progress`, фоновая проверка обновлений через `shallowRef<Update | null>(null)` и `scheduleUpdateCheck()`.
- **`UpdateBanner.vue`:** верхняя полоса уведомления о новом релизе с кнопкой **«Обновить»**, прогресс-баром скачивания и автоматическим перезапуском через `relaunch()`.
- **`SettingsModal.vue`:** вертикальная навигация по разделам (`Площадки`, `Профили порогов`, `Опрос и дефолт`, `Уведомления`, `Учётные данные`, `Плагины`), переключатель темы (`dark`/`light`), экспорт/импорт JSON.
- **`PluginRulesBuilder.vue`:** единый визуальный конструктор правил для всех 4 плагинов.
- **`SiteView.vue` / `FleetTable.vue` / `MinerDrawer.vue` / `LogsBar.vue`:** отображение флота, детальной таблицы площадки с плавающей панелью массовых действий, боковой карточки майнера и строки логов.

## Схема доступа к площадкам

1. **Локальная сеть (`local`):** клиент напрямую сканирует CIDR-подсеть и опрашивает майнеры через `asic-rs`.
2. **Агент + Relay (`server`):** для площадок за серым IP / NAT запускается `asic-site-agent-rs`, который пушит телеметрию на `asic-relay-rs`. Десктопный клиент получает снепшоты и отправляет команды по `server_url` + `site_tag` + `api_key`.

## Миграция со старой Go-версии (`v3.0.59 → v3.1.0+`)

1. В каждый релиз GitHub Actions дополнительно загружает portable-бинарник `target/release/asic-desktop.exe` под именем **`asic-monitor.exe`**.
2. Старый Go-апдейтер (`AppVersion = "3.0.59"`) при обнаружении тега выше `3.0.59` скачивает `asic-monitor.exe`, подменяет свой `.exe` и перезапускается.
3. Новый Rust-бинарник при первом старте проверяет `%APPDATA%\asic-monitor\config.json`, `%APPDATA%\AsicMonitor\config.json`, `%APPDATA%\AsicMonitorV3\config.json` и `config.json` рядом с собой, мигрирует его в директорию Tauri и применяет `normalize()`.
4. Все последующие обновления выполняются штатно через `tauri-plugin-updater` по `latest.json`.