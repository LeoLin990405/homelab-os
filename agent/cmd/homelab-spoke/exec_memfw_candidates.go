package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

func execMemfwCandidatesList(vaultDir string, args map[string]any) (any, error) {
	cat := strings.ToLower(strField(args, "category"))
	if cat == "" {
		cat = "remember"
	}
	query := strings.ToLower(strings.TrimSpace(strField(args, "query")))
	limit := 50
	if v, ok := args["limit"].(float64); ok && v >= 1 && v <= 200 {
		limit = int(v)
	}
	counts, pendingRem, appliedRem := candidateCounts(vaultDir)

	if cat == "remember" {
		items := make([]map[string]any, 0, min(len(pendingRem), limit))
		for _, item := range pendingRem {
			if query != "" {
				hay := strings.ToLower(strField(item, "title") + " " + strField(item, "body"))
				if !strings.Contains(hay, query) {
					continue
				}
			}
			items = append(items, item)
			if len(items) >= limit {
				break
			}
		}
		return map[string]any{"ok": true, "category": cat, "counts": counts, "items": items}, nil
	}

	if cat == "approved" {
		dirItems := listVaultDirCandidates(vaultDir, "approved", query, limit)
		combined := make([]map[string]any, 0, len(appliedRem)+len(dirItems))
		for _, item := range appliedRem {
			if query != "" {
				hay := strings.ToLower(strField(item, "title") + " " + strField(item, "body"))
				if !strings.Contains(hay, query) {
					continue
				}
			}
			combined = append(combined, item)
		}
		combined = append(combined, dirItems...)
		if len(combined) > limit {
			combined = combined[:limit]
		}
		return map[string]any{"ok": true, "category": cat, "counts": counts, "items": combined}, nil
	}

	items := listVaultDirCandidates(vaultDir, cat, query, limit)
	return map[string]any{"ok": true, "category": cat, "counts": counts, "items": items}, nil
}

func execMemfwCandidatePreview(ctx context.Context, bin, vaultDir string, args map[string]any) (any, error) {
	abs, rel, err := resolveCandidatePath(vaultDir, strField(args, "relativePath"))
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(rel, "_candidates/remember/") {
		mCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		raw, err := runMemfwCLI(mCtx, bin, "candidate-apply", "-r", vaultDir, "--dry-run", abs)
		if err == nil {
			var doc map[string]any
			if json.Unmarshal(raw, &doc) == nil {
				doc["relativePath"] = rel
				doc["ok"] = true
				return doc, nil
			}
		}
	}
	content, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	txt := string(content)
	if len(txt) > 16384 {
		txt = txt[:16384] + "\n...[truncated]"
	}
	return map[string]any{
		"ok":           true,
		"relativePath": rel,
		"path":         abs,
		"rawMarkdown":  txt,
		"dry_run":      true,
	}, nil
}

var safeCandidateBaseRe = regexp.MustCompile(`^[A-Za-z0-9._-]+\.md$`)

// discoverFleetCandAuthority reads FLEET_SYNC_CAND_REMOTE from the user's
// com.memfw.fleet-vault-sync LaunchAgent when operating on the live fleet-vault mirror.
func discoverFleetCandAuthority(vaultDir string) (sshHost, remoteCandDir string) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", ""
	}
	liveMirror := filepath.Clean(filepath.Join(home, ".local", "share", "memfw", "fleet-vault"))
	if filepath.Clean(vaultDir) != liveMirror {
		return "", ""
	}
	raw := strings.TrimSpace(os.Getenv("FLEET_SYNC_CAND_REMOTE"))
	if raw == "" {
		plistPath := filepath.Join(home, "Library", "LaunchAgents", "com.memfw.fleet-vault-sync.plist")
		if b, err := os.ReadFile(plistPath); err == nil {
			re := regexp.MustCompile(`<key>FLEET_SYNC_CAND_REMOTE</key>\s*<string>([^<]+)</string>`)
			if m := re.FindSubmatch(b); len(m) == 2 {
				raw = strings.TrimSpace(string(m[1]))
			}
		}
	}
	host, dir, ok := strings.Cut(raw, ":")
	if !ok || strings.TrimSpace(host) == "" || !strings.HasPrefix(strings.TrimSpace(dir), "/") {
		return "", ""
	}
	return strings.TrimSpace(host), strings.TrimRight(strings.TrimSpace(dir), "/")
}

