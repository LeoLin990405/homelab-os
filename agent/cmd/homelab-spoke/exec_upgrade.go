package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	maxUpgradeOutputBytes = 32 * 1024
	defaultUpgradeTimeout = 295 * time.Second
)

const linuxUpdatesInspectScript = `U=$(id -un 2>/dev/null || whoami 2>/dev/null || echo "")
echo "USER=$U"
IS_ROOT=0
[ "$(id -u 2>/dev/null || echo 1)" -eq 0 ] && IS_ROOT=1
if command -v apt-get >/dev/null 2>&1 || command -v apt >/dev/null 2>&1; then
  echo "MGR=apt"
  if [ "$IS_ROOT" -eq 1 ] || sudo -n /usr/bin/apt-get --version >/dev/null 2>&1; then
    echo "PERM=ready"
  else
    echo "PERM=needs_sudo"
  fi
  apt list --upgradable 2>/dev/null | sed '1d' | head -n 60 || true
elif command -v dnf >/dev/null 2>&1; then
  echo "MGR=dnf"
  if [ "$IS_ROOT" -eq 1 ] || sudo -n /usr/bin/dnf --version >/dev/null 2>&1; then
    echo "PERM=ready"
  else
    echo "PERM=needs_sudo"
  fi
  dnf check-update -q 2>/dev/null | head -n 60 || true
elif command -v pacman >/dev/null 2>&1; then
  echo "MGR=pacman"
  if [ "$IS_ROOT" -eq 1 ] || sudo -n /usr/bin/pacman -V >/dev/null 2>&1; then
    echo "PERM=ready"
  else
    echo "PERM=needs_sudo"
  fi
  (checkupdates 2>/dev/null || pacman -Qu 2>/dev/null || true) | head -n 60
else
  echo "MGR=none"
  echo "PERM=ready"
fi
`

const openwrtUpdatesInspectScript = `U=$(id -un 2>/dev/null || echo root)
echo "USER=$U"
if command -v apk >/dev/null 2>&1; then
  echo "MGR=apk"
  apk version -l '<' 2>/dev/null | head -n 60 || true
elif command -v opkg >/dev/null 2>&1; then
  echo "MGR=opkg"
  opkg list-upgradable 2>/dev/null | head -n 60 || true
else
  echo "MGR=none"
fi
`

const winUpdatesInspectPS = `Write-Output ("USER=" + $env:USERNAME)
if (Get-Command winget -ErrorAction SilentlyContinue) {
  Write-Output "MGR=winget"
  winget upgrade --include-unknown --accept-source-agreements 2>$null
} else {
  Write-Output "MGR=none"
}
`

const linuxUpgradeScript = `if [ -f /etc/fnos-release ] || [ -d /usr/trim ]; then
  echo "fnOS host upgrades must be performed via fnOS System Settings" >&2
  exit 1
fi
IS_ROOT=0
[ "$(id -u 2>/dev/null || echo 1)" -eq 0 ] && IS_ROOT=1
if command -v apt-get >/dev/null 2>&1; then
  echo "MGR=apt"
  if [ "$IS_ROOT" -eq 1 ]; then
    DEBIAN_FRONTEND=noninteractive /usr/bin/apt-get update </dev/null && DEBIAN_FRONTEND=noninteractive /usr/bin/apt-get -y upgrade </dev/null
  elif sudo -n /usr/bin/apt-get --version >/dev/null 2>&1; then
    DEBIAN_FRONTEND=noninteractive sudo -n /usr/bin/apt-get update </dev/null && DEBIAN_FRONTEND=noninteractive sudo -n /usr/bin/apt-get -y upgrade </dev/null
  else
    echo "needs_sudo: passwordless sudo is not configured for /usr/bin/apt-get" >&2
    exit 1
  fi
elif command -v dnf >/dev/null 2>&1; then
  echo "MGR=dnf"
  if [ "$IS_ROOT" -eq 1 ]; then
    /usr/bin/dnf -y upgrade </dev/null
  elif sudo -n /usr/bin/dnf --version >/dev/null 2>&1; then
    sudo -n /usr/bin/dnf -y upgrade </dev/null
  else
    echo "needs_sudo: passwordless sudo is not configured for /usr/bin/dnf" >&2
    exit 1
  fi
elif command -v pacman >/dev/null 2>&1; then
  echo "MGR=pacman"
  if [ "$IS_ROOT" -eq 1 ]; then
    /usr/bin/pacman -Syu --noconfirm </dev/null
  elif sudo -n /usr/bin/pacman -V >/dev/null 2>&1; then
    sudo -n /usr/bin/pacman -Syu --noconfirm </dev/null
  else
    echo "needs_sudo: passwordless sudo is not configured for /usr/bin/pacman" >&2
    exit 1
  fi
else
  echo "no supported Linux package manager found (apt, dnf, pacman)" >&2
  exit 1
fi
`

