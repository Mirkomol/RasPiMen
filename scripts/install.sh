#!/bin/sh
# Installs or updates RasPiMen on a Raspberry Pi.
#   curl -fsSL https://raw.githubusercontent.com/Mirkomol/RasPiMen/main/scripts/install.sh | sudo sh
# To install a binary you built yourself: sudo sh install.sh ./raspimen-linux-arm64
set -eu

REPO=https://github.com/Mirkomol/RasPiMen
BIN=/usr/local/bin/raspimen
UNIT=/etc/systemd/system/raspimen.service
NEW=$BIN.new

fail() { echo "Error: $*" >&2; exit 1; }

main() {
  [ "$(id -u)" -eq 0 ] || fail "run this script with sudo"
  [ -d /run/systemd/system ] || fail "systemd is required"

  if [ $# -gt 0 ]; then
    [ -f "$1" ] || fail "no such file: $1"
    install -m 0755 "$1" "$NEW"
  else
    case "$(uname -m)" in
      aarch64 | arm64) asset=raspimen-linux-arm64 ;;
      armv6l | armv7l) asset=raspimen-linux-armv6 ;;
      *) fail "unsupported processor: $(uname -m)" ;;
    esac
    # A 64-bit kernel can run a 32-bit system.
    [ "$(getconf LONG_BIT)" = 64 ] || asset=raspimen-linux-armv6
    echo "Downloading $asset ..."
    curl -fsSL "$REPO/releases/latest/download/$asset" -o "$NEW"
    want=$(curl -fsSL "$REPO/releases/latest/download/SHA256SUMS" | awk -v f="$asset" '$2 == f { print $1 }')
    have=$(sha256sum "$NEW" | awk '{ print $1 }')
    [ -n "$want" ] && [ "$want" = "$have" ] || fail "checksum mismatch, nothing was installed"
    chmod 0755 "$NEW"
  fi
  "$NEW" version >/dev/null || fail "the program does not run on this system"
  mv "$NEW" "$BIN"

  # The terminal signs in as the person who ran sudo, not as root.
  user=${SUDO_USER:-}
  [ -n "$user" ] && [ "$user" != root ] || user=$(id -nu 1000 2>/dev/null || echo root)

  if [ ! -f "$UNIT" ]; then
    cat > "$UNIT" <<UNIT_FILE
[Unit]
Description=RasPiMen control panel
Documentation=$REPO
After=network-online.target docker.service
Wants=network-online.target

[Service]
ExecStart=$BIN serve -addr :8088 -user $user
Environment=HOME=/root
StateDirectory=raspimen
Restart=on-failure
RestartSec=3
# Lets a running system upgrade finish before the service stops.
KillMode=mixed
TimeoutStopSec=10min

[Install]
WantedBy=multi-user.target
UNIT_FILE
    systemctl daemon-reload
    systemctl enable --quiet raspimen
  fi
  systemctl restart raspimen

  tries=0
  until curl -fs -o /dev/null http://127.0.0.1:8088/api/auth/status; do
    tries=$((tries + 1))
    [ "$tries" -lt 15 ] || fail "the panel did not start, see: journalctl -u raspimen"
    sleep 1
  done

  echo
  echo "RasPiMen $("$BIN" version) is running: http://$(hostname).local:8088"
  if code=$("$BIN" setup-code 2>/dev/null); then
    echo "One-time setup code: $code"
  fi
}

# Wrapped in a function so that an interrupted download runs nothing.
main "$@"
