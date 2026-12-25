package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	cp "homelab-agent/internal/controlplane"
)

var (
	nativeHostIDRe  = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
	uciSecretKeyRe  = regexp.MustCompile(`(?i)(pass|password|secret|token|psk|private|privkey|key|credential|auth|pwd)`)
	nativeSSHRunner = runSSHScript
	nativeCmdRunner = runLocalStdout
)

type nativeHostTarget struct {
	Host      string
	SSHTarget string
	OS        string // "openwrt" | "linux" | "macos" | "windows"
	Local     bool
}

func resolveNativeHost(spokeID, rawHost string) (nativeHostTarget, error) {
	h := strings.ToLower(strings.TrimSpace(rawHost))
	if h == "" {
		return nativeHostTarget{}, errors.New("host is required")
	}
	if h == "m2" || strings.Contains(h, "m2") {
		return nativeHostTarget{}, errors.New("host m2 is blocked by Homelab isolation policy")
	}
	if !nativeHostIDRe.MatchString(h) {
		return nativeHostTarget{}, errors.New("invalid host identifier")
	}
	localMatch := strings.EqualFold(h, strings.TrimSpace(spokeID))
	switch h {
	case "n305", "nucbox":
		return nativeHostTarget{Host: h, SSHTarget: h, OS: "windows"}, nil
	case "r4s":
		return nativeHostTarget{Host: h, SSHTarget: "r4s-direct", OS: "openwrt"}, nil
	case "datang":
		return nativeHostTarget{Host: h, SSHTarget: "datang-direct", OS: "openwrt"}, nil
	case "n100":
		return nativeHostTarget{Host: h, SSHTarget: "n100", OS: "openwrt"}, nil
	case "m5", "m4a":
		return nativeHostTarget{Host: h, SSHTarget: h, OS: "macos", Local: localMatch && runtime.GOOS == "darwin"}, nil
	case "gen8":
		return nativeHostTarget{Host: h, SSHTarget: "farm-gen8-readonly", OS: "linux"}, nil
	default:
		return nativeHostTarget{Host: h, SSHTarget: h, OS: "linux", Local: localMatch && runtime.GOOS == "linux"}, nil
	}
}

func execStdout(cmd *exec.Cmd) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := firstNonEmpty(trimBound(stderr.String(), 360), trimBound(stdout.String(), 360), err.Error())
		return stdout.Bytes(), errors.New(msg)
	}
	return stdout.Bytes(), nil
}

func runSSHScript(ctx context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
	tctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, "ssh", "-o", "ConnectTimeout=5", "-o", "BatchMode=yes", "-o", "LogLevel=ERROR", sshTarget, remoteCmd)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	return execStdout(cmd)
}

func runLocalStdout(ctx context.Context, bin string, args ...string) ([]byte, error) {
	return execStdout(exec.CommandContext(ctx, bin, args...))
}

func runWindowsPS(ctx context.Context, sshTarget, psScript string) ([]byte, error) {
	const preamble = "$ProgressPreference='SilentlyContinue'; [Console]::OutputEncoding=[System.Text.Encoding]::UTF8; $OutputEncoding=[System.Text.Encoding]::UTF8;\n"
	return nativeSSHRunner(ctx, sshTarget, "powershell -NoProfile -NonInteractive -EncodedCommand "+encodePowerShellUTF16LE(preamble+psScript), "")
}

func runLocalOrSSH(ctx context.Context, target nativeHostTarget, sshScript, localBin string, localArgs ...string) ([]byte, error) {
	if target.Local {
		return nativeCmdRunner(ctx, localBin, localArgs...)
	}
	return nativeSSHRunner(ctx, target.SSHTarget, "sh -s", sshScript)
}

func intField(args map[string]any, key string) (int, bool) {
	if args == nil {
		return 0, false
	}
	switch v := args[key].(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	default:
		return 0, false
	}
}

func trimBound(s string, maxBytes int) string {
	if s = strings.TrimSpace(s); maxBytes > 0 && len(s) > maxBytes {
		return s[:maxBytes]
	}
	return s
}

func tailBound(s string, maxBytes int) string {
	if s = strings.TrimSpace(s); maxBytes > 0 && len(s) > maxBytes {
		return s[len(s)-maxBytes:]
	}
	return s
}

