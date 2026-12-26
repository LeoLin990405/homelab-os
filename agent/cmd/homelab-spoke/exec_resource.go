package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	cp "homelab-agent/internal/controlplane"
)

type memProcItem struct {
	PID    int     `json:"pid"`
	Name   string  `json:"name"`
	RSSMB  float64 `json:"rssMb"`
	MemPct float64 `json:"memPct"`
	Cmd    string  `json:"cmd"`
}

type ollamaLoadedItem struct {
	Name      string `json:"name"`
	Size      string `json:"size"`
	Processor string `json:"processor"`
	Until     string `json:"until"`
}

type memoryInspectResult struct {
	Host         string             `json:"host"`
	OS           string             `json:"os"`
	TotalGB      float64            `json:"totalGb"`
	UsedGB       float64            `json:"usedGb"`
	AvailGB      float64            `json:"availGb"`
	WiredGB      float64            `json:"wiredGb"`
	CompressedGB float64            `json:"compressedGb"`
	CacheGB      float64            `json:"cacheGb"`
	SwapUsedGB   float64            `json:"swapUsedGb"`
	SwapTotalGB  float64            `json:"swapTotalGb"`
	Pressure     string             `json:"pressure"`
	OOMEvents    int                `json:"oomEvents"`
	TopMemProcs  []memProcItem      `json:"topMemProcs"`
	OllamaLoaded []ollamaLoadedItem `json:"ollamaLoaded"`
}

type storageMountItem struct {
	Mount   string  `json:"mount"`
	FS      string  `json:"fs"`
	TotalGB float64 `json:"totalGb"`
	UsedGB  float64 `json:"usedGb"`
	AvailGB float64 `json:"availGb"`
	UsedPct float64 `json:"usedPct"`
}

type storageCacheItem struct {
	Target   string  `json:"target"`
	Label    string  `json:"label"`
	Path     string  `json:"path"`
	SizeMB   float64 `json:"sizeMb"`
	SafeAuto bool    `json:"safeAuto"`
	Note     string  `json:"note"`
}

type storageInspectResult struct {
	Host   string             `json:"host"`
	OS     string             `json:"os"`
	Mounts []storageMountItem `json:"mounts"`
	Caches []storageCacheItem `json:"caches"`
}

func computeMemoryPressure(r *memoryInspectResult) string {
	usedPct := 0.0
	availPct := 100.0
	if r.TotalGB > 0 {
		usedPct = (r.UsedGB / r.TotalGB) * 100.0
		availPct = (r.AvailGB / r.TotalGB) * 100.0
	}
	swapRatio := 0.0
	if r.SwapTotalGB > 0 {
		swapRatio = r.SwapUsedGB / r.SwapTotalGB
	}
	if r.OOMEvents > 0 || usedPct >= 90 || (r.TotalGB > 0 && availPct < 10) || swapRatio >= 0.75 {
		return "high"
	}
	if usedPct >= 78 || (r.TotalGB > 0 && availPct < 20) || r.SwapUsedGB >= 2.0 {
		return "elevated"
	}
	return "normal"
}

func parseOllamaPS(raw string) []ollamaLoadedItem {
	out := []ollamaLoadedItem{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n") {
		s := strings.TrimSpace(line)
		upper := strings.ToUpper(s)
		if s == "" || (strings.HasPrefix(upper, "NAME") && strings.Contains(upper, "SIZE") && strings.Contains(upper, "PROCESSOR")) {
			continue
		}
		cols := multiSpaceRe.Split(s, -1)
		if len(cols) >= 4 {
			item := ollamaLoadedItem{Name: cols[0], Size: cols[2], Processor: cols[3]}
			if len(cols) >= 5 {
				item.Until = strings.Join(cols[4:], " ")
			}
			out = append(out, item)
			continue
		}
		if f := strings.Fields(s); len(f) >= 4 {
			size := f[2]
			idx := 3
			if len(f) >= 5 && slices.Contains([]string{"GB", "MB", "KB", "TB", "B"}, strings.ToUpper(f[3])) {
				size = f[2] + " " + f[3]
				idx = 4
			}
			proc := ""
			if idx < len(f) {
				proc = f[idx]
				idx++
				if idx < len(f) && (strings.EqualFold(f[idx], "GPU") || strings.EqualFold(f[idx], "CPU")) {
					proc += " " + f[idx]
					idx++
				}
			}
			until := ""
			if idx < len(f) {
				until = strings.Join(f[idx:], " ")
			}
			out = append(out, ollamaLoadedItem{Name: f[0], Size: size, Processor: proc, Until: until})
		}
	}
	return out
}

func findLocalBin(candidates ...string) string {
	for _, c := range candidates {
		if strings.Contains(c, "/") {
			if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
				return c
			}
			continue
		}
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	return ""
}