type remoteDecideResp struct {
	Applied []struct {
		File string `json:"file"`
		To   string `json:"to"`
	} `json:"applied"`
	Already []struct {
		File string `json:"file"`
	} `json:"already"`
	Failed []struct {
		File  string `json:"file"`
		Error string `json:"error"`
	} `json:"failed"`
}

const remoteFleetDecidePyScript = `import base64, json, os, shutil, subprocess
req = json.loads(base64.b64decode(%q).decode("utf-8"))
cand_dir = req["cand_dir"]
decision = req["decision"]
root_dir = os.path.dirname(cand_dir)
cli = os.path.join(root_dir, "bin", "fleet-candidates")
remember_dir = os.path.join(cand_dir, "remember")
approved_dir = os.path.join(cand_dir, "approved")
rejected_dir = os.path.join(cand_dir, "rejected")
out = {"applied": [], "already": [], "failed": []}

for it in req["items"]:
    rel = it["rel"]
    base = it["base"]
    if rel.startswith("_candidates/remember/") and os.path.isfile(cli):
        target_dir = approved_dir if decision == "approve" else rejected_dir
        rem_path = os.path.join(remember_dir, base)
        if not os.path.exists(rem_path):
            if os.path.exists(os.path.join(target_dir, base)):
                out["already"].append({"file": rel})
                continue
            if it.get("content_b64") and not os.path.exists(os.path.join(approved_dir, base)) and not os.path.exists(os.path.join(rejected_dir, base)):
                os.makedirs(remember_dir, exist_ok=True)
                tmp_path = rem_path + ".stage.tmp"
                with open(tmp_path, "wb") as wf:
                    wf.write(base64.b64decode(it["content_b64"]))
                os.replace(tmp_path, rem_path)
        p = subprocess.run([cli, "decide", base, decision, "--reason", "Homelab OS 网页工作台人工确认"], capture_output=True, text=True)
        if p.returncode == 0:
            to_path = ""
            try:
                to_path = json.loads(p.stdout).get("to", "")
            except Exception:
                pass
            out["applied"].append({"file": rel, "to": to_path})
            continue
        if os.path.exists(os.path.join(target_dir, base)):
            out["already"].append({"file": rel})
            continue
        err_msg = (p.stdout or p.stderr or "decide failed").strip()[:200]
        out["failed"].append({"file": rel, "error": err_msg})
    else:
        sub = rel[len("_candidates/"):]
        src = os.path.join(cand_dir, sub)
        dst_root = approved_dir if decision == "approve" else rejected_dir
        dst = os.path.join(dst_root, sub)
        if not os.path.exists(src):
            if os.path.exists(dst):
                out["already"].append({"file": rel})
            else:
                out["failed"].append({"file": rel, "error": "not found on authority"})
            continue
        os.makedirs(os.path.dirname(dst), exist_ok=True)
        shutil.move(src, dst)
        out["applied"].append({"file": rel, "to": dst})
print(json.dumps(out, ensure_ascii=False))
`

