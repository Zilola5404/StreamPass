#!/usr/bin/env bash
# StreamPass — установка Hysteria2 relay на Ubuntu/Debian (по docs/02_TZ.md)
# Запуск на сервере: bash setup-relay-hysteria.sh

set -euo pipefail
umask 077

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/hysteria-relay-common.sh"

HYSTERIA_VERSION="${HYSTERIA_VERSION:-v2.14.0}"
if [[ -z "${RELAY_AUTH_HTTP_URL:-}" ]]; then
  export AUTH_PASSWORD="${AUTH_PASSWORD:?Set AUTH_PASSWORD or RELAY_AUTH_HTTP_URL}"
fi
LISTEN_PORT="${LISTEN_PORT:-443}"

echo "=== StreamPass Hysteria2 relay setup ==="

if [[ $EUID -ne 0 ]]; then
  echo "Run as root: sudo bash $0"
  exit 1
fi

apt-get update -qq
apt-get install -y -qq curl openssl ca-certificates python3 iproute2

ARCH=$(uname -m)
case "$ARCH" in
  x86_64)
    HY_ARCH=amd64
    PINNED_SHA256=fc25edff9948708cb00a4ff01f3bccde677660aca050133bb1ad46c6860362d2
    ;;
  aarch64)
    HY_ARCH=arm64
    PINNED_SHA256=e7c52241299fe85aba11e9d36e85d8d88ddbb5799ac0e33d272219d20e313bab
    ;;
  *) echo "Unsupported arch: $ARCH"; exit 1 ;;
esac

if [[ "$HYSTERIA_VERSION" != v2.14.0 ]]; then
  PINNED_SHA256="${HYSTERIA_SHA256:?Set HYSTERIA_SHA256 for this version and architecture}"
fi
if [[ ! "$PINNED_SHA256" =~ ^[[:xdigit:]]{64}$ ]]; then
  echo "Hysteria SHA-256 must contain exactly 64 hex characters" >&2
  exit 1
fi
URL="https://github.com/HyNetworks/hysteria/releases/download/app/${HYSTERIA_VERSION}/hysteria-linux-${HY_ARCH}"
echo "Downloading $URL"
download=$(mktemp)
trap 'rm -f -- "$download"' EXIT
curl -fsSL "$URL" -o "$download"
printf '%s  %s\n' "$PINNED_SHA256" "$download" | sha256sum --check --status
install -m 0755 "$download" /usr/local/bin/hysteria
/usr/local/bin/hysteria version

prepare_relay_files
if [[ ! -f /etc/hysteria/cert.pem ]]; then
  openssl req -x509 -nodes -newkey rsa:2048 \
    -keyout /etc/hysteria/key.pem \
    -out /etc/hysteria/cert.pem \
    -days 3650 -subj "/CN=relay.streampass"
fi
chown "root:$HYSTERIA_GROUP" /etc/hysteria/{cert,key}.pem
chmod 0640 /etc/hysteria/{cert,key}.pem
main_unit=hysteria-server
if systemctl is-active --quiet hysteria && ! systemctl is-active --quiet hysteria-server; then
  main_unit=hysteria
fi
write_relay_config /etc/hysteria/config.yaml "$LISTEN_PORT"
write_relay_unit "$main_unit" /etc/hysteria/config.yaml "Hysteria2 Relay (StreamPass)"

systemctl daemon-reload
systemctl enable "$main_unit"
systemctl restart "$main_unit"

if command -v ufw >/dev/null 2>&1; then
  ufw allow "${LISTEN_PORT}/udp" || true
fi

sleep 2
systemctl is-active --quiet "$main_unit"
if command -v ss >/dev/null 2>&1; then
  ss -lunp | grep ":${LISTEN_PORT}" || true
fi

PUBLIC_IP=$(curl -fsSL -4 ifconfig.me 2>/dev/null || hostname -I | awk '{print $1}')
PIN_SHA256=$(openssl x509 -in /etc/hysteria/cert.pem -noout -fingerprint -sha256 | cut -d= -f2 | tr -d :)
echo ""
echo "=== Done ==="
echo "Relay endpoint: ${PUBLIC_IP}:${LISTEN_PORT}"
echo "RELAY_PIN_SHA256=${PIN_SHA256}"
