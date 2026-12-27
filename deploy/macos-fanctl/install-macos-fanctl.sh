#!/usr/bin/env bash
# Install HomelabOS AppleSMC Fan Control LaunchDaemon on macOS (M1-M5).
# Must be run interactively by the machine owner with sudo:
#   sudo bash deploy/macos-fanctl/install-macos-fanctl.sh
set -euo pipefail

if [[ "$(uname -s)" != "Darwin" ]]; then
  echo "This installer is for macOS only." >&2
  exit 1
fi
if [[ "$EUID" -ne 0 ]]; then
  echo "Please run with sudo: sudo bash $0" >&2
  exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/../.." && pwd)"
LIBEXEC="/usr/local/libexec"
STATE_DIR="/var/lib/homelab-fanctl"
PLIST="/Library/LaunchDaemons/com.homelabos.fanctl.plist"

mkdir -p "$LIBEXEC" "$STATE_DIR"

echo "==> 1. Compiling macos-smc-fanctl (IOKit AppleSMC)..."
clang -O2 -Wall -Wextra -framework IOKit -framework CoreFoundation \
  "$SCRIPT_DIR/smc_fanctl.c" -o "$LIBEXEC/macos-smc-fanctl.new"
chown root:wheel "$LIBEXEC/macos-smc-fanctl.new"
chmod 755 "$LIBEXEC/macos-smc-fanctl.new"
mv "$LIBEXEC/macos-smc-fanctl.new" "$LIBEXEC/macos-smc-fanctl"

echo "==> 2. Installing homelab-fanctl daemon binary..."
if [[ -x "$ROOT_DIR/deploy/bin/homelab-fanctl-darwin-arm64" ]]; then
  cp "$ROOT_DIR/deploy/bin/homelab-fanctl-darwin-arm64" "$LIBEXEC/homelab-fanctl.new"
else
  (cd "$ROOT_DIR/agent" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$LIBEXEC/homelab-fanctl.new" ./cmd/homelab-fanctl)
fi
chown root:wheel "$LIBEXEC/homelab-fanctl.new"
chmod 755 "$LIBEXEC/homelab-fanctl.new"
mv "$LIBEXEC/homelab-fanctl.new" "$LIBEXEC/homelab-fanctl"

echo "==> 3. Installing LaunchDaemon $PLIST..."
cat > "$PLIST" << 'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.homelabos.fanctl</string>
  <key>ProgramArguments</key>
  <array>
    <string>/usr/local/libexec/homelab-fanctl</string>
    <string>-socket</string>
    <string>/var/run/homelab-fanctl.sock</string>
    <string>-helper</string>
    <string>/usr/local/libexec/macos-smc-fanctl</string>
    <string>-state</string>
    <string>/var/lib/homelab-fanctl/state.json</string>
    <string>-group</string>
    <string>staff</string>
    <string>daemon</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>/var/log/homelab-fanctl.log</string>
  <key>StandardErrorPath</key>
  <string>/var/log/homelab-fanctl.log</string>
</dict>
</plist>
EOF
chown root:wheel "$PLIST"
chmod 644 "$PLIST"

launchctl bootout system/com.homelabos.fanctl 2>/dev/null || true
launchctl bootstrap system "$PLIST"
launchctl kickstart -k system/com.homelabos.fanctl
sleep 1

echo "==> 4. Verifying Unix socket & live SMC telemetry..."
"$LIBEXEC/homelab-fanctl" status
echo "✅ com.homelabos.fanctl installed and active!"
