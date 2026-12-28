package main

import (
	"context"
	"encoding/base64"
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
	"sync"
	"time"
	"unicode/utf16"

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
	d.Disks = collectLocalDarwinNVMeDisks(ctx, d.HostID, d.DiskTotalGB, d.DiskUsedGB)
	collectDarwinBattery(ctx, d)
	collectLocalIPs(d)
	d.Ports = collectDarwinPorts(ctx)
	d.Services = collectDarwinServices(ctx, d.Ports)
	d.TopProcs = collectDarwinTopProcs(ctx)
	d.Tools = detectLocalToolchain()
	return d
}

func detectLocalToolchain() []string {
	candidates := []string{"git", "python3", "uv", "pytest", "go", "node", "npm", "cargo", "rustc", "docker"}
	extraDirs := []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/local/go/bin"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		extraDirs = append(extraDirs, home+"/.local/bin", home+"/.cargo/bin")
	}
	found := make([]string, 0, len(candidates))
	for _, bin := range candidates {
		if _, err := exec.LookPath(bin); err == nil {
			found = append(found, bin)
			continue
		}
		for _, dir := range extraDirs {
			if st, err := os.Stat(dir + "/" + bin); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
				found = append(found, bin)
				break
			}
		}
	}
	return found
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
$out = @{
  hostname = $env:COMPUTERNAME; os = 'Windows'; arch = $env:PROCESSOR_ARCHITECTURE;
  memUsedGb = $usedMemGb; memTotalGb = $totMemGb;
  diskUsedGb = $diskUsedGb; diskTotalGb = $diskTotGb; diskPct = $diskPct;
  uptimeSec = $uptimeSec;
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
	}

	probeScript := `python3 - <<'PY'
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
                out["disks"].append({"name": name, "model": model_name, "kind": kind, "sizeGb": sz_gb, "powerState": "nvme" if kind == "nvme" else "active/idle"})
        with open("/proc/diskstats") as fh:
            for line in fh:
                p = line.split()
                if len(p) >= 10 and (p[2].startswith("nvme") or re.match(r"^sd[a-z]$", p[2])):
                    out["diskIo"][p[2]] = [int(p[5]) * 512, int(p[9]) * 512]
    except: pass
out["services"] = out["services"][:32]
extra_paths = ["/opt/homebrew/bin", "/usr/local/bin", "/usr/local/go/bin", os.path.expanduser("~/.local/bin"), os.path.expanduser("~/.cargo/bin")]
search_path = os.pathsep.join([p for p in extra_paths if os.path.isdir(p)] + [os.environ.get("PATH", "")])
out["tools"] = [b for b in ("git","python3","uv","pytest","go","node","npm","cargo","rustc","docker") if shutil.which(b, path=search_path)]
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
