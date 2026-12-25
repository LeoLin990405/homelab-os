package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/mcp"
	"homelab-agent/internal/model"
)

func newTabWriter(w io.Writer) *tabwriter.Writer {
	return tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
}

func writeJSONRaw(w io.Writer, raw json.RawMessage) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		_, err := fmt.Fprintln(w, "{}")
		return err
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, trimmed, "", "  "); err != nil {
		_, wErr := fmt.Fprintln(w, string(trimmed))
		return wErr
	}
	buf.WriteByte('\n')
	_, err := w.Write(buf.Bytes())
	return err
}

func writeJSONVal(w io.Writer, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(raw))
	return err
}

func orDash(s string) string {
	if t := strings.TrimSpace(s); t != "" {
		return t
	}
	return "-"
}

func fmtOptFloat(v *float64, layout string) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprintf(layout, *v)
}

func fmtOptPosInt(n int) string {
	if n <= 0 {
		return "-"
	}
	return fmt.Sprintf("%d", n)
}

func trunc(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if maxLen <= 3 || len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen-3]) + "..."
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func fmtAge(unixMs int64) string {
	if unixMs <= 0 {
		return "-"
	}
	d := max(0, time.Since(time.UnixMilli(unixMs)))
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func fmtTimeShort(unixMs int64) string {
	if unixMs <= 0 {
		return "-"
	}
	return time.UnixMilli(unixMs).Local().Format("15:04:05")
}

func pickTemp(n mcp.FleetNodeSummary) *float64 {
	if n.TempC != nil {
		return n.TempC
	}
	return n.MaxTempC
}

func maxDiskPct(n mcp.FleetNodeSummary) (float64, bool) {
	if len(n.Volumes) > 0 {
		best := n.Volumes[0].UsedPct
		for _, v := range n.Volumes[1:] {
			best = max(best, v.UsedPct)
		}
		return best, true
	}
	if n.DiskUsedGB != nil && n.DiskTotalGB != nil && *n.DiskTotalGB > 0 {
		return (*n.DiskUsedGB / *n.DiskTotalGB) * 100.0, true
	}
	return 0, false
}

func renderStatus(w io.Writer, insights LiveInsightsResponse, machines MachinesResponse) error {
	fmt.Fprintf(w, "Fleet Health: %d/100 (%s)\n", insights.HealthScore, insights.StatusLabel)
	if insights.Summary != "" {
		fmt.Fprintf(w, "Summary:      %s\n", insights.Summary)
	}
	if machines.Fleet.Total > 0 {
		fmt.Fprintf(w, "Inventory:    %d/%d online | %d alerts\n",
			machines.Fleet.Online, machines.Fleet.Total, machines.Fleet.AlertCount)
	}

	fmt.Fprintf(w, "\nSmart Insights (%d):\n", len(insights.Items))
	if len(insights.Items) == 0 {
		fmt.Fprintln(w, "  (no active issues)")
	} else {
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  SEV\tCATEGORY\tNODE\tTITLE\tDETAIL")
		for _, it := range insights.Items {
			detail := it.Summary
			if it.Cause != "" {
				detail += " | " + it.Cause
			}
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\n",
				strings.ToUpper(it.Severity), it.Category, orDash(it.NodeID), trunc(it.Title, 32), trunc(detail, 56))
		}
		_ = tw.Flush()
	}

	if len(machines.Spokes) > 0 {
		fmt.Fprintln(w)
		if err := renderAISpokes(w, machines.Spokes); err != nil {
			return err
		}
	}
	if len(machines.Fleet.Alerts) > 0 {
		fmt.Fprintf(w, "\nKey Alerts (%d):\n", len(machines.Fleet.Alerts))
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  SEV\tNODE\tKIND\tDETAIL")
		for _, al := range machines.Fleet.Alerts {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n",
				strings.ToUpper(al.Severity), al.NodeID, al.Kind, trunc(al.Detail, 60))
		}
		_ = tw.Flush()
	}
	return nil
}