func execRemoteFleetDecide(ctx context.Context, sshHost, remoteCandDir, vaultDir, decision string, relPaths []string) (*remoteDecideResp, error) {
	type reqItem struct {
		Rel        string `json:"rel"`
		Base       string `json:"base"`
		ContentB64 string `json:"content_b64,omitempty"`
	}
	items := make([]reqItem, 0, len(relPaths))
	for _, rp := range relPaths {
		abs, rel, err := resolveCandidatePath(vaultDir, rp)
		if err != nil {
			return nil, err
		}
		base := filepath.Base(rel)
		if !safeCandidateBaseRe.MatchString(base) {
			return nil, fmt.Errorf("unsafe candidate filename: %s", base)
		}
		item := reqItem{Rel: rel, Base: base}
		// Include local bytes for newly-created remember candidates that have not yet
		// been forwarded by the 30-minute fleet-vault-sync job, so approval never fails
		// with "no candidates" on the authority.
		if strings.HasPrefix(rel, "_candidates/remember/") {
			if raw, rerr := os.ReadFile(abs); rerr == nil && len(raw) > 0 && len(raw) <= 256*1024 {
				item.ContentB64 = base64.StdEncoding.EncodeToString(raw)
			}
		}
		items = append(items, item)
	}
	payload, err := json.Marshal(map[string]any{
		"cand_dir": remoteCandDir,
		"decision": decision,
		"items":    items,
	})
	if err != nil {
		return nil, err
	}
	pyScript := fmt.Sprintf(remoteFleetDecidePyScript, base64.StdEncoding.EncodeToString(payload))

	mCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(mCtx, "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", sshHost, "python3 -")
	cmd.Stdin = strings.NewReader(pyScript)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("authority decide failed on %s: %s", sshHost, strings.TrimSpace(string(raw)))
	}
	j := extractJSONObject(string(raw))
	if j == "" {
		return nil, fmt.Errorf("invalid authority decide response from %s", sshHost)
	}
	var resp remoteDecideResp
	if err := json.Unmarshal([]byte(j), &resp); err != nil {
		return nil, err
	}
	// Mirror succeeded/already-decided moves locally so the UI reflects them immediately.
	mirrorDir := "approved"
	if decision == "reject" {
		mirrorDir = "rejected"
	}
	mirrorOne := func(rel string) {
		abs, cleanRel, err := resolveCandidatePath(vaultDir, rel)
		if err != nil {
			return
		}
		if _, err := os.Stat(abs); err != nil {
			return
		}
		var dst string
		if strings.HasPrefix(cleanRel, "_candidates/remember/") {
			dst = filepath.Join(vaultDir, "_candidates", mirrorDir, filepath.Base(cleanRel))
		} else {
			sub := strings.TrimPrefix(cleanRel, "_candidates/")
			dst = filepath.Join(vaultDir, "_candidates", mirrorDir, filepath.FromSlash(sub))
		}
		if os.MkdirAll(filepath.Dir(dst), 0o755) == nil {
			_ = os.Rename(abs, dst)
		}
	}
	for _, a := range resp.Applied {
		mirrorOne(a.File)
	}
	for _, a := range resp.Already {
		mirrorOne(a.File)
	}
	return &resp, nil
}

func extractCandidateRelPaths(args map[string]any) ([]string, bool) {
	rawList, hasList := args["relativePaths"]
	if !hasList {
		return nil, false
	}
	arr, ok := rawList.([]any)
	if !ok {
		return nil, true
	}
	seen := make(map[string]struct{}, len(arr))
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		s, ok := it.(string)
		if !ok {
			continue
		}
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out, true
}

func applySingleCandidate(ctx context.Context, bin, vaultDir, relPath string, overrideTombstone bool) (doc map[string]any, alreadyApplied bool, memID string, err error) {
	abs, rel, err := resolveCandidatePath(vaultDir, relPath)
	if err != nil {
		return nil, false, "", err
	}
	cmdArgs := []string{"candidate-apply", "-r", vaultDir, "--apply"}
	if overrideTombstone {
		cmdArgs = append(cmdArgs, "--override-tombstone")
	}
	cmdArgs = append(cmdArgs, abs)
	mCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	raw, runErr := runMemfwCLI(mCtx, bin, cmdArgs...)
	if runErr != nil {
		var errDoc map[string]any
		if j := extractJSONObject(string(raw)); j != "" && json.Unmarshal([]byte(j), &errDoc) == nil {
			code := strField(errDoc, "error")
			mid := strField(errDoc, "applied_memory_id")
			if mid == "" {
				mid = strField(errDoc, "memory_id")
			}
			if code == "already_applied" {
				return errDoc, true, mid, nil
			}
			if code != "" {
				return nil, false, "", fmt.Errorf("采纳入库被拒绝：%s", code)
			}
		}
		return nil, false, "", fmt.Errorf("candidate-apply failed: %s", strings.TrimSpace(string(raw)))
	}
	var parsed map[string]any
	if json.Unmarshal(raw, &parsed) != nil {
		parsed = map[string]any{"raw": strings.TrimSpace(string(raw))}
	}
	parsed["ok"] = true
	parsed["relativePath"] = rel
	mid := strField(parsed, "applied_memory_id")
	if mid == "" {
		mid = strField(parsed, "memory_id")
	}
	return parsed, false, mid, nil
}