func (c spokeConfig) execMachineMemoryInspect(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	switch target.OS {
	case "macos":
		if target.Local {
			return collectMacOSMemoryLocal(ctx, target.Host), nil
		}
		script := "echo \"MEMBYTES=$(/usr/sbin/sysctl -n hw.memsize 2>/dev/null)\"\necho \"SWAP=$(/usr/sbin/sysctl -n vm.swapusage 2>/dev/null)\"\nvm_stat 2>/dev/null | sed 's/^/VM:/'\necho '---PROCS---'\nps -Ao pid=,rss=,pmem=,comm= -m 2>/dev/null | head -n 12\necho '---OLLAMA---'\nOL=$(command -v ollama || echo /opt/homebrew/bin/ollama)\n[ -x \"$OL\" ] && \"$OL\" ps 2>/dev/null || true\n"
		raw, err := nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
		if err != nil {
			return nil, fmt.Errorf("memory inspect failed on %s: %w", target.Host, err)
		}
		return parseMacOSMemoryRaw(target.Host, string(raw)), nil
	case "linux":
		script := "awk '/^(MemTotal|MemAvailable|Buffers|Cached|SReclaimable|SwapTotal|SwapFree):/{gsub(/:/,\"\",$1); print $1\"=\"$2}' /proc/meminfo 2>/dev/null\noom=0\nif command -v journalctl >/dev/null 2>&1; then oom=$(journalctl -k --since '24 hours ago' --no-pager 2>/dev/null | grep -ciE 'out of memory|oom-killer|killed process' || echo 0); elif command -v dmesg >/dev/null 2>&1; then oom=$(dmesg 2>/dev/null | grep -ciE 'out of memory|oom-killer' || echo 0); fi\necho \"OOM=$oom\"\necho '---PROCS---'\nps -eo pid=,rss=,pmem=,comm=,args= --sort=-rss 2>/dev/null | head -n 12\necho '---OLLAMA---'\nif command -v ollama >/dev/null 2>&1; then ollama ps 2>/dev/null || true; fi\n"
		raw, err := nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
		if err != nil {
			return nil, fmt.Errorf("memory inspect failed on %s: %w", target.Host, err)
		}
		return parseLinuxMemoryRaw(target.Host, target.OS, string(raw)), nil
	case "openwrt":
		script := "awk '/^(MemTotal|MemAvailable|MemFree|Buffers|Cached|SwapTotal|SwapFree):/{gsub(/:/,\"\",$1); print $1\"=\"$2}' /proc/meminfo 2>/dev/null\noom=$(dmesg 2>/dev/null | grep -ciE 'out of memory|oom-killer' || echo 0)\necho \"OOM=$oom\"\necho '---PROCS---'\nfor p in /proc/[0-9]*; do\n  pid=${p#/proc/}\n  rss=$(awk '/^VmRSS:/{print $2}' \"$p/status\" 2>/dev/null)\n  [ -n \"$rss\" ] || continue\n  comm=$(cat \"$p/comm\" 2>/dev/null)\n  echo \"$pid $rss 0 $comm $comm\"\ndone | sort -k2 -nr | head -n 12\necho '---OLLAMA---'\n"
		raw, err := nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
		if err != nil {
			return nil, fmt.Errorf("memory inspect failed on %s: %w", target.Host, err)
		}
		return parseLinuxMemoryRaw(target.Host, target.OS, string(raw)), nil
	case "windows":
		return collectWindowsMemory(ctx, target)
	default:
		return nil, fmt.Errorf("unsupported host OS: %s", target.OS)
	}
}

func collectMacOSMemoryLocal(ctx context.Context, host string) memoryInspectResult {
	var b strings.Builder
	if out, err := nativeCmdRunner(ctx, "/usr/sbin/sysctl", "-n", "hw.memsize"); err == nil {
		b.WriteString("MEMBYTES=" + strings.TrimSpace(string(out)) + "\n")
	}
	if out, err := nativeCmdRunner(ctx, "/usr/sbin/sysctl", "-n", "vm.swapusage"); err == nil {
		b.WriteString("SWAP=" + strings.TrimSpace(string(out)) + "\n")
	}
	if out, err := nativeCmdRunner(ctx, "vm_stat"); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			b.WriteString("VM:" + line + "\n")
		}
	}
	b.WriteString("---PROCS---\n")
	if out, err := nativeCmdRunner(ctx, "ps", "-Ao", "pid=,rss=,pmem=,comm=", "-m"); err == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines) > 12 {
			lines = lines[:12]
		}
		b.WriteString(strings.Join(lines, "\n") + "\n")
	}
	b.WriteString("---OLLAMA---\n")
	if ol := findLocalBin("/opt/homebrew/bin/ollama", "/usr/local/bin/ollama", "ollama"); ol != "" {
		if out, err := nativeCmdRunner(ctx, ol, "ps"); err == nil {
			b.WriteString(string(out))
		}
	}
	return parseMacOSMemoryRaw(host, b.String())
}