func renderMachineList(w io.Writer, fleet mcp.FleetStatusResult, svcCounts map[string]int, sortBy string) error {
	header := fmt.Sprintf("Fleet Machines: %d/%d online (%d shown, %d alerts)",
		fleet.Online, fleet.Total, len(fleet.Nodes), fleet.AlertCount)
	if sortBy != "" {
		header += " [sorted by " + sortBy + "]"
	}
	fmt.Fprintln(w, header)
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "ID\tNAME\tGROUP\tSTATE/RTT\tLOAD\tMEM\tDISK\tTEMP\tSVCS")
	for _, n := range fleet.Nodes {
		state := "offline"
		switch {
		case n.Online && n.LatencyMs != nil:
			state = fmt.Sprintf("up %.1fms", *n.LatencyMs)
		case n.Online:
			state = "up"
		case n.PowerMode == "on-demand":
			state = "standby"
		}
		memStr := "-"
		if n.MemUsedGB != nil && n.MemTotalGB != nil && *n.MemTotalGB > 0 {
			memStr = fmt.Sprintf("%.1f/%.0fG", *n.MemUsedGB, *n.MemTotalGB)
		}
		diskStr := "-"
		if pct, ok := maxDiskPct(n); ok {
			diskStr = fmt.Sprintf("%.0f%%", pct)
		}
		svcStr := "-"
		if c := svcCounts[strings.ToLower(n.ID)]; c > 0 {
			svcStr = fmt.Sprintf("%d", c)
		}
		if n.FailedUnits > 0 {
			svcStr = fmt.Sprintf("%s (%dfail)", svcStr, n.FailedUnits)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			n.ID, trunc(n.Name, 20), orDash(n.Group), state,
			fmtOptFloat(n.Load1, "%.2f"), memStr, diskStr, fmtOptFloat(pickTemp(n), "%.1fC"), svcStr)
	}
	return tw.Flush()
}

func renderHostPS(w io.Writer, host string, d model.SpokeHostDetail) error {
	fmt.Fprintf(w, "Host: %s (%s) | OS: %s | Arch: %s\n", host, orDash(d.Hostname), orDash(d.OS), orDash(d.Arch))
	if d.MemTotalGB > 0 || d.DiskTotalGB > 0 || d.Load1 > 0 {
		fmt.Fprintf(w, "Load: %.2f %.2f %.2f | Mem: %.1f/%.1fG | Disk: %.1f/%.1fG (%.0f%%)\n",
			d.Load1, d.Load5, d.Load15, d.MemUsedGB, d.MemTotalGB, d.DiskUsedGB, d.DiskTotalGB, d.DiskPct)
	}

	fmt.Fprintf(w, "\nServices (%d):\n", len(d.Services))
	if len(d.Services) == 0 {
		fmt.Fprintln(w, "  (none reported)")
	} else {
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  NAME\tSTATE\tKIND\tPID\tPORT")
		for _, s := range d.Services {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\n", s.Name, s.State, orDash(s.Kind), fmtOptPosInt(s.PID), fmtOptPosInt(s.Port))
		}
		_ = tw.Flush()
	}

	fmt.Fprintf(w, "\nListening TCP Ports (%d):\n", len(d.Ports))
	if len(d.Ports) == 0 {
		fmt.Fprintln(w, "  (none reported)")
	} else {
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  PORT\tPROCESS\tADDR\tPID")
		for _, p := range d.Ports {
			addr := p.Addr
			if addr == "" {
				addr = "*"
			}
			fmt.Fprintf(tw, "  %d\t%s\t%s\t%s\n", p.Port, p.Process, addr, fmtOptPosInt(p.PID))
		}
		_ = tw.Flush()
	}

	limit := min(len(d.TopProcs), 8)
	fmt.Fprintf(w, "\nTop %d Processes:\n", limit)
	if limit == 0 {
		fmt.Fprintln(w, "  (none reported)")
		return nil
	}
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "  PID\tCPU%\tMEM%\tNAME")
	for _, p := range d.TopProcs[:limit] {
		fmt.Fprintf(tw, "  %d\t%.1f\t%.1f\t%s\n", p.PID, p.CPUPct, p.MemPct, p.Name)
	}
	return tw.Flush()
}

func renderServiceLogs(w io.Writer, scope, target string, rec cp.ActionRecord) error {
	var doc map[string]any
	if len(rec.Result) > 0 {
		if err := json.Unmarshal(rec.Result, &doc); err != nil {
			return renderActionResult(w, rec)
		}
	}
	header := fmt.Sprintf("Logs: %s / %s (spoke=%s, %dms)", scope, target, rec.SpokeID, rec.DurationMs)
	if osName, _ := doc["os"].(string); osName != "" {
		header += " [" + osName + "]"
	}
	fmt.Fprintln(w, header)
	if logs, ok := doc["logs"].(string); ok {
		if strings.TrimSpace(logs) == "" {
			fmt.Fprintln(w, "(no log output)")
			return nil
		}
		fmt.Fprintln(w, strings.TrimRight(logs, "\n"))
		return nil
	}
	if lines, ok := doc["logs"].([]any); ok {
		for _, ln := range lines {
			fmt.Fprintln(w, ln)
		}
		return nil
	}
	return renderActionResult(w, rec)
}

