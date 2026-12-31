package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"homelab-agent/internal/model"
)

func findHomeTool(rel string) string {
	home, _ := os.UserHomeDir()
	p := filepath.Join(home, rel)
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
		return p
	}
	return ""
}

func findFnosCLI() string {
	if env := strings.TrimSpace(os.Getenv("HOMELAB_FNOS_CLI")); env != "" {
		if fi, err := os.Stat(env); err == nil && !fi.IsDir() {
			return env
		}
	}
	if p := findHomeTool("bin/fnos-cli"); p != "" {
		return p
	}
	if p, err := exec.LookPath("fnos-cli"); err == nil {
		return p
	}
	return ""
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func ptrF(v float64) *float64  { return &v }

func runFnosJSON(ctx context.Context, profile string, profiles []string, args ...string) ([]byte, error) {
	cli := findFnosCLI()
	if cli == "" {
		return nil, errors.New("fnos-cli not found")
	}
	p := strings.TrimSpace(profile)
	if len(profiles) > 0 && !slices.Contains(profiles, p) {
		return nil, fmt.Errorf("profile %q not in allowlist", p)
	}
	fullArgs := append([]string{"--profile", p, "--allow-insecure-http"}, args...)
	cmd := exec.CommandContext(ctx, cli, fullArgs...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg)
	}
	return out, nil
}

func parseFnosStorageRaw(raw map[string]any) ([]model.SpokeNASArray, []model.SpokeNASDisk) {
	var arrays []model.SpokeNASArray
	if arrList, ok := raw["array"].([]any); ok {
		for _, item := range arrList {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			fssize, _ := m["fssize"].(float64)
			frsize, _ := m["frsize"].(float64)
			used := max(0.0, fssize-frsize)
			pct := 0.0
			if fssize > 0 {
				pct = round1(used * 100.0 / fssize)
			}
			var mds []model.SpokeNASMD
			if mdList, ok := m["md"].([]any); ok {
				for _, mi := range mdList {
					mm, ok := mi.(map[string]any)
					if !ok {
						continue
					}
					rd, _ := mm["raidDisks"].(float64)
					mds = append(mds, model.SpokeNASMD{
						Name:       strField(mm, "name"),
						Level:      strField(mm, "level"),
						State:      strField(mm, "arrayState"),
						RaidDisks:  int(rd),
						SyncAction: strField(mm, "syncAction"),
					})
				}
			}
			arrays = append(arrays, model.SpokeNASArray{
				Name:       strField(m, "name"),
				Comment:    strField(m, "comment"),
				Level:      strField(m, "level"),
				Mountpoint: strField(m, "mountpoint"),
				UsedGB:     round1(used / (1024 * 1024 * 1024)),
				TotalGB:    round1(fssize / (1024 * 1024 * 1024)),
				UsedPct:    pct,
				MD:         mds,
			})
		}
	}
	var disks []model.SpokeNASDisk
	if blkList, ok := raw["block"].([]any); ok {
		for _, item := range blkList {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			sz := numField(m, "size")
			if sz <= 0 {
				sz = numField(m, "partSize")
			}
			if sz <= 0 {
				sz = numField(m, "fssizeSys")
			}
			d := model.SpokeNASDisk{
				Name:     strField(m, "name"),
				Model:    firstNonEmpty(strField(m, "modelName"), strField(m, "model")),
				Group:    strField(m, "diskGroup"),
				Firmware: strField(m, "firmwareVersion"),
				Health:   firstNonEmpty(strField(m, "health"), strField(m, "smartStatus")),
			}
			if sz > 0 {
				d.SizeGB = ptrF(round1(sz / (1024 * 1024 * 1024)))
			}
			if tc := numField(m, "temperature"); tc > 0 {
				d.TempC = ptrF(round1(tc))
			}
			disks = append(disks, d)
		}
	}
	return arrays, disks
}

