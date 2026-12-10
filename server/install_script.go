package main

import (
	"fmt"
	"strings"
)

func renderInstallScript(defaultServerURL, downloadBase string) string {
	cleanBase := strings.TrimRight(downloadBase, "/")
	return fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail

SERVER="%s"
TOKEN=""
INTERVAL="2s"
PROBE_INTERVAL="20s"
BINARY_URL=""
BIN_PATH="/usr/local/bin/pulse-vps-agent"
SERVICE_NAME="pulse-vps-agent"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --server)
      SERVER="$2"
      shift 2
      ;;
    --token)
      TOKEN="$2"
      shift 2
      ;;
    --interval)
      INTERVAL="$2"
      shift 2
      ;;
    --probe-interval)
      PROBE_INTERVAL="$2"
      shift 2
      ;;
    --binary-url)
      BINARY_URL="$2"
      shift 2
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 1
      ;;
  esac
done

if [[ -z "$TOKEN" ]]; then
  echo "Error: --token is required." >&2
  echo "Usage: curl -fsSL $SERVER/install.sh | sudo bash -s -- --server $SERVER --token <NODE_TOKEN>" >&2
  exit 1
fi

if [[ $EUID -ne 0 ]]; then
  echo "Please run as root (or via sudo)." >&2
  exit 1
fi

ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *)
    echo "Unsupported architecture: $ARCH_RAW" >&2
    exit 1
    ;;
esac

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
if [[ -z "$BINARY_URL" && -n "%s" ]]; then
  BINARY_URL="%s/vps-agent-${OS}-${ARCH}"
fi

if [[ -n "$BINARY_URL" ]]; then
  echo "Downloading PulseVPS Agent ($OS/$ARCH) from $BINARY_URL ..."
  curl -fsSL "$BINARY_URL" -o "${BIN_PATH}.tmp"
  chmod +x "${BIN_PATH}.tmp"
  mv -f "${BIN_PATH}.tmp" "$BIN_PATH"
elif [[ ! -x "$BIN_PATH" ]]; then
  echo "No binary download URL configured and $BIN_PATH does not exist." >&2
  exit 1
fi

cat > "/etc/systemd/system/${SERVICE_NAME}.service" <<EOF
[Unit]
Description=PulseVPS Lightweight Monitoring Agent
After=network-online.target docker.service
Wants=network-online.target

[Service]
Type=simple
ExecStart=${BIN_PATH} --server ${SERVER} --token ${TOKEN} --interval ${INTERVAL} --probe-interval ${PROBE_INTERVAL}
Restart=always
RestartSec=5
MemoryMax=160M

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now "${SERVICE_NAME}"
echo "✅ ${SERVICE_NAME} installed and started!"
systemctl --no-pager --full status "${SERVICE_NAME}" || true
`, defaultServerURL, cleanBase, cleanBase)
}

const defaultSingBoxStatsDownloadBase = "https://github.com/lyd-0718/pulse-vps/releases/download/singbox-stats"

func renderSingBoxStatsInstallScript(downloadBase string) string {
	cleanBase := strings.TrimRight(strings.TrimSpace(downloadBase), "/")
	if cleanBase == "" || strings.ContainsAny(cleanBase, " \t\r\n'\"$`\\;&|") {
		cleanBase = defaultSingBoxStatsDownloadBase
	}
	return strings.ReplaceAll(singBoxStatsInstallScriptTemplate, "__DEFAULT_DOWNLOAD_BASE__", cleanBase)
}