func renderEgress(w io.Writer, res mcp.EgressAuditResult) error {
	fmt.Fprintf(w, "Egress Audit (checked %s)\n\nLanes (3-Lane Purity):\n", fmtAge(res.CheckedAt))
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "  LANE\tSTATUS\tIP\tLOCATION\tISP/ORG\tTYPE\tPURITY\tCOLO\tRTT")
	for _, l := range res.Lanes {
		status := "offline"
		if l.Online {
			status = "online"
		} else if l.Error != "" {
			status = "err"
		}
		loc := strings.TrimSpace(l.CountryCode + " " + l.City)
		if loc == "" {
			loc = l.Country
		}
		org := l.ISP
		if org == "" {
			org = l.Org
		}
		purity, rtt := "-", "-"
		if l.PurityScore > 0 {
			purity = fmt.Sprintf("%d (%s)", l.PurityScore, l.Grade)
		}
		if l.LatencyMs > 0 {
			rtt = fmt.Sprintf("%.0fms", l.LatencyMs)
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			l.ID, status, orDash(l.IP), trunc(orDash(loc), 20), trunc(orDash(org), 22),
			trunc(orDash(l.IPType), 18), purity, orDash(l.Colo), rtt)
	}
	_ = tw.Flush()

	fmt.Fprintf(w, "\nAI & Split Targets (%d):\n", len(res.Targets))
	tw2 := newTabWriter(w)
	fmt.Fprintln(tw2, "  TARGET\tLANE\tREACHABLE\tHTTP\tRTT\tRISK/ERROR")
	for _, t := range res.Targets {
		rtt := "-"
		if t.LatencyMs > 0 {
			rtt = fmt.Sprintf("%.0fms", t.LatencyMs)
		}
		note := t.Error
		if note == "" {
			note = t.RiskFlag
		}
		if note == "" {
			note = "ok"
		}
		fmt.Fprintf(tw2, "  %s\t%s\t%s\t%s\t%s\t%s\n",
			t.Name, t.Lane, yesNo(t.Reachable), fmtOptPosInt(t.HTTPStatus), rtt, trunc(note, 36))
	}
	_ = tw2.Flush()

	g := res.Guardrails
	fmt.Fprintf(w, "\nGuardrails: stun_reject=%s  resi_cfg=%s  resi_7899=%s  failover_cron=%s  peer_watch=%s  weekly_audit=%s\n",
		yesNo(g.StunReject), yesNo(g.ResiConfigured), yesNo(g.ResiProxyListening),
		yesNo(g.FailoverCronActive), yesNo(g.PeerWatchActive), yesNo(g.WeeklyAuditActive))
	return nil
}

func renderK3sOverview(w io.Writer, rec cp.ActionRecord) error {
	var snap model.SpokeK3sSnapshot
	if err := json.Unmarshal(rec.Result, &snap); err != nil {
		return renderActionResult(w, rec)
	}
	fmt.Fprintf(w, "K3s Cluster: online=%s | Nodes: %d/%d ready | Pods: %d/%d running (%d unhealthy)\n",
		yesNo(snap.Online), snap.ReadyNodes, snap.NodeCount, snap.RunningPods, snap.TotalPods, snap.UnhealthyCount)
	if len(snap.Nodes) > 0 {
		fmt.Fprintln(w, "\nNodes:")
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  NAME\tREADY\tROLES\tIP\tVERSION")
		for _, n := range snap.Nodes {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\n", n.Name, yesNo(n.Ready), strings.Join(n.Roles, ","), n.IP, n.Version)
		}
		_ = tw.Flush()
	}
	if len(snap.Namespaces) > 0 {
		fmt.Fprintln(w, "\nNamespaces:")
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  NAMESPACE\tTOTAL\tRUNNING\tSUCCEEDED\tUNHEALTHY")
		for _, ns := range snap.Namespaces {
			fmt.Fprintf(tw, "  %s\t%d\t%d\t%d\t%d\n", ns.Name, ns.Total, ns.Running, ns.Succeeded, ns.Unhealthy)
		}
		_ = tw.Flush()
	}
	if len(snap.UnhealthyPods) > 0 {
		fmt.Fprintln(w, "\nUnhealthy Pods:")
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  NAMESPACE\tPOD\tPHASE\tREASON\tRESTARTS\tNODE")
		for _, p := range snap.UnhealthyPods {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%d\t%s\n", p.Namespace, p.Name, p.Phase, p.Reason, p.Restarts, p.Node)
		}
		_ = tw.Flush()
	}
	return nil
}

