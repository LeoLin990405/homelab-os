package main

import (
	"strings"

	"homelab-agent/internal/model"
)

type nasProfileTrack struct {
	lastOnlineSource string
	offlineStreak    int
}

func updateNASTrackFromSnapshot(source string, cur []model.SpokeNASSnapshot, track map[string]nasProfileTrack) {
	if track == nil {
		return
	}
	src := strings.ToLower(strings.TrimSpace(source))
	for _, c := range cur {
		k := strings.ToLower(strings.TrimSpace(c.Profile))
		if k == "" {
			continue
		}
		if c.Online {
			track[k] = nasProfileTrack{lastOnlineSource: src, offlineStreak: 0}
		} else {
			tr := track[k]
			tr.offlineStreak++
			track[k] = tr
		}
	}
}

func mergeNASSnapshots(prev, cur []model.SpokeNASSnapshot) []model.SpokeNASSnapshot {
	return mergeNASSnapshotsWithTrack("", prev, cur, nil)
}

func mergeNASSnapshotsWithTrack(source string, prev, cur []model.SpokeNASSnapshot, track map[string]nasProfileTrack) []model.SpokeNASSnapshot {
	if len(cur) == 0 {
		return prev
	}
	if len(prev) == 0 {
		updateNASTrackFromSnapshot(source, cur, track)
		return cur
	}
	// Union prev ∪ cur by profile so a partial spoke (e.g. m4a without fnos-cli) never erases
	// fnOS NAS nodes (flash/ha500/gen8) reported by another spoke (m5), while consecutive offline
	// reports from the SAME spoke (>=2) expire stale online status (HL-09).
	src := strings.ToLower(strings.TrimSpace(source))
	byProf := make(map[string]model.SpokeNASSnapshot, len(prev)+len(cur))
	order := make([]string, 0, len(prev)+len(cur))
	for _, p := range prev {
		k := strings.ToLower(strings.TrimSpace(p.Profile))
		if k == "" {
			continue
		}
		byProf[k] = p
		order = append(order, k)
	}
	for _, c := range cur {
		k := strings.ToLower(strings.TrimSpace(c.Profile))
		if k == "" {
			continue
		}
		if existing, exists := byProf[k]; exists {
			if c.Online {
				if track != nil {
					track[k] = nasProfileTrack{lastOnlineSource: src, offlineStreak: 0}
				}
				byProf[k] = c
				continue
			}
			if !c.Online && existing.Online {
				if track != nil {
					tr := track[k]
					sameOwner := tr.lastOnlineSource == "" || src == "" || strings.EqualFold(tr.lastOnlineSource, src)
					if sameOwner {
						tr.offlineStreak++
						track[k] = tr
						if tr.offlineStreak >= 2 {
							byProf[k] = c
						}
					}
				}
				continue
			}
			byProf[k] = c
		} else {
			if track != nil && c.Online {
				track[k] = nasProfileTrack{lastOnlineSource: src, offlineStreak: 0}
			}
			order = append(order, k)
			byProf[k] = c
		}
	}
	out := make([]model.SpokeNASSnapshot, 0, len(order))
	for _, k := range order {
		out = append(out, byProf[k])
	}
	return out
}

func mergeKnowledgeSnapshot(prev, cur *model.SpokeKnowledgeSnapshot) *model.SpokeKnowledgeSnapshot {
	if cur == nil {
		return prev
	}
	if prev == nil {
		return cur
	}
	merged := *cur
	if merged.QMD == nil || !merged.QMD.Available {
		if prev.QMD != nil && prev.QMD.Available {
			merged.QMD = prev.QMD
		}
	}
	if merged.Qdrant == nil || !merged.Qdrant.Online {
		if prev.Qdrant != nil && prev.Qdrant.Online {
			merged.Qdrant = prev.Qdrant
		}
	}
	if merged.LanceDB == nil {
		merged.LanceDB = prev.LanceDB
	}
	if merged.VectorWorkflow == nil {
		merged.VectorWorkflow = prev.VectorWorkflow
	}
	if prev.Memfw != nil && prev.Memfw.Memories > 0 {
		if merged.Memfw == nil || merged.Memfw.Memories == 0 {
			cp := *prev.Memfw
			if merged.Memfw != nil && merged.Memfw.AuthoritativeRows > 0 {
				cp.AuthoritativeRows = merged.Memfw.AuthoritativeRows
			}
			merged.Memfw = &cp
		}
	}
	return &merged
}

