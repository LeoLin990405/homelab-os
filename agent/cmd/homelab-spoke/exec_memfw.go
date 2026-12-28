package main

import (
	"context"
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
		return execMemfwCandidateReject(vaultDir, args)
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

	// Serialized via memfwCLIMu inside collectLocalMemfw & runMemfwCLI so SQLite never contends.
	st := collectLocalMemfw(ctx)
	var statsDoc map[string]any
	sCtx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	if raw, err := runMemfwCLI(sCtx, bin, "stats", "-r", vaultDir); err == nil {
		if j := extractJSONObject(string(raw)); j != "" {
			_ = json.Unmarshal([]byte(j), &statsDoc)
		}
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

func execMemfwCandidateApply(ctx context.Context, bin, vaultDir string, args map[string]any) (any, error) {
	abs, rel, err := resolveCandidatePath(vaultDir, strField(args, "relativePath"))
	if err != nil {
		return nil, err
	}
	cmdArgs := []string{"candidate-apply", "-r", vaultDir, "--apply"}
	if ov, _ := args["overrideTombstone"].(bool); ov {
		cmdArgs = append(cmdArgs, "--override-tombstone")
	}
	cmdArgs = append(cmdArgs, abs)
	mCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	raw, err := runMemfwCLI(mCtx, bin, cmdArgs...)
	invalidateMemfwOverviewCache()
	if err != nil {
		var errDoc map[string]any
		if j := extractJSONObject(string(raw)); j != "" && json.Unmarshal([]byte(j), &errDoc) == nil {
			code := strField(errDoc, "error")
			memID := strField(errDoc, "applied_memory_id")
			if memID == "" {
				memID = strField(errDoc, "memory_id")
			}
			if code == "already_applied" {
				if memID != "" {
					return nil, fmt.Errorf("该候选已采纳入库（编号 %s），无需重复写入", memID)
				}
				return nil, errors.New("该候选已采纳入库，无需重复写入")
			}
			if code != "" {
				return nil, fmt.Errorf("采纳入库被拒绝：%s", code)
			}
		}
		return nil, fmt.Errorf("candidate-apply failed: %s", strings.TrimSpace(string(raw)))
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return map[string]any{"ok": true, "relativePath": rel, "raw": strings.TrimSpace(string(raw))}, nil
	}
	doc["ok"] = true
	doc["relativePath"] = rel
	return doc, nil
}

func execMemfwCandidateReject(vaultDir string, args map[string]any) (any, error) {
	invalidateMemfwOverviewCache()
	if bulk, _ := args["bulkEmptyNightly"].(bool); bulk {
		nightlyDir := filepath.Join(vaultDir, "_candidates", "nightly")
		dstDir := filepath.Join(vaultDir, "_candidates", "rejected", "nightly")
		if err := os.MkdirAll(dstDir, 0o755); err != nil {
			return nil, err
		}
		moved := 0
		_ = filepath.WalkDir(nightlyDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
				return nil
			}
			rel, _ := filepath.Rel(vaultDir, path)
			info := parseNightlySummary(path, filepath.ToSlash(rel))
			if empty, _ := info["isEmpty"].(bool); empty {
				dst := filepath.Join(dstDir, d.Name())
				if os.Rename(path, dst) == nil {
					moved++
				}
			}
			return nil
		})
		return map[string]any{"ok": true, "bulkEmptyNightly": true, "moved": moved}, nil
	}

	abs, rel, err := resolveCandidatePath(vaultDir, strField(args, "relativePath"))
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(rel, "_candidates/rejected/") {
		return map[string]any{"ok": true, "relativePath": rel, "alreadyRejected": true}, nil
	}
	subRel := strings.TrimPrefix(rel, "_candidates/")
	dst := filepath.Join(vaultDir, "_candidates", "rejected", filepath.FromSlash(subRel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, err
	}
	if err := os.Rename(abs, dst); err != nil {
		return nil, err
	}
	dstRel, _ := filepath.Rel(vaultDir, dst)
	return map[string]any{
		"ok":         true,
		"from":       rel,
		"archivedTo": filepath.ToSlash(dstRel),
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
