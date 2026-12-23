#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
AGENT_DIR="${ROOT_DIR}/agent"

STATICCHECK_VERSION="v0.8.2"
GOVULNCHECK_VERSION="v1.11.0"
DEADCODE_VERSION="v0.54.0"
STRICT_GOVULNCHECK="${STRICT_GOVULNCHECK:-1}"

cd "${AGENT_DIR}"

echo "==> go mod tidy -diff"
go mod tidy -diff

echo "==> go vet ./..."
go vet ./...

echo "==> deadcode@${DEADCODE_VERSION} ./..."
DEADCODE_OUT="$(go run "golang.org/x/tools/cmd/deadcode@${DEADCODE_VERSION}" ./...)"
if [[ -n "${DEADCODE_OUT}" ]]; then
  echo "${DEADCODE_OUT}" >&2
  echo "deadcode reported unreachable functions" >&2
  exit 1
fi

echo "==> staticcheck@${STATICCHECK_VERSION} ./..."
go run "honnef.co/go/tools/cmd/staticcheck@${STATICCHECK_VERSION}" ./...

echo "==> GOOS=linux GOARCH=amd64 go build & test -c ./..."
GOOS=linux GOARCH=amd64 go build -o /dev/null .
while IFS= read -r pkg; do
  GOOS=linux GOARCH=amd64 go test -c -o /dev/null "${pkg}"
done < <(GOOS=linux GOARCH=amd64 go list ./...)

echo "==> go test -race -count=1 ./..."
go test -race -count=1 ./...

run_govulncheck() {
  local tmp_json rc
  tmp_json="$(mktemp)"
  trap 'rm -f "${tmp_json}"' RETURN
  echo "==> govulncheck@${GOVULNCHECK_VERSION} ./... (STRICT_GOVULNCHECK=${STRICT_GOVULNCHECK})"
  set +e
  go run "golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}" -format=json ./... >"${tmp_json}"
  rc=$?
  set -e
  if [[ "${rc}" -ne 0 && "${rc}" -ne 3 ]]; then
    echo "govulncheck failed with exit code ${rc}" >&2
    return "${rc}"
  fi
  python3 - "${tmp_json}" "${STRICT_GOVULNCHECK}" <<'PY'
import json
import sys

json_path, strict_raw = sys.argv[1], sys.argv[2]
strict = strict_raw == "1"

with open(json_path, "r", encoding="utf-8") as fh:
    raw = fh.read()

dec = json.JSONDecoder()
i, n = 0, len(raw)
go_version = "unknown"
osv_summary = {}
stdlib_vulns = {}
third_party_vulns = {}

while i < n:
    while i < n and raw[i].isspace():
        i += 1
    if i >= n:
        break
    obj, i = dec.raw_decode(raw, i)
    if "config" in obj:
        go_version = obj["config"].get("go_version", go_version)
    if "osv" in obj:
        osv = obj["osv"]
        osv_id = osv.get("id", "")
        if osv_id:
            osv_summary[osv_id] = osv.get("summary", "").strip()
    if "finding" in obj:
        finding = obj["finding"]
        osv_id = finding.get("osv", "")
        fixed = finding.get("fixed_version", "")
        trace = finding.get("trace") or []
        mod = trace[0].get("module", "") if trace else ""
        if mod == "stdlib":
            stdlib_vulns.setdefault(osv_id, fixed)
        else:
            third_party_vulns.setdefault((osv_id, mod), fixed)

print(f"govulncheck summary: Go stdlib={go_version}, third-party findings={len(third_party_vulns)}, stdlib findings={len(stdlib_vulns)}")

if stdlib_vulns:
    print(f"  stdlib vulnerabilities affecting {go_version}:")
    for osv_id in sorted(stdlib_vulns):
        fixed = stdlib_vulns[osv_id] or "unknown"
        summary = osv_summary.get(osv_id, "")
        print(f"    - {osv_id} (fixed in {fixed}): {summary}")

if third_party_vulns:
    print("  ERROR: third-party module vulnerabilities found:", file=sys.stderr)
    for (osv_id, mod) in sorted(third_party_vulns):
        fixed = third_party_vulns[(osv_id, mod)] or "unknown"
        summary = osv_summary.get(osv_id, "")
        print(f"    - {osv_id} in {mod} (fixed in {fixed}): {summary}", file=sys.stderr)
    sys.exit(1)

if strict and stdlib_vulns:
    print("  ERROR: STRICT_GOVULNCHECK=1 fails on Go stdlib vulnerabilities; upgrade Go toolchain.", file=sys.stderr)
    sys.exit(1)
PY
}

