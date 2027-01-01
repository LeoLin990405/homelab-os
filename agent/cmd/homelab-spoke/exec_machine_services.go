package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"homelab-agent/internal/model"
)

func encodePowerShellUTF16LE(script string) string {
	u16 := utf16.Encode([]rune(script))
	b := make([]byte, len(u16)*2)
	for i, v := range u16 {
		b[i*2] = byte(v)
		b[i*2+1] = byte(v >> 8)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func probeWindowsHostServices(ctx context.Context, host, sshTarget string) (*model.SpokeHostDetail, error) {
	ps := `
$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$os = Get-CimInstance Win32_OperatingSystem -ErrorAction SilentlyContinue
$totMemB = if ($os -and $os.TotalVisibleMemorySize) { [double]$os.TotalVisibleMemorySize * 1KB } else { 16GB }
$freeMemB = if ($os -and $os.FreePhysicalMemory) { [double]$os.FreePhysicalMemory * 1KB } else { 0 }
$usedMemGb = [math]::Round(($totMemB - $freeMemB) / 1GB, 1)
$totMemGb = [math]::Round($totMemB / 1GB, 1)
$uptimeSec = if ($os -and $os.LastBootUpTime) { [int64]((Get-Date) - $os.LastBootUpTime).TotalSeconds } else { 0 }
$drv = Get-CimInstance Win32_LogicalDisk -Filter "DeviceID='C:'" -ErrorAction SilentlyContinue
$diskTotGb = if ($drv -and $drv.Size) { [math]::Round($drv.Size / 1GB, 1) } else { 0 }
$diskUsedGb = if ($drv -and $drv.Size) { [math]::Round(($drv.Size - $drv.FreeSpace) / 1GB, 1) } else { 0 }
$diskPct = if ($diskTotGb -gt 0) { [math]::Round(($diskUsedGb / $diskTotGb) * 100, 1) } else { 0 }
$svcs = Get-Service -ErrorAction SilentlyContinue | Where-Object {
  $_.Name -match 'CrossDesk|Tailscale|sshd|Docker|Wsl|node_exporter|windows_exporter|LanmanServer|W32Time|Winmgmt|Spooler|TermService'
} | ForEach-Object {
  @{ name = $_.Name; state = if ($_.Status -eq 'Running') { 'running' } else { 'stopped' }; kind = 'windows' }
}
$ports = Get-NetTCPConnection -State Listen -ErrorAction SilentlyContinue | Where-Object {
  $_.LocalPort -lt 49000 -or $_.LocalPort -eq 52888
} | Sort-Object LocalPort -Unique | Select-Object -First 24 | ForEach-Object {
  $p = Get-Process -Id $_.OwningProcess -ErrorAction SilentlyContinue
  @{ port = [int]$_.LocalPort; process = if ($p) { $p.ProcessName } else { 'tcp' }; addr = $_.LocalAddress; pid = [int]$_.OwningProcess }
}
$procs = Get-Process -ErrorAction SilentlyContinue | Sort-Object WorkingSet64 -Descending | Select-Object -First 8 | ForEach-Object {
  @{ pid = [int]$_.Id; name = $_.ProcessName; cpuPct = 0.0; memPct = [math]::Round(($_.WorkingSet64 / $totMemB) * 100, 1) }
}
$extraPaths = @(
  "$env:USERPROFILE\.local\bin", "$env:USERPROFILE\.local\go\bin", "$env:USERPROFILE\.cargo\bin",
  "$env:APPDATA\npm", "$env:LOCALAPPDATA\pnpm",
  "$env:ProgramFiles\Git\cmd", "$env:ProgramFiles\Go\bin", "$env:ProgramFiles\nodejs", "$env:ProgramFiles\CMake\bin",
  "$env:LOCALAPPDATA\Programs\Python\Python313", "$env:LOCALAPPDATA\Programs\Python\Python312", "$env:LOCALAPPDATA\Programs\Python\Python311"
) | Where-Object { $_ -and (Test-Path $_) }
$env:PATH = (($extraPaths -join ';') + ';' + $env:PATH)
$toolSet = New-Object System.Collections.Generic.List[string]
foreach ($b in @('git','python3','uv','pytest','go','node','npm','pnpm','cargo','rustc','cmake','ninja','gcc','docker','wsl','dotnet')) {
  $probe = if ($b -eq 'python3') { @('python3','python') } else { @($b) }
  $hit = $false
  foreach ($p in $probe) {
    $c = Get-Command $p -ErrorAction SilentlyContinue | Where-Object { $_.Source -notlike '*WindowsApps*' } | Select-Object -First 1
    if ($c) { $hit = $true; break }
  }
  if ($hit) { $toolSet.Add($b) }
}
$out = @{
  hostname = $env:COMPUTERNAME; os = 'Windows'; arch = $env:PROCESSOR_ARCHITECTURE;
  cores = [int][Environment]::ProcessorCount;
  memUsedGb = $usedMemGb; memTotalGb = $totMemGb;
  diskUsedGb = $diskUsedGb; diskTotalGb = $diskTotGb; diskPct = $diskPct;
  uptimeSec = $uptimeSec;
  tools = @($toolSet);
  services = @($svcs); ports = @($ports); topProcs = @($procs)
}
$out | ConvertTo-Json -Depth 4 -Compress
`
	enc := encodePowerShellUTF16LE(ps)
	tctx, cancel := context.WithTimeout(ctx, 14*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, "ssh", "-o", "ConnectTimeout=4", "-o", "BatchMode=yes", sshTarget, "powershell -NoProfile -EncodedCommand "+enc)
	raw, err := cmd.Output()
	if err != nil {
		return nil, errors.New("windows service probe failed for " + host)
	}
	s := strings.TrimSpace(string(raw))
	if idx := strings.IndexByte(s, '{'); idx > 0 {
		s = s[idx:]
	}
	var detail model.SpokeHostDetail
	if err := json.Unmarshal([]byte(s), &detail); err != nil {
		return nil, err
	}
	detail.HostID = host
	detail.UpdatedAt = time.Now().UnixMilli()
	return &detail, nil
}

func probeOpenWrtRouterServices(ctx context.Context, host, sshTarget string) (*model.SpokeHostDetail, error) {
	shScript := `
echo "HOST=$(uname -n)"
echo "OS=$(uname -sr)"
echo "ARCH=$(uname -m)"
echo "LOAD=$(awk '{print $1,$2,$3}' /proc/loadavg 2>/dev/null)"
echo "UPTIME=$(cut -d. -f1 /proc/uptime 2>/dev/null)"
df -k /overlay 2>/dev/null | awk 'NR==2 {print "DISK|"$2"|"$3"|"$4}'
awk '/^MemTotal:/{t=$2} /^MemAvailable:/{a=$2} END{if(t>0) print "MEM|"t"|"a}' /proc/meminfo 2>/dev/null
for p in sing-box homelab-agent tailscaled dnsmasq dropbear uhttpd nginx node_exporter dockerd containerd openclash mihomo; do
  pid=$(pidof "$p" 2>/dev/null | awk '{print $1}')
  if [ -n "$pid" ]; then
    echo "SVC|$p|$pid"
  fi
done
netstat -tlnp 2>/dev/null | awk 'NR>2 {print "PORT|"$4"|"$7}' | head -30
`
	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, "ssh", "-o", "ConnectTimeout=4", "-o", "BatchMode=yes", sshTarget, "sh -s")
	cmd.Stdin = strings.NewReader(shScript)
	raw, err := cmd.Output()
	if err != nil {
		return nil, errors.New("router service probe failed for " + host)
	}
	d := &model.SpokeHostDetail{HostID: host, UpdatedAt: time.Now().UnixMilli()}
	seenPort := make(map[string]bool)
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "HOST="):
			d.Hostname = strings.TrimPrefix(line, "HOST=")
		case strings.HasPrefix(line, "OS="):
			d.OS = strings.TrimPrefix(line, "OS=")
		case strings.HasPrefix(line, "ARCH="):
			d.Arch = strings.TrimPrefix(line, "ARCH=")
		case strings.HasPrefix(line, "LOAD="):
			f := strings.Fields(strings.TrimPrefix(line, "LOAD="))
			if len(f) >= 1 {
				d.Load1, _ = strconv.ParseFloat(f[0], 64)
			}
			if len(f) >= 2 {
				d.Load5, _ = strconv.ParseFloat(f[1], 64)
			}
			if len(f) >= 3 {
				d.Load15, _ = strconv.ParseFloat(f[2], 64)
			}
		case strings.HasPrefix(line, "UPTIME="):
			d.UptimeSec, _ = strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "UPTIME=")), 10, 64)
		case strings.HasPrefix(line, "DISK|"):
			parts := strings.Split(line, "|")
			if len(parts) >= 4 {
				totKB, _ := strconv.ParseFloat(parts[1], 64)
				usedKB, _ := strconv.ParseFloat(parts[2], 64)
				if totKB > 0 {
					d.DiskTotalGB = math.Round((totKB/(1024*1024))*10) / 10
					d.DiskUsedGB = math.Round((usedKB/(1024*1024))*10) / 10
					d.DiskPct = math.Round((usedKB*100/totKB)*10) / 10
				}
			}
		case strings.HasPrefix(line, "MEM|"):
			parts := strings.Split(line, "|")
			if len(parts) >= 3 {
				totKB, _ := strconv.ParseFloat(parts[1], 64)
				availKB, _ := strconv.ParseFloat(parts[2], 64)
				if totKB > 0 {
					d.MemTotalGB = math.Round((totKB/(1024*1024))*10) / 10
					if availKB > 0 && availKB <= totKB {
						d.MemUsedGB = math.Round(((totKB-availKB)/(1024*1024))*10) / 10
					}
				}
			}
		case strings.HasPrefix(line, "SVC|"):
			parts := strings.Split(line, "|")
			if len(parts) >= 3 {
				pid, _ := strconv.Atoi(parts[2])
				d.Services = append(d.Services, model.SpokeHostService{
					Name: parts[1], State: "running", Kind: "openwrt", PID: pid,
				})
			}
		case strings.HasPrefix(line, "PORT|"):
			parts := strings.Split(line, "|")
			if len(parts) >= 3 {
				addrPort := parts[1]
				colon := strings.LastIndexByte(addrPort, ':')
				if colon < 0 {
					continue
				}
				portNum, err := strconv.Atoi(addrPort[colon+1:])
				if err != nil || portNum <= 0 {
					continue
				}
				proc := parts[2]
				if slash := strings.IndexByte(proc, '/'); slash >= 0 {
					proc = proc[slash+1:]
				}
				if proc == "" || proc == "-" {
					proc = "tcp"
				}
				k := strconv.Itoa(portNum) + ":" + proc
				if seenPort[k] {
					continue
				}
				seenPort[k] = true
				d.Ports = append(d.Ports, model.SpokeHostPort{
					Port: portNum, Process: proc, Addr: addrPort[:colon],
				})
			}
		}
	}
	sort.Slice(d.Ports, func(i, j int) bool { return d.Ports[i].Port < d.Ports[j].Port })
	if len(d.Ports) > 24 {
		d.Ports = d.Ports[:24]
	}
	return d, nil
}