func tailLines(text string, n int) string {
	lines := strings.Split(strings.TrimRight(text, "\r\n"), "\n")
	if n > 0 && len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func (c spokeConfig) execMachineServiceLogs(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	service := strings.TrimSpace(strField(args, "service"))
	if err := cp.ValidateServiceName(service); err != nil {
		return nil, err
	}
	lines := 80
	if args != nil && args["lines"] != nil {
		n, ok := intField(args, "lines")
		if !ok || n < 1 || n > 200 {
			return nil, errors.New("lines must be between 1 and 200")
		}
		lines = n
	}

	var out []byte
	switch target.OS {
	case "openwrt":
		script := fmt.Sprintf("SVC='%s'; N=%d\nout=$(logread 2>/dev/null | grep -iF -- \"$SVC\" | tail -n \"$N\")\nif [ -n \"$out\" ]; then printf '%%s\\n' \"$out\"; else echo \"(no logread entries matching $SVC)\"; fi\n", service, lines)
		out, err = nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
	case "linux":
		script := fmt.Sprintf("SVC='%s'; N=%d\nif command -v journalctl >/dev/null 2>&1; then\n  out=$(journalctl -u \"$SVC\" -n \"$N\" --no-pager 2>&1)\n  if [ -z \"$out\" ] || printf '%%s' \"$out\" | grep -q -- '-- No entries --'; then out=$(journalctl -t \"$SVC\" -n \"$N\" --no-pager 2>&1); fi\n  printf '%%s\\n' \"$out\"\nelse echo \"journalctl not available on host\"; fi\n", service, lines)
		out, err = runLocalOrSSH(ctx, target, script, "journalctl", "-u", service, "-n", strconv.Itoa(lines), "--no-pager")
	case "macos":
		out, err = collectMacOSServiceLogs(ctx, target, service, lines)
	case "windows":
		ps := fmt.Sprintf("$svc='%s'; $n=%d\n$evs=Get-WinEvent -FilterHashtable @{LogName=@('Application','System')} -MaxEvents 400 -ErrorAction SilentlyContinue | Where-Object { $_.ProviderName -like \"*$svc*\" -or $_.Message -like \"*$svc*\" } | Select-Object -First $n | ForEach-Object { \"{0:yyyy-MM-dd HH:mm:ss} [{1}] {2}: {3}\" -f $_.TimeCreated,$_.LevelDisplayName,$_.ProviderName,(($_.Message -replace '\\r?\\n',' ') -replace '\\s+',' ') }\nif ($evs) { $evs -join \"`n\" } else { \"(no recent Windows Event Log entries matching $svc)\" }\n", service, lines)
		out, err = runWindowsPS(ctx, target.SSHTarget, ps)
	default:
		return nil, fmt.Errorf("unsupported host OS: %s", target.OS)
	}
	if err != nil {
		return nil, fmt.Errorf("service logs failed on %s: %w", target.Host, err)
	}
	return map[string]any{"host": target.Host, "os": target.OS, "service": service, "lines": lines, "logs": tailBound(string(out), 16000)}, nil
}

func collectMacOSServiceLogs(ctx context.Context, target nativeHostTarget, service string, lines int) ([]byte, error) {
	if target.Local {
		home, _ := os.UserHomeDir()
		needle := strings.ToLower(service)
		for _, dir := range []string{filepath.Join(home, "Library", "Logs"), "/opt/homebrew/var/log", "/tmp"} {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, ent := range entries {
				low := strings.ToLower(ent.Name())
				if ent.IsDir() || !strings.Contains(low, needle) {
					continue
				}
				if !strings.HasSuffix(low, ".log") && !strings.HasSuffix(low, ".out") && !strings.HasSuffix(low, ".err") {
					continue
				}
				if raw, err := os.ReadFile(filepath.Join(dir, ent.Name())); err == nil && len(raw) > 0 {
					return []byte(tailLines(string(raw), lines)), nil
				}
			}
		}
		pred := fmt.Sprintf("process CONTAINS[c] %q OR subsystem CONTAINS[c] %q", service, service)
		raw, err := nativeCmdRunner(ctx, "/usr/bin/log", "show", "--last", "30m", "--style", "compact", "--predicate", pred)
		if err != nil {
			return nil, err
		}
		return []byte(tailLines(string(raw), lines)), nil
	}
	script := fmt.Sprintf("SVC='%s'; N=%d; found=\"\"\nfor d in \"$HOME/Library/Logs\" /opt/homebrew/var/log /tmp; do\n  [ -d \"$d\" ] || continue\n  f=$(find \"$d\" -maxdepth 2 -type f -iname \"*${SVC}*\" \\( -name '*.log' -o -name '*.out' -o -name '*.err' \\) 2>/dev/null | head -n 1)\n  [ -n \"$f\" ] && found=\"$f\" && break\ndone\nif [ -n \"$found\" ]; then tail -n \"$N\" \"$found\"; else /usr/bin/log show --last 30m --style compact --predicate \"process CONTAINS[c] '$SVC' OR subsystem CONTAINS[c] '$SVC'\" 2>/dev/null | tail -n \"$N\"; fi\n", service, lines)
	return nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
}

func (c spokeConfig) execMachineServiceControl(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	service := strings.TrimSpace(strField(args, "service"))
	action := strings.ToLower(strings.TrimSpace(strField(args, "action")))
	if err := cp.CheckServiceControlAllowed(service, action); err != nil {
		return nil, err
	}

	var out []byte
	switch target.OS {
	case "openwrt":
		script := fmt.Sprintf("SVC='%s'; ACT='%s'\n[ -x \"/etc/init.d/$SVC\" ] || { echo \"init script /etc/init.d/$SVC not found\" >&2; exit 1; }\n/etc/init.d/\"$SVC\" \"$ACT\"\n", service, action)
		out, err = nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
	case "linux":
		script := fmt.Sprintf("SVC='%s'; ACT='%s'\nif [ \"$(id -u)\" -eq 0 ]; then systemctl \"$ACT\" \"$SVC\"; else sudo -n systemctl \"$ACT\" \"$SVC\"; fi\n", service, action)
		out, err = runLocalOrSSH(ctx, target, script, "systemctl", action, service)
	case "macos":
		if action != "restart" {
			return nil, errors.New("macOS service_control only supports restart for user LaunchAgents")
		}
		out, err = runLocalOrSSH(ctx, target, fmt.Sprintf("launchctl kickstart -k \"gui/$(id -u)/%s\"\n", service), "launchctl", "kickstart", "-k", fmt.Sprintf("gui/%d/%s", os.Getuid(), service))
	case "windows":
		cmdlet := map[string]string{"restart": "Restart-Service", "start": "Start-Service", "stop": "Stop-Service"}[action]
		ps := fmt.Sprintf("$svc='%s'\n%s -Name $svc -ErrorAction Stop\n$s=Get-Service -Name $svc -ErrorAction SilentlyContinue\nif ($s) { @{name=$s.Name;status=\"$($s.Status)\"} | ConvertTo-Json -Compress }\n", service, cmdlet)
		out, err = runWindowsPS(ctx, target.SSHTarget, ps)
	default:
		return nil, fmt.Errorf("unsupported host OS: %s", target.OS)
	}
	if err != nil {
		return nil, fmt.Errorf("service %s %s failed on %s: %w", action, service, target.Host, err)
	}
	return map[string]any{"ok": true, "host": target.Host, "os": target.OS, "service": service, "action": action, "output": trimBound(string(out), 2000)}, nil
}

func (c spokeConfig) execMachineOSInspect(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	kind := strings.ToLower(strings.TrimSpace(strField(args, "kind")))
	if !slices.Contains([]string{"updates", "wsl", "uci", "pmset", "info"}, kind) {
		return nil, errors.New("kind must be one of updates, wsl, uci, pmset, info")
	}
	switch target.OS {
	case "openwrt":
		return inspectOpenWrt(ctx, target, kind)
	case "linux":
		return inspectLinux(ctx, target, kind)
	case "macos":
		return inspectMacOS(ctx, target, kind)
	case "windows":
		return inspectWindows(ctx, target, kind)
	default:
		return nil, fmt.Errorf("unsupported host OS: %s", target.OS)
	}
}

func inspectOpenWrt(ctx context.Context, target nativeHostTarget, kind string) (any, error) {
	switch kind {
	case "updates":
		raw, err := nativeSSHRunner(ctx, target.SSHTarget, "sh -s", "opkg list-upgradable 2>/dev/null || true\n")
		if err != nil {
			return nil, err
		}
		items := parseOpkgUpgradable(string(raw))
		return map[string]any{"host": target.Host, "os": target.OS, "kind": kind, "manager": "opkg", "upgradableCount": len(items), "summary": fmt.Sprintf("%d upgradable opkg packages", len(items)), "items": items, "raw": trimBound(string(raw), 3000)}, nil
	case "uci":
		raw, err := nativeSSHRunner(ctx, target.SSHTarget, "sh -s", "for sec in system network dhcp firewall; do uci show \"$sec\" 2>/dev/null; done\n")
		if err != nil {
			return nil, err
		}
		sections, items, safeRaw := parseSafeUCISummary(string(raw))
		return map[string]any{"host": target.Host, "os": target.OS, "kind": kind, "summary": fmt.Sprintf("%d non-secret UCI entries", len(items)), "sections": sections, "items": items, "raw": trimBound(safeRaw, 3000)}, nil
	case "info":
		script := "echo \"HOST=$(uname -n)\"; echo \"KERNEL=$(uname -r)\"; echo \"ARCH=$(uname -m)\"; echo \"UPTIME=$(cut -d. -f1 /proc/uptime 2>/dev/null)\"; echo \"LOAD=$(awk '{print $1,$2,$3}' /proc/loadavg 2>/dev/null)\"; [ -f /etc/openwrt_release ] && grep -E '^DISTRIB_(DESCRIPTION|RELEASE|TARGET)=' /etc/openwrt_release || true\n"
		raw, err := nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
		if err != nil {
			return nil, err
		}
		kv := parseKeyValueLines(string(raw))
		return map[string]any{"host": target.Host, "os": target.OS, "kind": kind, "hostname": kv["HOST"], "kernel": kv["KERNEL"], "arch": kv["ARCH"], "release": kv["DISTRIB_DESCRIPTION"], "uptimeSec": kv["UPTIME"], "load": kv["LOAD"], "info": kv, "raw": trimBound(string(raw), 2000)}, nil
	default:
		return nil, fmt.Errorf("inspect kind %q is not supported on openwrt", kind)
	}
}

func inspectLinux(ctx context.Context, target nativeHostTarget, kind string) (any, error) {
	switch kind {
	case "updates":
		script := "if command -v apt >/dev/null 2>&1; then echo 'MGR=apt'; apt list --upgradable 2>/dev/null | sed '1d' | head -n 60; elif command -v dnf >/dev/null 2>&1; then echo 'MGR=dnf'; dnf check-update -q 2>/dev/null | head -n 60 || true; else echo 'MGR=none'; fi\n"
		raw, err := nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
		if err != nil {
			return nil, err
		}
		mgr, items := parseLinuxUpgradable(string(raw))
		return map[string]any{"host": target.Host, "os": target.OS, "kind": kind, "manager": mgr, "upgradableCount": len(items), "summary": fmt.Sprintf("%d upgradable packages (%s)", len(items), mgr), "items": items, "raw": trimBound(string(raw), 3000)}, nil
	case "info":
		script := "echo \"HOST=$(uname -n)\"; echo \"KERNEL=$(uname -r)\"; echo \"ARCH=$(uname -m)\"; echo \"CORES=$(nproc 2>/dev/null || echo 0)\"; echo \"UPTIME=$(cut -d. -f1 /proc/uptime 2>/dev/null)\"; [ -f /etc/os-release ] && grep -E '^(PRETTY_NAME|ID|VERSION_ID)=' /etc/os-release || true\n"
		raw, err := nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
		if err != nil {
			return nil, err
		}
		kv := parseKeyValueLines(string(raw))
		return map[string]any{"host": target.Host, "os": target.OS, "kind": kind, "hostname": kv["HOST"], "distro": kv["PRETTY_NAME"], "kernel": kv["KERNEL"], "arch": kv["ARCH"], "cores": kv["CORES"], "uptimeSec": kv["UPTIME"], "info": kv, "raw": trimBound(string(raw), 2000)}, nil
	default:
		return nil, fmt.Errorf("inspect kind %q is not supported on linux", kind)
	}
}

func inspectMacOS(ctx context.Context, target nativeHostTarget, kind string) (any, error) {
	switch kind {
	case "updates":
		brewBin := "/opt/homebrew/bin/brew"
		if _, err := os.Stat(brewBin); err != nil {
			brewBin = "brew"
		}
		raw, err := runLocalOrSSH(ctx, target, "BREW=$(command -v brew || echo /opt/homebrew/bin/brew)\nif [ -x \"$BREW\" ]; then \"$BREW\" outdated --json=v2; else echo '{\"formulae\":[],\"casks\":[]}'; fi\n", brewBin, "outdated", "--json=v2")
		if err != nil {
			return nil, err
		}
		items := parseBrewOutdated(raw)
		return map[string]any{"host": target.Host, "os": target.OS, "kind": kind, "manager": "homebrew", "upgradableCount": len(items), "summary": fmt.Sprintf("%d outdated Homebrew packages", len(items)), "items": items, "raw": trimBound(string(raw), 3000)}, nil
	case "pmset":
		raw, err := runLocalOrSSH(ctx, target, "pmset -g\n", "pmset", "-g")
		if err != nil {
			return nil, err
		}
		settings, items := parsePmsetOutput(string(raw))
		return map[string]any{"host": target.Host, "os": target.OS, "kind": kind, "summary": fmt.Sprintf("%d pmset power settings", len(settings)), "settings": settings, "items": items, "raw": trimBound(string(raw), 3000)}, nil
	case "info":
		var raw []byte
		var err error
		if target.Local {
			v, _ := nativeCmdRunner(ctx, "sw_vers", "-productVersion")
			b, _ := nativeCmdRunner(ctx, "sw_vers", "-buildVersion")
			cpu, _ := nativeCmdRunner(ctx, "/usr/sbin/sysctl", "-n", "machdep.cpu.brand_string")
			mem, _ := nativeCmdRunner(ctx, "/usr/sbin/sysctl", "-n", "hw.memsize")
			hn, _ := os.Hostname()
			raw = []byte(fmt.Sprintf("HOST=%s\nVERSION=%s\nBUILD=%s\nCPU=%s\nMEMBYTES=%s\nARCH=%s\nCORES=%d\n", hn, strings.TrimSpace(string(v)), strings.TrimSpace(string(b)), strings.TrimSpace(string(cpu)), strings.TrimSpace(string(mem)), runtime.GOARCH, runtime.NumCPU()))
		} else {
			script := "echo \"HOST=$(hostname)\"; echo \"VERSION=$(sw_vers -productVersion)\"; echo \"BUILD=$(sw_vers -buildVersion)\"; echo \"CPU=$(/usr/sbin/sysctl -n machdep.cpu.brand_string)\"; echo \"MEMBYTES=$(/usr/sbin/sysctl -n hw.memsize)\"; echo \"ARCH=$(uname -m)\"; echo \"CORES=$(/usr/sbin/sysctl -n hw.ncpu)\"\n"
			raw, err = nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
		}
		if err != nil {
			return nil, err
		}
		kv := parseKeyValueLines(string(raw))
		return map[string]any{"host": target.Host, "os": target.OS, "kind": kind, "hostname": kv["HOST"], "version": "macOS " + kv["VERSION"], "build": kv["BUILD"], "cpu": kv["CPU"], "arch": kv["ARCH"], "cores": kv["CORES"], "info": kv, "raw": trimBound(string(raw), 2000)}, nil
	default:
		return nil, fmt.Errorf("inspect kind %q is not supported on macos", kind)
	}
}

func inspectWindows(ctx context.Context, target nativeHostTarget, kind string) (any, error) {
	switch kind {
	case "wsl":
		raw, err := runWindowsPS(ctx, target.SSHTarget, "$env:WSL_UTF8='1'; wsl.exe --list --verbose\n")
		if err != nil {
			return nil, err
		}
		clean := strings.ReplaceAll(strings.TrimPrefix(string(raw), "\ufeff"), "\x00", "")
		items := parseWSLList(clean)
		return map[string]any{"host": target.Host, "os": target.OS, "kind": kind, "count": len(items), "summary": fmt.Sprintf("%d WSL distributions", len(items)), "items": items, "raw": trimBound(clean, 3000)}, nil
	case "info":
		ps := "$os=Get-CimInstance Win32_OperatingSystem -ErrorAction SilentlyContinue; $cs=Get-CimInstance Win32_ComputerSystem -ErrorAction SilentlyContinue; $up=if($os -and $os.LastBootUpTime){[int64]((Get-Date)-$os.LastBootUpTime).TotalSeconds}else{0}; $memGb=if($cs -and $cs.TotalPhysicalMemory){[math]::Round($cs.TotalPhysicalMemory/1GB,1)}else{0}; @{hostname=$env:COMPUTERNAME;osName=$os.Caption;version=$os.Version;build=$os.BuildNumber;arch=$env:PROCESSOR_ARCHITECTURE;totalMemGb=$memGb;uptimeSec=$up}|ConvertTo-Json -Compress\n"
		raw, err := runWindowsPS(ctx, target.SSHTarget, ps)
		if err != nil {
			return nil, err
		}
		s := extractJSONObject(string(raw))
		var info map[string]any
		if err := json.Unmarshal([]byte(s), &info); err != nil {
			return map[string]any{"host": target.Host, "os": target.OS, "kind": kind, "raw": trimBound(string(raw), 2000)}, nil
		}
		return map[string]any{"host": target.Host, "os": target.OS, "kind": kind, "hostname": info["hostname"], "osName": info["osName"], "version": info["version"], "build": info["build"], "arch": info["arch"], "totalMemGb": info["totalMemGb"], "info": info, "raw": trimBound(s, 2000)}, nil
	default:
		return nil, fmt.Errorf("inspect kind %q is not supported on windows", kind)
	}
}

func extractJSONObject(raw string) string {
	s := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	if start := strings.IndexByte(s, '{'); start >= 0 {
		s = s[start:]
	}
	if end := strings.LastIndexByte(s, '}'); end >= 0 {
		s = s[:end+1]
	}
	return s
}

func (c spokeConfig) execMachinePower(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	if strings.ToLower(strings.TrimSpace(strField(args, "action"))) != "reboot" {
		return nil, errors.New("action must be reboot")
	}
	confirmed, ok := args["confirm"].(bool)
	if !ok || !confirmed {
		return nil, errors.New("confirm=true is required for machine.power")
	}
	switch target.OS {
	case "macos":
		return nil, errors.New("macOS remote reboot is blocked by safety guard")
	case "openwrt":
		if _, err = nativeSSHRunner(ctx, target.SSHTarget, "sh -s", "(sleep 2; reboot) >/dev/null 2>&1 &\necho scheduled\n"); err != nil {
			return nil, fmt.Errorf("reboot failed on %s: %w", target.Host, err)
		}
		return map[string]any{"ok": true, "host": target.Host, "os": target.OS, "action": "reboot", "scheduled": true, "delaySec": 2}, nil
	case "linux":
		script := "if [ \"$(id -u)\" -eq 0 ]; then (sleep 2; reboot) >/dev/null 2>&1 & echo scheduled; else sudo -n shutdown -r +1 'HomelabOS control-plane reboot'; fi\n"
		if _, err = nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script); err != nil {
			return nil, fmt.Errorf("reboot failed on %s: %w", target.Host, err)
		}
		return map[string]any{"ok": true, "host": target.Host, "os": target.OS, "action": "reboot", "scheduled": true, "delaySec": 2}, nil
	case "windows":
		if _, err = runWindowsPS(ctx, target.SSHTarget, "shutdown.exe /r /t 10 /c \"HomelabOS control-plane reboot\"\n"); err != nil {
			return nil, fmt.Errorf("reboot failed on %s: %w", target.Host, err)
		}
		return map[string]any{"ok": true, "host": target.Host, "os": target.OS, "action": "reboot", "scheduled": true, "delaySec": 10}, nil
	default:
		return nil, fmt.Errorf("unsupported host OS: %s", target.OS)
	}
}

