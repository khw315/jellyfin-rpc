#!/bin/sh
# Zero-dependency POSIX bootstrapper for Jellyfin-RPC (Linux & macOS).
# Usage: curl -fsSL https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/scripts/install.sh | sh
set -eu

OS="$(uname -s)"
ARCH="$(uname -m)"

case "$OS" in
  Linux)
    case "$ARCH" in
      x86_64|amd64)       ASSET="jellyfin-rpc-x86_64-linux" ;;
      aarch64|arm64)      ASSET="jellyfin-rpc-arm64-linux" ;;
      armv7*|arm*)        ASSET="jellyfin-rpc-arm32-linux" ;;
      *) echo "Unsupported Linux architecture: $ARCH" >&2; exit 1 ;;
    esac
    ;;
  Darwin)
    case "$ARCH" in
      arm64|aarch64)      ASSET="jellyfin-rpc-arm64-darwin" ;;
      x86_64|amd64)       ASSET="jellyfin-rpc-x86_64-darwin" ;;
      *) echo "Unsupported macOS architecture: $ARCH" >&2; exit 1 ;;
    esac
    ;;
  *)
    echo "Unsupported OS: $OS" >&2
    exit 1
    ;;
esac

BIN_DIR="$HOME/.local/bin"
BIN_PATH="$BIN_DIR/jellyfin-rpc"
URL="https://github.com/khw315/jellyfin-rpc/releases/latest/download/$ASSET"

mkdir -p "$BIN_DIR"
printf 'Downloading %s -> %s\n' "$URL" "$BIN_PATH"
curl --proto '=https' --tlsv1.2 -fsSL "$URL" -o "$BIN_PATH"
chmod +x "$BIN_PATH"

if [ "$OS" = "Darwin" ]; then
  xattr -d com.apple.quarantine "$BIN_PATH" 2>/dev/null || true
fi

if [ -t 0 ]; then
  exec "$BIN_PATH" install "$@"
elif [ -r /dev/tty ]; then
  exec "$BIN_PATH" install "$@" </dev/tty
else
  exec "$BIN_PATH" install --yes "$@"
fi