const unixMachineServicesProbeScript = `python3 - <<'PY'
import json, os, platform, re, shutil, socket, subprocess
out = {"hostname": socket.gethostname(), "os": platform.platform(), "arch": platform.machine(), "cores": os.cpu_count() or 0, "services": [], "ports": [], "topProcs": [], "disks": [], "diskIo": {}}
if platform.system() == "Darwin":
    r = subprocess.run(["launchctl", "list"], capture_output=True, text=True, timeout=5)
    kws = ("homelab","crossdesk","ego.lite","memfw","ollama","codex","conductor","orca","tailscale","qmd","gitea","redis","postgres")
    for line in r.stdout.splitlines()[1:]:
        p = line.split()
        if len(p) < 3: continue
        lbl = p[2]
        low = lbl.lower()
        if low.startswith("com.apple.") or not any(k in low for k in kws): continue
        pid = int(p[0]) if p[0].isdigit() else 0
        out["services"].append({"name": lbl, "state": "running" if pid > 0 else "scheduled", "kind": "launchd", "pid": pid})
    r = subprocess.run(["/usr/sbin/lsof", "-nP", "-iTCP", "-sTCP:LISTEN"], capture_output=True, text=True, timeout=5)
    seen = set()
    for line in r.stdout.splitlines()[1:]:
        p = line.split()
        if len(p) < 9: continue
        tok = next((x for x in reversed(p) if ":" in x), "")
        if ":" not in tok: continue
        addr, ps = tok.rsplit(":", 1)
        try: port = int(ps)
        except: continue
        if port >= 49000 and port != 52888: continue
        k = f"{port}:{p[0]}"
        if k in seen: continue
        seen.add(k)
        out["ports"].append({"port": port, "process": p[0], "addr": addr})
    r = subprocess.run(["ps", "-Ao", "pid=,pcpu=,pmem=,comm=", "-r"], capture_output=True, text=True, timeout=4)
    skip_pids = {os.getpid(), os.getppid()}
    for line in r.stdout.splitlines():
        if len(out["topProcs"]) >= 8: break
        p = line.split(None, 3)
        if len(p) == 4:
            try:
                pid = int(p[0])
                name = p[3].rsplit("/", 1)[-1]
                if pid in skip_pids or name in ("ps", "sh"): continue
                out["topProcs"].append({"pid": pid, "cpuPct": float(p[1]), "memPct": float(p[2]), "name": name})
            except: pass
    try:
        df = subprocess.run(["df", "-k", "/"], capture_output=True, text=True, timeout=3).stdout.splitlines()
        tot_gb = used_gb = 0.0
        if len(df) >= 2:
            f = df[-1].split()
            if len(f) >= 4:
                tot_k = float(f[1]); avail_k = float(f[3])
                tot_gb = round(tot_k / (1024*1024), 1)
                used_gb = round(max(0.0, tot_k - avail_k) / (1024*1024), 1)
        model_name = "Apple NVMe SSD"
        di = subprocess.run(["diskutil", "info", "disk0"], capture_output=True, text=True, timeout=3).stdout
        for l in di.splitlines():
            if "Device / Media Name:" in l:
                v = l.split(":", 1)[1].strip()
                if v: model_name = v
                break
        if tot_gb > 0:
            out["disks"].append({"name": "disk0", "model": model_name, "kind": "nvme", "sizeGb": tot_gb, "usedGb": used_gb, "powerState": "nvme"})
        ior = subprocess.run(["ioreg", "-rc", "IOBlockStorageDriver"], capture_output=True, text=True, timeout=3).stdout
        rb = sum(int(x) for x in re.findall(r'"Bytes \(Read\)"=(\d+)', ior))
        wb = sum(int(x) for x in re.findall(r'"Bytes \(Write\)"=(\d+)', ior))
        if rb or wb:
            out["diskIo"]["disk0"] = [rb, wb]
    except: pass
else:
    try:
        with open("/proc/loadavg") as fh:
            out["load1"] = round(float(fh.read().split()[0]), 2)
    except: pass
    try:
        mi = {}
        with open("/proc/meminfo") as fh:
            for line in fh:
                if ":" in line:
                    k, v = line.split(":", 1)
                    mi[k.strip()] = int(v.strip().split()[0])
        tot_kb = mi.get("MemTotal", 0)
        avail_kb = mi.get("MemAvailable", mi.get("MemFree", 0))
        if tot_kb > 0:
            out["memTotalGb"] = round(tot_kb / (1024 * 1024), 1)
            out["memUsedGb"] = round(max(0, tot_kb - avail_kb) / (1024 * 1024), 1)
    except: pass
    try:
        import glob as _glob
        for bp in sorted(_glob.glob("/sys/class/power_supply/BAT*/capacity")):
            out["batteryPct"] = int(open(bp).read().strip())
            break
    except: pass
    if shutil.which("systemctl"):
        r = subprocess.run(["systemctl", "list-units", "--type=service", "--all", "--no-pager", "--no-legend"], capture_output=True, text=True, timeout=5)
        kws = ("k3s","docker","containerd","tailscale","sing-box","xray","mihomo","nginx","caddy","ssh","fleet","memfw","qmd","lancedb","postgres","redis","minio","node_exporter","prometheus","crossdesk","gitea","cloudflared","frp","hysteria","v2ray","smb","ollama","qdrant","vless","trojan")
        for line in r.stdout.splitlines():
            p = line.split(None, 4)
            if len(p) < 4: continue
            unit, active = p[0].lstrip("● "), p[2]
            low = unit.lower()
            if active == "failed" or (active == "active" and any(k in low for k in kws)):
                out["services"].append({"name": unit.removesuffix(".service"), "state": "error" if active=="failed" else "running", "kind": "systemd"})
    if shutil.which("ss"):
        r = subprocess.run(["ss", "-tlnp"], capture_output=True, text=True, timeout=4)
        seen = set()
        for line in r.stdout.splitlines()[1:]:
            p = line.split()
            if len(p) < 4 or ":" not in p[3]: continue
            addr, port_s = p[3].rsplit(":", 1)
            try: port = int(port_s)
            except: continue
            proc = p[5].split('users:(("', 1)[1].split('"', 1)[0] if len(p) >= 6 and 'users:(("' in p[5] else "tcp"
            key = f"{port}:{proc}"
            if key in seen or port <= 0: continue
            seen.add(key)
            out["ports"].append({"port": port, "process": proc, "addr": addr})
        out["ports"] = sorted(out["ports"], key=lambda x: x["port"])[:24]
    r = subprocess.run(["ps", "-eo", "pid=,pcpu=,pmem=,comm=", "--sort=-pcpu"], capture_output=True, text=True, timeout=4)
    skip_pids = {os.getpid(), os.getppid()}
    for line in r.stdout.splitlines():
        if len(out["topProcs"]) >= 8: break
        p = line.split(None, 3)
        if len(p) == 4:
            try:
                pid = int(p[0])
                name = p[3].rsplit("/", 1)[-1]
                if pid in skip_pids or name in ("ps", "sh"): continue
                out["topProcs"].append({"pid": pid, "cpuPct": float(p[1]), "memPct": float(p[2]), "name": name})
            except: pass
    try:
        spindown_states = {}
        if os.path.exists("/usr/local/sbin/fleet-hdd-spindown"):
            try:
                sr = subprocess.run(["sudo", "-n", "/usr/local/sbin/fleet-hdd-spindown", "status"], capture_output=True, text=True, timeout=3)
                if sr.returncode == 0 and sr.stdout.strip():
                    for d in json.loads(sr.stdout).get("disks", []):
                        dn = str(d.get("dev", "")).removeprefix("/dev/")
                        if dn and d.get("state"):
                            spindown_states[dn] = str(d["state"]).lower()
            except: pass
        if shutil.which("lsblk"):
            r = subprocess.run(["lsblk", "-dn", "-b", "-o", "NAME,ROTA,TRAN,TYPE,SIZE,MODEL"], capture_output=True, text=True, timeout=3)
            for line in r.stdout.splitlines():
                p = line.split(None, 5)
                if len(p) < 5: continue
                name, rota, tran, dtype, sz_s = p[:5]
                model_name = p[5].strip() if len(p) > 5 else name
                if dtype != "disk" or not (name.startswith("nvme") or name.startswith("sd")): continue
                if tran == "usb": continue
                sz_gb = round(float(sz_s) / (1024**3), 1)
                if sz_gb < 16: continue
                kind = "nvme" if name.startswith("nvme") else ("ssd" if rota == "0" else "hdd")
                pstate = "nvme" if kind == "nvme" else spindown_states.get(name, "active/idle")
                out["disks"].append({"name": name, "model": model_name, "kind": kind, "sizeGb": sz_gb, "powerState": pstate})
        with open("/proc/diskstats") as fh:
            for line in fh:
                p = line.split()
                if len(p) >= 10 and (p[2].startswith("nvme") or re.match(r"^sd[a-z]$", p[2])):
                    out["diskIo"][p[2]] = [int(p[5]) * 512, int(p[9]) * 512]
    except: pass
out["services"] = out["services"][:32]
extra_paths = ["/opt/homebrew/bin", "/opt/rust/cargo/bin", "/usr/local/bin", "/usr/local/go/bin", os.path.expanduser("~/.local/bin"), os.path.expanduser("~/.cargo/bin")]
search_path = os.pathsep.join([p for p in extra_paths if os.path.isdir(p)] + [os.environ.get("PATH", "")])
out["tools"] = [b for b in ("git","python3","uv","pytest","go","node","npm","pnpm","cargo","rustc","cmake","ninja","ccache","gcc","docker") if shutil.which(b, path=search_path)]
print(json.dumps(out))
PY`

