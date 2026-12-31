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
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// memfwCLIMu serializes Python memfw CLI invocations on this Spoke so
	// concurrent UI polls and background telemetry sweeps never contend on SQLite.
	memfwCLIMu sync.Mutex

	memfwOverviewMu      sync.Mutex
	memfwOverviewCacheAt time.Time
	memfwOverviewCache   map[string]any
)

func runMemfwCLI(ctx context.Context, bin string, args ...string) ([]byte, error) {
	memfwCLIMu.Lock()
	defer memfwCLIMu.Unlock()
	return runCmd(ctx, bin, args...)
}

func runMemfwCLIRaw(ctx context.Context, bin string, args ...string) ([]byte, error) {
	memfwCLIMu.Lock()
	defer memfwCLIMu.Unlock()
	return exec.CommandContext(ctx, bin, args...).Output()
}

func invalidateMemfwOverviewCache() {
	memfwOverviewMu.Lock()
	memfwOverviewCache = nil
	memfwOverviewCacheAt = time.Time{}
	memfwOverviewMu.Unlock()

	memfwStatusCacheMu.Lock()
	memfwStatusCache = nil
	memfwStatusCacheAt = time.Time{}
	memfwStatusCacheMu.Unlock()
}

func findMemfwVaultDir() string {
	home, _ := os.UserHomeDir()
	for _, sub := range []string{"fleet-vault", "vault"} {
		p := filepath.Join(home, ".local", "share", "memfw", sub)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return p
		}
	}
	return ""
}

func resolveCandidatePath(vaultDir, relPath string) (string, string, error) {
	rel := filepath.ToSlash(strings.TrimSpace(relPath))
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "..") || strings.Contains(rel, "\x00") {
		return "", "", errors.New("invalid relativePath")
	}
	if !strings.HasPrefix(rel, "_candidates/") || !strings.HasSuffix(strings.ToLower(rel), ".md") {
		return "", "", errors.New("candidate path must stay inside _candidates/*.md")
	}
	candRoot := filepath.Join(vaultDir, "_candidates")
	abs := filepath.Clean(filepath.Join(vaultDir, filepath.FromSlash(rel)))
	relCheck, err := filepath.Rel(candRoot, abs)
	if err != nil || strings.HasPrefix(relCheck, "..") {
		return "", "", errors.New("candidate path escapes _candidates")
	}
	// Resolve symlinks to prevent escaping the vault.
	realRoot, err1 := filepath.EvalSymlinks(candRoot)
	realFile, err2 := filepath.EvalSymlinks(abs)
	if err1 == nil && err2 == nil {
		if r2, err := filepath.Rel(realRoot, realFile); err != nil || strings.HasPrefix(r2, "..") {
			return "", "", errors.New("candidate symlink escapes _candidates")
		}
	}
	return abs, rel, nil
}

func countMarkdownFiles(dir string) int {
	n := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			n++
		}
		return nil
	})
	return n
}