func parseMacOSMemoryRaw(host, raw string) memoryInspectResult {
	res := memoryInspectResult{Host: host, OS: "macos", TopMemProcs: []memProcItem{}, OllamaLoaded: []ollamaLoadedItem{}}
	mainSec, rest, _ := strings.Cut(raw, "---PROCS---")
	procsSec, ollamaSec, _ := strings.Cut(rest, "---OLLAMA---")
	var pageSize float64 = 16384
	var active, wired, compressed, cached float64
	for _, line := range strings.Split(mainSec, "\n") {
		s := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(s, "MEMBYTES="):
			if b, err := strconv.ParseFloat(strings.TrimPrefix(s, "MEMBYTES="), 64); err == nil && b > 0 {
				res.TotalGB = round2(b / (1024 * 1024 * 1024))
			}
		case strings.HasPrefix(s, "SWAP="):
			parseMacSwapUsage(strings.TrimPrefix(s, "SWAP="), &res)
		case strings.HasPrefix(s, "VM:"):
			vl := strings.TrimPrefix(s, "VM:")
			if strings.Contains(vl, "page size of ") {
				for _, tok := range strings.Fields(vl) {
					if n, err := strconv.ParseFloat(tok, 64); err == nil && n >= 4096 {
						pageSize = n
						break
					}
				}
				continue
			}
			k, v, ok := strings.Cut(vl, ":")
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
			case "File-backed pages":
				cached = n
			}
		}
	}
	gb := 1024.0 * 1024.0 * 1024.0
	res.WiredGB = round2(wired * pageSize / gb)
	res.CompressedGB = round2(compressed * pageSize / gb)
	res.CacheGB = round2(cached * pageSize / gb)
	res.UsedGB = round2((active + wired + compressed) * pageSize / gb)
	if res.TotalGB > 0 {
		res.AvailGB = round2(max(0.0, res.TotalGB-res.UsedGB))
	}
	res.TopMemProcs = parseMemProcs(procsSec, res.TotalGB)
	res.OllamaLoaded = parseOllamaPS(ollamaSec)
	res.Pressure = computeMemoryPressure(&res)
	return res
}

func parseMacSwapUsage(s string, res *memoryInspectResult) {
	fields := strings.Fields(s)
	parseMB := func(tok string) float64 {
		tok = strings.TrimRight(tok, ",;")
		switch {
		case strings.HasSuffix(tok, "G"):
			v, _ := strconv.ParseFloat(strings.TrimSuffix(tok, "G"), 64)
			return v
		case strings.HasSuffix(tok, "M"):
			v, _ := strconv.ParseFloat(strings.TrimSuffix(tok, "M"), 64)
			return v / 1024.0
		}
		return 0
	}
	for i := 0; i+2 < len(fields); i++ {
		if fields[i] == "total" && fields[i+1] == "=" {
			res.SwapTotalGB = round2(parseMB(fields[i+2]))
		}
		if fields[i] == "used" && fields[i+1] == "=" {
			res.SwapUsedGB = round2(parseMB(fields[i+2]))
		}
	}
}

func parseLinuxMemoryRaw(host, osName, raw string) memoryInspectResult {
	res := memoryInspectResult{Host: host, OS: osName, TopMemProcs: []memProcItem{}, OllamaLoaded: []ollamaLoadedItem{}}
	mainSec, rest, _ := strings.Cut(raw, "---PROCS---")
	procsSec, ollamaSec, _ := strings.Cut(rest, "---OLLAMA---")
	kv := parseKeyValueLines(mainSec)
	kbToGB := func(k string) float64 {
		v, _ := strconv.ParseFloat(kv[k], 64)
		return v / (1024 * 1024)
	}
	res.TotalGB = round2(kbToGB("MemTotal"))
	avail := kbToGB("MemAvailable")
	if avail == 0 && kv["MemFree"] != "" {
		avail = kbToGB("MemFree") + kbToGB("Buffers") + kbToGB("Cached")
	}
	res.AvailGB = round2(avail)
	res.UsedGB = round2(max(0.0, res.TotalGB-res.AvailGB))
	res.CacheGB = round2(kbToGB("Buffers") + kbToGB("Cached") + kbToGB("SReclaimable"))
	res.SwapTotalGB = round2(kbToGB("SwapTotal"))
	res.SwapUsedGB = round2(max(0.0, res.SwapTotalGB-kbToGB("SwapFree")))
	res.OOMEvents, _ = strconv.Atoi(strings.TrimSpace(kv["OOM"]))
	res.TopMemProcs = parseMemProcs(procsSec, res.TotalGB)
	res.OllamaLoaded = parseOllamaPS(ollamaSec)
	res.Pressure = computeMemoryPressure(&res)
	return res
}

