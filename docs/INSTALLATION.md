# Установка и запуск

Все готовые сборки публикуются в разделе **GitHub Releases**.

## Десктопный клиент (Windows, Tauri 2)

1. Скачайте установщик (`.msi` или `-setup.exe`) либо portable-файл `asic-monitor.exe` из последнего релиза.
2. Запустите приложение.
3. Если ранее использовалась старая Go-версия (`v3.0.59`), она при запуске сама увидит новый релиз (`v3.1.0+`), скачает `asic-monitor.exe`, заменит себя и перезапустится с автоматической миграцией `config.json`.
4. Дальнейшие обновления приходят автоматически через верхнюю полоску **`UpdateBanner`** (с проверкой подписи `minisign`).

## Сборка десктопа из исходников

Требования: Node.js 20+, Rust (stable), WebView2 (на Windows).

```powershell
cd asic-desktop
npm ci
npm run build
npx tauri build
```

## Развёртывание `asic-relay-rs`

### OpenWrt (ARM64, musl + procd)

Скопируйте `relay-server-linux-arm64` на роутер как `/usr/bin/relay-server` и выдайте права:

```bash
chmod +x /usr/bin/relay-server
```

Создайте `/etc/relay-server/sites.json` (пример в `CONFIGURATION.md`).

Создайте `/etc/init.d/relay-server`:

```bash
cat > /etc/init.d/relay-server << 'EOF'
#!/bin/sh /etc/rc.common

START=99
STOP=10
USE_PROCD=1

BIN="/usr/bin/relay-server"
SITES_FILE="/etc/relay-server/sites.json"

start_service() {
    procd_open_instance
    procd_set_param env RELAY_SITES_FILE="$SITES_FILE"
    procd_set_param command /bin/sh -c "exec \"$BIN\" >/dev/null 2>&1"
    procd_set_param respawn 3600 5 0
    procd_set_param stdout 0
    procd_set_param stderr 0
    procd_close_instance
}
EOF

chmod +x /etc/init.d/relay-server
/etc/init.d/relay-server enable
/etc/init.d/relay-server restart
```

### Windows

Скачайте `relay-server-windows-amd64.exe`, задайте переменные окружения `RELAY_SITES_FILE` (или `RELAY_SITE_KEYS`) и запустите бинарник.

### Linux (amd64)

Скачайте `relay-server-linux-amd64`, выдайте `chmod +x` и запустите как systemd-сервис с `RELAY_SITES_FILE`.

## Развёртывание `asic-site-agent-rs`

- **OpenWrt (ARM64):** скопируйте `site-agent-linux-arm64` в `/usr/bin/site-agent`, выдайте `chmod +x`, задайте `RELAY_URL`, `SITE_TAG`, `API_KEY`, `SITE_CIDR` и перезапустите службу.
- **Linux (amd64):** используйте `site-agent-linux-amd64`.
- **Windows (amd64):** используйте `site-agent-windows-amd64.exe`.

## Развёртывание `asic-web-rs`

Скачайте `asic-web-server-linux-amd64` из релиза (или соберите локально через `cargo build --release` в `asic-web-rs/`), настройте окружение и запустите через `systemd` / `nginx`.