param(
    [switch]$SkipFrontend,
    [switch]$OnlyExe,
    [switch]$OnlyApk,
    [switch]$Install
)

$ErrorActionPreference = "Stop"

$RootDir = Split-Path -Parent $PSScriptRoot
Set-Location $RootDir

$BinDir = Join-Path $RootDir "bin"
New-Item -ItemType Directory -Path $BinDir -Force | Out-Null

function Write-Step($msg) {
    Write-Host ""
    Write-Host "=== $msg ===" -ForegroundColor Cyan
}

function Ensure-JavaHome {
    if ($env:JAVA_HOME -and (Test-Path (Join-Path $env:JAVA_HOME "bin\java.exe"))) {
        return
    }
    $candidates = @(
        "C:\Program Files\Android\Android Studio\jbr",
        "C:\Program Files\Android\Android Studio\jre",
        "$env:LOCALAPPDATA\Programs\Android Studio\jbr"
    )
    foreach ($c in $candidates) {
        if (Test-Path (Join-Path $c "bin\java.exe")) {
            $env:JAVA_HOME = $c
            $env:PATH = "$(Join-Path $c 'bin');$env:PATH"
            Write-Host "Using JAVA_HOME: $c" -ForegroundColor DarkGray
            return
        }
    }
    $javaCmd = Get-Command "java" -ErrorAction SilentlyContinue
    if ($javaCmd) {
        $env:JAVA_HOME = Split-Path -Parent (Split-Path -Parent $javaCmd.Source)
    }
}

function Ensure-WindowsGcc {
    # Clear Android NDK CC/CXX if set in current shell
    Remove-Item Env:\CC -ErrorAction SilentlyContinue
    Remove-Item Env:\CXX -ErrorAction SilentlyContinue

    if (Get-Command "gcc.exe" -ErrorAction SilentlyContinue) {
        return
    }

    $searchRoots = @(
        "C:\msys64\ucrt64\bin",
        "C:\msys64\mingw64\bin",
        "C:\mingw64\bin",
        "C:\MinGW\bin",
        "C:\WinLibs\mingw64\bin",
        "$env:LOCALAPPDATA\Microsoft\WinGet\Packages"
    )

    foreach ($root in $searchRoots) {
        if (-not (Test-Path $root)) { continue }
        if (Test-Path (Join-Path $root "gcc.exe")) {
            $env:PATH = "$root;$env:PATH"
            Write-Host "Found gcc.exe in: $root" -ForegroundColor DarkGray
            return
        }
        $found = Get-ChildItem -Path $root -Recurse -Filter "gcc.exe" -ErrorAction SilentlyContinue | Select-Object -First 1
        if ($found) {
            $env:PATH = "$($found.DirectoryName);$env:PATH"
            Write-Host "Found gcc.exe in: $($found.DirectoryName)" -ForegroundColor DarkGray
            return
        }
    }

    throw "gcc.exe not found. Install MinGW-w64 via: winget install -e --id BrechtSanders.WinLibs.POSIX.UCRT"
}

# 1. Build frontend (shared for Windows .exe and Android .apk)
if (-not $SkipFrontend) {
    Write-Step "1/3 Building frontend (frontend/dist)"
    Push-Location (Join-Path $RootDir "frontend")
    try {
        if (-not (Test-Path "node_modules")) {
            npm install
            if ($LASTEXITCODE -ne 0) { throw "npm install failed" }
        }
        npm run build
        if ($LASTEXITCODE -ne 0) { throw "npm run build failed" }
    }
    finally {
        Pop-Location
    }
}

# 2. Build Windows .exe
if (-not $OnlyApk) {
    Write-Step "2/3 Building Windows x64 (.exe)"
    Ensure-WindowsGcc

    $ExeOut = Join-Path $BinDir "asic-monitor.exe"
    if (Test-Path $ExeOut) {
        Remove-Item $ExeOut -Force
    }

    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    $env:CGO_ENABLED = "1"

    # go build -trimpath -tags "production" -ldflags="-s -w -H=windowsgui" -o $ExeOut .
    go build -trimpath -tags "production" -ldflags="-s -w" -o $ExeOut .
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path $ExeOut)) {
        throw "Failed to build $ExeOut"
    }

    $sizeMB = [math]::Round((Get-Item $ExeOut).Length / 1MB, 2)
    Write-Host "Done: $ExeOut ($($sizeMB) MB)" -ForegroundColor Green
}

# 3. Build and sign Android .apk
if (-not $OnlyExe) {
    Write-Step "3/3 Building and signing Android arm64 (.apk)"
    Ensure-JavaHome

    $AndroidScript = Join-Path $PSScriptRoot "build-android.ps1"
    if (-not (Test-Path $AndroidScript)) {
        throw "Script not found: $AndroidScript"
    }

    & powershell -ExecutionPolicy Bypass -File $AndroidScript
    if ($LASTEXITCODE -ne 0) {
        throw "build-android.ps1 failed"
    }

    $RawApk = Join-Path $BinDir "asic-monitor-android-arm64.apk"
    $SignedApk = Join-Path $BinDir "asic-monitor-android-arm64-signed.apk"

    if (-not (Test-Path $RawApk)) {
        throw "Built APK not found: $RawApk"
    }
    if (Test-Path $SignedApk) {
        Remove-Item $SignedApk -Force
    }

    $KsPath = Join-Path $env:USERPROFILE ".android\debug.keystore"
    if (-not (Test-Path $KsPath)) {
        New-Item -ItemType Directory -Path (Split-Path $KsPath) -Force | Out-Null
        & keytool -genkey -v -keystore $KsPath -storepass android -alias androiddebugkey -keypass android -keyalg RSA -keysize 2048 -validity 10000 -dname "CN=Android Debug,O=Android,C=US"
        if ($LASTEXITCODE -ne 0) { throw "keytool failed" }
    }

    $SdkRoot = $env:ANDROID_HOME
    if (-not $SdkRoot) { $SdkRoot = $env:ANDROID_SDK_ROOT }
    if (-not $SdkRoot) { $SdkRoot = "C:\Users\$env:USERNAME\AppData\Local\Android\Sdk" }

    $ApkSigner = Get-ChildItem (Join-Path $SdkRoot "build-tools") -Recurse -Filter "apksigner.bat" -ErrorAction SilentlyContinue |
        Select-Object -Last 1 -ExpandProperty FullName

    if (-not $ApkSigner) {
        throw "apksigner.bat not found in $SdkRoot\build-tools"
    }

    & $ApkSigner sign `
        --ks $KsPath `
        --ks-pass pass:android `
        --key-pass pass:android `
        --ks-key-alias androiddebugkey `
        --out $SignedApk `
        $RawApk

    if ($LASTEXITCODE -ne 0 -or -not (Test-Path $SignedApk)) {
        throw "apksigner failed to sign $RawApk"
    }

    $apkSizeMB = [math]::Round((Get-Item $SignedApk).Length / 1MB, 2)
    Write-Host "Done: $SignedApk ($($apkSizeMB) MB)" -ForegroundColor Green

    if ($Install) {
        $Adb = Get-Command "adb" -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Source
        if (-not $Adb) {
            $Adb = Join-Path $SdkRoot "platform-tools\adb.exe"
        }
        if (Test-Path $Adb) {
            Write-Host "Installing APK via ADB..." -ForegroundColor Yellow
            & $Adb install -r $SignedApk
        }
        else {
            Write-Warning "adb.exe not found, skipping device install."
        }
    }
}

Write-Host ""
Write-Host "Build completed successfully!" -ForegroundColor Green