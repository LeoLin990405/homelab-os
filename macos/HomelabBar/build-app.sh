#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
APP_NAME="HomelabBar"
BUNDLE_ID="com.homelabos.menubar"
INSTALL_DIR="${HOMELAB_BAR_INSTALL_DIR:-/Applications}"
APP_BUNDLE="${INSTALL_DIR}/${APP_NAME}.app"
INSTALL_AGENT=0

for arg in "$@"; do
  case "$arg" in
    --install-launchagent) INSTALL_AGENT=1 ;;
  esac
done

echo "[1/4] Building ${APP_NAME} (release)..."
cd "$SCRIPT_DIR"
swift build -c release
BIN_PATH="${SCRIPT_DIR}/.build/release/${APP_NAME}"
if [[ ! -x "$BIN_PATH" ]]; then
  echo "ERROR: built binary not found at $BIN_PATH" >&2
  exit 1
fi

echo "[2/4] Packaging ${APP_BUNDLE}..."
mkdir -p "${APP_BUNDLE}/Contents/MacOS" "${APP_BUNDLE}/Contents/Resources"
cp -f "$BIN_PATH" "${APP_BUNDLE}/Contents/MacOS/${APP_NAME}"
chmod 755 "${APP_BUNDLE}/Contents/MacOS/${APP_NAME}"

cat > "${APP_BUNDLE}/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>zh_CN</string>
  <key>CFBundleExecutable</key>
  <string>${APP_NAME}</string>
  <key>CFBundleIdentifier</key>
  <string>${BUNDLE_ID}</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>${APP_NAME}</string>
  <key>CFBundleDisplayName</key>
  <string>HomelabBar</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>3.2.0</string>
  <key>CFBundleVersion</key>
  <string>1</string>
  <key>LSMinimumSystemVersion</key>
  <string>14.0</string>
  <key>LSUIElement</key>
  <true/>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
EOF

echo "[3/4] Ad-hoc signing ${APP_BUNDLE}..."
codesign --force --deep --sign - "${APP_BUNDLE}"

if [[ "$INSTALL_AGENT" -eq 1 ]]; then
  PLIST="$HOME/Library/LaunchAgents/${BUNDLE_ID}.plist"
  echo "[4/4] Installing login LaunchAgent at ${PLIST}..."
  mkdir -p "$HOME/Library/LaunchAgents" "$HOME/Library/Logs"
  cat > "$PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>${BUNDLE_ID}</string>
  <key>ProgramArguments</key>
  <array>
    <string>${APP_BUNDLE}/Contents/MacOS/${APP_NAME}</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <dict>
    <key>SuccessfulExit</key>
    <false/>
  </dict>
  <key>StandardOutPath</key>
  <string>${HOME}/Library/Logs/homelab-bar.out.log</string>
  <key>StandardErrorPath</key>
  <string>${HOME}/Library/Logs/homelab-bar.err.log</string>
</dict>
</plist>
EOF
  launchctl bootout "gui/$(id -u)/${BUNDLE_ID}" 2>/dev/null || true
  sleep 1
  launchctl bootstrap "gui/$(id -u)" "$PLIST"
  launchctl kickstart -k "gui/$(id -u)/${BUNDLE_ID}"
else
  echo "[4/4] Done. Run: open -a \"${APP_BUNDLE}\""
fi
