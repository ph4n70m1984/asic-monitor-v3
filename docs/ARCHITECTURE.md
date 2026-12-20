# Архитектура и технологический стек

## Стек технологий

- **Языки:** Go 1.26, Rust (stable), TypeScript, Vue 3 SFC, C/C++ (FFI / NDK 27)
- **Десктоп и мобильный UI:** Wails v3.1.0 (GTK4 / WebKitGTK 6.0 на Linux, WebView2 на Windows, Android SDK 35 / Kotlin / Gradle), Vue 3, Node.js 24, Tailwind CSS
- **Ядро опроса ASIC:** `asic-rs` / `asic-rs-ffi` (подключение через cgo)
- **Сеть и туннелирование:** userspace WireGuard, Relay REST API (HTTP POST + keep-alive)
- **Сборка для роутеров:**
  - `site-agent`: статическая сборка под OpenWrt (`aarch64-unknown-linux-musl` через `zig cc` + `UPX --best --lzma`)
  - `relay-server`: чистый Go (`CGO_ENABLED=0`) под `linux/amd64`, `linux/arm64` и `windows/amd64`; Linux-бинарники сжаты `UPX --best --lzma`
- **CI/CD:** GitHub Actions (`release.yml`) — автосборка под все 6 таргетов, упаковка `.deb`/`.rpm` через `nfpm`, `.AppImage` с валидацией AppStream (`io.github.ph4n70m1984.asic-monitor`), публикация в GitHub Releases

## Схема работы

Проект поддерживает три независимых режима доступа к площадкам:

1. **Локальная сеть (LAN / `direct`):** клиент напрямую сканирует указанную подсеть (CIDR) и опрашивает майнеры через `asic-rs-ffi`.
2. **Встроенный VPN (`auto` / `profile`):** клиент поднимает userspace WireGuard-туннель на основе загруженного конфига и маршрутизирует трафик к нужным подсетям согласно `AllowedIPs`. Один туннель может обслуживать несколько подсетей.
3. **Агент + Relay (`server`):** для площадок за серым IP / NAT без VPN на роутере или мини-ПК площадки запускается `site-agent`, который отправляет телеметрию на ваш собственный `relay-server` (можно развернуть как на VPS, так и прямо на роутере OpenWrt ARM64 или Keenetic с Entware). Клиент получает данные и отправляет команды по REST API по связке `ServerURL` + `site_tag` + `API Key`.

### Сквозное управление питанием площадки (`power-relay`)

Цепочка работает поверх существующей очереди команд и ACK-механизма:
1. **Клиент (Vue + Wails bindings):** `SiteActionsBar.vue` отображает кнопки **ВКЛ / Ребут / ВЫКЛ** только при выборе конкретной площадки (`selectedSite`), если `HasSitePowerRelay(site.id)` вернул `true`. Для выключения/ребута используется двухэтапное подтверждение (диалог + ввод названия площадки).
2. **Бэкенд (`FarmService` / `plugins_bridge.go`):** `ControlSitePowerRelay` проверяет правило в `PowerRelayPlugin` (пауза майнеров перед отключением, кулдаун, busy lock), находит площадку по `ID` в `SiteConfig` и для режимов `server` / `agent` (или при заполненных `ServerURL` + `SiteTag`) отправляет `POST /api/v1/client/sites/{site_tag}/command` с `action: "relay_action"` и объектом `relay`, эмитя `farm:command_status`.
3. **`relay-server` (`cmd/relay-server/main.go`):** принимает `action: "relay_action"` с `relay` (`json.RawMessage`), кладёт в очередь `st.commands`, выдаёт на следующем `push` агенту и фиксирует статус `queued → sent → ok/error` по `POST /api/v1/agent/sites/{site_tag}/ack`.
4. **`site-agent` (`cmd/site-agent/main.go`):** исполняет `relay_action` локально в подсети площадки (`ewelink_lan` — HTTP DIY-запрос на `http://<ip>:8081/zeroconf/switch`, `tuya_local` — точка подключения TCP v3.3/v3.4 на порт `6668`, поддержка `cycle` с задержкой) и отправляет ACK обратно на `relay-server`.

### Бэкап и восстановление плагинов (ConfigBackup v2)

- При экспорте (`ExportConfigJSON`) в JSON включаются `plugin_states` и `plugin_configs` (`omitempty` для совместимости с бэкапами v1).
- При импорте (`ImportConfigJSON`) состояния и конфиги записываются в `FarmService`, сохраняются в `plugins.json` через `savePluginsLocked()` и сразу применяются к работающему `pluginMgr` (`UpdateConfig`, затем `SetEnabled`), после чего `App.vue` через `@config-imported` перезагружает список плагинов и доступность `power-relay`.

### Детектор режима белых списков (БС)

Цепочка работает полностью сквозным образом:
1. **`site-agent`:** при `CHECK_WHITELIST="1"` на каждом цикле опроса выполняет TCP-пробники внешних хостов (`WL_PROBES`, по умолчанию `1.1.1.1:443,8.8.8.8:443`, таймаут 2.5 с). Если внешний контур недоступен, а релей доступен, выставляет `whitelist_active: true`.
2. **`relay-server`:** принимает поля `whitelist_check_enabled`, `whitelist_active`, `whitelist_checked_unix` и `whitelist_detail` в `PushPayload`, хранит их в `siteState`, сохраняет на диск в `snapshots.json`, отдаёт клиенту в `SiteSnapshotResponse` и выводит `wl=ON/off` в heartbeat-логах.
3. **Клиент (Vue 3):** отображает фиолетовый бейдж `🛡 БС` на плитках, в ленте проблемных площадок и в модалке выбора площадки, поднимает такие точки вверх списка (`isSiteProblem`) и при включённой настройке `notifyWhitelist` отправляет нативный push только при смене статуса (`false ↔ true`).

> **Примечание по фоновым уведомлениям Android:** нативные пуши о статусе ASIC и оффлайне работают через Go-бэкенд в связке с Android Foreground Service («Дежурный»). Логика `notifyWhitelist` в текущей версии обрабатывается в `App.vue` (WebView), поэтому при выключенном экране может срабатывать только при открытии приложения до переноса проверки `whitelist_active` в Go-цикл опроса.

## Оптимизации производительности UI

Для плавной работы на больших фермах и мобильном WebView используются:
- `shallowRef` для корневого состояния дашборда (`DashboardState`), чтобы избежать глубокого реактивного проксирования сотен устройств.
- Единый плоский список `MinerFlatList.vue` с `v-memo` на строках майнеров — строка перерисовывается только при изменении значимых полей (статус, хешрейт, температура, платы, обороты вентиляторов, пул, выделение, тема).
- `content-visibility: auto` (`contain-intrinsic-size: 0 56px`) для быстрой прокрутки длинных списков.
- Кастомные CSS-чекбоксы (`custom-check`) для корректного отображения в тёмной и светлой темах Android WebView.
- Адаптивный режим отображения площадок `compactSitesMode` (`> 8` площадок): вместо сетки плиток отображается компактный селектор с поиском, кнопкой сброса `✕` и лентой только проблемных площадок.
- Троттлинг IPC-обновлений состояния (`emitStateNow`) с принудительной отправкой (`emitStateForce`) после критических действий (например, импорта бэкапа).
- Приоритетная сортировка (`priorityScore`): оффлайн → авария / неисправный вентилятор → перегрев / чужой пул → пауза → норма.