func trimYAMLQuote(v string) string {
	s := strings.TrimSpace(v)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

// parseRememberCandidateFile reads a memfw staged remember candidate directly
// from disk in ~1ms, avoiding Python CLI startup and SQLite lock contention.
func parseRememberCandidateFile(absPath, relPath string) (map[string]any, bool) {
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return nil, false
	}
	txt := string(raw)
	title := strings.TrimSuffix(filepath.Base(absPath), ".md")
	status := "pending"
	applied := false
	appliedMemID := ""
	createdAt := ""
	var tags []string
	var related []string
	var suggestions []map[string]any
	body := txt

	if strings.HasPrefix(txt, "---\n") || strings.HasPrefix(txt, "---\r\n") {
		rest := txt[4:]
		if idx := strings.Index(rest, "\n---\n"); idx >= 0 {
			fm := rest[:idx]
			body = strings.TrimSpace(rest[idx+5:])
			section := ""
			var curSug map[string]any
			flushSug := func() {
				if curSug != nil && strField(curSug, "memory_id") != "" {
					suggestions = append(suggestions, curSug)
				}
				curSug = nil
			}
			for _, line := range strings.Split(fm, "\n") {
				rawLine := strings.TrimRight(line, "\r")
				trimmed := strings.TrimSpace(rawLine)
				if trimmed == "" {
					continue
				}
				indent := len(rawLine) - len(strings.TrimLeft(rawLine, " "))
				if indent == 0 && !strings.HasPrefix(trimmed, "- ") {
					flushSug()
					section = ""
					if k, v, ok := strings.Cut(trimmed, ":"); ok {
						val := trimYAMLQuote(v)
						switch k {
						case "title":
							if val != "" {
								title = val
							}
						case "status":
							if val != "" {
								status = strings.ToLower(val)
							}
						case "applied":
							if strings.EqualFold(val, "true") {
								applied = true
							}
						case "applied_memory_id":
							if val != "" && val != "null" && val != "~" {
								appliedMemID = val
							}
						case "created_at":
							if val != "" {
								createdAt = val
							}
						case "tags", "related", "suggestions":
							section = k
						}
					}
					continue
				}
				// Top-level list items under tags / related / suggestions (ignore nested metadata copies)
				switch section {
				case "tags":
					if strings.HasPrefix(trimmed, "- ") {
						if t := trimYAMLQuote(strings.TrimPrefix(trimmed, "- ")); t != "" {
							tags = append(tags, t)
						}
					}
				case "related":
					if strings.HasPrefix(trimmed, "- ") {
						if r := trimYAMLQuote(strings.TrimPrefix(trimmed, "- ")); r != "" {
							related = append(related, r)
						}
					}
				case "suggestions":
					if strings.HasPrefix(trimmed, "- ") {
						flushSug()
						curSug = map[string]any{}
						itemRest := strings.TrimPrefix(trimmed, "- ")
						if k, v, ok := strings.Cut(itemRest, ":"); ok {
							curSug[strings.TrimSpace(k)] = trimYAMLQuote(v)
						}
					} else if curSug != nil {
						if k, v, ok := strings.Cut(trimmed, ":"); ok {
							key := strings.TrimSpace(k)
							val := trimYAMLQuote(v)
							if key == "score" {
								if f, err := strconv.ParseFloat(val, 64); err == nil {
									curSug[key] = f
									continue
								}
							}
							curSug[key] = val
						}
					}
				}
			}
			flushSug()
		}
	}

	isApplied := applied || status == "applied" || appliedMemID != ""
	if isApplied {
		status = "applied"
	}

	var updatedAt int64
	if createdAt != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, createdAt); err == nil {
			updatedAt = parsed.UnixMilli()
		} else if parsed, err := time.Parse(time.RFC3339, createdAt); err == nil {
			updatedAt = parsed.UnixMilli()
		}
	}
	if updatedAt == 0 {
		if st, err := os.Stat(absPath); err == nil {
			updatedAt = st.ModTime().UnixMilli()
		}
	}

	cat := "remember"
	if isApplied {
		cat = "approved"
	}
	item := map[string]any{
		"relativePath":      relPath,
		"path":              absPath,
		"category":          cat,
		"title":             title,
		"body":              body,
		"status":            status,
		"applied_memory_id": nil,
		"tags":              tags,
		"related":           related,
		"suggestions":       suggestions,
		"updatedAt":         updatedAt,
	}
	if appliedMemID != "" {
		item["applied_memory_id"] = appliedMemID
	}
	return item, isApplied
}

func scanRememberDir(vaultDir string) (pending []map[string]any, applied []map[string]any) {
	remDir := filepath.Join(vaultDir, "_candidates", "remember")
	_ = filepath.WalkDir(remDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			return nil
		}
		rel, err := filepath.Rel(vaultDir, path)
		if err != nil {
			return nil
		}
		item, isApplied := parseRememberCandidateFile(path, filepath.ToSlash(rel))
		if item == nil {
			return nil
		}
		if isApplied {
			applied = append(applied, item)
		} else {
			pending = append(pending, item)
		}
		return nil
	})
	sortByUpdated := func(s []map[string]any) {
		sort.Slice(s, func(i, j int) bool {
			ti, _ := s[i]["updatedAt"].(int64)
			tj, _ := s[j]["updatedAt"].(int64)
			return ti > tj
		})
	}
	sortByUpdated(pending)
	sortByUpdated(applied)
	return pending, applied
}

