package main

import (
	"context"
	"strconv"
	"strings"
)

const macOSMemorySSHScript = `echo "MEMBYTES=$(/usr/sbin/sysctl -n hw.memsize 2>/dev/null)"
echo "SWAP=$(/usr/sbin/sysctl -n vm.swapusage 2>/dev/null)"
vm_stat 2>/dev/null | sed 's/^/VM:/'
echo '---TOPMEM---'
/usr/bin/top -l 1 -o mem -n 16 -stats pid,mem,command 2>/dev/null || true
echo '---PSARGS---'
ps -ww -Ao pid=,args= 2>/dev/null || true
echo '---PROCS---'
ps -ww -Ao pid=,rss=,pmem=,args= -m 2>/dev/null | head -n 12
echo '---OLLAMA---'
OL=$(command -v ollama || echo /opt/homebrew/bin/ollama)
[ -x "$OL" ] && "$OL" ps 2>/dev/null || true
`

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
	b.WriteString("---TOPMEM---\n")
	if out, err := nativeCmdRunner(ctx, "/usr/bin/top", "-l", "1", "-o", "mem", "-n", "16", "-stats", "pid,mem,command"); err == nil {
		b.WriteString(string(out) + "\n")
	}
	b.WriteString("---PSARGS---\n")
	if out, err := nativeCmdRunner(ctx, "ps", "-ww", "-Ao", "pid=,args="); err == nil {
		b.WriteString(string(out) + "\n")
	}
	b.WriteString("---PROCS---\n")
	if out, err := nativeCmdRunner(ctx, "ps", "-ww", "-Ao", "pid=,rss=,pmem=,args=", "-m"); err == nil {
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

func extractRawSection(raw, marker string, nextMarkers ...string) string {
	_, rest, ok := strings.Cut(raw, marker)
	if !ok {
		return ""
	}
	end := len(rest)
	for _, nm := range nextMarkers {
		if idx := strings.Index(rest, nm); idx >= 0 && idx < end {
			end = idx
		}
	}
	return rest[:end]
}

func parseMacOSMemoryRaw(host, raw string) memoryInspectResult {
	res := memoryInspectResult{Host: host, OS: "macos", TopMemProcs: []memProcItem{}, OllamaLoaded: []ollamaLoadedItem{}}
	mainSec := raw
	for _, marker := range []string{"---TOPMEM---", "---PSARGS---", "---PROCS---", "---OLLAMA---"} {
		if idx := strings.Index(mainSec, marker); idx >= 0 {
			mainSec = mainSec[:idx]
		}
	}
	topMemSec := extractRawSection(raw, "---TOPMEM---", "---PSARGS---", "---PROCS---", "---OLLAMA---")
	psArgsSec := extractRawSection(raw, "---PSARGS---", "---PROCS---", "---OLLAMA---")
	procsSec := extractRawSection(raw, "---PROCS---", "---OLLAMA---")
	ollamaSec := extractRawSection(raw, "---OLLAMA---")

	var pageSize float64 = 16384
	var active, anonymous, purgeable, wired, compressed, fileBacked float64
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
			case "Anonymous pages":
				anonymous = n
			case "Pages purgeable":
				purgeable = n
			case "Pages wired down":
				wired = n
			case "Pages occupied by compressor":
				compressed = n
			case "File-backed pages":
				fileBacked = n
			}
		}
	}

	gb := 1024.0 * 1024.0 * 1024.0
	res.WiredGB = round2(wired * pageSize / gb)
	res.CompressedGB = round2(compressed * pageSize / gb)
	if anonymous > 0 {
		// Apple Activity Monitor exact disjoint formula (avoids double-counting file-backed cache inside active pages):
		// App = Anonymous - Purgeable; Wired = Wired down; Compressed = Compressor; Cached = File-backed + Purgeable.
		app := max(0.0, anonymous-purgeable)
		res.CacheGB = round2((fileBacked + purgeable) * pageSize / gb)
		res.UsedGB = round2((app + wired + compressed) * pageSize / gb)
	} else {
		res.CacheGB = round2(fileBacked * pageSize / gb)
		res.UsedGB = round2((active + wired + compressed) * pageSize / gb)
	}
	if res.TotalGB > 0 {
		res.AvailGB = round2(max(0.0, res.TotalGB-res.UsedGB))
	}

	if topProcs := parseMacOSTopMem(topMemSec, parsePSArgsMap(psArgsSec), res.TotalGB); len(topProcs) > 0 {
		res.TopMemProcs = topProcs
	} else {
		res.TopMemProcs = parseMemProcs(procsSec, res.TotalGB)
	}
	res.OllamaLoaded = parseOllamaPS(ollamaSec)
	res.Pressure = computeMemoryPressure(&res)
	return res
}