func parseMemProcs(raw string, totalGB float64) []memProcItem {
	out := []memProcItem{}
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) < 4 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil || pid <= 0 {
			continue
		}
		rssKB, _ := strconv.ParseFloat(f[1], 64)
		pct, _ := strconv.ParseFloat(f[2], 64)
		rssMB := round1(rssKB / 1024.0)
		if pct == 0 && totalGB > 0 && rssMB > 0 {
			pct = round1((rssMB / (totalGB * 1024.0)) * 100.0)
		}
		name := f[3]
		if slash := strings.LastIndexByte(name, '/'); slash >= 0 && slash+1 < len(name) {
			name = name[slash+1:]
		}
		cmd := name
		if len(f) >= 5 {
			cmd = trimBound(strings.Join(f[4:], " "), 120)
		}
		out = append(out, memProcItem{PID: pid, Name: name, RSSMB: rssMB, MemPct: round1(pct), Cmd: cmd})
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func collectWindowsMemory(ctx context.Context, target nativeHostTarget) (memoryInspectResult, error) {
	ps := "$os=Get-CimInstance Win32_OperatingSystem -ErrorAction SilentlyContinue; $pf=Get-CimInstance Win32_PageFileUsage -ErrorAction SilentlyContinue; $totB=if($os -and $os.TotalVisibleMemorySize){[double]$os.TotalVisibleMemorySize*1KB}else{16GB}; $freeB=if($os -and $os.FreePhysicalMemory){[double]$os.FreePhysicalMemory*1KB}else{0}; $swapTot=if($pf){[math]::Round((($pf|Measure-Object AllocatedBaseSize -Sum).Sum)/1024,2)}else{0}; $swapUsed=if($pf){[math]::Round((($pf|Measure-Object CurrentUsage -Sum).Sum)/1024,2)}else{0}; $procs=Get-Process -ErrorAction SilentlyContinue | Sort-Object WorkingSet64 -Descending | Select-Object -First 12 | ForEach-Object { @{pid=[int]$_.Id;name=$_.ProcessName;rssMb=[math]::Round($_.WorkingSet64/1MB,1);memPct=[math]::Round(($_.WorkingSet64/$totB)*100,1);cmd=$_.ProcessName} }; $ol=''; if(Get-Command ollama -ErrorAction SilentlyContinue){ $ol=(ollama ps 2>$null) -join \"`n\" }; @{totalGb=[math]::Round($totB/1GB,2);availGb=[math]::Round($freeB/1GB,2);usedGb=[math]::Round(($totB-$freeB)/1GB,2);swapTotalGb=$swapTot;swapUsedGb=$swapUsed;topMemProcs=@($procs);ollamaRaw=$ol}|ConvertTo-Json -Depth 4 -Compress\n"
	raw, err := runWindowsPS(ctx, target.SSHTarget, ps)
	if err != nil {
		return memoryInspectResult{}, fmt.Errorf("memory inspect failed on %s: %w", target.Host, err)
	}
	var doc struct {
		TotalGB     float64       `json:"totalGb"`
		AvailGB     float64       `json:"availGb"`
		UsedGB      float64       `json:"usedGb"`
		SwapTotalGB float64       `json:"swapTotalGb"`
		SwapUsedGB  float64       `json:"swapUsedGb"`
		TopMemProcs []memProcItem `json:"topMemProcs"`
		OllamaRaw   string        `json:"ollamaRaw"`
	}
	if err := json.Unmarshal([]byte(extractJSONObject(string(raw))), &doc); err != nil {
		return memoryInspectResult{}, fmt.Errorf("invalid windows memory json: %w", err)
	}
	res := memoryInspectResult{
		Host: target.Host, OS: "windows", TotalGB: doc.TotalGB, UsedGB: doc.UsedGB, AvailGB: doc.AvailGB,
		SwapTotalGB: doc.SwapTotalGB, SwapUsedGB: doc.SwapUsedGB,
		TopMemProcs: doc.TopMemProcs, OllamaLoaded: parseOllamaPS(doc.OllamaRaw),
	}
	if res.TopMemProcs == nil {
		res.TopMemProcs = []memProcItem{}
	}
	res.Pressure = computeMemoryPressure(&res)
	return res, nil
}

func (c spokeConfig) execMachineStorageInspect(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	switch target.OS {
	case "macos":
		if target.Local {
			return collectMacOSStorageLocal(ctx, target.Host), nil
		}
		script := "df -kP / /System/Volumes/Data 2>/dev/null | awk 'NR>1 && !seen[$6]++ {print \"MOUNT|\"$6\"|\"$1\"|\"$2\"|\"$3\"|\"$4}'\ndu_mb(){ [ -e \"$1\" ] && du -sk \"$1\" 2>/dev/null | awk '{printf \"%.1f\", $1/1024}' || echo 0; }\necho \"CACHE|ollama_kv|Ollama KV Cache|$HOME/.ollama/cache|$(du_mb \"$HOME/.ollama/cache\")|true|Temporary KV cache only (never models)\"\necho \"CACHE|go_build|Go Build Cache|$HOME/Library/Caches/go-build|$(du_mb \"$HOME/Library/Caches/go-build\")|true|Regenerable Go compiler cache\"\necho \"CACHE|pnpm|pnpm Store|$HOME/Library/pnpm/store|$(du_mb \"$HOME/Library/pnpm/store\")|true|Content-addressable pnpm package store\"\necho \"CACHE|npm|npm Cache|$HOME/.npm/_cacache|$(du_mb \"$HOME/.npm/_cacache\")|true|Regenerable npm download cache\"\necho \"CACHE|brew|Homebrew Cache|$HOME/Library/Caches/Homebrew|$(du_mb \"$HOME/Library/Caches/Homebrew\")|true|Downloaded Homebrew bottles\"\n"
		raw, err := nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
		if err != nil {
			return nil, fmt.Errorf("storage inspect failed on %s: %w", target.Host, err)
		}
		return parseUnixStorageRaw(target.Host, "macos", string(raw)), nil
	case "linux":
		script := "df -kP -x tmpfs -x devtmpfs -x squashfs -x overlay 2>/dev/null | awk 'NR>1 && $2>0 && !seen[$6]++ {print \"MOUNT|\"$6\"|\"$1\"|\"$2\"|\"$3\"|\"$4}' | head -n 16\ndu_mb(){ [ -e \"$1\" ] && du -sk \"$1\" 2>/dev/null | awk '{printf \"%.1f\", $1/1024}' || echo 0; }\necho \"CACHE|ollama_kv|Ollama KV Cache|$HOME/.ollama/cache|$(du_mb \"$HOME/.ollama/cache\")|true|Temporary KV cache only (never models)\"\necho \"CACHE|go_build|Go Build Cache|$HOME/.cache/go-build|$(du_mb \"$HOME/.cache/go-build\")|true|Regenerable Go compiler cache\"\necho \"CACHE|pnpm|pnpm Store|$HOME/.local/share/pnpm/store|$(du_mb \"$HOME/.local/share/pnpm/store\")|true|Content-addressable pnpm store\"\necho \"CACHE|npm|npm Cache|$HOME/.npm/_cacache|$(du_mb \"$HOME/.npm/_cacache\")|true|Regenerable npm cache\"\nif command -v journalctl >/dev/null 2>&1; then jmb=$(journalctl --disk-usage 2>/dev/null | grep -oE '[0-9.]+[KMGT]' | head -n 1); echo \"JOURNAL=$jmb\"; fi\nif command -v docker >/dev/null 2>&1; then docker system df --format 'DOCKER|{{.Type}}|{{.Reclaimable}}' 2>/dev/null || true; fi\n"
		raw, err := nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
		if err != nil {
			return nil, fmt.Errorf("storage inspect failed on %s: %w", target.Host, err)
		}
		return parseUnixStorageRaw(target.Host, "linux", string(raw)), nil
	case "openwrt":
		script := "df -k / /overlay /tmp 2>/dev/null | awk 'NR>1 && $2>0 && !seen[$6]++ {print \"MOUNT|\"$6\"|\"$1\"|\"$2\"|\"$3\"|\"$4}'\ntmp_mb=$(du -sk /tmp 2>/dev/null | awk '{printf \"%.1f\", $1/1024}')\necho \"CACHE|openwrt_tmp|OpenWrt /tmp RAMFS|/tmp|${tmp_mb:-0}|false|Ephemeral router tmpfs (read-only inventory)\"\n"
		raw, err := nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
		if err != nil {
			return nil, fmt.Errorf("storage inspect failed on %s: %w", target.Host, err)
		}
		return parseUnixStorageRaw(target.Host, "openwrt", string(raw)), nil
	case "windows":
		return collectWindowsStorage(ctx, target)
	default:
		return nil, fmt.Errorf("unsupported host OS: %s", target.OS)
	}
}

