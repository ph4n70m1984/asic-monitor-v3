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