func candidateCounts(vaultDir string) (map[string]int, []map[string]any, []map[string]any) {
	cRoot := filepath.Join(vaultDir, "_candidates")
	pendingRem, appliedRem := scanRememberDir(vaultDir)
	counts := map[string]int{
		"remember": len(pendingRem),
		"nightly":  countMarkdownFiles(filepath.Join(cRoot, "nightly")),
		"approved": countMarkdownFiles(filepath.Join(cRoot, "approved")) + len(appliedRem),
		"rejected": countMarkdownFiles(filepath.Join(cRoot, "rejected")),
	}
	return counts, pendingRem, appliedRem
}

var nightlySignalCountRe = regexp.MustCompile(`(?m)^##\s+.*\s+\((\d+)\)\s*$`)

func parseNightlySummary(absPath, relPath string) map[string]any {
	raw, _ := os.ReadFile(absPath)
	txt := string(raw)
	title := strings.TrimSuffix(filepath.Base(absPath), ".md")
	signals := 0
	for _, m := range nightlySignalCountRe.FindAllStringSubmatch(txt, -1) {
		if len(m) >= 2 {
			if v, err := strconv.Atoi(m[1]); err == nil {
				signals += v
			}
		}
	}
	for _, ln := range strings.Split(txt, "\n") {
		s := strings.TrimSpace(ln)
		if strings.HasPrefix(s, "# ") {
			title = strings.TrimSpace(strings.TrimPrefix(s, "# "))
			break
		}
	}
	snippet := txt
	if len(snippet) > 1200 {
		snippet = snippet[:1200] + "\n..."
	}
	var mtime int64
	if st, err := os.Stat(absPath); err == nil {
		mtime = st.ModTime().UnixMilli()
	}
	return map[string]any{
		"relativePath": relPath,
		"path":         absPath,
		"category":     "nightly",
		"title":        title,
		"body":         snippet,
		"signalCount":  signals,
		"isEmpty":      signals == 0,
		"updatedAt":    mtime,
	}
}

func listVaultDirCandidates(vaultDir, category, query string, limit int) []map[string]any {
	baseDir := filepath.Join(vaultDir, "_candidates", category)
	q := strings.ToLower(strings.TrimSpace(query))
	type fileRec struct {
		abs   string
		rel   string
		mtime int64
	}
	var files []fileRec
	_ = filepath.WalkDir(baseDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			return nil
		}
		rel, err := filepath.Rel(vaultDir, path)
		if err != nil {
			return nil
		}
		var mt int64
		if fi, err := d.Info(); err == nil {
			mt = fi.ModTime().UnixMilli()
		}
		files = append(files, fileRec{abs: path, rel: filepath.ToSlash(rel), mtime: mt})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].mtime > files[j].mtime })

	out := make([]map[string]any, 0, min(len(files), limit))
	for _, f := range files {
		if category == "nightly" {
			item := parseNightlySummary(f.abs, f.rel)
			if q != "" && !strings.Contains(strings.ToLower(fmt.Sprint(item["title"])+fmt.Sprint(item["body"])), q) {
				continue
			}
			out = append(out, item)
		} else {
			raw, _ := os.ReadFile(f.abs)
			txt := string(raw)
			title := strings.TrimSuffix(filepath.Base(f.abs), ".md")
			for _, ln := range strings.Split(txt, "\n") {
				s := strings.TrimSpace(ln)
				if strings.HasPrefix(s, "title:") {
					title = trimYAMLQuote(strings.TrimPrefix(s, "title:"))
					break
				}
				if strings.HasPrefix(s, "# ") {
					title = strings.TrimSpace(strings.TrimPrefix(s, "# "))
					break
				}
			}
			if q != "" && !strings.Contains(strings.ToLower(title+txt), q) {
				continue
			}
			if len(txt) > 1200 {
				txt = txt[:1200] + "\n..."
			}
			out = append(out, map[string]any{
				"relativePath": f.rel,
				"path":         f.abs,
				"category":     category,
				"title":        title,
				"body":         txt,
				"updatedAt":    f.mtime,
			})
		}
		if len(out) >= limit {
			break
		}
	}
	return out
}