func collectSingleNAS(ctx context.Context, profile string, profiles []string, probeDefs []nasHTTPProbeDef) model.SpokeNASSnapshot {
	snap := model.SpokeNASSnapshot{Profile: profile, Name: strings.ToUpper(profile), Kind: "fnos"}
	raw, err := runFnosJSON(ctx, profile, profiles, "+status")
	if err != nil {
		snap.Error = err.Error()
		return snap
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		snap.Error = "invalid +status JSON"
		return snap
	}
	snap.Online = true
	plan, _ := doc["plan"].(map[string]any)
	cpuOuter, _ := plan["cpu"].(map[string]any)
	cpu, _ := cpuOuter["cpu"].(map[string]any)
	snap.CPUModel = strField(cpu, "name")
	if busy, ok := cpu["busy"].(map[string]any); ok {
		if all, ok := busy["all"].(float64); ok {
			snap.CPUBusyPct = ptrF(round1(all))
		}
	}
	if la, ok := cpu["loadavg"].(map[string]any); ok {
		if v, ok := la["avg1min"].(float64); ok {
			snap.Load1 = ptrF(round2(v))
		}
	}
	if temps, ok := cpu["temp"].([]any); ok && len(temps) > 0 {
		if t, ok := temps[0].(float64); ok {
			snap.TempC = ptrF(round1(t))
		}
	}
	memOuter, _ := plan["memory"].(map[string]any)
	if mem, ok := memOuter["mem"].(map[string]any); ok {
		if tot := numField(mem, "total"); tot > 0 {
			snap.MemTotalGB = ptrF(round1(tot / (1024 * 1024 * 1024)))
			snap.MemUsedGB = ptrF(round1(numField(mem, "used") / (1024 * 1024 * 1024)))
		}
	}
	if sw, ok := memOuter["swap"].(map[string]any); ok {
		if tot := numField(sw, "total"); tot > 0 {
			snap.SwapTotalGB = ptrF(round1(tot / (1024 * 1024 * 1024)))
			snap.SwapUsedGB = ptrF(round1(numField(sw, "used") / (1024 * 1024 * 1024)))
		}
	}
	if st, ok := plan["storage"].(map[string]any); ok {
		snap.Arrays, snap.Disks = parseFnosStorageRaw(st)
		enrichNASDiskHealth(ctx, profile, profiles, snap.Disks)
	}
	if dk, err := execFnosDockerLs(ctx, profile, profiles); err == nil && dk.Available {
		snap.DockerAvailable = true
		snap.DockerRunning = dk.Running
		snap.DockerTotal = dk.Total
		snap.Containers = dk.Containers
	}
	snap.Services = collectNASServiceProbes(ctx, profile, snap.Containers, probeDefs)
	if appsRaw, err := runFnosJSON(ctx, profile, profiles, "app", "list"); err == nil {
		var aDoc struct {
			List []struct {
				Control struct {
					Upgrade bool `json:"upgrade"`
				} `json:"control"`
			} `json:"list"`
		}
		if json.Unmarshal(appsRaw, &aDoc) == nil {
			snap.AppsTotal = len(aDoc.List)
			for _, a := range aDoc.List {
				if a.Control.Upgrade {
					snap.AppsUpgradeable++
				}
			}
		}
	}
	return snap
}

const sshNASProbeScript = `sh -c 'echo "HOST=$(hostname)"; echo "LOAD=$(cut -d" " -f1 /proc/loadavg 2>/dev/null)"; echo "MEM=$(awk "/MemTotal|MemAvailable/{print \$1,\$2}" /proc/meminfo 2>/dev/null | tr "\n" " ")"; echo "TEMP=$(cat /sys/class/thermal/thermal_zone0/temp 2>/dev/null)"; echo "===DF==="; df -P -B1 2>/dev/null | awk "NR>1 && (\$6 ~ /^\\/data/ || \$6 ~ /^\\/vol/ || \$6 ~ /^\\/srv/ || \$6 == \"/\") {print \$1,\$2,\$3,\$6}"; echo "===DISKS==="; lsblk -dn -b -o NAME,SIZE,MODEL 2>/dev/null | grep -E "^(sd|nvme|hd)"; echo "===IO==="; awk "\$3~/^(sd[a-z]|nvme[0-9]+n[0-9]+)$/{print \$3,\$6,\$10}" /proc/diskstats 2>/dev/null; echo "===POWER==="; HP=$(command -v hdparm || echo /sbin/hdparm); if [ -x "$HP" ]; then for d in /dev/sd[a-z]; do [ -b "$d" ] || continue; st=$(sudo -n "$HP" -C "$d" 2>/dev/null | awk -F: "/drive state is/{gsub(/[ \t\r]/,\"\",\$2); print \$2}"); [ -n "$st" ] && echo "$(basename "$d") $st"; done; fi'`