func allTaggedFleetNodesOffline(nodes []FleetNodeTelemetry, tag string) bool {
	matched := 0
	for _, n := range nodes {
		for _, t := range n.Tags {
			if strings.EqualFold(strings.TrimSpace(t), tag) {
				matched++
				if n.Online {
					return false
				}
				break
			}
		}
	}
	return matched > 0
}

func updateK3sTrackFromSnapshot(source string, cur *model.SpokeK3sSnapshot, track *nasProfileTrack) {
	if track == nil || cur == nil {
		return
	}
	src := strings.ToLower(strings.TrimSpace(source))
	if cur.Online {
		*track = nasProfileTrack{lastOnlineSource: src, offlineStreak: 0}
	} else {
		track.offlineStreak++
	}
}

func mergeK3sSnapshotWithTrack(source string, prev, cur *model.SpokeK3sSnapshot, track *nasProfileTrack, allFleetOffline bool) *model.SpokeK3sSnapshot {
	if cur == nil {
		if allFleetOffline && prev != nil && prev.Online {
			if track != nil {
				track.offlineStreak++
			}
			return &model.SpokeK3sSnapshot{Online: false, NodeCount: prev.NodeCount, Error: "all k3s nodes standby/offline"}
		}
		return prev
	}
	src := strings.ToLower(strings.TrimSpace(source))
	if cur.Online {
		if track != nil {
			*track = nasProfileTrack{lastOnlineSource: src, offlineStreak: 0}
		}
		return cur
	}
	if prev == nil || !prev.Online {
		return cur
	}
	if allFleetOffline {
		if track != nil {
			track.offlineStreak++
		}
		if cur.NodeCount == 0 && prev.NodeCount > 0 {
			cp := *cur
			cp.NodeCount = prev.NodeCount
			return &cp
		}
		return cur
	}
	if track != nil {
		sameOwner := track.lastOnlineSource == "" || src == "" || strings.EqualFold(track.lastOnlineSource, src)
		track.offlineStreak++
		threshold := 2
		if !sameOwner {
			threshold = 3
		}
		if track.offlineStreak >= threshold {
			if cur.NodeCount == 0 && prev.NodeCount > 0 {
				cp := *cur
				cp.NodeCount = prev.NodeCount
				return &cp
			}
			return cur
		}
	}
	return prev
}

func updateStorageTrackFromSnapshot(source string, cur []model.SpokeStorageTier, track map[string]nasProfileTrack) {
	if track == nil {
		return
	}
	src := strings.ToLower(strings.TrimSpace(source))
	for _, c := range cur {
		k := strings.ToLower(strings.TrimSpace(c.ID))
		if k == "" {
			continue
		}
		if c.Online {
			track[k] = nasProfileTrack{lastOnlineSource: src, offlineStreak: 0}
		} else {
			tr := track[k]
			tr.offlineStreak++
			track[k] = tr
		}
	}
}

func mergeStorageTiers(prev, cur []model.SpokeStorageTier) []model.SpokeStorageTier {
	return mergeStorageTiersWithTrack("", prev, cur, nil)
}