func parsePSArgsMap(raw string) map[int]string {
	m := map[int]string{}
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		pidStr, args, ok := strings.Cut(s, " ")
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(pidStr))
		if err != nil || pid <= 0 {
			continue
		}
		args = strings.TrimSpace(args)
		if args != "" {
			m[pid] = args
		}
	}
	return m
}

func parseTopMemMB(tok string) float64 {
	s := strings.ToUpper(strings.TrimRight(strings.TrimSpace(tok), "+-"))
	if s == "" {
		return 0
	}
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "T"):
		mult = 1024 * 1024
		s = strings.TrimSuffix(s, "T")
	case strings.HasSuffix(s, "G"):
		mult = 1024
		s = strings.TrimSuffix(s, "G")
	case strings.HasSuffix(s, "M"):
		mult = 1
		s = strings.TrimSuffix(s, "M")
	case strings.HasSuffix(s, "K"):
		mult = 1.0 / 1024.0
		s = strings.TrimSuffix(s, "K")
	case strings.HasSuffix(s, "B"):
		mult = 1.0 / (1024.0 * 1024.0)
		s = strings.TrimSuffix(s, "B")
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0
	}
	return round1(v * mult)
}

func deriveMacProcName(topCmd, fullArgs string) string {
	args := strings.TrimSpace(fullArgs)
	if args != "" {
		if idx := strings.Index(args, "/Contents/MacOS/"); idx >= 0 {
			after := args[idx+len("/Contents/MacOS/"):]
			if cut := strings.Index(after, " -"); cut > 0 {
				after = after[:cut]
			}
			if slash := strings.LastIndexByte(after, '/'); slash >= 0 && slash+1 < len(after) {
				after = after[slash+1:]
			}
			if name := strings.TrimSpace(after); name != "" {
				return trimBound(name, 64)
			}
		}
		first := strings.Fields(args)[0]
		if slash := strings.LastIndexByte(first, '/'); slash >= 0 && slash+1 < len(first) {
			first = first[slash+1:]
		}
		if first != "" {
			return trimBound(first, 64)
		}
	}
	return trimBound(strings.TrimSpace(topCmd), 64)
}

func parseMacOSTopMem(raw string, argsByPID map[int]string, totalGB float64) []memProcItem {
	out := []memProcItem{}
	inTable := false
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n") {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		if !inTable {
			f := strings.Fields(s)
			if len(f) >= 3 && strings.EqualFold(f[0], "PID") && strings.EqualFold(f[1], "MEM") {
				inTable = true
			}
			continue
		}
		f := strings.Fields(s)
		if len(f) < 3 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil || pid <= 0 {
			continue
		}
		rssMB := parseTopMemMB(f[1])
		if rssMB <= 0 {
			continue
		}
		topCmd := strings.Join(f[2:], " ")
		fullArgs := argsByPID[pid]
		name := deriveMacProcName(topCmd, fullArgs)
		cmd := trimBound(fullArgs, 240)
		if cmd == "" {
			cmd = trimBound(topCmd, 240)
		}
		pct := 0.0
		if totalGB > 0 {
			pct = round1((rssMB / (totalGB * 1024.0)) * 100.0)
		}
		out = append(out, memProcItem{PID: pid, Name: name, RSSMB: rssMB, MemPct: pct, Cmd: cmd})
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func parseMacSwapUsage(s string, res *memoryInspectResult) {
	fields := strings.Fields(s)
	parseGB := func(tok string) float64 {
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
			res.SwapTotalGB = round2(parseGB(fields[i+2]))
		}
		if fields[i] == "used" && fields[i+1] == "=" {
			res.SwapUsedGB = round2(parseGB(fields[i+2]))
		}
	}
}
