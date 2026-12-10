#!/usr/bin/env bash
# Register de/pl/fi region relays against StreamPass Admin API.
# Usage:
#   ADMIN_API_KEY=... HOST_IP=... RELAY_PIN_SHA256=<64hex> bash scripts/register-region-relays.sh
#   Use RELAY_TLS=public_ca for a publicly trusted certificate.

set -euo pipefail

API_BASE="${API_BASE:-https://194-150-220-106.nip.io/api/v1}"
ADMIN_API_KEY="${ADMIN_API_KEY:?Set ADMIN_API_KEY}"
HOST_IP="${HOST_IP:?Set HOST_IP to the region relay host}"
AUTH_PASSWORD="${AUTH_PASSWORD:?Set AUTH_PASSWORD}"
OBFS_PASSWORD="${OBFS_PASSWORD:?Set OBFS_PASSWORD}"
RELAY_TLS="${RELAY_TLS:-pin}"

RELAY_PIN_SHA256="${RELAY_PIN_SHA256:-}"
RELAY_SNI="${RELAY_SNI:-}"
case "$RELAY_TLS" in
  pin)
    if [[ ! "$RELAY_PIN_SHA256" =~ ^[[:xdigit:]]{64}$ ]]; then
      echo "Set RELAY_PIN_SHA256 to the certificate's 64-character fingerprint" >&2
      exit 1
    fi
    ;;
  public_ca) RELAY_PIN_SHA256="" ;;
  *) echo "RELAY_TLS must be pin or public_ca" >&2; exit 1 ;;
esac
export HOST_IP AUTH_PASSWORD OBFS_PASSWORD RELAY_PIN_SHA256 RELAY_SNI

register() {
  local id="$1" region="$2" port="$3"
  local body
  body="$(python3 - "$id" "$region" "$port" <<'PY'
import json
import os
import sys
from urllib.parse import quote, urlencode

relay_id, region, port = sys.argv[1:]
host = os.environ["HOST_IP"]
endpoint = f"[{host}]" if ":" in host else host
auth = quote(os.environ["AUTH_PASSWORD"], safe="")
query = {"obfs": "salamander", "obfs-password": os.environ["OBFS_PASSWORD"]}
if os.environ["RELAY_PIN_SHA256"]:
    query["pinSHA256"] = os.environ["RELAY_PIN_SHA256"]
if os.environ["RELAY_SNI"]:
    query["sni"] = os.environ["RELAY_SNI"]
uri = f"hysteria2://{auth}@{endpoint}:{port}/?{urlencode(query)}"
print(json.dumps({"id": relay_id, "region": region, "host": host, "port": int(port), "connection_config": uri}))
PY
)"
  echo "Register $id ($region:$port) tls=$RELAY_TLS..."
  curl -fsS -X POST "$API_BASE/servers" \
    -H "Content-Type: application/json" \
    -H "X-Admin-Key: $ADMIN_API_KEY" \
    --data-binary @- >/dev/null <<<"$body"
  echo "OK $id"
}

register "de-frankfurt-1" "de" 8443
register "pl-warsaw-1" "pl" 24443
register "fi-helsinki-1" "fi" 34443

echo "All region relays registered."