func mergeStorageTiersWithTrack(source string, prev, cur []model.SpokeStorageTier, track map[string]nasProfileTrack) []model.SpokeStorageTier {
	if len(cur) == 0 {
		return prev
	}
	if len(prev) == 0 {
		updateStorageTrackFromSnapshot(source, cur, track)
		return cur
	}
	src := strings.ToLower(strings.TrimSpace(source))
	prevByID := make(map[string]model.SpokeStorageTier, len(prev))
	for _, p := range prev {
		prevByID[strings.ToLower(p.ID)] = p
	}
	out := make([]model.SpokeStorageTier, len(cur))
	for i, c := range cur {
		k := strings.ToLower(strings.TrimSpace(c.ID))
		if c.Online {
			if track != nil && k != "" {
				track[k] = nasProfileTrack{lastOnlineSource: src, offlineStreak: 0}
			}
			out[i] = c
			continue
		}
		if p, ok := prevByID[k]; ok && p.Online {
			if track != nil && k != "" {
				tr := track[k]
				sameOwner := tr.lastOnlineSource == "" || src == "" || strings.EqualFold(tr.lastOnlineSource, src)
				if sameOwner {
					tr.offlineStreak++
					track[k] = tr
					if tr.offlineStreak >= 2 {
						out[i] = c
						continue
					}
				}
			}
			out[i] = p
			continue
		}
		out[i] = c
	}
	return out
}

func updateOpsTrackFromSnapshot(source string, cur []model.SpokeOpsHost, track map[string]nasProfileTrack) {
	if track == nil {
		return
	}
	src := strings.ToLower(strings.TrimSpace(source))
	for _, c := range cur {
		k := strings.ToLower(strings.TrimSpace(c.Host))
		if k == "" {
			continue
		}
		if c.SSHOk {
			track[k] = nasProfileTrack{lastOnlineSource: src, offlineStreak: 0}
		} else {
			tr := track[k]
			tr.offlineStreak++
			track[k] = tr
		}
	}
}

func mergeOpsSnapshots(prev, cur []model.SpokeOpsHost) []model.SpokeOpsHost {
	return mergeOpsSnapshotsWithTrack("", prev, cur, nil)
}

func mergeOpsSnapshotsWithTrack(source string, prev, cur []model.SpokeOpsHost, track map[string]nasProfileTrack) []model.SpokeOpsHost {
	if len(cur) == 0 {
		return prev
	}
	if len(prev) == 0 {
		updateOpsTrackFromSnapshot(source, cur, track)
		return cur
	}
	src := strings.ToLower(strings.TrimSpace(source))
	prevByHost := make(map[string]model.SpokeOpsHost, len(prev))
	for _, p := range prev {
		prevByHost[strings.ToLower(p.Host)] = p
	}
	out := make([]model.SpokeOpsHost, len(cur))
	for i, c := range cur {
		k := strings.ToLower(strings.TrimSpace(c.Host))
		if c.SSHOk {
			if track != nil && k != "" {
				track[k] = nasProfileTrack{lastOnlineSource: src, offlineStreak: 0}
			}
			out[i] = c
			continue
		}
		if p, ok := prevByHost[k]; ok && p.SSHOk {
			if track != nil && k != "" {
				tr := track[k]
				sameOwner := tr.lastOnlineSource == "" || src == "" || strings.EqualFold(tr.lastOnlineSource, src)
				tr.offlineStreak++
				track[k] = tr
				threshold := 2
				if !sameOwner {
					threshold = 3
				}
				if tr.offlineStreak >= threshold {
					out[i] = c
					continue
				}
			}
			out[i] = p
			continue
		}
		out[i] = c
	}
	return out
}

func mergeHostDetails(prev, cur []model.SpokeHostDetail) []model.SpokeHostDetail {
	if len(cur) == 0 {
		return prev
	}
	if len(prev) == 0 {
		return cur
	}
	byID := make(map[string]model.SpokeHostDetail, len(prev)+len(cur))
	order := make([]string, 0, len(prev)+len(cur))
	for _, p := range prev {
		k := strings.ToLower(p.HostID)
		if k == "" {
			continue
		}
		byID[k] = p
		order = append(order, k)
	}
	for _, c := range cur {
		k := strings.ToLower(c.HostID)
		if k == "" {
			continue
		}
		if _, exists := byID[k]; !exists {
			order = append(order, k)
		}
		byID[k] = c
	}
	out := make([]model.SpokeHostDetail, 0, len(order))
	for _, k := range order {
		out = append(out, byID[k])
	}
	return out
}

