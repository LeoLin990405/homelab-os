package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"homelab-agent/internal/model"
)

var k3sProtectedNamespaces = []string{
	"kube-system", "longhorn-system", "cert-manager", "kube-public", "kube-node-lease",
}

func collectLonghornVolumes(ctx context.Context, kb string) []model.SpokeLonghornVolume {
	raw, err := runCmd(ctx, kb, "-n", "longhorn-system", "get", "volumes.longhorn.io", "-o", "json")
	if err != nil {
		return nil
	}
	var doc struct {
		Items []map[string]any `json:"items"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	out := make([]model.SpokeLonghornVolume, 0, len(doc.Items))
	for _, it := range doc.Items {
		meta, _ := it["metadata"].(map[string]any)
		spec, _ := it["spec"].(map[string]any)
		st, _ := it["status"].(map[string]any)
		ks, _ := st["kubernetesStatus"].(map[string]any)
		sizeBytes, _ := strconv.ParseFloat(strField(spec, "size"), 64)
		actualBytes := numField(st, "actualSize")
		out = append(out, model.SpokeLonghornVolume{
			Name:       strField(meta, "name"),
			PVC:        strField(ks, "pvcName"),
			Namespace:  strField(ks, "namespace"),
			State:      firstNonEmpty(strField(st, "state"), "unknown"),
			Robustness: firstNonEmpty(strField(st, "robustness"), "unknown"),
			Node:       strField(st, "currentNodeID"),
			SizeGB:     round1(sizeBytes / (1024 * 1024 * 1024)),
			ActualGB:   round1(actualBytes / (1024 * 1024 * 1024)),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].State != out[j].State {
			return out[i].State == "attached"
		}
		return out[i].PVC+out[i].Name < out[j].PVC+out[j].Name
	})
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func collectVeleroStatus(ctx context.Context, kb string) *model.SpokeVeleroStatus {
	raw, err := runCmd(ctx, kb, "-n", "velero", "get", "backupstoragelocations,backups", "-o", "json")
	if err != nil {
		return nil
	}
	var doc struct {
		Items []map[string]any `json:"items"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	res := &model.SpokeVeleroStatus{}
	for _, it := range doc.Items {
		kind := strField(it, "kind")
		meta, _ := it["metadata"].(map[string]any)
		spec, _ := it["spec"].(map[string]any)
		st, _ := it["status"].(map[string]any)
		switch kind {
		case "BackupStorageLocation":
			phase := firstNonEmpty(strField(st, "phase"), "Unknown")
			ospec, _ := spec["objectStorage"].(map[string]any)
			res.TotalBSLs++
			if strings.EqualFold(phase, "Available") {
				res.HealthyBSLs++
			}
			msg := strField(st, "message")
			if len(msg) > 180 {
				msg = msg[:180]
			}
			res.BSLs = append(res.BSLs, model.SpokeVeleroBSL{
				Name: strField(meta, "name"), Phase: phase,
				Bucket: strField(ospec, "bucket"), Message: msg,
			})
		case "Backup":
			res.RecentBackups = append(res.RecentBackups, model.SpokeVeleroBackup{
				Name:      strField(meta, "name"),
				Phase:     firstNonEmpty(strField(st, "phase"), "Unknown"),
				Errors:    int(numField(st, "errors")),
				Warnings:  int(numField(st, "warnings")),
				StartedAt: strField(st, "startTimestamp"),
			})
		}
	}
	sort.Slice(res.RecentBackups, func(i, j int) bool {
		return res.RecentBackups[i].StartedAt > res.RecentBackups[j].StartedAt
	})
	if len(res.RecentBackups) > 10 {
		res.RecentBackups = res.RecentBackups[:10]
	}
	return res
}

func collectK3sWorkloads(ctx context.Context, kb, nsFilter string) []model.SpokeK3sWorkload {
	args := []string{"get", "deployments,statefulsets", "-o", "json"}
	if nsFilter != "" {
		args = append(args, "-n", nsFilter)
	} else {
		args = append(args, "-A")
	}
	raw, err := runCmd(ctx, kb, args...)
	if err != nil {
		return nil
	}
	var doc struct {
		Items []map[string]any `json:"items"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	out := make([]model.SpokeK3sWorkload, 0, len(doc.Items))
	for _, it := range doc.Items {
		kind := strField(it, "kind")
		meta, _ := it["metadata"].(map[string]any)
		spec, _ := it["spec"].(map[string]any)
		st, _ := it["status"].(map[string]any)
		ns := firstNonEmpty(strField(meta, "namespace"), "default")
		desired := int(numField(spec, "replicas"))
		if _, has := spec["replicas"]; !has {
			desired = 1
		}
		ready := int(numField(st, "readyReplicas"))
		out = append(out, model.SpokeK3sWorkload{
			Kind:      kind,
			Namespace: ns,
			Name:      strField(meta, "name"),
			Ready:     ready,
			Desired:   desired,
			Protected: slices.Contains(k3sProtectedNamespaces, ns),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		ui, uj := out[i].Ready < out[i].Desired, out[j].Ready < out[j].Desired
		if ui != uj {
			return ui
		}
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}

func execK3sExtraAction(ctx context.Context, kb, action string, args map[string]any) (any, bool, error) {
	switch action {
	case "compute.longhorn_status":
		vols := collectLonghornVolumes(ctx, kb)
		degraded, attached := 0, 0
		for _, v := range vols {
			if v.State == "attached" {
				attached++
			}
			if v.Robustness == "degraded" || v.Robustness == "faulted" {
				degraded++
			}
		}
		return map[string]any{
			"total": len(vols), "attached": attached, "degraded": degraded, "volumes": vols,
		}, true, nil
	case "compute.velero_status":
		st := collectVeleroStatus(ctx, kb)
		if st == nil {
			return nil, true, errors.New("velero status unavailable")
		}
		return st, true, nil
	case "compute.workloads":
		ns := strField(args, "namespace")
		list := collectK3sWorkloads(ctx, kb, ns)
		return map[string]any{"total": len(list), "workloads": list}, true, nil
	case "compute.k3s_rollout_restart":
		ns, dep := strField(args, "namespace"), strField(args, "deployment")
		if slices.Contains(k3sProtectedNamespaces, ns) {
			return nil, true, errors.New("protected namespace")
		}
		kind := strings.ToLower(strField(args, "kind"))
		if kind != "statefulset" {
			kind = "deployment"
		}
		raw, err := runCmd(ctx, kb, "rollout", "restart", fmt.Sprintf("%s/%s", kind, dep), "-n", ns)
		if err != nil {
			return nil, true, err
		}
		return map[string]any{
			"ok": true, "kind": kind, "namespace": ns, "deployment": dep,
			"message": strings.TrimSpace(string(raw)),
		}, true, nil
	default:
		return nil, false, nil
	}
}