func localDirSizeMB(ctx context.Context, path string) float64 {
	if _, err := os.Stat(path); err != nil {
		return 0
	}
	out, err := nativeCmdRunner(ctx, "du", "-sk", path)
	if err != nil {
		return 0
	}
	fields := strings.Fields(strings.TrimSpace(string(out)))
	if len(fields) == 0 {
		return 0
	}
	kb, _ := strconv.ParseFloat(fields[0], 64)
	return round1(kb / 1024.0)
}

func collectMacOSStorageLocal(ctx context.Context, host string) storageInspectResult {
	res := storageInspectResult{Host: host, OS: "macos", Mounts: []storageMountItem{}, Caches: []storageCacheItem{}}
	if out, err := nativeCmdRunner(ctx, "df", "-kP", "/"); err == nil {
		for _, line := range strings.Split(string(out), "\n")[1:] {
			f := strings.Fields(line)
			if len(f) < 6 {
				continue
			}
			tot, _ := strconv.ParseFloat(f[1], 64)
			used, _ := strconv.ParseFloat(f[2], 64)
			avail, _ := strconv.ParseFloat(f[3], 64)
			if tot > 0 {
				res.Mounts = append(res.Mounts, storageMountItem{
					Mount: f[5], FS: f[0], TotalGB: round1(tot / (1024 * 1024)),
					UsedGB: round1(used / (1024 * 1024)), AvailGB: round1(avail / (1024 * 1024)),
					UsedPct: round1(used * 100.0 / tot),
				})
			}
		}
	}
	home, _ := os.UserHomeDir()
	defs := []struct{ target, label, path, note string }{
		{"ollama_kv", "Ollama KV Cache", filepath.Join(home, ".ollama", "cache"), "Temporary KV cache only (never models)"},
		{"go_build", "Go Build Cache", filepath.Join(home, "Library", "Caches", "go-build"), "Regenerable Go compiler cache"},
		{"pnpm", "pnpm Store", filepath.Join(home, "Library", "pnpm", "store"), "Content-addressable pnpm package store"},
		{"npm", "npm Cache", filepath.Join(home, ".npm", "_cacache"), "Regenerable npm download cache"},
		{"brew", "Homebrew Cache", filepath.Join(home, "Library", "Caches", "Homebrew"), "Downloaded Homebrew bottles"},
	}
	for _, d := range defs {
		if sz := localDirSizeMB(ctx, d.path); sz > 0 {
			res.Caches = append(res.Caches, storageCacheItem{Target: d.target, Label: d.label, Path: d.path, SizeMB: sz, SafeAuto: true, Note: d.note})
		}
	}
	return res
}