func probeUnixHostServices(ctx context.Context, host, sshTarget string) (*model.SpokeHostDetail, error) {
	tctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, "ssh", "-o", "ConnectTimeout=4", "-o", "BatchMode=yes", sshTarget, "sh", "-s")
	cmd.Stdin = strings.NewReader(unixMachineServicesProbeScript)
	raw, err := cmd.Output()
	if err != nil {
		return nil, errors.New("ssh service probe failed for " + host)
	}
	var parsed struct {
		model.SpokeHostDetail
		DiskIO map[string][2]uint64 `json:"diskIo"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	detail := parsed.SpokeHostDetail
	for i := range detail.Disks {
		dev := strings.ToLower(strings.TrimSpace(detail.Disks[i].Name))
		if ioVal, ok := parsed.DiskIO[dev]; ok {
			if rMB, wMB, hasRate := globalDiskIOTracker.record(host, dev, ioVal[0], ioVal[1]); hasRate {
				detail.Disks[i].ReadMBs = ptrF(rMB)
				detail.Disks[i].WriteMBs = ptrF(wMB)
			}
		}
	}
	detail.HostID = host
	detail.UpdatedAt = time.Now().UnixMilli()
	return &detail, nil
}

func (c spokeConfig) execMachineServices(ctx context.Context, args map[string]any) (any, error) {
	host := strings.ToLower(strings.TrimSpace(strField(args, "host")))
	targetAddr := strings.TrimSpace(strField(args, "addr"))
	if host == "" {
		return nil, errors.New("host is required")
	}
	if spokePolicy.isBlocked(host) {
		return nil, errors.New("host is blocked by Homelab isolation policy")
	}
	if host == strings.ToLower(strings.TrimSpace(c.SpokeID)) {
		d := collectLocalHost(ctx, c.SpokeID)
		if d == nil {
			return nil, errors.New("local host collection unsupported on this OS")
		}
		return d, nil
	}

	sshTarget, osName := spokePolicy.hostTarget(host)
	switch osName {
	case "windows":
		return probeWindowsHostServices(ctx, host, sshTarget)
	case "openwrt":
		return probeOpenWrtRouterServices(ctx, host, sshTarget)
	default:
		if sshTarget == host && strings.HasPrefix(host, "vps-") && targetAddr != "" && !strings.HasPrefix(targetAddr, "-") {
			sshTarget = "root@" + targetAddr
		}
		return probeUnixHostServices(ctx, host, sshTarget)
	}
}

func (c spokeConfig) collectRemoteHostsSweep(ctx context.Context) []model.SpokeHostDetail {
	sweepHosts := spokePolicy.sweepHosts()
	if len(sweepHosts) == 0 {
		return nil
	}
	sem := make(chan struct{}, 6)
	var mu sync.Mutex
	var wg sync.WaitGroup
	out := make([]model.SpokeHostDetail, 0, len(sweepHosts))
	for _, h := range sweepHosts {
		if strings.EqualFold(h, c.SpokeID) || spokePolicy.isBlocked(h) {
			continue
		}
		wg.Add(1)
		go func(hostID string) {
			defer recoverTask("sweep." + hostID)
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			hctx, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			res, err := c.execMachineServices(hctx, map[string]any{"host": hostID})
			if err != nil {
				return
			}
			if d, ok := res.(*model.SpokeHostDetail); ok && d != nil {
				mu.Lock()
				out = append(out, *d)
				mu.Unlock()
			}
		}(h)
	}
	wg.Wait()
	return out
}