func renderK3sPods(w io.Writer, rec cp.ActionRecord) error {
	var doc struct {
		Total int                 `json:"total"`
		Pods  []model.SpokeK3sPod `json:"pods"`
	}
	if err := json.Unmarshal(rec.Result, &doc); err != nil {
		return renderActionResult(w, rec)
	}
	fmt.Fprintf(w, "K3s Pods (%d):\n", doc.Total)
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "NAMESPACE\tPOD\tPHASE\tNODE\tRESTARTS")
	for _, p := range doc.Pods {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\n", p.Namespace, p.Name, p.Phase, p.Node, p.Restarts)
	}
	return tw.Flush()
}

func renderK3sVelero(w io.Writer, rec cp.ActionRecord) error {
	var st model.SpokeVeleroStatus
	if err := json.Unmarshal(rec.Result, &st); err != nil {
		return renderActionResult(w, rec)
	}
	fmt.Fprintf(w, "Velero BSLs: %d/%d healthy\n", st.HealthyBSLs, st.TotalBSLs)
	if len(st.BSLs) > 0 {
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  NAME\tPHASE\tBUCKET\tMESSAGE")
		for _, b := range st.BSLs {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", b.Name, b.Phase, b.Bucket, trunc(b.Message, 48))
		}
		_ = tw.Flush()
	}
	if len(st.RecentBackups) > 0 {
		fmt.Fprintln(w, "\nRecent Backups:")
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  NAME\tPHASE\tERRORS\tWARNINGS\tSTARTED")
		for _, b := range st.RecentBackups {
			fmt.Fprintf(tw, "  %s\t%s\t%d\t%d\t%s\n", b.Name, b.Phase, b.Errors, b.Warnings, b.StartedAt)
		}
		_ = tw.Flush()
	}
	return nil
}

func renderK3sLonghorn(w io.Writer, rec cp.ActionRecord) error {
	var doc struct {
		Total    int                         `json:"total"`
		Attached int                         `json:"attached"`
		Degraded int                         `json:"degraded"`
		Volumes  []model.SpokeLonghornVolume `json:"volumes"`
	}
	if err := json.Unmarshal(rec.Result, &doc); err != nil {
		return renderActionResult(w, rec)
	}
	fmt.Fprintf(w, "Longhorn Volumes: %d total | %d attached | %d degraded\n", doc.Total, doc.Attached, doc.Degraded)
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "VOLUME\tPVC\tSTATE\tROBUSTNESS\tNODE\tSIZE\tACTUAL")
	for _, v := range doc.Volumes {
		pvc := v.PVC
		if v.Namespace != "" && pvc != "" {
			pvc = v.Namespace + "/" + pvc
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%.1fG\t%.1fG\n",
			trunc(v.Name, 24), trunc(pvc, 28), v.State, v.Robustness, v.Node, v.SizeGB, v.ActualGB)
	}
	return tw.Flush()
}

func renderNASStatus(w io.Writer, rec cp.ActionRecord) error {
	var snap model.SpokeNASSnapshot
	if err := json.Unmarshal(rec.Result, &snap); err != nil {
		return renderActionResult(w, rec)
	}
	fmt.Fprintf(w, "NAS: %s | Online: %s | CPU: %s\n", snap.Profile, yesNo(snap.Online), orDash(snap.CPUModel))
	if snap.Error != "" {
		fmt.Fprintf(w, "Error: %s\n", snap.Error)
	}
	mem := "-"
	if snap.MemUsedGB != nil && snap.MemTotalGB != nil {
		mem = fmt.Sprintf("%.1f/%.1fG", *snap.MemUsedGB, *snap.MemTotalGB)
	}
	fmt.Fprintf(w, "Load: %s | Temp: %s | Mem: %s | Docker: %d/%d running | Apps: %d (%d upgradeable)\n",
		fmtOptFloat(snap.Load1, "%.2f"), fmtOptFloat(snap.TempC, "%.1fC"), mem,
		snap.DockerRunning, snap.DockerTotal, snap.AppsTotal, snap.AppsUpgradeable)
	renderNASArraysAndDisks(w, snap.Arrays, snap.Disks)
	return nil
}

