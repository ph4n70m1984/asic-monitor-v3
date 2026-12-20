# Установка и запуск

Все готовые сборки публикуются в разделе **GitHub Releases**.

## Windows (x86_64)

1. Скачайте `asic-monitor.exe` и `asic_rs_ffi.dll`.
2. Положите оба файла в **одну папку**.
3. Запустите `asic-monitor.exe`.

## Linux (x86_64)

Для работы интерфейса требуются системные библиотеки GTK4, WebKitGTK 6.0 и `libnotify`.

### Debian / Ubuntu (`.deb`)

```bash
sudo apt update
sudo apt install ./asic-monitor_*_amd64.deb
```

### Fedora / RHEL / Rocky (`.rpm`)

```bash
sudo dnf install ./asic-monitor_*_x86_64.rpm
```

### Универсальный запуск (`.AppImage`)

```bash
chmod +x ./asic-monitor_*_amd64.AppImage
./asic-monitor_*_amd64.AppImage
```

### Запуск из бинарника

Скачайте `asic-monitor_*_linux_amd64` и `libasic_rs_ffi.so` в одну папку:

```bash
chmod +x ./asic-monitor_*_linux_amd64
./asic-monitor_*_linux_amd64
```

## Android (ARM64)

Скачайте `asic-monitor-android-arm64-signed.apk`.

1. Разрешите установку из неизвестных источников и установите APK.
2. В настройках Android откройте **О приложении → Расход заряда** и выберите **«Без ограничений»** (разрешить использование в фоновом режиме), а также выключите **«Приостановить работу в неактивный период»**.
3. Внутри приложения включите **Настройки → Мониторинг и аварии → Режим «Дежурный»**.

## Развёртывание `relay-server`

### OpenWrt (ARM64, через procd)

Скопируйте `relay-server-linux-arm64` на роутер как `/usr/bin/relay-server` и выдайте права:

```bash
chmod +x /usr/bin/relay-server
```

Создайте `/etc/relay-server/sites.json` со списком `site_tag: api_key` (пример в `CONFIGURATION.md`).

Создайте `/etc/init.d/relay-server` (тихий запуск без логирования):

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
```

Включите автозапуск и стартуйте службу:

```bash
/etc/init.d/relay-server enable
/etc/init.d/relay-server restart
ps | grep relay-server
```

### Keenetic (Entware, aarch64)

Убедитесь, что архитектура роутера — `aarch64` (`uname -m`).

Положите бинарник в `/opt/bin/relay-server`, а конфиг — в `/opt/etc/relay-server/sites.json`.

Создайте `/opt/etc/init.d/S99relay-server`:

```bash
#!/bin/sh

ENABLED=yes
PROCS=relay-server
BIN="/opt/bin/relay-server"
SITES_FILE="/opt/etc/relay-server/sites.json"
PIDFILE="/opt/var/run/relay-server.pid"

start() {
    if [ -f "$PIDFILE" ] && kill -0 "$(cat "$PIDFILE")" 2>/dev/null; then
        echo "$PROCS already running"
        return 0
    fi
    export RELAY_SITES_FILE="$SITES_FILE"
    nohup "$BIN" >/dev/null 2>&1 &
    echo $! > "$PIDFILE"
}

stop() {
    if [ -f "$PIDFILE" ]; then
        kill "$(cat "$PIDFILE")" 2>/dev/null
        rm -f "$PIDFILE"
    else
        killall "$PROCS" 2>/dev/null
    fi
}

case "$1" in
    start)   start ;;
    stop)    stop ;;
    restart) stop; sleep 1; start ;;
    *)       echo "Usage: $0 {start|stop|restart}" ;;
esac
```

Запустите:

```bash
chmod +x /opt/bin/relay-server /opt/etc/init.d/S99relay-server
/opt/etc/init.d/S99relay-server start
```

## Развёртывание `site-agent` (для `relay_action` и телеметрии)

Скопируйте `site-agent-linux-arm64` на роутер площадки как `/usr/bin/site-agent` и выдайте права:

```bash
chmod +x /usr/bin/site-agent
```

Убедитесь, что в окружении агента заданы `RELAY_URL`, `SITE_TAG`, `API_KEY` и `SITE_CIDR`, а также перезапустите службу после обновления (для работы `relay_action` через `relay-server` и локального `ewelink_lan` на порту `8081`).