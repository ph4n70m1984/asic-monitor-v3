#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
RUST_DIR="${ROOT_DIR}/third_party/asic-rs"
OUT_DIR="${ROOT_DIR}/dist/agent"
OUT_BIN="${OUT_DIR}/site-agent-linux-arm64"
TARGET="aarch64-unknown-linux-musl"
ZIG_TARGET="aarch64-linux-musl"
WRAP_DIR="${HOME}/.local/bin"

USE_UPX=0
for arg in "$@"; do
  case "$arg" in
    --upx) USE_UPX=1 ;;
    *)
      echo "Использование: $0 [--upx]"
      exit 1
      ;;
  esac
done

echo "=== Проверка зависимостей ==="
command -v zig >/dev/null 2>&1 || { echo "Ошибка: zig не найден в PATH"; exit 1; }
command -v cargo >/dev/null 2>&1 || { echo "Ошибка: cargo не найден в PATH"; exit 1; }
command -v rustup >/dev/null 2>&1 || { echo "Ошибка: rustup не найден в PATH"; exit 1; }
command -v go >/dev/null 2>&1 || { echo "Ошибка: go не найден в PATH"; exit 1; }

echo "=== Установка Rust target: ${TARGET} ==="
rustup target add "$TARGET"

echo "=== Создание zig-обёрток в ${WRAP_DIR} ==="
mkdir -p "$WRAP_DIR"

cat << EOF > "${WRAP_DIR}/${ZIG_TARGET}-gcc"
#!/bin/sh
args=""
for a in "\$@"; do
  case "\$a" in
    --target=${TARGET}|-target) continue ;;
    ${TARGET}) continue ;;
    *) args="\$args \"\$(printf '%s' "\$a" | sed 's/"/\\\\"/g')\"" ;;
  esac
done
eval "exec zig cc -target ${ZIG_TARGET} \$args"
EOF

cat << EOF > "${WRAP_DIR}/${ZIG_TARGET}-g++"
#!/bin/sh
args=""
for a in "\$@"; do
  case "\$a" in
    --target=${TARGET}|-target) continue ;;
    ${TARGET}) continue ;;
    *) args="\$args \"\$(printf '%s' "\$a" | sed 's/"/\\\\"/g')\"" ;;
  esac
done
eval "exec zig c++ -target ${ZIG_TARGET} \$args"
EOF

cat << 'EOF' > "${WRAP_DIR}/aarch64-linux-musl-ar"
#!/bin/sh
exec zig ar "$@"
EOF

chmod +x "${WRAP_DIR}/${ZIG_TARGET}-"*
export PATH="${WRAP_DIR}:${PATH}"

if [ -f "${RUST_DIR}/Cargo.toml" ]; then
  echo "=== Сборка Rust FFI (${TARGET}) ==="
  (
    cd "$RUST_DIR"
    CC_aarch64_unknown_linux_musl="${ZIG_TARGET}-gcc" \
    CXX_aarch64_unknown_linux_musl="${ZIG_TARGET}-g++" \
    AR_aarch64_unknown_linux_musl="${ZIG_TARGET}-ar" \
    CARGO_TARGET_AARCH64_UNKNOWN_LINUX_MUSL_LINKER="${ZIG_TARGET}-gcc" \
    cargo build --release --target "$TARGET" -p asic-rs-ffi
  )
fi

echo "=== Статическая сборка site-agent (OpenWrt ARMv8 / linux/arm64 musl) ==="
mkdir -p "$OUT_DIR"
cd "$ROOT_DIR"

LIB_DIR="${RUST_DIR}/target/${TARGET}/release"
CGO_ENABLED=1 GOOS=linux GOARCH=arm64 CC="${ZIG_TARGET}-gcc" \
  CGO_LDFLAGS="-L${LIB_DIR} -lasic_rs_ffi -lunwind -lm -ldl -lpthread -static" \
  go build -trimpath -ldflags="-s -w -linkmode external -extldflags '-static'" \
  -o "$OUT_BIN" ./cmd/site-agent

if [ "$USE_UPX" -eq 1 ]; then
  if command -v upx >/dev/null 2>&1; then
    echo "=== Сжатие UPX ==="
    upx --best --lzma "$OUT_BIN" || upx --best "$OUT_BIN"
  else
    echo "WARN: upx не найден (sudo apt install -y upx-ucl), пропускаем"
  fi
fi

echo ""
echo "=== Готово ==="
file "$OUT_BIN"
ls -lh "$OUT_BIN"