func renderNASStorage(w io.Writer, rec cp.ActionRecord) error {
	var doc struct {
		Profile string                `json:"profile"`
		Disk    string                `json:"disk"`
		Arrays  []model.SpokeNASArray `json:"arrays"`
		Disks   []model.SpokeNASDisk  `json:"disks"`
	}
	if err := json.Unmarshal(rec.Result, &doc); err != nil || doc.Disk != "" {
		return renderActionResult(w, rec)
	}
	fmt.Fprintf(w, "NAS Storage: %s\n", doc.Profile)
	renderNASArraysAndDisks(w, doc.Arrays, doc.Disks)
	return nil
}

func renderNASArraysAndDisks(w io.Writer, arrays []model.SpokeNASArray, disks []model.SpokeNASDisk) {
	if len(arrays) > 0 {
		fmt.Fprintln(w, "\nArrays:")
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  NAME\tLEVEL\tMOUNT\tUSED/TOTAL\tPCT")
		for _, a := range arrays {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%.1f/%.1fG\t%.1f%%\n", a.Name, a.Level, a.Mountpoint, a.UsedGB, a.TotalGB, a.UsedPct)
		}
		_ = tw.Flush()
	}
	if len(disks) > 0 {
		fmt.Fprintln(w, "\nDisks:")
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  NAME\tMODEL\tSIZE\tTEMP\tHEALTH\tPOH")
		for _, d := range disks {
			poh := "-"
			if d.PowerOnHours != nil {
				poh = fmt.Sprintf("%dh", *d.PowerOnHours)
			}
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\t%s\n",
				d.Name, trunc(d.Model, 26), fmtOptFloat(d.SizeGB, "%.0fG"), fmtOptFloat(d.TempC, "%.0fC"), orDash(d.Health), poh)
		}
		_ = tw.Flush()
	}
}

func renderNASDocker(w io.Writer, rec cp.ActionRecord) error {
	var doc struct {
		Profile    string                    `json:"profile"`
		Available  bool                      `json:"available"`
		Reason     string                    `json:"reason"`
		Total      int                       `json:"total"`
		Running    int                       `json:"running"`
		Containers []model.SpokeNASContainer `json:"containers"`
	}
	if err := json.Unmarshal(rec.Result, &doc); err != nil {
		return renderActionResult(w, rec)
	}
	if !doc.Available {
		fmt.Fprintf(w, "NAS Docker (%s): unavailable (%s)\n", doc.Profile, doc.Reason)
		return nil
	}
	fmt.Fprintf(w, "NAS Docker (%s): %d/%d running\n", doc.Profile, doc.Running, doc.Total)
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "ID\tNAME\tSTATE\tSTATUS\tPROJECT\tPORTS")
	for _, c := range doc.Containers {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			c.ID, trunc(c.Name, 26), c.State, trunc(c.Status, 24), c.Project, trunc(strings.Join(c.Ports, ","), 28))
	}
	return tw.Flush()
}

func renderThermalStatus(w io.Writer, rec cp.ActionRecord) error {
	var rawList []map[string]any
	if err := json.Unmarshal(rec.Result, &rawList); err != nil {
		var wrap map[string]any
		if wErr := json.Unmarshal(rec.Result, &wrap); wErr != nil {
			return renderActionResult(w, rec)
		}
		for _, k := range []string{"hosts", "results"} {
			if list, ok := wrap[k].([]any); ok {
				for _, item := range list {
					if m, ok := item.(map[string]any); ok {
						rawList = append(rawList, m)
					}
				}
				break
			}
		}
		if len(rawList) == 0 && wrap["telemetry"] != nil {
			rawList = append(rawList, wrap)
		}
	}
	if len(rawList) == 0 {
		return renderActionResult(w, rec)
	}
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "HOST\tDRIVER\tCPU_AVG\tCPU_MAX\tFAN_RPM\tPOLICY\tGUARD")
	for _, it := range rawList {
		tel, _ := it["telemetry"].(map[string]any)
		if tel == nil {
			tel = it
		}
		host := firstStr(tel, "host_id", "host")
		if host == "" {
			host = firstStr(it, "host")
		}
		temps, _ := tel["temperatures"].(map[string]any)
		avgStr, maxStr, fanStr := mapFloat(temps, "cpu_avg", "%.1fC"), mapFloat(temps, "cpu_max", "%.1fC"), "-"
		if fans, ok := tel["fans"].([]any); ok && len(fans) > 0 {
			if fm, ok := fans[0].(map[string]any); ok {
				fanStr = mapFloat(fm, "rpm", "%.0f")
			}
		}
		pol, _ := it["policy"].(map[string]any)
		policy := orDash(firstStr(pol, "thermal_profile", "thermal_mode", "thermal"))
		guard := "clear"
		if g, ok := it["guard"].(map[string]any); ok {
			if trig, _ := g["hard_guard_triggered"].(bool); trig {
				guard = "TRIGGERED"
			} else if st := firstStr(g, "status"); st != "" {
				guard = st
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			host, orDash(firstStr(tel, "driver")), avgStr, maxStr, fanStr, policy, guard)
	}
	return tw.Flush()
}

