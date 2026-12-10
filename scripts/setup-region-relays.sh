#!/usr/bin/env bash
# Extra region listeners on an existing StreamPass Hysteria host (BL-026 ops).
# Spawns de/pl/fi UDP ports for region picker / ranking tests.
# NOTE: exit IP is still this VPS geography until real DE/PL/FI machines exist.
#
# Usage (on relay host as root):
#   AUTH_PASSWORD=... OBFS_PASSWORD=... bash scripts/setup-region-relays.sh
# Then register via Admin API / scripts/register-region-relays.sh

set -euo pipefail
umask 077

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/hysteria-relay-common.sh"

if [[ -z "${RELAY_AUTH_HTTP_URL:-}" ]]; then
  export AUTH_PASSWORD="${AUTH_PASSWORD:?Set AUTH_PASSWORD or RELAY_AUTH_HTTP_URL}"
fi
# These test listeners share a host and cannot bind the same stats port.
unset RELAY_TRAFFIC_STATS_LISTEN

if [[ ! -x /usr/local/bin/hysteria ]]; then
  echo "hysteria binary missing — run setup-relay-hysteria.sh first" >&2
  exit 1
fi
if [[ ! -f /etc/hysteria/cert.pem || ! -f /etc/hysteria/key.pem ]]; then
  echo "missing /etc/hysteria/cert.pem — run setup-relay-hysteria.sh first" >&2
  exit 1
fi

prepare_relay_files
install -d -o root -g "$HYSTERIA_GROUP" -m 0750 /etc/hysteria/regions
PIN_SHA256=$(openssl x509 -in /etc/hysteria/cert.pem -noout -fingerprint -sha256 | cut -d= -f2 | tr -d :)

declare -A PORTS=(
  [de]=8443
  [pl]=24443
  [fi]=34443
)
declare -A CITIES=(
  [de]=frankfurt
  [pl]=warsaw
  [fi]=helsinki
)

for code in de pl fi; do
  port="${PORTS[$code]}"
  city="${CITIES[$code]}"
  cfg="/etc/hysteria/regions/${code}.yaml"
  unit="hysteria-${code}"

  write_relay_config "$cfg" "$port"
  write_relay_unit "$unit" "$cfg" "Hysteria2 StreamPass region ${code} (${city})"

  if command -v ufw >/dev/null 2>&1; then
    ufw allow "${port}/udp" || true
  fi

  systemctl daemon-reload
  systemctl enable "$unit"
  systemctl restart "$unit"
  sleep 1
  systemctl is-active --quiet "$unit"
  if command -v ss >/dev/null 2>&1; then
    ss -ulnp | grep ":${port}" || echo "WARN: port ${port} not listening"
  fi

  echo "Region ${code} UDP ${port}"
done

echo "Done. Register with: ADMIN_API_KEY=... bash scripts/register-region-relays.sh"
echo "RELAY_PIN_SHA256=${PIN_SHA256}"
