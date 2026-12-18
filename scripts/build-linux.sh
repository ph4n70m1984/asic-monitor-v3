#!/usr/bin/env bash
set -euo pipefail

# Переход в корень проекта (на уровень выше scripts/)
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

VERSION="${1:-3.0.0}"
APP_NAME="asic-monitor"
BIN_DIR="build/bin"
OUT_DIR="build/packages"
APPDIR="build/AppDir"

mkdir -p "$BIN_DIR" "$OUT_DIR"

echo "==> 1. Сборка фронтенда"
(cd frontend && npm ci && npm run build)

echo "==> 2. Бинарная сборка (Go / Wails v3)"
CGO_ENABLED=1 go build \
  -tags production \
  -ldflags="-s -w -X asic-monitor/internal/service.AppVersion=${VERSION}" \
  -o "${BIN_DIR}/${APP_NAME}" .

cp "${BIN_DIR}/${APP_NAME}" "${OUT_DIR}/${APP_NAME}_${VERSION}_linux_amd64"

echo "==> 3. Сборка .deb и .rpm (nfpm)"
if command -v nfpm >/dev/null 2>&1; then
  VERSION="$VERSION" nfpm pkg -f build/linux/nfpm.yaml -p deb -t "${OUT_DIR}/${APP_NAME}_${VERSION}_amd64.deb"
  VERSION="$VERSION" nfpm pkg -f build/linux/nfpm.yaml -p rpm -t "${OUT_DIR}/${APP_NAME}_${VERSION}_x86_64.rpm"
else
  echo "WARNING: nfpm не найден. Установите: go install github.com/goreleaser/nfpm/v2/cmd/nfpm@latest"
fi

echo "==> 4. Сборка .AppImage"
rm -rf "$APPDIR"
mkdir -p "${APPDIR}/usr/bin" "${APPDIR}/usr/share/applications" "${APPDIR}/usr/share/icons/hicolor/256x256/apps"

cp "${BIN_DIR}/${APP_NAME}" "${APPDIR}/usr/bin/${APP_NAME}"
cp build/linux/asic-monitor.desktop "${APPDIR}/asic-monitor.desktop"
cp build/linux/asic-monitor.desktop "${APPDIR}/usr/share/applications/asic-monitor.desktop"
cp build/appicon.png "${APPDIR}/asic-monitor.png"
cp build/appicon.png "${APPDIR}/usr/share/icons/hicolor/256x256/apps/asic-monitor.png"

cat > "${APPDIR}/AppRun" <<'EOF'
#!/usr/bin/env bash
HERE="$(dirname "$(readlink -f "$0")")"
exec "${HERE}/usr/bin/asic-monitor" "$@"
EOF
chmod +x "${APPDIR}/AppRun"

APPIMAGETOOL="build/appimagetool-x86_64.AppImage"
if [ ! -f "$APPIMAGETOOL" ]; then
  echo "Скачивание appimagetool..."
  curl -fsSL -o "$APPIMAGETOOL" \
    "https://github.com/AppImage/appimagetool/releases/download/continuous/appimagetool-x86_64.AppImage"
  chmod +x "$APPIMAGETOOL"
fi

ARCH=x86_64 "$APPIMAGETOOL" --appimage-extract-and-run \
  "$APPDIR" "${OUT_DIR}/${APP_NAME}_${VERSION}_x86_64.AppImage"

echo "==> Готово! Артефакты в ${OUT_DIR}:"
ls -lh "$OUT_DIR"