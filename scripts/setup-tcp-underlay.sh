#!/usr/bin/env bash
# Install StreamPass TCP underlay bridge on a relay host.
# Forwards framed TCP datagrams (ports 8443, 24443) → local Hysteria UDP/443.
#
# Usage on VPS:
#   TCP_UNDERLAY_BINARY=/path/to/streampass-tcpunderlay bash scripts/setup-tcp-underlay.sh
set -euo pipefail

LISTEN="${LISTEN:-:8443,:24443}"
UDP_TARGET="${UDP_TARGET:-127.0.0.1:443}"
INSTALL_DIR="${INSTALL_DIR:-/usr/local/bin}"
TCP_UNDERLAY_BINARY="${TCP_UNDERLAY_BINARY:?Set TCP_UNDERLAY_BINARY to the prebuilt Linux executable}"
MAX_CONNECTIONS="${MAX_CONNECTIONS:-256}"
MAX_CONNECTIONS_PER_IP="${MAX_CONNECTIONS_PER_IP:-32}"
HYSTERIA_UNIT="${HYSTERIA_UNIT:-hysteria-server.service}"

if [[ ! -s "$TCP_UNDERLAY_BINARY" ]]; then
  echo "Missing TCP underlay executable: $TCP_UNDERLAY_BINARY" >&2
  exit 1
fi

install -m 0755 "$TCP_UNDERLAY_BINARY" "${INSTALL_DIR}/streampass-tcpunderlay"

cat > /etc/systemd/system/streampass-tcpunderlay.service <<EOF
[Unit]
Description=StreamPass TCP underlay bridge (Hysteria2)
After=network.target ${HYSTERIA_UNIT}
Wants=${HYSTERIA_UNIT}

[Service]
ExecStart="${INSTALL_DIR}/streampass-tcpunderlay" -listen "${LISTEN}" -udp "${UDP_TARGET}" -max-connections ${MAX_CONNECTIONS} -max-per-ip ${MAX_CONNECTIONS_PER_IP}
Restart=always
RestartSec=3
DynamicUser=yes
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
LimitNOFILE=4096

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable streampass-tcpunderlay
systemctl restart streampass-tcpunderlay

if command -v ufw >/dev/null 2>&1; then
  IFS=, read -ra listeners <<< "$LISTEN"
  for listener in "${listeners[@]}"; do
    ufw allow "${listener##*:}/tcp"
  done
fi

sleep 1
systemctl status streampass-tcpunderlay --no-pager || true
ss -lntp | grep -E ':(8443|24443)\b' || true
echo "TCP underlay ready: TCP ${LISTEN} → UDP ${UDP_TARGET}"