const openwrtUpgradeScript = `if command -v apk >/dev/null 2>&1; then
  echo "MGR=apk"
  apk update && (apk upgrade --no-interactive 2>/dev/null || apk upgrade)
elif command -v opkg >/dev/null 2>&1; then
  echo "MGR=opkg"
  opkg update && upg=$(opkg list-upgradable | cut -d' ' -f1) && [ -n "$upg" ] && opkg upgrade $upg || true
else
  echo "no supported OpenWrt package manager found (apk, opkg)" >&2
  exit 1
fi
`

const macUpgradeScript = `BREW=$(command -v brew || echo /opt/homebrew/bin/brew)
if [ ! -x "$BREW" ]; then
  echo "homebrew not found" >&2
  exit 1
fi
echo "MGR=homebrew"
"$BREW" upgrade
`

const winUpgradePS = `if (-not (Get-Command winget -ErrorAction SilentlyContinue)) {
  Write-Error "winget not found"
  exit 1
}
Write-Output "MGR=winget"
winget upgrade --all --accept-source-agreements --accept-package-agreements --silent
`

var (
	upgradeSSHRunner   = runLongSSHScript
	upgradeLocalRunner = runLongLocalCmd
	aptFromRe          = regexp.MustCompile(`\[upgradable from:\s*([^\]]+)\]`)
	wingetColSplitRe   = regexp.MustCompile(`\s{2,}`)
	apkVerSplitRe      = regexp.MustCompile(`^(.*)-([0-9][^-]*(?:-r[0-9]+)?)$`)
)

func runLongSSHScript(ctx context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
	tctx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		tctx, cancel = context.WithTimeout(ctx, defaultUpgradeTimeout)
		defer cancel()
	}
	cmd := exec.CommandContext(tctx, "ssh", "-o", "ConnectTimeout=8", "-o", "BatchMode=yes", "-o", "LogLevel=ERROR", sshTarget, remoteCmd)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	combined := combineCappedOutput(stdout.String(), stderr.String(), maxUpgradeOutputBytes)
	if err != nil {
		msg := firstNonEmpty(trimBound(stderr.String(), 360), trimBound(stdout.String(), 360), err.Error())
		return []byte(combined), errors.New(msg)
	}
	return []byte(combined), nil
}

func runLongLocalCmd(ctx context.Context, bin string, args ...string) ([]byte, error) {
	tctx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		tctx, cancel = context.WithTimeout(ctx, defaultUpgradeTimeout)
		defer cancel()
	}
	cmd := exec.CommandContext(tctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	combined := combineCappedOutput(stdout.String(), stderr.String(), maxUpgradeOutputBytes)
	if err != nil {
		msg := firstNonEmpty(trimBound(stderr.String(), 360), trimBound(stdout.String(), 360), err.Error())
		return []byte(combined), errors.New(msg)
	}
	return []byte(combined), nil
}

func combineCappedOutput(stdout, stderr string, maxBytes int) string {
	s := strings.TrimSpace(stdout)
	if e := strings.TrimSpace(stderr); e != "" {
		if s == "" {
			s = e
		} else {
			s = s + "\n" + e
		}
	}
	return capOutput(s, maxBytes)
}

func localMacUser(target nativeHostTarget) string {
	if !target.Local {
		return ""
	}
	return strings.TrimSpace(os.Getenv("USER"))
}