func parseOpkgUpgradable(raw string) []map[string]any {
	var items []map[string]any
	for _, line := range strings.Split(raw, "\n") {
		parts := strings.Split(strings.TrimSpace(line), " - ")
		if len(parts) < 3 {
			continue
		}
		items = append(items, map[string]any{"name": strings.TrimSpace(parts[0]), "current": strings.TrimSpace(parts[1]), "latest": strings.TrimSpace(parts[2])})
		if len(items) >= 50 {
			break
		}
	}
	return items
}

func parseSafeUCISummary(raw string) (map[string]any, []map[string]any, string) {
	counts := map[string]int{}
	var items []map[string]any
	var safeLines []string
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || !strings.Contains(s, "=") {
			continue
		}
		k, v, _ := strings.Cut(s, "=")
		if uciSecretKeyRe.MatchString(k) {
			continue
		}
		sec := strings.SplitN(k, ".", 2)[0]
		counts[sec]++
		safeLines = append(safeLines, s)
		if len(items) < 40 {
			items = append(items, map[string]any{"section": sec, "key": k, "value": strings.Trim(v, "'\"")})
		}
	}
	sections := make(map[string]any, len(counts))
	for k, v := range counts {
		sections[k] = v
	}
	return sections, items, strings.Join(safeLines, "\n")
}

