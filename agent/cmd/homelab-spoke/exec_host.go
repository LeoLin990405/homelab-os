package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/model"
)

func collectLocalHost(ctx context.Context, spokeID string) *model.SpokeHostDetail {
	if runtime.GOOS != "darwin" {
		return nil
	}
	id := strings.ToLower(strings.TrimSpace(spokeID))
	if id == "" {
		id = "local"
	}
	d := &model.SpokeHostDetail{
		HostID:    id,
		Arch:      runtime.GOARCH,
		Cores:     runtime.NumCPU(),
		UpdatedAt: time.Now().UnixMilli(),
	}
	if h, err := os.Hostname(); err == nil {
		d.Hostname = h
	}
	if out, err := runCmd(ctx, "sw_vers", "-productVersion"); err == nil {
		d.OS = "macOS " + strings.TrimSpace(string(out))
	}
	if out, err := runCmd(ctx, "/usr/sbin/sysctl", "-n", "machdep.cpu.brand_string"); err == nil {
		d.CPUModel = strings.TrimSpace(string(out))
	}
	if out, err := runCmd(ctx, "/usr/sbin/sysctl", "-n", "vm.loadavg"); err == nil {
		fields := strings.Fields(strings.Trim(strings.TrimSpace(string(out)), "{}"))
		if len(fields) >= 3 {
			d.Load1, _ = strconv.ParseFloat(fields[0], 64)
			d.Load5, _ = strconv.ParseFloat(fields[1], 64)
			d.Load15, _ = strconv.ParseFloat(fields[2], 64)
		}
	}
	if out, err := runCmd(ctx, "/usr/sbin/sysctl", "-n", "kern.boottime"); err == nil {
		s := string(out)
		if idx := strings.Index(s, "sec = "); idx >= 0 {
			rest := s[idx+len("sec = "):]
			if comma := strings.IndexByte(rest, ','); comma > 0 {
				if sec, err := strconv.ParseInt(strings.TrimSpace(rest[:comma]), 10, 64); err == nil && sec > 0 {
					d.UptimeSec = time.Now().Unix() - sec
				}
			}
		}
	}
	collectDarwinMemory(ctx, d)
	collectDarwinDisk(ctx, d)
	collectDarwinBattery(ctx, d)
	collectLocalIPs(d)
	d.Ports = collectDarwinPorts(ctx)
	d.Services = collectDarwinServices(ctx, d.Ports)
	d.TopProcs = collectDarwinTopProcs(ctx)
	return d
}

func collectDarwinMemory(ctx context.Context, d *model.SpokeHostDetail) {
	if out, err := runCmd(ctx, "/usr/sbin/sysctl", "-n", "hw.memsize"); err == nil {
		if totalBytes, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64); err == nil && totalBytes > 0 {
			d.MemTotalGB = math.Round((totalBytes/(1024*1024*1024))*10) / 10
		}
	}
	out, err := runCmd(ctx, "vm_stat")
	if err != nil {
		return
	}
	var pageSize float64 = 16384
	var active, wired, compressed float64
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "page size of ") {
			for _, tok := range strings.Fields(line) {
				if n, err := strconv.ParseFloat(tok, 64); err == nil && n >= 4096 {
					pageSize = n
					break
				}
			}
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		n, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), "."), 64)
		if err != nil {
			continue
		}
		switch strings.TrimSpace(k) {
		case "Pages active":
			active = n
		case "Pages wired down":
			wired = n
		case "Pages occupied by compressor":
			compressed = n
		}
	}
	gb := 1024.0 * 1024.0 * 1024.0
	d.MemWiredGB = math.Round((wired*pageSize/gb)*10) / 10
	d.MemCompressedGB = math.Round((compressed*pageSize/gb)*10) / 10
	used := (active + wired + compressed) * pageSize / gb
	if used > 0 {
		d.MemUsedGB = math.Round(used*10) / 10
	}
}