const singBoxStatsInstallScriptTemplate = `#!/usr/bin/env bash
set -euo pipefail
umask 022

DOWNLOAD_BASE="${DOWNLOAD_BASE:-__DEFAULT_DOWNLOAD_BASE__}"
DOWNLOAD_URL="${DOWNLOAD_URL:-}"
CHECKSUMS_URL="${CHECKSUMS_URL:-}"
EXPECTED_SHA256="${EXPECTED_SHA256:-}"
SINGBOX_BIN="${SINGBOX_BIN:-}"
SINGBOX_SERVICE="${SINGBOX_SERVICE:-}"
SINGBOX_CONFIG="${SINGBOX_CONFIG:-}"

usage() {
  cat <<'EOF'
Usage: install-singbox-stats.sh [OPTIONS]

Install or upgrade sing-box to the Prism build compiled with -tags with_v2ray_api.

Options (or equivalent environment variables):
  --bin <path>              Target sing-box binary path (env: SINGBOX_BIN)
  --service <name>          Systemd service name to restart (env: SINGBOX_SERVICE)
  --config <path>           sing-box config file or directory for pre-flight check (env: SINGBOX_CONFIG)
  --download-url <url>      Direct binary download URL (env: DOWNLOAD_URL)
  --download-base <url>     Release base URL containing sing-box-linux-<arch> & SHA256SUMS (env: DOWNLOAD_BASE)
  --checksums-url <url>     Override SHA256SUMS URL (env: CHECKSUMS_URL)
  --expected-sha256 <hex>   Verify binary against explicit SHA256 hex digest (env: EXPECTED_SHA256)
  -h, --help                Show this help
EOF
}

require_arg() {
  if [[ "$2" -lt 2 ]]; then
    echo "Error: option $1 requires a value." >&2
    exit 1
  fi
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --bin)
      require_arg "$1" "$#"
      SINGBOX_BIN="$2"
      shift 2
      ;;
    --service)
      require_arg "$1" "$#"
      SINGBOX_SERVICE="$2"
      shift 2
      ;;
    --config)
      require_arg "$1" "$#"
      SINGBOX_CONFIG="$2"
      shift 2
      ;;
    --download-url)
      require_arg "$1" "$#"
      DOWNLOAD_URL="$2"
      shift 2
      ;;
    --download-base)
      require_arg "$1" "$#"
      DOWNLOAD_BASE="$2"
      shift 2
      ;;
    --checksums-url)
      require_arg "$1" "$#"
      CHECKSUMS_URL="$2"
      shift 2
      ;;
    --expected-sha256)
      require_arg "$1" "$#"
      EXPECTED_SHA256="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

if [[ "${EUID}" -ne 0 ]]; then
  echo "Error: please run as root (e.g. curl -fsSL https://vps.ydiws.xyz/install-singbox.sh | sudo bash)." >&2
  exit 1
fi

OS="$(uname -s)"
if [[ "${OS}" != "Linux" ]]; then
  echo "Error: unsupported OS ${OS}; Linux is required." >&2
  exit 1
fi

ARCH_RAW="$(uname -m)"
case "${ARCH_RAW}" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *)
    echo "Error: unsupported architecture ${ARCH_RAW} (expected amd64 or arm64)." >&2
    exit 1
    ;;
esac

if ! command -v curl >/dev/null 2>&1; then
  echo "Error: curl is required." >&2
  exit 1
fi

sha256_file() {
  local f="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "${f}" | awk '{print tolower($1)}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "${f}" | awk '{print tolower($1)}'
  else
    echo "Error: neither sha256sum nor shasum is installed." >&2
    exit 1
  fi
}

HAVE_SYSTEMCTL=0
if command -v systemctl >/dev/null 2>&1 && [[ -d /run/systemd/system ]]; then
  HAVE_SYSTEMCTL=1
fi

systemd_exec_start() {
  local svc="$1"
  if [[ "${HAVE_SYSTEMCTL}" -ne 1 || -z "${svc}" ]]; then
    return 0
  fi
  systemctl show -p ExecStart --value "${svc}" 2>/dev/null || true
}

extract_exec_bin() {
  printf '%s\n' "$1" | sed -n 's/.*path=\([^ ;]*\).*/\1/p' | head -n1
}

extract_exec_config() {
  local argv_part
  argv_part="$(printf '%s\n' "$1" | sed -n 's/.*argv\[\]=\([^;]*\).*/\1/p' | head -n1)"
  if [[ -z "${argv_part}" ]]; then
    return 0
  fi
  printf '%s\n' "${argv_part}" | awk '
    {
      for (i = 1; i <= NF; i++) {
        if ($i == "-c" || $i == "--config") {
          if (i + 1 <= NF) { print "-c " $(i+1); exit }
        } else if (index($i, "--config=") == 1) {
          print "-c " substr($i, 10); exit
        } else if ($i == "-C" || $i == "--config-directory") {
          if (i + 1 <= NF) { print "-C " $(i+1); exit }
        } else if (index($i, "--config-directory=") == 1) {
          print "-C " substr($i, 20); exit
        }
      }
    }
  '
}

CANDIDATE_SERVICES=("sing-box@anytls" "sing-box" "hk-anytls")

# 1. Auto-detect systemd service if not explicitly specified.
if [[ -z "${SINGBOX_SERVICE}" && "${HAVE_SYSTEMCTL}" -eq 1 ]]; then
  # If caller specified SINGBOX_BIN, prefer the service whose ExecStart uses that exact binary.
  if [[ -n "${SINGBOX_BIN}" ]]; then
    for svc in "${CANDIDATE_SERVICES[@]}"; do
      exec_line="$(systemd_exec_start "${svc}")"
      exec_bin="$(extract_exec_bin "${exec_line}")"
      if [[ -n "${exec_bin}" && "${exec_bin}" == "${SINGBOX_BIN}" ]]; then
        SINGBOX_SERVICE="${svc}"
        break
      fi
    done
  fi
  # Next prefer currently active service.
  if [[ -z "${SINGBOX_SERVICE}" ]]; then
    for svc in "${CANDIDATE_SERVICES[@]}"; do
      if systemctl is-active --quiet "${svc}" 2>/dev/null; then
        SINGBOX_SERVICE="${svc}"
        break
      fi
    done
  fi
  # Finally fall back to installed/loaded unit.
  if [[ -z "${SINGBOX_SERVICE}" ]]; then
    for svc in "${CANDIDATE_SERVICES[@]}"; do
      if systemctl cat "${svc}" >/dev/null 2>&1; then
        SINGBOX_SERVICE="${svc}"
        break
      fi
    done
  fi
fi

SERVICE_EXEC_LINE="$(systemd_exec_start "${SINGBOX_SERVICE}")"

# 2. Auto-detect target sing-box binary path.
if [[ -z "${SINGBOX_BIN}" ]]; then
  svc_bin="$(extract_exec_bin "${SERVICE_EXEC_LINE}")"
  if [[ -n "${svc_bin}" && "${svc_bin}" == /* ]]; then
    SINGBOX_BIN="${svc_bin}"
  fi
fi
if [[ -z "${SINGBOX_BIN}" ]]; then
  for cand in /usr/bin/sing-box /usr/local/bin/sing-box /opt/hk-anytls/sing-box; do
    if [[ -x "${cand}" ]]; then
      SINGBOX_BIN="${cand}"
      break
    fi
  done
fi
if [[ -z "${SINGBOX_BIN}" ]]; then
  which_bin="$(command -v sing-box 2>/dev/null || true)"
  if [[ -n "${which_bin}" && "${which_bin}" == /* ]]; then
    SINGBOX_BIN="${which_bin}"
  else
    SINGBOX_BIN="/usr/local/bin/sing-box"
  fi
fi

if [[ "${SINGBOX_BIN}" != /* || "${SINGBOX_BIN}" == "/" || -d "${SINGBOX_BIN}" ]]; then
  echo "Error: invalid SINGBOX_BIN path: ${SINGBOX_BIN}" >&2
  exit 1
fi

# 3. Auto-detect sing-box config file/directory for pre-flight ` + "`sing-box check`" + `.
CHECK_FLAG="-c"
if [[ -n "${SINGBOX_CONFIG}" ]]; then
  if [[ ! -e "${SINGBOX_CONFIG}" ]]; then
    echo "Error: configured SINGBOX_CONFIG does not exist: ${SINGBOX_CONFIG}" >&2
    exit 1
  fi
  if [[ -d "${SINGBOX_CONFIG}" ]]; then
    CHECK_FLAG="-C"
  fi
else
  detected_cfg="$(extract_exec_config "${SERVICE_EXEC_LINE}")"
  if [[ -n "${detected_cfg}" ]]; then
    cand_flag="${detected_cfg%% *}"
    cand_path="${detected_cfg#* }"
    if [[ -e "${cand_path}" ]]; then
      CHECK_FLAG="${cand_flag}"
      SINGBOX_CONFIG="${cand_path}"
    fi
  fi
  if [[ -z "${SINGBOX_CONFIG}" ]]; then
    case "${SINGBOX_SERVICE}" in
      sing-box@anytls)
        if [[ -f /etc/sing-box/anytls.json ]]; then
          SINGBOX_CONFIG="/etc/sing-box/anytls.json"
        fi
        ;;
      hk-anytls)
        if [[ -f /etc/hk-anytls/config.json ]]; then
          SINGBOX_CONFIG="/etc/hk-anytls/config.json"
        fi
        ;;
    esac
  fi
  if [[ -z "${SINGBOX_CONFIG}" ]]; then
    for cand_cfg in /etc/sing-box/anytls.json /etc/sing-box/config.json /etc/hk-anytls/config.json; do
      if [[ -f "${cand_cfg}" ]]; then
        SINGBOX_CONFIG="${cand_cfg}"
        CHECK_FLAG="-c"
        break
      fi
    done
  fi
fi

ASSET_NAME="sing-box-linux-${ARCH}"
if [[ -z "${DOWNLOAD_URL}" ]]; then
  DOWNLOAD_URL="${DOWNLOAD_BASE%/}/${ASSET_NAME}"
  if [[ -z "${CHECKSUMS_URL}" ]]; then
    CHECKSUMS_URL="${DOWNLOAD_BASE%/}/SHA256SUMS"
  fi
else
  if [[ -z "${CHECKSUMS_URL}" && -z "${EXPECTED_SHA256}" ]]; then
    url_no_query="${DOWNLOAD_URL%%\?*}"
    CHECKSUMS_URL="${url_no_query%/*}/SHA256SUMS"
  fi
fi

TMP_DIR="$(mktemp -d)"
STAGE_BIN=""
ROLLBACK_STAGE=""
cleanup() {
  rm -rf "${TMP_DIR}"
  if [[ -n "${STAGE_BIN}" ]]; then
    rm -f "${STAGE_BIN}"
  fi
  if [[ -n "${ROLLBACK_STAGE}" ]]; then
    rm -f "${ROLLBACK_STAGE}"
  fi
}
trap cleanup EXIT

NEW_BIN="${TMP_DIR}/${ASSET_NAME}"
echo "==> Target arch:    linux/${ARCH}"
echo "==> Target binary:  ${SINGBOX_BIN}"
echo "==> Target service: ${SINGBOX_SERVICE:-<none detected>}"
echo "==> Pre-flight cfg: ${SINGBOX_CONFIG:-<none detected>}"
echo "==> Downloading:    ${DOWNLOAD_URL}"

curl -fsSL --retry 3 --retry-delay 2 --connect-timeout 15 --max-time 300 \
  -o "${NEW_BIN}" "${DOWNLOAD_URL}"

ACTUAL_SHA256="$(sha256_file "${NEW_BIN}")"

if [[ -n "${EXPECTED_SHA256}" ]]; then
  EXPECTED_SHA256="$(printf '%s' "${EXPECTED_SHA256}" | tr '[:upper:]' '[:lower:]' | tr -d '[:space:]')"
else
  SUMS_FILE="${TMP_DIR}/SHA256SUMS"
  echo "==> Downloading:    ${CHECKSUMS_URL}"
  curl -fsSL --retry 3 --retry-delay 2 --connect-timeout 15 --max-time 60 \
    -o "${SUMS_FILE}" "${CHECKSUMS_URL}"

  URL_BASENAME="$(basename "${DOWNLOAD_URL%%\?*}")"
  EXPECTED_SHA256="$(awk -v a="${ASSET_NAME}" -v b="${URL_BASENAME}" '
    NF >= 2 {
      name = $2
      sub(/\r$/, "", name)
      sub(/^\*/, "", name)
      sub(/^\.\//, "", name)
      if (name == a || name == b) {
        print tolower($1)
        exit
      }
    }
  ' "${SUMS_FILE}")"
fi

if [[ ! "${EXPECTED_SHA256}" =~ ^[0-9a-f]{64}$ ]]; then
  echo "Error: failed to resolve valid SHA256 checksum for ${ASSET_NAME} from ${CHECKSUMS_URL:-EXPECTED_SHA256}." >&2
  exit 1
fi

if [[ "${ACTUAL_SHA256}" != "${EXPECTED_SHA256}" ]]; then
  echo "Error: SHA256 mismatch for ${ASSET_NAME}!" >&2
  echo "  expected: ${EXPECTED_SHA256}" >&2
  echo "  actual:   ${ACTUAL_SHA256}" >&2
  exit 1
fi
echo "==> SHA256 verified: ${ACTUAL_SHA256}"

chmod 0755 "${NEW_BIN}"

NEW_VER_OUT="$("${NEW_BIN}" version 2>&1)"
if ! printf '%s\n' "${NEW_VER_OUT}" | grep -Fq "with_v2ray_api"; then
  echo "Error: downloaded sing-box binary does NOT include with_v2ray_api!" >&2
  printf '%s\n' "${NEW_VER_OUT}" >&2
  exit 1
fi
echo "==> Verified with_v2ray_api build:"
printf '%s\n' "${NEW_VER_OUT}" | sed 's/^/    /'

if [[ -n "${SINGBOX_CONFIG}" ]]; then
  echo "==> Running pre-flight check: ${NEW_BIN} check ${CHECK_FLAG} ${SINGBOX_CONFIG}"
  "${NEW_BIN}" check "${CHECK_FLAG}" "${SINGBOX_CONFIG}"
  echo "==> Config check passed."
fi

# Skip unnecessary restart if live binary already matches byte-for-byte and service is active.
if [[ -f "${SINGBOX_BIN}" ]]; then
  EXISTING_SHA256="$(sha256_file "${SINGBOX_BIN}")"
  if [[ "${EXISTING_SHA256}" == "${ACTUAL_SHA256}" ]]; then
    if [[ -z "${SINGBOX_SERVICE}" || "${HAVE_SYSTEMCTL}" -ne 1 ]] || systemctl is-active --quiet "${SINGBOX_SERVICE}"; then
      echo "✅ ${SINGBOX_BIN} is already running this exact sing-box (with_v2ray_api) build; no restart needed."
      exit 0
    fi
  fi
fi

BIN_DIR="$(dirname "${SINGBOX_BIN}")"
BIN_BASE="$(basename "${SINGBOX_BIN}")"
mkdir -p "${BIN_DIR}"

ORIG_MODE="0755"
ORIG_OWNER=""
HAD_EXISTING=0
BACKUP_PATH="${SINGBOX_BIN}.pre-stats.bak"
PREV_COPY="${TMP_DIR}/prev-sing-box.bak"

if [[ -f "${SINGBOX_BIN}" ]]; then
  HAD_EXISTING=1
  ORIG_MODE="$(stat -L -c '%a' "${SINGBOX_BIN}" 2>/dev/null || echo '0755')"
  ORIG_OWNER="$(stat -L -c '%u:%g' "${SINGBOX_BIN}" 2>/dev/null || true)"
  cp -L "${SINGBOX_BIN}" "${PREV_COPY}"
  if [[ ! -e "${BACKUP_PATH}" ]]; then
    cp -L "${SINGBOX_BIN}" "${BACKUP_PATH}"
    chmod "${ORIG_MODE}" "${BACKUP_PATH}" || true
    if [[ -n "${ORIG_OWNER}" ]]; then
      chown "${ORIG_OWNER}" "${BACKUP_PATH}" || true
    fi
    echo "==> Backed up original binary to ${BACKUP_PATH}"
  else
    echo "==> Preserving existing pre-stats backup at ${BACKUP_PATH}"
  fi
fi

rollback_binary() {
  echo "!! Restoring previous binary..." >&2
  if [[ "${HAD_EXISTING}" -eq 1 && -f "${PREV_COPY}" ]]; then
    ROLLBACK_STAGE="${BIN_DIR}/.${BIN_BASE}.rollback.tmp.$$"
    if cp "${PREV_COPY}" "${ROLLBACK_STAGE}"; then
      chmod "${ORIG_MODE}" "${ROLLBACK_STAGE}" || true
      if [[ -n "${ORIG_OWNER}" ]]; then
        chown "${ORIG_OWNER}" "${ROLLBACK_STAGE}" || true
      fi
      mv -f "${ROLLBACK_STAGE}" "${SINGBOX_BIN}"
      ROLLBACK_STAGE=""
    fi
    if [[ -n "${SINGBOX_SERVICE}" && "${HAVE_SYSTEMCTL}" -eq 1 ]]; then
      systemctl restart "${SINGBOX_SERVICE}" || true
    fi
    echo "!! Rolled back ${SINGBOX_BIN} to previous binary." >&2
  else
    rm -f "${SINGBOX_BIN}" || true
    echo "!! Removed newly installed ${SINGBOX_BIN}." >&2
  fi
}

# Atomic swap via same-directory staging file (never triggers ETXTBSY on Linux).
STAGE_BIN="${BIN_DIR}/.${BIN_BASE}.stats.tmp.$$"
cp "${NEW_BIN}" "${STAGE_BIN}"
chmod "${ORIG_MODE}" "${STAGE_BIN}"
if [[ -n "${ORIG_OWNER}" ]]; then
  chown "${ORIG_OWNER}" "${STAGE_BIN}" || true
fi
mv -f "${STAGE_BIN}" "${SINGBOX_BIN}"
STAGE_BIN=""

if [[ -n "${SINGBOX_SERVICE}" && "${HAVE_SYSTEMCTL}" -eq 1 ]]; then
  echo "==> Restarting service ${SINGBOX_SERVICE}..."
  if ! systemctl restart "${SINGBOX_SERVICE}"; then
    echo "Error: systemctl restart ${SINGBOX_SERVICE} failed!" >&2
    journalctl -u "${SINGBOX_SERVICE}" -n 20 --no-pager >&2 || true
    rollback_binary
    exit 1
  fi
  sleep 2
  if ! systemctl is-active --quiet "${SINGBOX_SERVICE}"; then
    echo "Error: service ${SINGBOX_SERVICE} is not active after restart!" >&2
    systemctl --no-pager status "${SINGBOX_SERVICE}" >&2 || true
    journalctl -u "${SINGBOX_SERVICE}" -n 20 --no-pager >&2 || true
    rollback_binary
    exit 1
  fi
  echo "✅ ${SINGBOX_BIN} upgraded and ${SINGBOX_SERVICE} is active!"
  systemctl --no-pager --lines=5 status "${SINGBOX_SERVICE}" || true
else
  echo "✅ ${SINGBOX_BIN} installed (no systemd service detected to restart)."
fi
`