run_govulncheck

run_remote_linux_tests() {
  local host="$1"
  local remote_uname remote_arch local_tmp remote_tmp out_log rc
  echo "==> Running Linux-only tests remotely on ${host}"
  remote_uname="$(ssh "${host}" "uname -m")"
  case "${remote_uname}" in
    x86_64|amd64) remote_arch="amd64" ;;
    aarch64|arm64) remote_arch="arm64" ;;
    *)
      echo "Unsupported remote Linux architecture: ${remote_uname}" >&2
      return 1
      ;;
  esac

  local_tmp="$(mktemp -d)"
  remote_tmp="$(ssh "${host}" "mktemp -d /tmp/hl-linux-test.XXXXXX")"
  cleanup_remote() {
    rm -rf "${local_tmp}"
    if [[ -n "${remote_tmp}" ]]; then
      ssh "${host}" "rm -rf '${remote_tmp}'" >/dev/null 2>&1 || true
    fi
  }
  trap cleanup_remote RETURN

  CGO_ENABLED=0 GOOS=linux GOARCH="${remote_arch}" go test -c -o "${local_tmp}/agent.test" .
  CGO_ENABLED=0 GOOS=linux GOARCH="${remote_arch}" go test -c -o "${local_tmp}/sysx.test" ./internal/sysx

  scp -q "${local_tmp}/agent.test" "${local_tmp}/sysx.test" "${host}:${remote_tmp}/"

  out_log="${local_tmp}/remote.log"
  set +e
  ssh "${host}" "set -euo pipefail
    chmod 755 '${remote_tmp}/agent.test' '${remote_tmp}/sysx.test'
    HOMELAB_QA_NETNS=yes '${remote_tmp}/agent.test' -test.v -test.count=1 -test.run='^(TestDriveLinuxAtomicOperations|TestNamespaceCoexistence)$'
    HOMELAB_TEST_CGROUP=yes '${remote_tmp}/sysx.test' -test.v -test.count=1 -test.run='^(TestProcessTreeCancellation|TestJobLimits)$'
  " | tee "${out_log}"
  rc="${PIPESTATUS[0]}"
  set -e

  if [[ "${rc}" -ne 0 ]]; then
    echo "Remote Linux tests failed on ${host} (exit ${rc})" >&2
    return "${rc}"
  fi
  if grep -qE '^--- SKIP:' "${out_log}"; then
    echo "Remote Linux tests had skipped test(s) on ${host}; zero skips required" >&2
    return 1
  fi
  echo "==> Remote Linux-only tests passed on ${host} with zero skips"
}

if [[ -n "${RUN_LINUX_HOST:-}" ]]; then
  run_remote_linux_tests "${RUN_LINUX_HOST}"
elif [[ "${RUN_LINUX_TESTS:-0}" == "1" ]]; then
  if [[ "$(uname -s)" == "Linux" ]]; then
    echo "==> go test -race -count=1 ./... (Linux host)"
    go test -race -count=1 ./...
  else
    echo "==> GOOS=linux GOARCH=amd64 go test -c ./..."
    while IFS= read -r pkg; do
      GOOS=linux GOARCH=amd64 go test -c -o /dev/null "${pkg}"
    done < <(GOOS=linux GOARCH=amd64 go list ./...)
  fi
fi

echo "==> backend checks passed"