func parseLinuxUpgradable(raw string) (string, []map[string]any) {
	mgr := "none"
	var items []map[string]any
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "MGR=") {
			mgr = strings.TrimPrefix(s, "MGR=")
			continue
		}
		fields := strings.Fields(s)
		if mgr == "apt" {
			if slash := strings.IndexByte(s, '/'); slash > 0 && len(fields) >= 2 {
				items = append(items, map[string]any{"name": s[:slash], "latest": fields[1]})
			}
		} else if mgr == "dnf" && len(fields) >= 2 {
			items = append(items, map[string]any{"name": fields[0], "latest": fields[1]})
		}
		if len(items) >= 50 {
			break
		}
	}
	return mgr, items
}

func parseBrewOutdated(raw []byte) []map[string]any {
	var doc struct {
		Formulae []struct {
			Name              string   `json:"name"`
			InstalledVersions []string `json:"installed_versions"`
			CurrentVersion    string   `json:"current_version"`
		} `json:"formulae"`
		Casks []struct {
			Name              string `json:"name"`
			InstalledVersions any    `json:"installed_versions"`
			CurrentVersion    string `json:"current_version"`
		} `json:"casks"`
	}
	if err := json.Unmarshal([]byte(extractJSONObject(string(raw))), &doc); err != nil {
		return nil
	}
	var items []map[string]any
	for _, f := range doc.Formulae {
		cur := ""
		if len(f.InstalledVersions) > 0 {
			cur = f.InstalledVersions[0]
		}
		items = append(items, map[string]any{"name": f.Name, "kind": "formula", "current": cur, "latest": f.CurrentVersion})
	}
	for _, c := range doc.Casks {
		cur := ""
		if s, ok := c.InstalledVersions.(string); ok {
			cur = s
		} else if list, ok := c.InstalledVersions.([]any); ok && len(list) > 0 {
			cur = fmt.Sprint(list[0])
		}
		items = append(items, map[string]any{"name": c.Name, "kind": "cask", "current": cur, "latest": c.CurrentVersion})
	}
	return items
}

