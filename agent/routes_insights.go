package main

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/httpx"
	"homelab-agent/internal/model"
)

type SmartInsightAction struct {
	Label  string         `json:"label"`
	Action string         `json:"action"`
	Args   map[string]any `json:"args,omitempty"`
}

type SmartInsightItem struct {
	ID       string              `json:"id"`
	Severity string              `json:"severity"` // "critical" | "warn" | "info"
	Category string              `json:"category"` // "thermal" | "node" | "storage" | "k3s" | "vps" | "ops" | "knowledge"
	NodeID   string              `json:"nodeId,omitempty"`
	Title    string              `json:"title"`
	Summary  string              `json:"summary"`
	Cause    string              `json:"cause,omitempty"`
	Action   *SmartInsightAction `json:"action,omitempty"`
}

type LiveInsightsResponse struct {
	GeneratedAt int64              `json:"generatedAt"`
	HealthScore int                `json:"healthScore"`
	StatusLabel string             `json:"statusLabel"`
	Summary     string             `json:"summary"`
	Items       []SmartInsightItem `json:"items"`
}

func formatTopProcessCause(h *model.SpokeHostDetail) string {
	if h == nil || len(h.TopProcs) == 0 {
		return ""
	}
	var parts []string
	for _, p := range h.TopProcs {
		if p.CPUPct < 12 && len(parts) > 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %.0f%%", p.Name, p.CPUPct))
		if len(parts) >= 3 {
			break
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "高负载进程: " + strings.Join(parts, " · ")
}

func evaluateNodeThermalInsight(
	n FleetNodeTelemetry,
	th model.SpokeThermalHost,
	hasTh bool,
	hd *model.SpokeHostDetail,
) (*SmartInsightItem, int) {
	hdOS := ""
	if hd != nil {
		hdOS = hd.OS
	}
	isMac := isMacOSString(n.OS) || isMacOSString(hdOS) || (hasTh && strings.Contains(strings.ToLower(th.Driver), "applesmc"))
	if isMac {
		avgT := n.TempC
		if hasTh && th.CPUAvgC != nil {
			avgT = th.CPUAvgC
		}
		hardTrig := hasTh && th.HardGuard == "triggered"
		if !hardTrig && (avgT == nil || *avgT < 82) {
			return nil, 0
		}
		sev, pen := "warn", 6
		if avgT != nil && *avgT >= 90 {
			sev, pen = "critical", 12
		}
		var detailParts []string
		if avgT != nil {
			detailParts = append(detailParts, fmt.Sprintf("芯片均值 %.0f°C", *avgT))
		}
		if hasTh && th.CPUMaxC != nil {
			detailParts = append(detailParts, fmt.Sprintf("峰值 %.0f°C", *th.CPUMaxC))
		}
		if hasTh && th.BatteryMaxC != nil {
			detailParts = append(detailParts, fmt.Sprintf("机身/电池 %.0f°C", *th.BatteryMaxC))
		}
		if hasTh && th.FanRPM != nil {
			detailParts = append(detailParts, fmt.Sprintf("风扇 %d RPM", *th.FanRPM))
		}
		return &SmartInsightItem{
			ID:       "thermal-" + n.ID,
			Severity: sev,
			Category: "thermal",
			NodeID:   n.ID,
			Title:    fmt.Sprintf("%s 芯片高温负载", n.Name),
			Summary:  strings.Join(detailParts, " · "),
			Cause:    formatTopProcessCause(hd),
			Action: &SmartInsightAction{
				Label: "一键强冷 (30m)", Action: "thermal.fan_control",
				Args: map[string]any{"host": n.ID, "mode": "boost", "ttlMin": 30},
			},
		}, pen
	}

	hot := n.TempC
	if hot == nil {
		hot = n.MaxTempC
	}
	if hot == nil || *hot < 72 {
		return nil, 0
	}
	sev, pen := "warn", 5
	if *hot >= 82 {
		sev, pen = "critical", 12
	}
	return &SmartInsightItem{
		ID:       "thermal-" + n.ID,
		Severity: sev,
		Category: "thermal",
		NodeID:   n.ID,
		Title:    fmt.Sprintf("%s 温度偏高 %.0f°C", n.Name, *hot),
		Summary:  fmt.Sprintf("服务器节点实测 %.1f°C", *hot),
		Cause:    formatTopProcessCause(hd),
		Action: &SmartInsightAction{
			Label: "温控诊断", Action: "thermal.diagnose",
			Args: map[string]any{"host": n.ID},
		},
	}, pen
}

func evaluateFleetNodeInsights(
	fleet []FleetNodeTelemetry,
	hostsByID map[string]*model.SpokeHostDetail,
	thermalByID map[string]model.SpokeThermalHost,
) ([]SmartInsightItem, int, int, int) {
	var items []SmartInsightItem
	penalty, onlineCount, standbyCount := 0, 0, 0
	for _, n := range fleet {
		lowID := strings.ToLower(n.ID)
		if !n.Online {
			if n.PowerMode == "on-demand" {
				standbyCount++
				continue
			}
			penalty += 18
			desc := strings.TrimSpace(n.Role)
			if desc == "" {
				desc = strings.TrimSpace(n.Group)
			}
			if desc == "" {
				desc = n.Host
			}
			it := SmartInsightItem{
				ID:       "offline-" + n.ID,
				Severity: "critical",
				Category: "node",
				NodeID:   n.ID,
				Title:    fmt.Sprintf("%s 离线", n.Name),
				Summary:  fmt.Sprintf("常驻节点 %s 无法连通", desc),
			}
			if n.MAC != "" {
				it.Action = &SmartInsightAction{
					Label: "WoL 唤醒", Action: "machine.wake",
					Args: map[string]any{"mac": n.MAC, "nodeId": n.ID},
				}
			}
			items = append(items, it)
			continue
		}
		onlineCount++

		th, hasTh := thermalByID[lowID]
		if it, pen := evaluateNodeThermalInsight(n, th, hasTh, hostsByID[lowID]); it != nil {
			items = append(items, *it)
			penalty += pen
		}
		if n.FailedUnits > 0 {
			penalty += 6
			items = append(items, SmartInsightItem{
				ID:       "units-" + n.ID,
				Severity: "warn",
				Category: "node",
				NodeID:   n.ID,
				Title:    fmt.Sprintf("%s 存在 %d 个失败服务", n.Name, n.FailedUnits),
				Summary:  "systemd 检测到 failed 单元，建议拉取服务详情排查",
				Action: &SmartInsightAction{
					Label: "深度抓取服务", Action: "machine.services",
					Args: map[string]any{"host": n.ID, "addr": n.Host},
				},
			})
		}
		for _, v := range n.Volumes {
			if v.UsedPct >= 85 {
				sev, pen := "warn", 4
				if v.UsedPct >= 92 {
					sev, pen = "critical", 10
				}
				penalty += pen
				items = append(items, SmartInsightItem{
					ID:       "disk-" + n.ID + "-" + v.Mount,
					Severity: sev,
					Category: "storage",
					NodeID:   n.ID,
					Title:    fmt.Sprintf("%s 磁盘占用 %.0f%%", n.Name, v.UsedPct),
					Summary:  fmt.Sprintf("挂载点 %s 已用 %.1f / %.1f GB", v.Mount, v.UsedGB, v.TotalGB),
				})
			}
		}
		if n.RenewalDate != "" {
			if t, err := time.Parse("2006-01-02", n.RenewalDate); err == nil {
				days := int(math.Ceil(time.Until(t).Hours() / 24.0))
				if days <= 30 {
					sev, pen := "warn", 3
					if days <= 7 {
						sev, pen = "critical", 8
					}
					penalty += pen
					items = append(items, SmartInsightItem{
						ID:       "renew-" + n.ID,
						Severity: sev,
						Category: "vps",
						NodeID:   n.ID,
						Title:    fmt.Sprintf("%s 即将到期（剩 %d 天）", n.Name, days),
						Summary:  fmt.Sprintf("%s · 到期日 %s", n.Provider, n.RenewalDate),
					})
				}
			}
		}
	}
	return items, penalty, onlineCount, standbyCount
}

func evaluateSpokeInsights(spoke *model.SpokeSnapshot) ([]SmartInsightItem, int) {
	if spoke == nil {
		return nil, 0
	}
	var items []SmartInsightItem
	penalty := 0
	if spoke.K3s != nil {
		if spoke.K3s.UnhealthyCount > 0 {
			penalty += 10
			items = append(items, SmartInsightItem{
				ID:       "k3s-unhealthy",
				Severity: "warn",
				Category: "k3s",
				Title:    fmt.Sprintf("K3s 集群存在 %d 个异常 Pod", spoke.K3s.UnhealthyCount),
				Summary:  fmt.Sprintf("节点 %d/%d 就绪，建议查看异常 Pod 日志", spoke.K3s.ReadyNodes, spoke.K3s.NodeCount),
				Action: &SmartInsightAction{
					Label: "查看 K3s 告警事件", Action: "compute.k3s_events",
					Args: map[string]any{"warningsOnly": true},
				},
			})
		}
		if spoke.K3s.Velero != nil && spoke.K3s.Velero.HealthyBSLs < spoke.K3s.Velero.TotalBSLs {
			penalty += 10
			items = append(items, SmartInsightItem{
				ID:       "k3s-velero",
				Severity: "warn",
				Category: "k3s",
				Title:    "Velero 备份存储位置异常",
				Summary:  fmt.Sprintf("可用 BSL %d/%d", spoke.K3s.Velero.HealthyBSLs, spoke.K3s.Velero.TotalBSLs),
				Action: &SmartInsightAction{
					Label:  "复核 Velero",
					Action: "compute.velero_status",
				},
			})
		}
	}
	for _, o := range spoke.Ops {
		if strings.Contains(o.Detail, "DUP!") {
			penalty += 5
			items = append(items, SmartInsightItem{
				ID:       "ops-dup-" + o.Host,
				Severity: "warn",
				Category: "ops",
				NodeID:   o.Host,
				Title:    fmt.Sprintf("%s CrossDesk 进程重复 (DUP!)", o.Host),
				Summary:  "检测到多个 CrossDesk 实例，可能影响远程画面控制",
			})
		}
		if o.SSHOk && o.Locked != nil && *o.Locked {
			penalty += 3
			items = append(items, SmartInsightItem{
				ID:       "ops-lock-" + o.Host,
				Severity: "warn",
				Category: "ops",
				NodeID:   o.Host,
				Title:    fmt.Sprintf("%s 处于锁屏态", o.Host),
				Summary:  "Windows 锁屏后 Ego-lite 浏览器分身与 GUI 操作受限",
			})
		}
	}
	if spoke.Knowledge != nil && spoke.Knowledge.Memfw != nil && spoke.Knowledge.Memfw.PendingCandidates >= 100 {
		qmdDocs := 0
		if spoke.Knowledge.QMD != nil {
			qmdDocs = spoke.Knowledge.QMD.ActiveDocs
		}
		items = append(items, SmartInsightItem{
			ID:       "knowledge-pending",
			Severity: "info",
			Category: "knowledge",
			Title:    fmt.Sprintf("memfw 有 %d 条待审候选记忆", spoke.Knowledge.Memfw.PendingCandidates),
			Summary:  fmt.Sprintf("当前有效记忆 %d 条 · QMD 文档 %d 篇", spoke.Knowledge.Memfw.Memories, qmdDocs),
		})
	}
	return items, penalty
}

func (a *Agent) buildLiveInsights() LiveInsightsResponse {
	now := time.Now()
	a.cache.mu.RLock()
	rawFleet := append([]FleetNodeTelemetry(nil), a.cache.fleetNodes...)
	spoke := a.cache.spoke.WithFreshness(now)
	a.cache.mu.RUnlock()

	fleet := enrichFleetNodesFromSpoke(rawFleet, spoke)
	hostsByID := make(map[string]*model.SpokeHostDetail)
	thermalByID := make(map[string]model.SpokeThermalHost)
	if spoke != nil {
		for i := range spoke.Hosts {
			h := &spoke.Hosts[i]
			hostsByID[strings.ToLower(h.HostID)] = h
		}
		for _, th := range spoke.Thermal {
			k := strings.ToLower(th.Host)
			thermalByID[k] = th
			if trimmed := strings.TrimSuffix(k, "-direct"); trimmed != k {
				thermalByID[trimmed] = th
			}
		}
	}

	items, penalty, onlineCount, standbyCount := evaluateFleetNodeInsights(fleet, hostsByID, thermalByID)
	spokeItems, spokePen := evaluateSpokeInsights(spoke)
	items = append(items, spokeItems...)
	penalty += spokePen

	sort.Slice(items, func(i, j int) bool {
		rank := func(s string) int {
			switch s {
			case "critical":
				return 0
			case "warn":
				return 1
			default:
				return 2
			}
		}
		if rank(items[i].Severity) != rank(items[j].Severity) {
			return rank(items[i].Severity) < rank(items[j].Severity)
		}
		return items[i].ID < items[j].ID
	})

	score := max(0, 100-penalty)
	statusText := "全网健康"
	if score < 70 {
		statusText = "需要处理"
	} else if score < 92 {
		statusText = "轻度预警"
	}
	summary := fmt.Sprintf("%d/%d 节点在线", onlineCount, len(fleet))
	if standbyCount > 0 {
		summary += fmt.Sprintf(" · %d 台按需休眠", standbyCount)
	}
	if len(items) == 0 {
		summary += " · 零风险项"
	} else {
		summary += fmt.Sprintf(" · %d 条智能建议", len(items))
	}
	return LiveInsightsResponse{
		GeneratedAt: now.UnixMilli(),
		HealthScore: score,
		StatusLabel: statusText,
		Summary:     summary,
		Items:       items,
	}
}

func (h servicesRoutes) handleV2InsightsLive(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, h.a.buildLiveInsights())
}