func (c spokeConfig) execMemfwAction(ctx context.Context, action string, args map[string]any) (any, error) {
	bin := findMemfwBin()
	vaultDir := findMemfwVaultDir()
	if bin == "" || vaultDir == "" {
		return nil, errors.New("memfw CLI or vault not found on this Spoke")
	}

	switch action {
	case "memfw.overview":
		return execMemfwOverview(ctx, bin, vaultDir)
	case "memfw.candidates_list":
		return execMemfwCandidatesList(vaultDir, args)
	case "memfw.candidate_preview":
		return execMemfwCandidatePreview(ctx, bin, vaultDir, args)
	case "memfw.candidate_apply":
		return execMemfwCandidateApply(ctx, bin, vaultDir, args)
	case "memfw.candidate_reject":
		return execMemfwCandidateReject(ctx, vaultDir, args)
	case "memfw.search":
		return execMemfwSearch(ctx, bin, vaultDir, args)
	case "memfw.show":
		return execMemfwShow(ctx, bin, vaultDir, args)
	case "memfw.add":
		return execMemfwAdd(ctx, bin, vaultDir, args)
	case "memfw.layer_set":
		return execMemfwLayerSet(ctx, bin, vaultDir, args)
	case "memfw.dream_run":
		return execMemfwDreamRun(ctx, bin, vaultDir, args)
	default:
		return nil, fmt.Errorf("unsupported memfw action: %s", action)
	}
}

func execMemfwOverview(ctx context.Context, bin, vaultDir string) (any, error) {
	counts, _, _ := candidateCounts(vaultDir)

	memfwOverviewMu.Lock()
	if memfwOverviewCache != nil && time.Since(memfwOverviewCacheAt) < 15*time.Second {
		cached := make(map[string]any, len(memfwOverviewCache))
		for k, v := range memfwOverviewCache {
			cached[k] = v
		}
		memfwOverviewMu.Unlock()
		cached["candidates"] = counts
		return cached, nil
	}
	memfwOverviewMu.Unlock()

	// Reuse collectLocalMemfw (serialized via memfwCLIMu + 30s cache) without
	// spawning a redundant third Python `memfw stats` process.
	st := collectLocalMemfw(ctx)
	statsDoc := map[string]any{}
	if st != nil {
		statsDoc["memory_count"] = st.Memories
		statsDoc["memories"] = st.Memories
	}
	res := map[string]any{
		"ok":         true,
		"vaultDir":   vaultDir,
		"status":     st,
		"stats":      statsDoc,
		"candidates": counts,
		"updatedAt":  time.Now().UnixMilli(),
	}
	memfwOverviewMu.Lock()
	memfwOverviewCache = res
	memfwOverviewCacheAt = time.Now()
	memfwOverviewMu.Unlock()
	return res, nil
}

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
	encoded := base64.StdEncoding.EncodeToString(payload)
	pyScript := fmt.Sprintf(`import base64, json, os, shutil, subprocess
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
`, encoded)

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