func isProtectedUpgradeHost(host string) (bool, string) {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "q2c" {
		return true, "host is readonly and cannot be upgraded"
	}
	if slices.Contains(spokePolicy.nasProfiles(), h) || slices.Contains(spokePolicy.sshNASHosts(), h) {
		return true, "NAS/fnOS host upgrades are advisory-only and must be performed via NAS UI"
	}
	return false, ""
}

func (c spokeConfig) execMachineUpgrade(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	if blocked, reason := isProtectedUpgradeHost(target.Host); blocked {
		return nil, errors.New(reason)
	}
	confirmed, _ := args["confirm"].(bool)
	if target.OS == "openwrt" && !confirmed {
		return nil, errors.New("confirm=true is required for OpenWrt/iStoreOS upgrade")
	}

	start := time.Now()
	var raw []byte
	var mgrHint string
	switch target.OS {
	case "linux":
		raw, err = upgradeSSHRunner(ctx, target.SSHTarget, "sh -s", linuxUpgradeScript)
	case "openwrt":
		raw, err = upgradeSSHRunner(ctx, target.SSHTarget, "sh -s", openwrtUpgradeScript)
	case "macos":
		mgrHint = "homebrew"
		if target.Local {
			brewBin := "/opt/homebrew/bin/brew"
			if _, statErr := os.Stat(brewBin); statErr != nil {
				brewBin = "brew"
			}
			raw, err = upgradeLocalRunner(ctx, brewBin, "upgrade")
		} else {
			raw, err = upgradeSSHRunner(ctx, target.SSHTarget, "sh -s", macUpgradeScript)
		}
	case "windows":
		mgrHint = "winget"
		const preamble = "$ProgressPreference='SilentlyContinue'; [Console]::OutputEncoding=[System.Text.Encoding]::UTF8; $OutputEncoding=[System.Text.Encoding]::UTF8;\n"
		raw, err = upgradeSSHRunner(ctx, target.SSHTarget, "powershell -NoProfile -NonInteractive -EncodedCommand "+encodePowerShellUTF16LE(preamble+winUpgradePS), "")
	default:
		return nil, fmt.Errorf("unsupported host OS for upgrade: %s", target.OS)
	}

	mgr, cleanedOut := extractManagerPrefix(string(raw), mgrHint)
	if err != nil {
		return nil, err
	}
	durMs := time.Since(start).Milliseconds()
	return map[string]any{
		"host":       target.Host,
		"os":         target.OS,
		"manager":    mgr,
		"ok":         true,
		"summary":    fmt.Sprintf("upgrade completed via %s in %.1fs", mgr, float64(durMs)/1000.0),
		"output":     capOutput(cleanedOut, maxUpgradeOutputBytes),
		"durationMs": durMs,
	}, nil
}

func extractManagerPrefix(raw, fallback string) (string, string) {
	mgr := fallback
	var kept []string
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "MGR=") {
			mgr = strings.TrimSpace(strings.TrimPrefix(t, "MGR="))
			continue
		}
		kept = append(kept, line)
	}
	if mgr == "" {
		mgr = "none"
	}
	return mgr, strings.TrimSpace(strings.Join(kept, "\n"))
}

func parseOpenWrtUpgradable(raw string) (string, string, []map[string]any) {
	mgr := ""
	user := "root"
	var bodyLines []string
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n") {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "USER=") {
			if u := strings.TrimSpace(strings.TrimPrefix(s, "USER=")); u != "" {
				user = u
			}
			continue
		}
		if strings.HasPrefix(s, "MGR=") {
			mgr = strings.TrimSpace(strings.TrimPrefix(s, "MGR="))
			continue
		}
		bodyLines = append(bodyLines, s)
	}
	if mgr == "" {
		mgr = "opkg"
	}
	items := make([]map[string]any, 0)
	switch mgr {
	case "apk":
		for _, s := range bodyLines {
			if strings.HasPrefix(s, "Installed:") || strings.HasPrefix(s, "WARNING:") {
				continue
			}
			left, right, ok := strings.Cut(s, "<")
			if !ok {
				continue
			}
			left, right = strings.TrimSpace(left), strings.TrimSpace(right)
			if left == "" || right == "" {
				continue
			}
			name, cur := left, ""
			if m := apkVerSplitRe.FindStringSubmatch(left); len(m) == 3 {
				name, cur = m[1], m[2]
			}
			items = append(items, map[string]any{"name": name, "current": cur, "target": right})
			if len(items) >= 50 {
				break
			}
		}
	case "opkg":
		for _, s := range bodyLines {
			parts := strings.Split(s, " - ")
			if len(parts) < 3 {
				continue
			}
			items = append(items, map[string]any{
				"name":    strings.TrimSpace(parts[0]),
				"current": strings.TrimSpace(parts[1]),
				"target":  strings.TrimSpace(parts[2]),
			})
			if len(items) >= 50 {
				break
			}
		}
	}
	return mgr, user, items
}