func parsePmsetOutput(raw string) (map[string]any, []map[string]any) {
	settings := map[string]any{}
	var items []map[string]any
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasSuffix(s, ":") {
			continue
		}
		if fields := strings.Fields(s); len(fields) >= 2 {
			k, v := fields[0], strings.Join(fields[1:], " ")
			settings[k] = v
			items = append(items, map[string]any{"key": k, "value": v})
		}
	}
	return settings, items
}

func parseWSLList(raw string) []map[string]any {
	clean := strings.ReplaceAll(strings.ReplaceAll(strings.TrimPrefix(raw, "\ufeff"), "\x00", ""), "\r", "")
	var items []map[string]any
	for _, line := range strings.Split(clean, "\n") {
		s := strings.TrimSpace(line)
		upper := strings.ToUpper(s)
		if s == "" || strings.HasPrefix(s, "**") || strings.HasPrefix(s, "#<") || (strings.Contains(upper, "NAME") && strings.Contains(upper, "STATE") && strings.Contains(upper, "VERSION")) {
			continue
		}
		isDefault := strings.HasPrefix(s, "*")
		fields := strings.Fields(strings.TrimSpace(strings.TrimPrefix(s, "*")))
		if len(fields) >= 3 {
			if _, err := strconv.Atoi(fields[2]); err == nil {
				items = append(items, map[string]any{"name": fields[0], "state": fields[1], "version": fields[2], "default": isDefault})
			}
		}
	}
	return items
}

func parseKeyValueLines(raw string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return out
}