func applySSHNASPowerLine(snap *model.SpokeNASSnapshot, line string) {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return
	}
	dev := strings.ToLower(strings.TrimSpace(fields[0]))
	state := strings.ToLower(strings.TrimSpace(fields[1]))
	if dev == "" || state == "" {
		return
	}
	for i := range snap.Disks {
		if strings.ToLower(snap.Disks[i].Name) == dev {
			snap.Disks[i].PowerState = state
			if state == "standby" || state == "sleeping" {
				zero := 0.0
				snap.Disks[i].ReadMBs = &zero
				snap.Disks[i].WriteMBs = &zero
			}
			return
		}
	}
}

func collectGenericSSHNAS(ctx context.Context, hostID string) model.SpokeNASSnapshot {
	snap := model.SpokeNASSnapshot{Profile: hostID, Name: strings.ToUpper(hostID), Kind: "ssh"}
	if spokePolicy.isBlocked(hostID) {
		return snap
	}
	target, _ := spokePolicy.hostTarget(hostID)
	raw, err := runCmd(ctx, "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", target, sshNASProbeScript)
	if err != nil {
		snap.Error = strings.TrimSpace(string(raw))
		return snap
	}
	snap.Online = true
	section := ""
	var memTotalKB, memAvailKB float64
	seenMount := make(map[string]bool)
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line == "===DF===" || line == "===DISKS===" || line == "===IO===" || line == "===POWER===" {
			section = line
			continue
		}
		switch section {
		case "":
			if strings.HasPrefix(line, "HOST=") {
				if h := strings.TrimSpace(strings.TrimPrefix(line, "HOST=")); h != "" {
					snap.Name = h
				}
			} else if strings.HasPrefix(line, "LOAD=") {
				if v, e := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(line, "LOAD=")), 64); e == nil && v >= 0 {
					snap.Load1 = ptrF(round2(v))
				}
			} else if strings.HasPrefix(line, "TEMP=") {
				if v, e := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(line, "TEMP=")), 64); e == nil && v > 0 {
					if v > 200 {
						v = v / 1000.0
					}
					if v > 0 && v < 120 {
						snap.TempC = ptrF(round1(v))
					}
				}
			} else if strings.HasPrefix(line, "MEM=") {
				fields := strings.Fields(strings.TrimPrefix(line, "MEM="))
				for i := 0; i+1 < len(fields); i += 2 {
					v, e := strconv.ParseFloat(fields[i+1], 64)
					if e != nil {
						continue
					}
					if strings.HasPrefix(fields[i], "MemTotal") {
						memTotalKB = v
					} else if strings.HasPrefix(fields[i], "MemAvailable") {
						memAvailKB = v
					}
				}
			}
		case "===DF===":
			fields := strings.Fields(line)
			if len(fields) < 4 {
				continue
			}
			totB, e1 := strconv.ParseFloat(fields[1], 64)
			usedB, e2 := strconv.ParseFloat(fields[2], 64)
			mp := fields[3]
			if e1 != nil || e2 != nil || totB <= 0 || seenMount[mp] {
				continue
			}
			seenMount[mp] = true
			totGB := round1(totB / (1024 * 1024 * 1024))
			usedGB := round1(usedB / (1024 * 1024 * 1024))
			if mp == "/" && totGB < 32 {
				continue // skip tiny rootfs when data pools exist
			}
			pct := round1(usedB * 100.0 / totB)
			snap.Arrays = append(snap.Arrays, model.SpokeNASArray{
				Name:       mp,
				Mountpoint: mp,
				UsedGB:     usedGB,
				TotalGB:    totGB,
				UsedPct:    pct,
			})
		case "===DISKS===":
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			szB, err := strconv.ParseFloat(fields[1], 64)
			if err != nil || szB <= 0 {
				continue
			}
			modelName := strings.ReplaceAll(strings.Join(fields[2:], " "), "_", " ")
			snap.Disks = append(snap.Disks, model.SpokeNASDisk{
				Name:   fields[0],
				Model:  strings.TrimSpace(modelName),
				SizeGB: ptrF(round1(szB / (1024 * 1024 * 1024))),
			})
		case "===IO===":
			fields := strings.Fields(line)
			if len(fields) < 3 {
				continue
			}
			rSec, e1 := strconv.ParseUint(fields[1], 10, 64)
			wSec, e2 := strconv.ParseUint(fields[2], 10, 64)
			if e1 == nil && e2 == nil {
				dev := strings.ToLower(fields[0])
				if rMB, wMB, ok := globalDiskIOTracker.record(hostID, dev, rSec*512, wSec*512); ok {
					for i := range snap.Disks {
						if strings.ToLower(snap.Disks[i].Name) == dev {
							snap.Disks[i].ReadMBs = ptrF(rMB)
							snap.Disks[i].WriteMBs = ptrF(wMB)
							break
						}
					}
				}
			}
		case "===POWER===":
			applySSHNASPowerLine(&snap, line)
		}
	}
	if memTotalKB > 0 {
		tot := round1(memTotalKB / (1024 * 1024))
		snap.MemTotalGB = ptrF(tot)
		if memAvailKB > 0 && memAvailKB <= memTotalKB {
			snap.MemUsedGB = ptrF(round1((memTotalKB - memAvailKB) / (1024 * 1024)))
		}
	}
	return snap
}

