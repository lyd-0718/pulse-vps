#!/usr/bin/env bash
# Build the single-binary PulseVPS server and roll it out to the control-plane host.
#
#   PULSE_DEPLOY_HOST=root@your.host bash scripts/deploy-server.sh [--no-build]
#
# Optional overrides:
#   PULSE_DEPLOY_SERVICE  systemd unit name        (default: pulse-vps-server)
#   PULSE_DEPLOY_BIN      remote binary path       (default: /usr/local/bin/pulse-vps-server)
#   PULSE_DEPLOY_HEALTH   remote health check URL  (default: http://127.0.0.1:8080/api/health)
#   PULSE_DEPLOY_ARCH     linux arch to ship       (default: amd64)
#
# The previous binary is kept next to the new one as <bin>.bak. Roll back with:
#   ssh $PULSE_DEPLOY_HOST 'systemctl stop pulse-vps-server && mv -f /usr/local/bin/pulse-vps-server.bak /usr/local/bin/pulse-vps-server && systemctl start pulse-vps-server'
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
HOST="${PULSE_DEPLOY_HOST:-}"
SERVICE="${PULSE_DEPLOY_SERVICE:-pulse-vps-server}"
REMOTE_BIN="${PULSE_DEPLOY_BIN:-/usr/local/bin/pulse-vps-server}"
HEALTH_URL="${PULSE_DEPLOY_HEALTH:-http://127.0.0.1:8080/api/health}"
ARCH="${PULSE_DEPLOY_ARCH:-amd64}"

if [[ -z "${HOST}" ]]; then
  echo "PULSE_DEPLOY_HOST is not set (example: PULSE_DEPLOY_HOST=root@1.2.3.4)" >&2
  exit 1
fi

if [[ "${1:-}" != "--no-build" ]]; then
  bash "${ROOT_DIR}/scripts/build-server.sh"
fi

LOCAL_BIN="${ROOT_DIR}/dist-server/pulse-vps-server-linux-${ARCH}"
if [[ ! -f "${LOCAL_BIN}" ]]; then
  echo "Missing ${LOCAL_BIN}; run scripts/build-server.sh first." >&2
  exit 1
fi

echo "Uploading $(basename "${LOCAL_BIN}") to ${HOST}:${REMOTE_BIN}.new ..."
scp -q "${LOCAL_BIN}" "${HOST}:${REMOTE_BIN}.new"

echo "Swapping binary and restarting ${SERVICE} ..."
ssh "${HOST}" "REMOTE_BIN='${REMOTE_BIN}' SERVICE='${SERVICE}' HEALTH_URL='${HEALTH_URL}' bash -s" <<'EOF'
set -euo pipefail
chmod +x "${REMOTE_BIN}.new"
if [[ -f "${REMOTE_BIN}" ]]; then
  cp -f "${REMOTE_BIN}" "${REMOTE_BIN}.bak"
fi
systemctl stop "${SERVICE}"
mv -f "${REMOTE_BIN}.new" "${REMOTE_BIN}"
systemctl start "${SERVICE}"
sleep 2
systemctl is-active "${SERVICE}"
curl -fsS "${HEALTH_URL}"
echo
EOF

echo "Deployed. Previous binary kept at ${REMOTE_BIN}.bak on ${HOST}."
