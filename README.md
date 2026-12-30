# ASIC Monitor v3

Кроссплатформенный **self-hosted** комплекс для мониторинга и оперативного управления ASIC-майнерами (Antminer Stock, Vnish, Whatsminer / MicroBT), полностью переписанный на **Rust** и **Tauri 2** — без подписок, облачных зависимостей и dev fee.

## Состав монорепозитория

- **`asic-desktop/`** — десктопный клиент на **Tauri 2 + Rust + Vue 3 + TypeScript** (с автообновлением через GitHub Releases / `latest.json` и миграцией старых конфигов).
- **`asic-site-agent-rs/`** — агент площадок на Rust (для работы за NAT без VPN, включая статическую сборку `musl` + UPX для роутеров **OpenWrt ARM64**).
- **`asic-relay-rs/`** — relay-сервер на Rust (Linux `amd64`, OpenWrt `arm64 musl` + UPX, Windows `amd64`).
- **`asic-web-rs/`** — веб-сервер на Rust (Linux `amd64`).

## Основные возможности

- **Мультиплощадочный мониторинг:** сводная статистика по всем площадкам (хешрейт PH/s, мощность kW, эффективность J/TH, онлайн/оффлайн, алармы, нагрев, пауза), быстрый поиск по IP, воркеру, модели и MAC, фильтрация по статусам, отображение состояния плат и вентиляторов (`Кулеры`).
- **Профили порогов:** раздельные уставки для `air`, `hydro` и `immersion` с приоритетом `персональный override (MAC/IP) → автоподбор по подстрокам модели → глобальный fallback`.
- **Гибкая сетевая связность:**
  - **LAN (`local`):** прямое сканирование CIDR-подсетей с кэшированием IP и прогресс-баром в `SiteView.vue`.
  - **Relay (`server`):** работа за NAT без VPN через связку **`asic-site-agent-rs` + `asic-relay-rs`**.
- **Декларативные плагины (`plugins.rs` + `PluginRulesBuilder.vue`):**
  - `auto-reboot` — авто-перезапуск или пауза по просадке хешрейта, количеству активных плат и перегреву (индивидуальные правила по площадкам).
  - `pool-guard` — контроль Stratum URL и префикса воркера (включая Regex-режим) с мгновенным уведомлением или автопаузой.
  - `power-relay` — конфигурация вводных умных автоматов площадок (`tuya_local` / `ewelink_lan`).
  - `power-scheduler` — индивидуальное расписание паузы и запуска по времени для каждой площадки (с учётом часового пояса).
- **Управление устройствами:** одиночные и массовые команды (`pause`, `resume`, `restart`), смена пулов, массовое назначение профилей порогов через плавающую панель в `SiteView.vue`.
- **Автообновление (OTA):** встроенный `tauri-plugin-updater` с проверкой подписи `minisign`, верхней полоской `UpdateBanner.vue`, прогресс-баром скачивания и настраиваемым интервалом проверки (`update_check_mins`).
- **Совместимость с Go-версией:** автоматическая миграция старого `config.json` при первом запуске (через `#[serde(alias)]` для `offlineDelayMins` и `cooldownMins`), а также выпуск bridge-бинарника `asic-monitor.exe` в релизах для автоматического перехода со старых Go-клиентов `v3.0.59`.

## Поддерживаемые платформы и артефакты релизов

| Компонент | Артефакты в GitHub Releases |
| :--- | :--- |
| **Desktop (Windows, Tauri 2)** | Установщики `.msi` / `-setup.exe`, `latest.json` (для `tauri-plugin-updater`), `asic-monitor.exe` (portable / bridge для миграции с Go) |
| **Агент площадки (`asic-site-agent-rs`)** | `site-agent-linux-amd64`, `site-agent-linux-arm64` (OpenWrt musl, UPX), `site-agent-windows-amd64.exe` |
| **Relay-сервер (`asic-relay-rs`)** | `relay-server-linux-amd64`, `relay-server-linux-arm64` (OpenWrt musl, UPX), `relay-server-windows-amd64.exe` |
| **Веб-сервер (`asic-web-rs`)** | `asic-web-server-linux-amd64` |

## Документация

- [Архитектура и технологический стек](docs/ARCHITECTURE.md)
- [Установка и развёртывание](docs/INSTALLATION.md)
- [Настройка площадок, порогов, бэкапов и плагинов](docs/CONFIGURATION.md)

## Быстрый старт

1. Скачайте актуальный релиз со страницы **Releases** (`v3.1.0+`).
2. Запустите десктопное приложение — при наличии старого `config.json` настройки подтянутся автоматически.
3. Откройте **«Настройки → Площадки»** и добавьте площадку в режиме **LAN** (CIDR) или **Relay** (`server_url`, `site_tag`, `api_key`).
4. При необходимости настройте учётные данные вендоров (Bitmain, Whatsminer, Vnish), профили порогов и плагины.