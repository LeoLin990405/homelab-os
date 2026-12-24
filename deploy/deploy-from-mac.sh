#!/usr/bin/env bash
# Build on this computer and install on the gateway over SSH, with verification and rollback.
#   ./deploy/deploy-from-mac.sh <ssh-host>          update
#   ./deploy/deploy-from-mac.sh <ssh-host> --init   first installation, see docs/INSTALL.md
# HL_APP_DIR and HL_DATA_MOUNT override the install directory and the disk it must be on.
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ROUTER_HOST="${1:-}"
target="root@$ROUTER_HOST"
default_app=/mnt/nvme-docker/apps/hl-home
app="${HL_APP_DIR:-$default_app}"
mount_point="${HL_DATA_MOUNT:-/mnt/nvme-docker}"
binary="$ROOT_DIR/deploy/bin/homelab-agent-linux-amd64"

check_arguments() {
  local safe='^/[A-Za-z0-9._/-]+$'
  if [[ ! "$ROUTER_HOST" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ ]]; then
    echo "Usage: $0 <ssh-host> [--init]" >&2
    exit 2
  fi
  if [[ ! "$app" =~ $safe || ! "$mount_point" =~ $safe || "$app" != "$mount_point"/* || "$app/" == */../* ]]; then
    echo "HL_APP_DIR must be a plain absolute path below HL_DATA_MOUNT" >&2
    exit 2
  fi
}

build_gateway() {
  cd "$ROOT_DIR"
  pnpm test
  (cd agent && go vet ./...)
  pnpm build
  mkdir -p deploy/bin
  (cd agent && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$binary" .)
}

initialize_gateway() {
  # Refuse to touch the gateway until the parts only its owner can provide exist.
  ssh "$target" "set -e
    [ \"\$(uname -m)\" = x86_64 ] || { echo \"This build is for x86-64, the gateway is \$(uname -m)\" >&2; exit 1; }
    for tool in curl flock jsonfilter nft sha256sum; do
      command -v \$tool >/dev/null || { echo \"Install \$tool on the gateway first\" >&2; exit 1; }
    done
    grep -q ' $mount_point ' /proc/mounts || { echo 'Mount your data disk at $mount_point first' >&2; exit 1; }
    test -s '$app/site.json' || { echo 'Create $app/site.json first, see agent/SITE_CONFIG.md' >&2; exit 1; }
    [ \"\$(jsonfilter -e '@.storageMounts.routerDataDir' < '$app/site.json')\" = '$app' ] ||
      { echo 'storageMounts.routerDataDir in site.json must be $app' >&2; exit 1; }
    mkdir -p /usr/local/bin '$app/deploy'"
  # Choose the console password before anything is installed. It goes over stdin only.
  # A failed connection must not look like a missing file: that would replace the login.
  local auth_state password again
  auth_state=$(ssh "$target" "if test -e '$app/auth.json'; then echo present; else echo missing; fi") || return 1
  if [[ "$auth_state" == missing ]]; then
    read -rsp "New console password: " password; echo
    read -rsp "Repeat: " again; echo
    if [[ -z "$password" || "$password" != "$again" ]]; then echo "The passwords are empty or differ" >&2; return 1; fi
    scp -O "$binary" "$target:$app/.init-auth"
    printf '%s' "$password" | ssh "$target" "chmod 700 '$app/.init-auth' && '$app/.init-auth' --init-auth -out '$app/auth.json'; code=\$?; rm -f '$app/.init-auth'; exit \$code"
  fi
  sed "s#$default_app#$app#g" "$ROOT_DIR/deploy/homelab-agent.init" | ssh "$target" "cat > /etc/init.d/homelab-agent"
  scp -O "$ROOT_DIR/deploy/docker-compose.yml" \
    "$ROOT_DIR/deploy/Caddyfile" \
    "$ROOT_DIR/deploy/.env.example" \
    "$ROOT_DIR/deploy/ha-configuration.snippet.yaml" \
    "$target:$app/deploy/"

  ssh "$target" 'set -e
  chmod +x /etc/init.d/homelab-agent
  # Not enabled here: deploy_gateway does that once the new version is verified.

  # 1. Persist homelab-agent across sysupgrade (keep settings)
  for p in /usr/local/bin/homelab-agent /etc/init.d/homelab-agent /etc/rc.d/S95homelab-agent; do
    grep -qxF "$p" /etc/sysupgrade.conf 2>/dev/null || echo "$p" >> /etc/sysupgrade.conf
  done

  # 2. Raise the conntrack ceiling to 262144. A higher value stays as it is.
  current=$(cat /proc/sys/net/netfilter/nf_conntrack_max 2>/dev/null || echo 0)
  saved=$(sed -n "s/^net.netfilter.nf_conntrack_max=\([0-9][0-9]*\)$/\1/p" /etc/sysctl.conf 2>/dev/null | tail -n 1)
  if [ "$current" -lt 262144 ] && [ "${saved:-0}" -lt 262144 ]; then
    sed -i "/^net.netfilter.nf_conntrack_max=/d" /etc/sysctl.conf 2>/dev/null || true
    echo "net.netfilter.nf_conntrack_max=262144" >> /etc/sysctl.conf
    sysctl -w net.netfilter.nf_conntrack_max=262144 >/dev/null 2>&1 || true
  fi
  '
}

deploy_gateway() {
  local sha stage version install_mode=routine
  if [[ "${1:-}" == --init ]]; then install_mode=precutover; fi
  version=$(node -p 'require(process.argv[1]).version' "$ROOT_DIR/package.json")
  [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || return 1
  sha=$(shasum -a 256 "$binary" | awk '{print $1}')
  stage=$(ssh "$target" "set -e; grep -q ' $mount_point ' /proc/mounts; cd '$app'; mktemp -d .release.XXXXXX")
  [[ "$stage" =~ ^\.release\.[a-zA-Z0-9]+$ ]] || return 1
  COPYFILE_DISABLE=1 tar --no-xattrs -czf - -C "$ROOT_DIR" dist deploy/bin/homelab-agent-linux-amd64 deploy/homelab-guardian.init |
    ssh "$target" "tar -C '$app/$stage' -xzf -"
  ssh "$target" "sh -se -- '$stage' '$sha' '$version' '$install_mode' '$app'" <<'REMOTE'
cd "${5:-/mnt/nvme-docker/apps/hl-home}"
stage=$1
expected=$2
version=$3
sys=/usr/local/bin/homelab-agent
guard=/usr/local/bin/homelab-guard
init=/etc/init.d/homelab-guardian
gcg=/sys/fs/cgroup/homelab-guardian
pulse=/var/run/homelab-guardian/alive
no_changes() {
  [ ! -e /etc/homelab-safeops/pending.json ] && [ ! -e nikki-mixin.pending-rollback.yaml ]
}
# Keep new changes out of the verification window, including first install.
# Apply() takes the same non-blocking lock before changing any network service.
mkdir -p -m 700 /etc/homelab-safeops/
(umask 077; touch /etc/homelab-safeops/transaction.lock)
exec 9>>/etc/homelab-safeops/transaction.lock
flock -n 9 || exit 1
no_changes
keep=/lib/upgrade/keep.d/homelab-guardian
test -d /lib/upgrade/keep.d/
test -s "$stage/deploy/homelab-guardian.init"
sh -n "$stage/deploy/homelab-guardian.init"
chmod 700 "$stage"
for cfg in aliases.json client-models.json api-tokens.json host-services.json; do
  if [ -f "$cfg" ]; then cp -p "$cfg" "$stage/$cfg"; fi
done
# A failed update goes back to the previous version. That needs a complete one. An
# interrupted installation is no such thing: start over, and on failure leave nothing running.
first_install=yes
if [ -x "$sys" ] && [ -x "$guard" ] && [ -x "$init" ] && [ -s dist/index.html ]; then
  first_install=no
elif [ "${4:-routine}" != precutover ]; then
  echo "No complete installation found here. Run the script with --init." >&2
  exit 1
fi
if [ "$first_install" = no ]; then
  cp -p "$init" "$stage/previous-guardian.init"
  cp -p "$guard" "$stage/previous-guardian"
fi
new=$stage/deploy/bin/homelab-agent-linux-amd64
check_sha() {
  actual=$(sha256sum "$1") || return 1
  [ "${actual%% *}" = "$expected" ]
}
test -s "$stage/dist/index.html"
check_sha "$new"
chown root:root "$new"
# The floor plan is the owner's own file in the site root, not part of a build: it moves along.
if [ -f dist/floorplan-layout.json ] && [ ! -e "$stage/dist/floorplan-layout.json" ]; then
  cp -p dist/floorplan-layout.json "$stage/dist/"
fi
chown -R root:root "$stage/dist"
chmod 755 "$new"
# The API needs a session even from the gateway itself. Root signs a five minute one, kept
# in a private file so it never shows up in the process list. Nothing is replaced without it.
token=$("$new" --session-token auth.json) || exit 1
(umask 077; printf 'Cookie: hl_session=%s\n' "$token" > "$stage/session")
unset token
tmp=$(mktemp /usr/local/bin/.homelab-agent.XXXXXX)
cp "$new" "$tmp"
chmod 755 "$tmp"
check_sha "$tmp"
# Keep prior files on their own filesystems until the live process is verified.
[ ! -f "$sys" ] || ln "$sys" "$tmp.old"
[ ! -f homelab-agent ] || ln homelab-agent "$stage/previous"
rollback() {
  trap - EXIT HUP INT TERM
  set +e
  if [ "$first_install" = yes ]; then
    # Nothing to go back to. Do not leave an unverified agent running without its guardian.
    /etc/init.d/homelab-agent disable
    /etc/init.d/homelab-agent stop
    for i in $(seq 1 10); do
      pidof homelab-agent >/dev/null || break
      sleep 1
    done
    if pidof homelab-agent >/dev/null; then
      echo "homelab-agent did not stop. It stays installed together with its guardian." >&2
      rm -f "$stage/session"
      exit 1
    fi
    # Leftovers of an interrupted installation stay in the stage directory, unused.
    [ ! -f "$tmp.old" ] || mv -f "$tmp.old" "$stage/leftover-agent"
    rm -f "$sys" homelab-agent
    if [ -d dist ] && [ ! -d "$stage/dist" ]; then mv dist "$stage/failed-dist"; fi
  elif [ -f "$tmp.old" ]; then mv -f "$tmp.old" "$sys"; fi
  if [ "$first_install" = no ] && [ -f "$stage/previous" ]; then mv -f "$stage/previous" homelab-agent; fi
  if [ "$first_install" = no ] && [ -d "$stage/old-dist" ]; then
    if [ -d dist ]; then mv dist "$stage/failed-dist"; fi
    mv "$stage/old-dist" dist
  fi
  if ! no_changes; then
    echo "Pending recovery, keeping the new guardian installed" >&2
  elif [ -f "$stage/previous-guardian" ]; then
    "$init" stop
    cp -p "$stage/previous-guardian" "$tmp.guard"
    mv -f "$tmp.guard" "$guard"
    cp -p "$stage/previous-guardian.init" "$init"
    "$init" enable
    "$init" start
  else
    if [ -e "$init" ]; then "$init" stop; "$init" disable; fi
    rm -f "$init" "$guard"
  fi
  rm -f "$tmp" "$stage/session" "$tmp.guard" "$init.next" "$keep.next"
  [ "$first_install" = yes ] || /etc/init.d/homelab-agent restart
  exit 1
}
trap rollback EXIT
trap 'exit 1' HUP INT TERM
ln "$tmp" "$tmp.guard"
mv -f "$tmp.guard" "$guard"
cp "$stage/deploy/homelab-guardian.init" "$init.next"
chown root:root "$init.next"
chmod 755 "$init.next"
mv -f "$init.next" "$init"
"$init" enable
"$init" restart
verify_guard() {
  gpid=$(pidof homelab-guard || true)
  case "$gpid" in ""|*[!0-9]*) return 1;; esac
  check_sha "/proc/$gpid/exe" &&
    grep -qxF "0::/homelab-guardian" "/proc/$gpid/cgroup" &&
    [ "$(cat "$gcg/memory.max")" = "33554432" ] &&
    [ "$(cat "$gcg/cpu.max")" = "5000 20000" ] &&
    [ "$(cat "$gcg/pids.max")" = "32" ] &&
    [ "$(cat "/proc/$gpid/oom_score_adj")" = "-900" ] &&
    [ -s "$pulse" ]
}
for i in $(seq 1 8); do
  if verify_guard; then break; fi
  sleep 1
done
verify_guard || exit 1
initial_guard=$gpid
initial_pulse=$(cat "$pulse")
no_changes
mv -f "$tmp" "$sys"
mv -f "$new" homelab-agent
if [ -d dist ]; then mv dist "$stage/old-dist"; fi
mv "$stage/dist" dist
check_sha "$sys"
check_sha homelab-agent
cg=/sys/fs/cgroup/homelab-agent
api=http://127.0.0.1:4180/api/v1
verify_budget() {
  grep -qxF "0::/homelab-agent" "/proc/$pid/cgroup" &&
    [ "$(cat "$cg/cpu.max")" = "30000 20000" ] &&
    [ "$(cat "$cg/memory.max")" = "536870912" ] &&
    [ "$(cat "$cg/memory.high")" = "402653184" ] &&
    [ "$(cat "$cg/cpu.weight")" = "25" ] &&
    [ "$(cat "$cg/memory.oom.group")" = 1 ] &&
    [ "$(cat "$cg/pids.max")" = 512 ]
}
sample_clock() {
  # No traffic generation. Both the publisher and the independent port
  # collector must advance, even if no user has the dashboard open.
  values=$(curl -fsS --max-time 3 -H "@$stage/session" "$api/telemetry?compact=1" |
    jsonfilter -e '@.timestamp' -e '@.wanRates[*].at') || return 1
  set -- $values
  [ "$#" -gt 1 ] || return 1
  published=$1
  shift
  for point do port=$point; done
  case "$published$port" in *[!0-9]*|"") return 1;; esac
}
/etc/init.d/homelab-agent restart
for i in $(seq 1 40); do
  pid=$(pidof homelab-agent || true)
  case "$pid" in ""|*[!0-9]*) sleep 1; continue;; esac
  if check_sha "/proc/$pid/exe" && health=$(curl -fs --max-time 2 "$api/health") &&
      [ "$(echo "$health" | jsonfilter -e '@.version')" = "$version" ] && verify_budget && sample_clock; then
    first=$published
    initial=$port
    sleep 4
    sample_clock || continue
    [ "$published" -gt "$first" ] && [ "$port" -gt "$initial" ] || continue
    [ "$pid" = "$(pidof homelab-agent)" ] && verify_budget || exit 1
    verify_guard && [ "$gpid" = "$initial_guard" ] && [ "$(cat "$pulse")" != "$initial_pulse" ] || exit 1
    # Local requests to the LAN-only listener must fail the client-address check.
    if [ "${4:-routine}" != precutover ]; then
      gateway=$(jsonfilter -e '@.gatewayIp' < site.json)
      rescue=$(jsonfilter -e '@.rescuePort' < site.json || true)
      # Same rule as the agent: anything that is not a port means the default.
      case "$rescue" in ""|*[!0-9]*|??????*) rescue=4443;; esac
      if [ "$rescue" -lt 1 ] || [ "$rescue" -gt 65535 ]; then rescue=4443; fi
      [ "$(curl -ksS -o /dev/null -w '%{http_code}' --max-time 3 "https://$gateway:$rescue/")" = 403 ] || exit 1
    fi
    [ "$(curl -fsS --max-time 3 -H "@$stage/session" "$api/recovery" | jsonfilter -e '@.pending')" = false ] || exit 1
    echo "$health"
    echo "Telemetry $first -> $published, WAN $initial -> $port"
    sha256sum "$sys" homelab-agent "/proc/$pid/exe"
    no_changes
    # Only the app's own keep list. Do not edit the system upgrade policy.
    printf '%s\n' "$keep" "$guard" "$init" /etc/rc.d/S94homelab-guardian /etc/homelab-safeops/ > "$keep.next"
    mv -f "$keep.next" "$keep"
    # Also repairs a gateway where an earlier failed installation turned autostart off.
    /etc/init.d/homelab-agent enable
    trap - EXIT HUP INT TERM
    rm -f "$tmp.old" "$stage/session"
    echo "Rollback files: $PWD/$stage"
    exit 0
  fi
  sleep 1
done
exit 1
REMOTE
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  check_arguments
  build_gateway
  if [[ "${2:-}" == --init ]]; then initialize_gateway; fi
  deploy_gateway "${2:-}"
fi
