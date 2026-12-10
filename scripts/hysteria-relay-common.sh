#!/usr/bin/env bash
# Shared configuration for the main and regional Hysteria installations.

prepare_relay_files() {
  if ! id hysteria >/dev/null 2>&1; then
    useradd --system --user-group --no-create-home --shell /usr/sbin/nologin hysteria
  fi
  HYSTERIA_GROUP=$(id -gn hysteria)
  install -d -o root -g "$HYSTERIA_GROUP" -m 0750 /etc/hysteria
  install -o root -g "$HYSTERIA_GROUP" -m 0640 "$SCRIPT_DIR/relay-egress.acl" /etc/hysteria/relay-egress.acl
}

write_relay_config() {
  local destination="$1" port="$2" temp
  temp=$(mktemp "${destination}.XXXXXX.yaml")
  if ! python3 - "$port" >"$temp" <<'PY'
import json
import ipaddress
import os
import sys

port = int(sys.argv[1])
if not 1 <= port <= 65535:
    raise SystemExit("invalid relay port")
auth_url = os.getenv("RELAY_AUTH_HTTP_URL")
if auth_url:
    auth = {"type": "http", "http": {"url": auth_url}}
else:
    auth = {"type": "password", "password": os.environ["AUTH_PASSWORD"]}
cfg = {
    "listen": f"0.0.0.0:{port}",
    "tls": {"cert": "/etc/hysteria/cert.pem", "key": "/etc/hysteria/key.pem"},
    "auth": auth,
    "bandwidth": {"up": "1 gbps", "down": "1 gbps"},
    "outbounds": [{"name": "v4", "type": "direct", "direct": {"mode": 4}}],
    "resolver": {"type": "udp", "udp": {"addr": "8.8.8.8:53"}},
    "acl": {"file": "/etc/hysteria/relay-egress.acl"},
    "sniff": {"enable": False},
}
if obfs := os.getenv("OBFS_PASSWORD"):
    cfg["obfs"] = {"type": "salamander", "salamander": {"password": obfs}}
if stats := os.getenv("RELAY_TRAFFIC_STATS_LISTEN"):
    stats_secret = os.getenv("RELAY_STATS_SECRET", "")
    host, _, _ = stats.rpartition(":")
    address = ipaddress.ip_address(host.strip("[]"))
    if not (address.is_private and not address.is_unspecified) or len(stats_secret) < 32:
        raise SystemExit("Traffic Stats requires a private IP and a secret of at least 32 bytes")
    cfg["trafficStats"] = {"listen": stats, "secret": stats_secret}
print(json.dumps(cfg, indent=2))
PY
  then
    rm -f -- "$temp"
    return 1
  fi
  if ! /usr/local/bin/hysteria acl test -c "$temp" 127.0.0.1:3000 |
    grep -Eq '^Outbound:[[:space:]]+reject'; then
    echo "Relay configuration did not reject loopback traffic" >&2
    rm -f -- "$temp"
    return 1
  fi
  chown "root:$HYSTERIA_GROUP" "$temp"
  chmod 0640 "$temp"
  mv -f -- "$temp" "$destination"
}

write_relay_unit() {
  local unit="$1" config="$2" description="$3"
  cat > "/etc/systemd/system/${unit}.service" <<EOF
[Unit]
Description=${description}
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/hysteria server -c ${config}
User=hysteria
Group=${HYSTERIA_GROUP}
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ProtectHome=yes
ProtectSystem=strict
Restart=on-failure
RestartSec=5
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF
  chmod 0644 "/etc/systemd/system/${unit}.service"
}
