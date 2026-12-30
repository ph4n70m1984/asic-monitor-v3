@echo off
chcp 65001 >nul
setlocal EnableDelayedExpansion

set "BIN_DIR=.\bin"
set "EXE_PATH=%BIN_DIR%\web-server.exe"
set "ENV_FILE=.env"

:: 1. Создаём папку .\bin\ если её нет
if not exist "%BIN_DIR%" (
    mkdir "%BIN_DIR%"
)

:: 2. Сборка Go-бэкенда
echo [1/4] Build web-server.exe to %BIN_DIR%\ ...
go build -o "%EXE_PATH%" ./cmd/web-server
if errorlevel 1 (
    echo [ERROR] Build failed.
    pause
    exit /b 1
)

:: 3. Если .env нет — генерируем ключи (чистый ASCII без BOM)
if not exist "%ENV_FILE%" (
    echo [2/4] %ENV_FILE% not found. Generating keys...
    "%EXE_PATH%" gen-keys > "%ENV_FILE%"
    if errorlevel 1 (
        echo [ERROR] Failed to generate keys.
        pause
        exit /b 1
    )
    echo Created %ENV_FILE%.
    echo To create an admin user run:
    echo   %EXE_PATH% create-user -u admin -p "admin"
    echo.
)

:: 4. Загрузка переменных из .env
echo [3/4] Loading %ENV_FILE% ...
for /f "usebackq tokens=1,* delims==" %%A in ("%ENV_FILE%") do (
    set "LINE_KEY=%%A"
    if not "!LINE_KEY!"=="" (
        if not "!LINE_KEY:~0,1!"=="#" (
            set "%%A=%%B"
        )
    )
)

:: Для локального запуска по HTTP (без TLS) раскомментируйте строку ниже:
:: set "COOKIE_SECURE=false"

:: 5. Запуск сервера
echo [4/4] Starting %EXE_PATH% ...
echo.
"%EXE_PATH%"

endlocal