func renderAISpokes(w io.Writer, spokes []cp.SpokeInfo) error {
	fmt.Fprintf(w, "Online Spokes (%d):\n", len(spokes))
	if len(spokes) == 0 {
		fmt.Fprintln(w, "  (none connected)")
		return nil
	}
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "  SPOKE\tSTATE\tPRIORITY\tCAPABILITIES\tLAST_SEEN")
	for _, s := range spokes {
		st := "offline"
		if s.Online {
			st = "online"
		}
		fmt.Fprintf(tw, "  %s\t%s\t%d\t%s\t%s\n",
			s.ID, st, s.Priority, strings.Join(s.Capabilities, ","), fmtAge(s.LastSeen))
	}
	return tw.Flush()
}

func renderAIAudit(w io.Writer, recent []cp.ActionRecord) error {
	fmt.Fprintf(w, "Recent Control-Plane Actions (%d):\n", len(recent))
	if len(recent) == 0 {
		fmt.Fprintln(w, "  (no recent actions)")
		return nil
	}
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "  TIME\tACTION\tTARGET\tTIER\tACTOR\tSPOKE\tSTATUS\tDUR\tERROR")
	for _, r := range recent {
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\t%s\t%s\t%dms\t%s\n",
			fmtTimeShort(r.CreatedAt), r.Action, trunc(orDash(r.Target), 22), r.Tier,
			trunc(orDash(r.Actor), 14), orDash(r.SpokeID), r.Status, r.DurationMs, trunc(orDash(r.Error), 36))
	}
	return tw.Flush()
}

func renderAICatalog(w io.Writer, catalog []cp.ActionSpec) error {
	fmt.Fprintf(w, "Action Catalog (%d):\n", len(catalog))
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "  ACTION\tTIER\tSCOPE\tCAP\tTIMEOUT\tDESCRIPTION")
	for _, s := range catalog {
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%ds\t%s\n",
			s.Name, s.Tier, s.Scope, s.Capability, s.TimeoutSec, trunc(s.Description, 64))
	}
	return tw.Flush()
}

func renderHistory(w io.Writer, res FleetHistoryResponse) error {
	fmt.Fprintf(w, "Fleet History: %dh window (%ds step) | %d nodes\n", res.WindowHours, res.StepSec, len(res.Nodes))
	keys := make([]string, 0, len(res.Nodes))
	for k := range res.Nodes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "NODE\tSAMPLES\tLATEST_AT\tONLINE\tLOAD\tMEM%\tTEMP\tRTT")
	for _, id := range keys {
		list := res.Nodes[id]
		if len(list) == 0 {
			continue
		}
		last := list[len(list)-1]
		fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\n",
			id, len(list), fmtTimeShort(last.At), yesNo(last.Online),
			fmtOptFloat(last.Load1, "%.2f"), fmtOptFloat(last.MemPct, "%.1f%%"),
			fmtOptFloat(last.TempC, "%.1fC"), fmtOptFloat(last.LatencyMs, "%.1fms"))
	}
	return tw.Flush()
}

func renderActionResult(w io.Writer, rec cp.ActionRecord) error {
	fmt.Fprintf(w, "Action: %s | Target: %s | Status: %s | Spoke: %s | Duration: %dms\n",
		rec.Action, orDash(rec.Target), rec.Status, orDash(rec.SpokeID), rec.DurationMs)
	if rec.Error != "" {
		fmt.Fprintf(w, "Error:  %s\n", rec.Error)
	}
	if len(bytes.TrimSpace(rec.Result)) > 0 {
		return writeJSONRaw(w, rec.Result)
	}
	return nil
}

func firstStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func mapFloat(m map[string]any, key, layout string) string {
	if v, ok := m[key].(float64); ok && v > 0 {
		return fmt.Sprintf(layout, v)
	}
	return "-"
}