func execMemfwSearch(ctx context.Context, bin, vaultDir string, args map[string]any) (any, error) {
	query := strings.TrimSpace(strField(args, "query"))
	layer := strings.ToLower(strField(args, "layer"))
	limit := 30
	if v, ok := args["limit"].(float64); ok && v >= 1 && v <= 100 {
		limit = int(v)
	}
	mCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	if query != "" {
		raw, err := runMemfwCLI(mCtx, bin, "search", "-r", vaultDir, query, "--limit", strconv.Itoa(limit), "--json")
		if err != nil {
			return nil, fmt.Errorf("memfw search failed: %w", err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, errors.New("invalid memfw search JSON")
		}
		doc["ok"] = true
		return doc, nil
	}

	raw, err := runMemfwCLI(mCtx, bin, "list", "-r", vaultDir, "--json")
	if err != nil {
		return nil, fmt.Errorf("memfw list failed: %w", err)
	}
	// memfw list --json may emit trailing warning lines after JSON; extract first JSON object.
	jsonStr := extractJSONObject(string(raw))
	var doc struct {
		Memories []map[string]any `json:"memories"`
		Warnings []string         `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &doc); err != nil {
		return nil, errors.New("invalid memfw list JSON")
	}
	filtered := make([]map[string]any, 0, min(len(doc.Memories), limit))
	for i := len(doc.Memories) - 1; i >= 0; i-- {
		m := doc.Memories[i]
		title := strField(m, "title")
		if strings.HasPrefix(title, "feedback-change-event-") {
			continue
		}
		if layer != "" && layer != "all" && !strings.EqualFold(strField(m, "layer"), layer) {
			continue
		}
		filtered = append(filtered, m)
		if len(filtered) >= limit {
			break
		}
	}
	return map[string]any{
		"ok":       true,
		"mode":     "browse",
		"total":    len(doc.Memories),
		"results":  filtered,
		"warnings": doc.Warnings,
	}, nil
}

func execMemfwShow(ctx context.Context, bin, vaultDir string, args map[string]any) (any, error) {
	id := strings.TrimSpace(strField(args, "memoryId"))
	mCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	raw, err := runMemfwCLI(mCtx, bin, "show", "-r", vaultDir, id, "--json")
	if err != nil {
		return nil, fmt.Errorf("memfw show failed: %w", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, errors.New("invalid memfw show JSON")
	}
	doc["ok"] = true
	return doc, nil
}

func execMemfwAdd(ctx context.Context, bin, vaultDir string, args map[string]any) (any, error) {
	title := strings.TrimSpace(strField(args, "title"))
	body := strings.TrimSpace(strField(args, "body"))
	layer := strings.ToLower(strField(args, "layer"))
	if layer == "" {
		layer = "current"
	}
	cmdArgs := []string{"add", "-r", vaultDir, "--title", title, "--body", body, "--layer", layer, "--apply"}
	if priv := strings.ToLower(strField(args, "privacy")); priv == "public" || priv == "shared" || priv == "local-private" {
		cmdArgs = append(cmdArgs, "--privacy", priv)
	}
	mCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	raw, err := runMemfwCLI(mCtx, bin, cmdArgs...)
	invalidateMemfwOverviewCache()
	if err != nil {
		return nil, fmt.Errorf("memfw add failed: %s", strings.TrimSpace(string(raw)))
	}
	return map[string]any{"ok": true, "output": strings.TrimSpace(string(raw))}, nil
}

func execMemfwLayerSet(ctx context.Context, bin, vaultDir string, args map[string]any) (any, error) {
	id := strings.TrimSpace(strField(args, "memoryId"))
	layer := strings.ToLower(strField(args, "layer"))
	mCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	raw, err := runMemfwCLI(mCtx, bin, "layer-set", "-r", vaultDir, "--apply", id, layer)
	invalidateMemfwOverviewCache()
	if err != nil {
		return nil, fmt.Errorf("memfw layer-set failed: %s", strings.TrimSpace(string(raw)))
	}
	return map[string]any{"ok": true, "memoryId": id, "layer": layer, "output": strings.TrimSpace(string(raw))}, nil
}

func execMemfwDreamRun(ctx context.Context, bin, vaultDir string, args map[string]any) (any, error) {
	mode := strings.ToLower(strField(args, "mode"))
	if mode == "" {
		mode = "dream"
	}
	mCtx, cancel := context.WithTimeout(ctx, 80*time.Second)
	defer cancel()
	var raw []byte
	var err error
	if mode == "expire" {
		raw, err = runMemfwCLI(mCtx, bin, "candidates-expire", "-r", vaultDir)
	} else {
		raw, err = runMemfwCLI(mCtx, bin, "dream", "run", "-r", vaultDir)
	}
	invalidateMemfwOverviewCache()
	if err != nil {
		return nil, fmt.Errorf("memfw %s failed: %s", mode, strings.TrimSpace(string(raw)))
	}
	return map[string]any{"ok": true, "mode": mode, "result": jsonOrRaw(raw)}, nil
}