func collectDarwinDisk(ctx context.Context, d *model.SpokeHostDetail) {
	out, err := runCmd(ctx, "df", "-k", "/")
	if err != nil {
		return
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 2 {
		return
	}
	fields := strings.Fields(lines[len(lines)-1])
	if len(fields) < 5 {
		return
	}
	totalKB, err1 := strconv.ParseFloat(fields[1], 64)
	availKB, err2 := strconv.ParseFloat(fields[3], 64)
	if err1 != nil || err2 != nil || totalKB <= 0 {
		return
	}
	usedKB := totalKB - availKB
	if usedKB < 0 {
		usedKB = 0
	}
	d.DiskTotalGB = math.Round((totalKB/(1024*1024))*10) / 10
	d.DiskUsedGB = math.Round((usedKB/(1024*1024))*10) / 10
	d.DiskPct = math.Round((usedKB*100/totalKB)*10) / 10
}

func collectDarwinBattery(ctx context.Context, d *model.SpokeHostDetail) {
	out, err := runCmd(ctx, "pmset", "-g", "batt")
	if err != nil {
		return
	}
	s := string(out)
	for _, line := range strings.Split(s, "\n") {
		if !strings.Contains(line, "%") {
			continue
		}
		for _, tok := range strings.Fields(line) {
			if strings.HasSuffix(tok, "%;") || strings.HasSuffix(tok, "%") {
				clean := strings.TrimRight(tok, "%;")
				if pct, err := strconv.Atoi(clean); err == nil && pct >= 0 && pct <= 100 {
					d.BatteryPct = &pct
					charging := strings.Contains(strings.ToLower(s), "ac power") || strings.Contains(strings.ToLower(line), "charging")
					d.Charging = &charging
					return
				}
			}
		}
	}
}

func collectLocalIPs(d *model.SpokeHostDetail) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil {
				continue
			}
			s := ip4.String()
			if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 && d.TailscaleIP == "" {
				d.TailscaleIP = s
			} else if d.LocalIP == "" && !strings.HasPrefix(s, "169.254.") {
				d.LocalIP = s
			}
		}
	}
}

func collectDarwinPorts(ctx context.Context) []model.SpokeHostPort {
	out, err := runCmd(ctx, "/usr/sbin/lsof", "-nP", "-iTCP", "-sTCP:LISTEN")
	if err != nil {
		return nil
	}
	seen := make(map[string]bool)
	var ports []model.SpokeHostPort
	for idx, line := range strings.Split(string(out), "\n") {
		if idx == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 9 {
			continue
		}
		proc := fields[0]
		if proc == "ControlCe" || proc == "rapportd" || proc == "sharingd" {
			continue
		}
		pid, _ := strconv.Atoi(fields[1])
		nameCol := fields[len(fields)-2]
		if nameCol == "(LISTEN)" && len(fields) >= 10 {
			nameCol = fields[len(fields)-2]
		}
		// Find token with ":" before (LISTEN)
		addrTok := ""
		for i := len(fields) - 1; i >= 0; i-- {
			if strings.Contains(fields[i], ":") {
				addrTok = fields[i]
				break
			}
		}
		colon := strings.LastIndexByte(addrTok, ':')
		if colon < 0 {
			continue
		}
		portNum, err := strconv.Atoi(addrTok[colon+1:])
		if err != nil || portNum <= 0 || portNum >= 49000 {
			// Skip ephemeral dynamic ports except well-known CrossDesk 52888
			if portNum != 52888 {
				continue
			}
		}
		key := strconv.Itoa(portNum) + ":" + proc
		if seen[key] {
			continue
		}
		seen[key] = true
		ports = append(ports, model.SpokeHostPort{
			Port:    portNum,
			Process: proc,
			Addr:    addrTok[:colon],
			PID:     pid,
		})
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].Port < ports[j].Port })
	if len(ports) > 24 {
		ports = ports[:24]
	}
	return ports
}

func matchPortByProcess(ports []model.SpokeHostPort, hints ...string) int {
	for _, p := range ports {
		low := strings.ToLower(p.Process)
		for _, h := range hints {
			if strings.Contains(low, h) {
				return p.Port
			}
		}
	}
	return 0
}