func execMemfwCandidateApply(ctx context.Context, bin, vaultDir string, args map[string]any) (any, error) {
	overrideTombstone, _ := args["overrideTombstone"].(bool)
	paths, isBatch := extractCandidateRelPaths(args)
	targetPaths := paths
	if !isBatch {
		rel := strings.TrimSpace(strField(args, "relativePath"))
		if rel != "" {
			targetPaths = []string{rel}
		}
	}
	if len(targetPaths) == 0 {
		return nil, errors.New("relativePath or relativePaths is required")
	}

	// Fast authoritative path: when fleet-vault is a mirror of ha500 authority,
	// approve directly on the authority via fleet-candidates (~0.4s for 15 items!)
	// so fleet-vault-sync never reverts decisions and Agents can consume approved/.
	if sshHost, remoteCandDir := discoverFleetCandAuthority(vaultDir); sshHost != "" {
		resp, err := execRemoteFleetDecide(ctx, sshHost, remoteCandDir, vaultDir, "approve", targetPaths)
		invalidateMemfwOverviewCache()
		if err != nil {
			return nil, err
		}
		if !isBatch {
			if len(resp.Failed) > 0 {
				return nil, errors.New(resp.Failed[0].Error)
			}
			return map[string]any{
				"ok":           true,
				"authority":    sshHost,
				"relativePath": targetPaths[0],
				"staged":       true,
			}, nil
		}
		return map[string]any{
			"ok":                  true,
			"batch":               true,
			"authority":           sshHost,
			"staged":              true,
			"total":               len(targetPaths),
			"appliedCount":        len(resp.Applied),
			"alreadyAppliedCount": len(resp.Already),
			"failedCount":         len(resp.Failed),
			"applied":             resp.Applied,
			"alreadyApplied":      resp.Already,
			"failed":              resp.Failed,
		}, nil
	}

	if isBatch {
		applied := make([]map[string]any, 0, len(paths))
		already := make([]map[string]any, 0)
		failed := make([]map[string]any, 0)
		for _, p := range paths {
			_, isAlready, mid, err := applySingleCandidate(ctx, bin, vaultDir, p, overrideTombstone)
			if err != nil {
				failed = append(failed, map[string]any{"relativePath": p, "error": err.Error()})
				continue
			}
			if isAlready {
				already = append(already, map[string]any{"relativePath": p, "memoryId": mid})
				continue
			}
			applied = append(applied, map[string]any{"relativePath": p, "memoryId": mid})
		}
		invalidateMemfwOverviewCache()
		return map[string]any{
			"ok":                  true,
			"batch":               true,
			"total":               len(paths),
			"appliedCount":        len(applied),
			"alreadyAppliedCount": len(already),
			"failedCount":         len(failed),
			"applied":             applied,
			"alreadyApplied":      already,
			"failed":              failed,
		}, nil
	}

	doc, isAlready, mid, err := applySingleCandidate(ctx, bin, vaultDir, targetPaths[0], overrideTombstone)
	invalidateMemfwOverviewCache()
	if err != nil {
		return nil, err
	}
	if isAlready {
		if mid != "" {
			return nil, fmt.Errorf("该候选已采纳入库（编号 %s），无需重复写入", mid)
		}
		return nil, errors.New("该候选已采纳入库，无需重复写入")
	}
	return doc, nil
}