func enrichFleetNodesFromSpoke(nodes []FleetNodeTelemetry, spoke *model.SpokeSnapshot) []FleetNodeTelemetry {
	if len(nodes) == 0 || spoke == nil || spoke.Stale {
		return nodes
	}
	hostsByID := make(map[string]model.SpokeHostDetail, len(spoke.Hosts))
	for _, h := range spoke.Hosts {
		k := strings.ToLower(strings.TrimSpace(h.HostID))
		if k != "" {
			hostsByID[k] = h
		}
	}
	thermalByID := make(map[string]model.SpokeThermalHost, len(spoke.Thermal)*2)
	for _, th := range spoke.Thermal {
		k := strings.ToLower(strings.TrimSpace(th.Host))
		if k == "" {
			continue
		}
		thermalByID[k] = th
		if trimmed := strings.TrimSuffix(k, "-direct"); trimmed != k {
			thermalByID[trimmed] = th
		}
	}

	out := make([]FleetNodeTelemetry, len(nodes))
	for i, n := range nodes {
		id := strings.ToLower(strings.TrimSpace(n.ID))
		hostOS := ""
		if h, ok := hostsByID[id]; ok {
			hostOS = h.OS
			if n.OS == "" && h.OS != "" {
				n.OS = h.OS
			}
			if n.Load1 == nil && h.Load1 > 0 {
				v := round2(h.Load1)
				n.Load1 = &v
			}
			// Prefer real Windows host RAM over WSL2 virtual RAM if Windows probe reported it.
			if h.MemTotalGB > 0 && (n.MemTotalGB == nil || (strings.EqualFold(h.OS, "Windows") && *n.MemTotalGB < h.MemTotalGB)) {
				tot := round1(h.MemTotalGB)
				n.MemTotalGB = &tot
				if h.MemUsedGB > 0 {
					used := round1(h.MemUsedGB)
					n.MemUsedGB = &used
				}
			}
			if h.DiskTotalGB > 0 && (n.DiskTotalGB == nil || strings.EqualFold(h.OS, "Windows")) {
				tot := round1(h.DiskTotalGB)
				used := round1(h.DiskUsedGB)
				n.DiskTotalGB = &tot
				n.DiskUsedGB = &used
				if len(n.Volumes) == 0 || strings.EqualFold(h.OS, "Windows") {
					pct := h.DiskPct
					if pct <= 0 && tot > 0 {
						pct = round1(used * 100.0 / tot)
					}
					mountName := "/"
					if strings.EqualFold(h.OS, "Windows") {
						mountName = "C:"
					}
					n.Volumes = []model.FleetVolumeTelemetry{{
						Mount:   mountName,
						UsedGB:  used,
						TotalGB: tot,
						UsedPct: pct,
					}}
				}
			}
			if n.UptimeSec == 0 && h.UptimeSec > 0 {
				n.UptimeSec = h.UptimeSec
			}
			if len(n.Services) == 0 && len(h.Services) > 0 {
				svcs := make([]model.FleetServiceStatus, 0, len(h.Services))
				for _, s := range h.Services {
					st := "active"
					if s.State == "error" || s.State == "failed" {
						st = "failed"
					} else if s.State == "stopped" {
						st = "inactive"
					}
					svcs = append(svcs, model.FleetServiceStatus{
						Name:   s.Name,
						State:  st,
						Kind:   s.Kind,
						Source: "spoke",
					})
				}
				n.Services = svcs
			}
		}
		if th, ok := thermalByID[id]; ok {
			// For Apple Silicon Macs, report sustained CPUAvgC as TempC and CPUMaxC as MaxTempC
			// so transient single-core bursts don't mask sustained package temperature.
			isMac := isMacOSString(n.OS) || isMacOSString(hostOS) || strings.Contains(strings.ToLower(th.Driver), "applesmc")
			if n.TempC == nil {
				if isMac && th.CPUAvgC != nil {
					v := round1(*th.CPUAvgC)
					n.TempC = &v
				} else if th.CPUMaxC != nil {
					v := round1(*th.CPUMaxC)
					n.TempC = &v
				}
			}
			if n.MaxTempC == nil && th.CPUMaxC != nil {
				v := round1(*th.CPUMaxC)
				n.MaxTempC = &v
			}
		}
		out[i] = n
	}
	return out
}