func parseHumanSizeMB(s string) float64 {
	s = strings.TrimSpace(strings.Split(s, " ")[0])
	if len(s) < 2 {
		return 0
	}
	unit := strings.ToUpper(s[len(s)-1:])
	numStr := strings.TrimRight(s, "kKmMgGtTbBiI")
	v, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return 0
	}
	switch {
	case strings.Contains(strings.ToUpper(s), "T"):
		return round1(v * 1024 * 1024)
	case strings.Contains(strings.ToUpper(s), "G"):
		return round1(v * 1024)
	case strings.Contains(strings.ToUpper(s), "M"):
		return round1(v)
	case unit == "K" || strings.Contains(strings.ToUpper(s), "K"):
		return round1(v / 1024)
	default:
		return round1(v / (1024 * 1024))
	}
}

func parseUnixStorageRaw(host, osName, raw string) storageInspectResult {
	res := storageInspectResult{Host: host, OS: osName, Mounts: []storageMountItem{}, Caches: []storageCacheItem{}}
	var dockerMB float64
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(s, "MOUNT|"):
			p := strings.Split(s, "|")
			if len(p) < 6 {
				continue
			}
			tot, _ := strconv.ParseFloat(p[3], 64)
			used, _ := strconv.ParseFloat(p[4], 64)
			avail, _ := strconv.ParseFloat(p[5], 64)
			if tot > 0 {
				res.Mounts = append(res.Mounts, storageMountItem{
					Mount: p[1], FS: p[2], TotalGB: round1(tot / (1024 * 1024)),
					UsedGB: round1(used / (1024 * 1024)), AvailGB: round1(avail / (1024 * 1024)),
					UsedPct: round1(used * 100.0 / tot),
				})
			}
		case strings.HasPrefix(s, "CACHE|"):
			p := strings.SplitN(s, "|", 7)
			if len(p) < 7 {
				continue
			}
			sz, _ := strconv.ParseFloat(strings.TrimSpace(p[4]), 64)
			if sz <= 0 {
				continue
			}
			res.Caches = append(res.Caches, storageCacheItem{
				Target: p[1], Label: p[2], Path: p[3], SizeMB: round1(sz), SafeAuto: p[5] == "true", Note: p[6],
			})
		case strings.HasPrefix(s, "JOURNAL="):
			if mb := parseHumanSizeMB(strings.TrimPrefix(s, "JOURNAL=")); mb > 0 {
				res.Caches = append(res.Caches, storageCacheItem{
					Target: "journalctl", Label: "systemd Journal", Path: "/var/log/journal", SizeMB: mb, SafeAuto: true, Note: "Vacuumed safely to 200M",
				})
			}
		case strings.HasPrefix(s, "DOCKER|"):
			p := strings.Split(s, "|")
			if len(p) >= 3 && (strings.Contains(p[1], "Images") || strings.Contains(p[1], "Build Cache")) {
				dockerMB += parseHumanSizeMB(p[2])
			}
		}
	}
	if dockerMB > 0 {
		res.Caches = append(res.Caches, storageCacheItem{
			Target: "docker_dangling", Label: "Docker Dangling & Build Cache", Path: "docker system df",
			SizeMB: round1(dockerMB), SafeAuto: true, Note: "Dangling images and build cache only (never volumes)",
		})
	}
	return res
}

func collectWindowsStorage(ctx context.Context, target nativeHostTarget) (storageInspectResult, error) {
	ps := "$mounts=Get-CimInstance Win32_LogicalDisk -Filter 'DriveType=3' -ErrorAction SilentlyContinue | ForEach-Object { $t=[math]::Round($_.Size/1GB,1); $a=[math]::Round($_.FreeSpace/1GB,1); $u=[math]::Round(($_.Size-$_.FreeSpace)/1GB,1); $p=if($_.Size -gt 0){[math]::Round((($_.Size-$_.FreeSpace)/$_.Size)*100,1)}else{0}; @{mount=$_.DeviceID;fs=$_.FileSystem;totalGb=$t;usedGb=$u;availGb=$a;usedPct=$p} }; $caches=@(); function AddC($tgt,$lbl,$pth,$note){ if(Test-Path $pth){ $b=(Get-ChildItem $pth -Recurse -Force -ErrorAction SilentlyContinue | Measure-Object Length -Sum).Sum; if($b -gt 0){ $script:caches += @{target=$tgt;label=$lbl;path=$pth;sizeMb=[math]::Round($b/1MB,1);safeAuto=$true;note=$note} } } }; AddC 'ollama_kv' 'Ollama KV Cache' (Join-Path $env:USERPROFILE '.ollama\\cache') 'Temporary KV cache only'; AddC 'go_build' 'Go Build Cache' (Join-Path $env:LOCALAPPDATA 'go-build') 'Regenerable Go build cache'; AddC 'npm' 'npm Cache' (Join-Path $env:LOCALAPPDATA 'npm-cache') 'Regenerable npm cache'; @{mounts=@($mounts);caches=@($caches)}|ConvertTo-Json -Depth 4 -Compress\n"
	raw, err := runWindowsPS(ctx, target.SSHTarget, ps)
	if err != nil {
		return storageInspectResult{}, fmt.Errorf("storage inspect failed on %s: %w", target.Host, err)
	}
	var doc struct {
		Mounts []storageMountItem `json:"mounts"`
		Caches []storageCacheItem `json:"caches"`
	}
	if err := json.Unmarshal([]byte(extractJSONObject(string(raw))), &doc); err != nil {
		return storageInspectResult{}, fmt.Errorf("invalid windows storage json: %w", err)
	}
	if doc.Mounts == nil {
		doc.Mounts = []storageMountItem{}
	}
	if doc.Caches == nil {
		doc.Caches = []storageCacheItem{}
	}
	return storageInspectResult{Host: target.Host, OS: "windows", Mounts: doc.Mounts, Caches: doc.Caches}, nil
}