func collectAllNAS(ctx context.Context, profiles []string, sshHosts []string, probeDefs []nasHTTPProbeDef) []model.SpokeNASSnapshot {
	var fnosProfs []string
	if findFnosCLI() != "" {
		fnosProfs = profiles
	}
	total := len(fnosProfs) + len(sshHosts)
	if total == 0 {
		return nil
	}
	out := make([]model.SpokeNASSnapshot, total)
	var wg sync.WaitGroup
	for i, p := range fnosProfs {
		wg.Add(1)
		go func(idx int, prof string) {
			defer recoverTask("nas." + prof)
			defer wg.Done()
			out[idx] = collectSingleNAS(ctx, prof, profiles, probeDefs)
		}(i, p)
	}
	for i, h := range sshHosts {
		wg.Add(1)
		go func(idx int, hostID string) {
			defer recoverTask("nas.ssh." + hostID)
			defer wg.Done()
			out[idx] = collectGenericSSHNAS(ctx, hostID)
		}(len(fnosProfs)+i, h)
	}
	wg.Wait()
	return out
}

type dockerLsResult struct {
	Profile    string                    `json:"profile"`
	Available  bool                      `json:"available"`
	Reason     string                    `json:"reason,omitempty"`
	Total      int                       `json:"total,omitempty"`
	Running    int                       `json:"running,omitempty"`
	Containers []model.SpokeNASContainer `json:"containers"`
}

func execFnosDockerLs(ctx context.Context, profile string, profiles []string) (dockerLsResult, error) {
	raw, err := runFnosJSON(ctx, profile, profiles, "docker", "container", "ls")
	if err != nil {
		if strings.Contains(err.Error(), "266240") || strings.Contains(strings.ToLower(err.Error()), "dockermgr") {
			return dockerLsResult{Profile: profile, Available: false, Reason: "fnOS Docker manager not enabled", Containers: []model.SpokeNASContainer{}}, nil
		}
		return dockerLsResult{}, err
	}
	var items []map[string]any
	if json.Unmarshal(raw, &items) != nil {
		var wrap map[string]any
		if json.Unmarshal(raw, &wrap) == nil {
			if l, ok := wrap["list"].([]any); ok {
				for _, x := range l {
					if m, ok := x.(map[string]any); ok {
						items = append(items, m)
					}
				}
			}
		}
	}
	containers := make([]model.SpokeNASContainer, 0, len(items))
	running := 0
	for _, c := range items {
		name := strings.TrimPrefix(strField(c, "Name"), "/")
		if names, ok := c["Names"].([]any); ok && len(names) > 0 {
			if s, ok := names[0].(string); ok {
				name = strings.TrimPrefix(s, "/")
			}
		}
		id := strField(c, "Id")
		if len(id) > 12 {
			id = id[:12]
		}
		var ports []string
		if plist, ok := c["Ports"].([]any); ok {
			for _, pi := range plist {
				if pm, ok := pi.(map[string]any); ok {
					pub := int(numField(pm, "PublicPort"))
					priv := int(numField(pm, "PrivatePort"))
					if pub > 0 {
						ports = append(ports, fmt.Sprintf("%d->%d/%s", pub, priv, firstNonEmpty(strField(pm, "Type"), "tcp")))
					}
				}
			}
		}
		state := strField(c, "State")
		if state == "running" {
			running++
		}
		containers = append(containers, model.SpokeNASContainer{
			ID: id, Name: name, Image: strField(c, "Image"), State: state,
			Status: strField(c, "Status"), Project: strField(c, "Project"), Ports: ports,
		})
	}
	return dockerLsResult{Profile: profile, Available: true, Total: len(containers), Running: running, Containers: containers}, nil
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}

func numField(m map[string]any, key string) float64 {
	if m == nil {
		return 0
	}
	f, _ := m[key].(float64)
	return f
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