func archiveOneCandidate(vaultDir, relPath string) (archivedTo string, alreadyRejected bool, err error) {
	abs, rel, err := resolveCandidatePath(vaultDir, relPath)
	if err != nil {
		return "", false, err
	}
	if strings.HasPrefix(rel, "_candidates/rejected/") {
		return rel, true, nil
	}
	subRel := strings.TrimPrefix(rel, "_candidates/")
	dst := filepath.Join(vaultDir, "_candidates", "rejected", filepath.FromSlash(subRel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", false, err
	}
	if err := os.Rename(abs, dst); err != nil {
		return "", false, err
	}
	dstRel, _ := filepath.Rel(vaultDir, dst)
	return filepath.ToSlash(dstRel), false, nil
}

func execMemfwCandidateReject(ctx context.Context, vaultDir string, args map[string]any) (any, error) {
	invalidateMemfwOverviewCache()
	sshHost, remoteCandDir := discoverFleetCandAuthority(vaultDir)
	if bulk, _ := args["bulkEmptyNightly"].(bool); bulk {
		nightlyDir := filepath.Join(vaultDir, "_candidates", "nightly")
		var emptyPaths []string
		_ = filepath.WalkDir(nightlyDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
				return nil
			}
			rel, _ := filepath.Rel(vaultDir, path)
			info := parseNightlySummary(path, filepath.ToSlash(rel))
			if empty, _ := info["isEmpty"].(bool); empty {
				emptyPaths = append(emptyPaths, filepath.ToSlash(rel))
			}
			return nil
		})
		if sshHost != "" && len(emptyPaths) > 0 {
			moved := 0
			for i := 0; i < len(emptyPaths); i += 50 {
				end := min(i+50, len(emptyPaths))
				resp, err := execRemoteFleetDecide(ctx, sshHost, remoteCandDir, vaultDir, "reject", emptyPaths[i:end])
				if err != nil {
					return nil, err
				}
				moved += len(resp.Applied)
			}
			return map[string]any{"ok": true, "bulkEmptyNightly": true, "authority": sshHost, "moved": moved}, nil
		}
		dstDir := filepath.Join(vaultDir, "_candidates", "rejected", "nightly")
		if err := os.MkdirAll(dstDir, 0o755); err != nil {
			return nil, err
		}
		moved := 0
		for _, rel := range emptyPaths {
			if _, alreadyRej, err := archiveOneCandidate(vaultDir, rel); err == nil && !alreadyRej {
				moved++
			}
		}
		return map[string]any{"ok": true, "bulkEmptyNightly": true, "moved": moved}, nil
	}

	if paths, isBatch := extractCandidateRelPaths(args); isBatch {
		if sshHost != "" {
			resp, err := execRemoteFleetDecide(ctx, sshHost, remoteCandDir, vaultDir, "reject", paths)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"ok":          true,
				"batch":       true,
				"authority":   sshHost,
				"moved":       len(resp.Applied),
				"skipped":     len(resp.Already),
				"failedCount": len(resp.Failed),
				"failed":      resp.Failed,
				"reversible":  true,
			}, nil
		}
		moved := 0
		skipped := 0
		failed := make([]map[string]any, 0)
		for _, p := range paths {
			_, alreadyRej, err := archiveOneCandidate(vaultDir, p)
			if err != nil {
				failed = append(failed, map[string]any{"relativePath": p, "error": err.Error()})
				continue
			}
			if alreadyRej {
				skipped++
			} else {
				moved++
			}
		}
		return map[string]any{
			"ok":          true,
			"batch":       true,
			"moved":       moved,
			"skipped":     skipped,
			"failedCount": len(failed),
			"failed":      failed,
			"reversible":  true,
		}, nil
	}

	rel := strField(args, "relativePath")
	if sshHost != "" {
		resp, err := execRemoteFleetDecide(ctx, sshHost, remoteCandDir, vaultDir, "reject", []string{rel})
		if err != nil {
			return nil, err
		}
		if len(resp.Failed) > 0 {
			return nil, errors.New(resp.Failed[0].Error)
		}
		return map[string]any{
			"ok":         true,
			"authority":  sshHost,
			"from":       rel,
			"reversible": true,
		}, nil
	}
	dstRel, alreadyRej, err := archiveOneCandidate(vaultDir, rel)
	if err != nil {
		return nil, err
	}
	if alreadyRej {
		return map[string]any{"ok": true, "relativePath": rel, "alreadyRejected": true}, nil
	}
	return map[string]any{
		"ok":         true,
		"from":       rel,
		"archivedTo": dstRel,
		"reversible": true,
	}, nil
}