func (c spokeConfig) execMachineOllamaUnload(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	modelName := strings.TrimSpace(strField(args, "model"))
	if err := cp.ValidateModelName(modelName); err != nil {
		return nil, err
	}
	var out []byte
	switch target.OS {
	case "windows":
		out, err = runWindowsPS(ctx, target.SSHTarget, fmt.Sprintf("ollama stop '%s'\n", modelName))
	case "macos":
		if target.Local {
			ol := findLocalBin("/opt/homebrew/bin/ollama", "/usr/local/bin/ollama", "ollama")
			if ol == "" {
				return nil, errors.New("ollama binary not found on host")
			}
			out, err = nativeCmdRunner(ctx, ol, "stop", modelName)
		} else {
			script := fmt.Sprintf("OL=$(command -v ollama || echo /opt/homebrew/bin/ollama)\n[ -x \"$OL\" ] || { echo 'ollama not found' >&2; exit 1; }\n\"$OL\" stop '%s'\n", modelName)
			out, err = nativeSSHRunner(ctx, target.SSHTarget, "sh -s", script)
		}
	case "linux":
		out, err = runLocalOrSSH(ctx, target, fmt.Sprintf("ollama stop '%s'\n", modelName), "ollama", "stop", modelName)
	default:
		return nil, fmt.Errorf("ollama unload is not supported on %s", target.OS)
	}
	if err != nil {
		return nil, fmt.Errorf("ollama stop %s failed on %s: %w", modelName, target.Host, err)
	}
	return map[string]any{"ok": true, "host": target.Host, "os": target.OS, "model": modelName, "action": "ollama_unload", "output": trimBound(string(out), 1000)}, nil
}

func (c spokeConfig) execMachineCacheClean(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	cleanTarget := strings.ToLower(strings.TrimSpace(strField(args, "target")))
	if err := cp.ValidateCacheCleanTarget(cleanTarget); err != nil {
		return nil, err
	}
	if cleanTarget == "brew" && target.OS != "macos" {
		return nil, errors.New("brew cache clean is only supported on macOS")
	}
	if cleanTarget == "journalctl" && target.OS != "linux" {
		return nil, errors.New("journalctl vacuum is only supported on Linux")
	}
	if target.OS == "openwrt" {
		return nil, fmt.Errorf("cache target %q is not supported on openwrt", cleanTarget)
	}
	if cleanTarget == "ollama_kv" {
		if err := ensureNoActiveOllamaModels(ctx, target); err != nil {
			return nil, err
		}
	}

	var out []byte
	switch target.OS {
	case "windows":
		out, err = runWindowsCacheClean(ctx, target.SSHTarget, cleanTarget)
	case "macos":
		out, err = runMacOSCacheClean(ctx, target, cleanTarget)
	case "linux":
		out, err = runLinuxCacheClean(ctx, target, cleanTarget)
	}
	if err != nil {
		return nil, fmt.Errorf("cache clean %s failed on %s: %w", cleanTarget, target.Host, err)
	}
	return map[string]any{"ok": true, "host": target.Host, "os": target.OS, "target": cleanTarget, "output": trimBound(string(out), 1500)}, nil
}

func ensureNoActiveOllamaModels(ctx context.Context, target nativeHostTarget) error {
	var raw []byte
	var err error
	switch target.OS {
	case "windows":
		raw, err = runWindowsPS(ctx, target.SSHTarget, "if(Get-Command ollama -ErrorAction SilentlyContinue){ ollama ps }\n")
	case "macos":
		if target.Local {
			if ol := findLocalBin("/opt/homebrew/bin/ollama", "/usr/local/bin/ollama", "ollama"); ol != "" {
				raw, err = nativeCmdRunner(ctx, ol, "ps")
			}
		} else {
			raw, err = nativeSSHRunner(ctx, target.SSHTarget, "sh -s", "OL=$(command -v ollama || echo /opt/homebrew/bin/ollama); [ -x \"$OL\" ] && \"$OL\" ps || true\n")
		}
	case "linux":
		raw, err = runLocalOrSSH(ctx, target, "command -v ollama >/dev/null 2>&1 && ollama ps || true\n", "ollama", "ps")
	}
	if err == nil && len(parseOllamaPS(string(raw))) > 0 {
		return errors.New("refusing ollama_kv clean while Ollama model(s) are actively loaded; unload models first")
	}
	return nil
}