func parseLinuxUpgradable(raw string) (string, string, string, []map[string]any) {
	mgr := "none"
	perm := "needs_sudo"
	user := ""
	items := make([]map[string]any, 0)
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n") {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		switch {
		case strings.HasPrefix(s, "USER="):
			user = strings.TrimSpace(strings.TrimPrefix(s, "USER="))
			continue
		case strings.HasPrefix(s, "MGR="):
			mgr = strings.TrimSpace(strings.TrimPrefix(s, "MGR="))
			continue
		case strings.HasPrefix(s, "PERM="):
			perm = strings.TrimSpace(strings.TrimPrefix(s, "PERM="))
			continue
		}
		fields := strings.Fields(s)
		switch mgr {
		case "apt":
			if slash := strings.IndexByte(s, '/'); slash > 0 && len(fields) >= 2 {
				cur := ""
				if m := aptFromRe.FindStringSubmatch(s); len(m) == 2 {
					cur = strings.TrimSpace(m[1])
				}
				items = append(items, map[string]any{"name": s[:slash], "current": cur, "target": fields[1]})
			}
		case "dnf":
			if len(fields) >= 2 && !strings.HasPrefix(s, "Obsoleting") && !strings.HasPrefix(s, "Last metadata") {
				items = append(items, map[string]any{"name": fields[0], "current": "", "target": fields[1]})
			}
		case "pacman":
			if len(fields) >= 4 && fields[2] == "->" {
				items = append(items, map[string]any{"name": fields[0], "current": fields[1], "target": fields[3]})
			}
		}
		if len(items) >= 50 {
			break
		}
	}
	if mgr == "none" && perm == "needs_sudo" {
		perm = "ready"
	}
	return mgr, perm, user, items
}

func parseWingetUpgradable(raw string) (string, string, []map[string]any) {
	clean := strings.ReplaceAll(strings.TrimPrefix(raw, "\ufeff"), "\r", "")
	mgr := "none"
	user := ""
	var lines []string
	for _, line := range strings.Split(clean, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "USER=") {
			user = strings.TrimSpace(strings.TrimPrefix(t, "USER="))
			continue
		}
		if strings.HasPrefix(t, "MGR=") {
			mgr = strings.TrimSpace(strings.TrimPrefix(t, "MGR="))
			continue
		}
		lines = append(lines, line)
	}
	items := make([]map[string]any, 0)
	if mgr != "winget" {
		return mgr, user, items
	}
	sepIdx := -1
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if len(t) >= 10 && strings.Trim(t, "-") == "" {
			sepIdx = i
			break
		}
	}
	if sepIdx < 0 {
		return mgr, user, items
	}
	for _, ln := range lines[sepIdx+1:] {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasSuffix(t, "upgrades available.") || strings.HasSuffix(t, "upgrade available.") || strings.HasPrefix(t, "The following") {
			break
		}
		cols := wingetColSplitRe.Split(t, -1)
		if len(cols) >= 4 {
			name := cols[1]
			if name == "" {
				name = cols[0]
			}
			items = append(items, map[string]any{"name": name, "current": cols[2], "target": cols[3]})
		} else if len(cols) == 3 {
			items = append(items, map[string]any{"name": cols[0], "current": cols[1], "target": cols[2]})
		}
		if len(items) >= 50 {
			break
		}
	}
	return mgr, user, items
}
