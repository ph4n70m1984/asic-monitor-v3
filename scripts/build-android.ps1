$ErrorActionPreference = "Stop"

# 1. Check ANDROID_HOME and NDK
if (-not $env:ANDROID_HOME) {
    $env:ANDROID_HOME = "$env:LOCALAPPDATA\Android\Sdk"
}
$ndkDir = Get-ChildItem "$env:ANDROID_HOME\ndk" -Directory | Sort-Object Name -Descending | Select-Object -First 1
if (-not $ndkDir) {
    throw "Android NDK not found in $env:ANDROID_HOME\ndk"
}
$tc = "$($ndkDir.FullName)\toolchains\llvm\prebuilt\windows-x86_64\bin"

# 2. Check JAVA_HOME
if (-not $env:JAVA_HOME -or -not (Test-Path "$env:JAVA_HOME\bin\java.exe")) {
    $jdk = @(
        Get-ChildItem "C:\Program Files\Eclipse Adoptium" -Directory -ErrorAction SilentlyContinue | Select-Object -First 1 -ExpandProperty FullName
        Get-ChildItem "C:\Program Files\Java" -Directory -ErrorAction SilentlyContinue | Select-Object -First 1 -ExpandProperty FullName
        "C:\Program Files\Android\Android Studio\jbr"
    ) | Where-Object { $_ -and (Test-Path "$_\bin\java.exe") } | Select-Object -First 1

    if (-not $jdk) {
        throw "JAVA_HOME is not set and JDK was not found. Install OpenJDK 21."
    }
    $env:JAVA_HOME = $jdk
}
$env:PATH = "$env:JAVA_HOME\bin;$env:PATH"

# 3. Build libwails.so for arm64-v8a
$jniDir = "build\android\app\src\main\jniLibs\arm64-v8a"
New-Item -ItemType Directory -Path $jniDir -Force | Out-Null

$env:CGO_CFLAGS = ""
$env:CGO_LDFLAGS = ""
$env:GOOS = "android"
$env:GOARCH = "arm64"
$env:CGO_ENABLED = "1"
$env:CC = "$tc\aarch64-linux-android35-clang.cmd"
$env:CXX = "$tc\aarch64-linux-android35-clang++.cmd"

Write-Host "Building libwails.so using NDK $($ndkDir.Name)..."
go build -buildmode=c-shared -tags "production,android" -ldflags="-s -w" -o "$jniDir\libwails.so" .

# 4. Copy libasic_rs_ffi.so
$rustSo = "third_party\asic-rs\target\aarch64-linux-android\release\libasic_rs_ffi.so"
if (-not (Test-Path $rustSo)) {
    throw "Missing $rustSo - compile Rust FFI for aarch64-linux-android first"
}
Copy-Item $rustSo "$jniDir\" -Force

# 5. Assemble APK with Gradle
Push-Location "build\android"
try {
    if (Test-Path ".\gradlew.bat") {
        .\gradlew.bat assembleRelease
    } else {
        gradle assembleRelease
    }
} finally {
    Pop-Location
}

# 6. Copy output APK to bin/
$apk = Get-ChildItem "build\android\app\build\outputs\apk" -Recurse -Filter "*.apk" | Select-Object -First 1
if (-not $apk) {
    throw "APK not found in build\android\app\build\outputs\apk"
}
New-Item -ItemType Directory -Path "bin" -Force | Out-Null
Copy-Item $apk.FullName "bin\asic-monitor-android-arm64.apk" -Force
Write-Host "Done! APK saved to bin\asic-monitor-android-arm64.apk"