func collectDarwinServices(ctx context.Context, ports []model.SpokeHostPort) []model.SpokeHostService {
	var out []model.SpokeHostService
	seen := make(map[string]bool)

	if raw, err := runCmd(ctx, "launchctl", "list"); err == nil {
		for idx, line := range strings.Split(string(raw), "\n") {
			if idx == 0 || strings.TrimSpace(line) == "" {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 3 {
				continue
			}
			label := fields[2]
			low := strings.ToLower(label)
			if strings.HasPrefix(low, "com.apple.") {
				continue
			}
			keep := strings.Contains(low, "homelab") ||
				strings.Contains(low, "crossdesk") ||
				strings.Contains(low, "ego.lite") ||
				strings.Contains(low, "memfw") ||
				strings.Contains(low, "ollama") ||
				strings.Contains(low, "codex") ||
				strings.Contains(low, "conductor") ||
				strings.Contains(low, "orca") ||
				strings.Contains(low, "tailscale") ||
				strings.Contains(low, "qmd") ||
				strings.Contains(low, "gitea") ||
				strings.Contains(low, "redis") ||
				strings.Contains(low, "postgres")
			if !keep || strings.Contains(low, "shipit") || strings.Contains(low, "updater") || strings.Contains(low, "helper") {
				continue
			}
			pid, _ := strconv.Atoi(fields[0])
			exitCode, _ := strconv.Atoi(fields[1])
			state := "scheduled"
			if pid > 0 {
				state = "running"
			} else if exitCode != 0 && exitCode != -15 {
				state = "error"
			}
			friendly := label
			if strings.HasPrefix(label, "application.") {
				parts := strings.Split(label, ".")
				if len(parts) >= 4 {
					friendly = parts[2] + "." + parts[3]
				}
			}
			if seen[friendly] {
				continue
			}
			seen[friendly] = true
			port := 0
			switch {
			case strings.Contains(low, "crossdesk"):
				port = matchPortByProcess(ports, "crossdesk")
			case strings.Contains(low, "ollama"):
				port = matchPortByProcess(ports, "ollama")
			case strings.Contains(low, "orca"):
				port = matchPortByProcess(ports, "orca")
			}
			out = append(out, model.SpokeHostService{
				Name:     friendly,
				Label:    label,
				State:    state,
				Kind:     "launchd",
				PID:      pid,
				ExitCode: exitCode,
				Port:     port,
			})
		}
	}

	// Add listening daemon services not surfaced by launchctl (postgres, redis, wechatDownload, gitea-runner, tailscaled)
	for _, p := range ports {
		low := strings.ToLower(p.Process)
		for _, daemon := range []string{"postgres", "redis", "wechat", "gitea", "ollama", "crossdesk", "tailscale"} {
			if strings.Contains(low, daemon) && !seen[p.Process] {
				already := false
				for _, s := range out {
					if strings.Contains(strings.ToLower(s.Name), daemon) {
						already = true
						break
					}
				}
				if !already {
					seen[p.Process] = true
					out = append(out, model.SpokeHostService{
						Name:  p.Process,
						State: "running",
						Kind:  "daemon",
						PID:   p.PID,
						Port:  p.Port,
					})
				}
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		prio := func(s string) int {
			switch s {
			case "error":
				return 0
			case "running":
				return 1
			default:
				return 2
			}
		}
		if prio(out[i].State) != prio(out[j].State) {
			return prio(out[i].State) < prio(out[j].State)
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > 32 {
		out = out[:32]
	}
	return out
}

func collectDarwinTopProcs(ctx context.Context) []model.SpokeHostProc {
	out, err := runCmd(ctx, "ps", "-Ao", "pid=,pcpu=,pmem=,comm=", "-r")
	if err != nil {
		return nil
	}
	var procs []model.SpokeHostProc
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil || pid <= 0 {
			continue
		}
		cpuPct, _ := strconv.ParseFloat(fields[1], 64)
		memPct, _ := strconv.ParseFloat(fields[2], 64)
		comm := strings.Join(fields[3:], " ")
		if slash := strings.LastIndexByte(comm, '/'); slash >= 0 && slash+1 < len(comm) {
			comm = comm[slash+1:]
		}
		if comm == "ps" {
			continue
		}
		procs = append(procs, model.SpokeHostProc{
			PID:    pid,
			Name:   comm,
			CPUPct: math.Round(cpuPct*10) / 10,
			MemPct: math.Round(memPct*10) / 10,
		})
		if len(procs) >= 8 {
			break
		}
	}
	return procs
}

func (c spokeConfig) execMachineServices(ctx context.Context, args map[string]any) (any, error) {
	host := strings.ToLower(strings.TrimSpace(strField(args, "host")))
	targetAddr := strings.TrimSpace(strField(args, "addr"))
	if host == "" {
		return nil, errors.New("host is required")
	}
	if host == "m2" || strings.Contains(host, "m2") {
		return nil, errors.New("host m2 blocked")
	}
	if host == strings.ToLower(strings.TrimSpace(c.SpokeID)) {
		d := collectLocalHost(ctx, c.SpokeID)
		if d == nil {
			return nil, errors.New("local host collection unsupported on this OS")
		}
		return d, nil
	}
	// Resolve SSH target from host ID or passed address
	sshTarget := host
	if targetAddr != "" && !strings.HasPrefix(targetAddr, "-") {
		if strings.HasPrefix(host, "vps-") || strings.HasPrefix(host, "leo-") || host == "r4s" || host == "datang" || host == "n100" {
			sshTarget = "root@" + targetAddr
		}
	}
	if host == "gen8" {
		sshTarget = "farm-gen8-readonly"
	} else if host == "r4s" {
		sshTarget = "r4s-direct"
	} else if host == "datang" {
		sshTarget = "datang-direct"
	}

	probeScript := `python3 - <<'PY'
import json, os, platform, shutil, socket, subprocess, time
out = {"hostname": socket.gethostname(), "os": platform.platform(), "arch": platform.machine(), "services": [], "ports": [], "topProcs": []}
if shutil.which("systemctl"):
    r = subprocess.run(["systemctl", "list-units", "--type=service", "--all", "--no-pager", "--no-legend"], capture_output=True, text=True, timeout=5)
    kws = ("k3s","docker","containerd","tailscale","sing-box","xray","mihomo","nginx","caddy","ssh","ha500","fleet","memfw","qmd","lancedb","postgres","redis","minio","node_exporter","prometheus","crossdesk","gitea","cloudflared","frp","hysteria","v2ray","smb","ollama","qdrant","xray","vless","trojan")
    for line in r.stdout.splitlines():
        p = line.split(None, 4)
        if len(p) < 4: continue
        unit, load, active, sub = p[0].lstrip("● "), p[1], p[2], p[3]
        low = unit.lower()
        if active == "failed" or (active == "active" and any(k in low for k in kws)):
            out["services"].append({"name": unit.removesuffix(".service"), "state": "error" if active=="failed" else "running", "kind": "systemd"})
if shutil.which("ss"):
    r = subprocess.run(["ss", "-tlnp"], capture_output=True, text=True, timeout=4)
    seen = set()
    for line in r.stdout.splitlines()[1:]:
        p = line.split()
        if len(p) < 4: continue
        local = p[3]
        if ":" not in local: continue
        addr, port_s = local.rsplit(":", 1)
        try: port = int(port_s)
        except: continue
        proc = ""
        if len(p) >= 6 and 'users:(("' in p[5]:
            proc = p[5].split('users:(("', 1)[1].split('"', 1)[0]
        key = f"{port}:{proc}"
        if key in seen or port <= 0: continue
        seen.add(key)
        out["ports"].append({"port": port, "process": proc or "tcp", "addr": addr})
    out["ports"] = sorted(out["ports"], key=lambda x: x["port"])[:24]
r = subprocess.run(["ps", "-eo", "pid=,pcpu=,pmem=,comm=", "--sort=-pcpu"], capture_output=True, text=True, timeout=4)
for line in r.stdout.splitlines()[:8]:
    p = line.split(None, 3)
    if len(p) == 4:
        try: out["topProcs"].append({"pid": int(p[0]), "cpuPct": float(p[1]), "memPct": float(p[2]), "name": p[3]})
        except: pass
out["services"] = out["services"][:32]
print(json.dumps(out))
PY`
	tctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, "ssh", "-o", "ConnectTimeout=4", "-o", "BatchMode=yes", sshTarget, "sh", "-s")
	cmd.Stdin = strings.NewReader(probeScript)
	raw, err := cmd.Output()
	if err != nil {
		return nil, errors.New("ssh service probe failed for " + host)
	}
	var detail model.SpokeHostDetail
	if err := json.Unmarshal(raw, &detail); err != nil {
		return nil, err
	}
	detail.HostID = host
	detail.UpdatedAt = time.Now().UnixMilli()
	return &detail, nil
}