func runMacOSCacheClean(ctx context.Context, target nativeHostTarget, cleanTarget string) ([]byte, error) {
	if target.Local {
		switch cleanTarget {
		case "ollama_kv":
			home, _ := os.UserHomeDir()
			if err := os.RemoveAll(filepath.Join(home, ".ollama", "cache")); err != nil {
				return nil, err
			}
			return []byte("cleaned ~/.ollama/cache"), nil
		case "go_build":
			return nativeCmdRunner(ctx, findLocalBin("/opt/homebrew/bin/go", "/usr/local/go/bin/go", "go"), "clean", "-cache")
		case "pnpm":
			return nativeCmdRunner(ctx, findLocalBin("/opt/homebrew/bin/pnpm", "pnpm"), "store", "prune")
		case "npm":
			return nativeCmdRunner(ctx, findLocalBin("/opt/homebrew/bin/npm", "npm"), "cache", "clean", "--force")
		case "brew":
			return nativeCmdRunner(ctx, findLocalBin("/opt/homebrew/bin/brew", "brew"), "cleanup", "--prune=7")
		case "docker_dangling":
			b := findLocalBin("/opt/homebrew/bin/docker", "/usr/local/bin/docker", "docker")
			o1, err := nativeCmdRunner(ctx, b, "image", "prune", "-f")
			if err != nil {
				return o1, err
			}
			o2, err := nativeCmdRunner(ctx, b, "builder", "prune", "-f")
			return append(o1, o2...), err
		}
	}
	scripts := map[string]string{
		"ollama_kv":       "rm -rf \"$HOME/.ollama/cache\" && echo 'cleaned ~/.ollama/cache'\n",
		"go_build":        "go clean -cache && echo 'cleaned go build cache'\n",
		"pnpm":            "pnpm store prune\n",
		"npm":             "npm cache clean --force\n",
		"brew":            "BREW=$(command -v brew || echo /opt/homebrew/bin/brew); \"$BREW\" cleanup --prune=7\n",
		"docker_dangling": "docker image prune -f && docker builder prune -f\n",
	}
	return nativeSSHRunner(ctx, target.SSHTarget, "sh -s", scripts[cleanTarget])
}

func runLinuxCacheClean(ctx context.Context, target nativeHostTarget, cleanTarget string) ([]byte, error) {
	scripts := map[string]string{
		"ollama_kv":       "rm -rf \"$HOME/.ollama/cache\" && echo 'cleaned ~/.ollama/cache'\n",
		"go_build":        "go clean -cache && echo 'cleaned go build cache'\n",
		"pnpm":            "pnpm store prune\n",
		"npm":             "npm cache clean --force\n",
		"docker_dangling": "docker image prune -f && docker builder prune -f\n",
		"journalctl":      "if [ \"$(id -u)\" -eq 0 ]; then journalctl --vacuum-size=200M; else sudo -n journalctl --vacuum-size=200M; fi\n",
	}
	return nativeSSHRunner(ctx, target.SSHTarget, "sh -s", scripts[cleanTarget])
}

func runWindowsCacheClean(ctx context.Context, sshTarget, cleanTarget string) ([]byte, error) {
	scripts := map[string]string{
		"ollama_kv":       "$p=Join-Path $env:USERPROFILE '.ollama\\cache'; if(Test-Path $p){ Remove-Item -Recurse -Force $p }; 'cleaned ollama_kv'\n",
		"go_build":        "go clean -cache; 'cleaned go_build'\n",
		"pnpm":            "pnpm store prune\n",
		"npm":             "npm cache clean --force\n",
		"docker_dangling": "docker image prune -f; docker builder prune -f\n",
	}
	return runWindowsPS(ctx, sshTarget, scripts[cleanTarget])
}

func (c spokeConfig) execMachineProcessKill(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	pid, ok := intField(args, "pid")
	if !ok || pid <= 1 {
		return nil, errors.New("pid must be an integer > 1")
	}
	confirmed, ok := args["confirm"].(bool)
	if !ok || !confirmed {
		return nil, errors.New("confirm=true is required for machine.process_kill")
	}
	procName, err := lookupProcessName(ctx, target, pid)
	if err != nil || procName == "" {
		return nil, fmt.Errorf("process pid %d not found on %s", pid, target.Host)
	}
	if cp.IsCriticalProcessName(procName) {
		return nil, fmt.Errorf("killing critical process %q (pid %d) is blocked by safety guard", procName, pid)
	}
	switch target.OS {
	case "windows":
		_, err = runWindowsPS(ctx, target.SSHTarget, fmt.Sprintf("Stop-Process -Id %d -ErrorAction Stop\n", pid))
	default:
		_, err = runLocalOrSSH(ctx, target, fmt.Sprintf("kill -TERM %d\n", pid), "kill", "-TERM", strconv.Itoa(pid))
	}
	if err != nil {
		return nil, fmt.Errorf("kill pid %d failed on %s: %w", pid, target.Host, err)
	}
	return map[string]any{"ok": true, "host": target.Host, "os": target.OS, "pid": pid, "process": procName, "signal": "SIGTERM"}, nil
}

func lookupProcessName(ctx context.Context, target nativeHostTarget, pid int) (string, error) {
	var raw []byte
	var err error
	switch target.OS {
	case "windows":
		raw, err = runWindowsPS(ctx, target.SSHTarget, fmt.Sprintf("(Get-Process -Id %d -ErrorAction Stop).ProcessName\n", pid))
	case "openwrt":
		raw, err = nativeSSHRunner(ctx, target.SSHTarget, "sh -s", fmt.Sprintf("cat /proc/%d/comm 2>/dev/null\n", pid))
	default:
		raw, err = runLocalOrSSH(ctx, target, fmt.Sprintf("ps -p %d -o comm=\n", pid), "ps", "-p", strconv.Itoa(pid), "-o", "comm=")
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(strings.Split(string(raw), "\n")[0]), nil
}
