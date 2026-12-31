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

type rememberFrontmatter struct {
	title        string
	status       string
	applied      bool
	appliedMemID string
	createdAt    string
	tags         []string
	related      []string
	suggestions  []map[string]any
}

func parseRememberFrontmatter(fm, defaultTitle string) rememberFrontmatter {
	out := rememberFrontmatter{title: defaultTitle, status: "pending"}
	section := ""
	var curSug map[string]any
	flushSug := func() {
		if curSug != nil && strField(curSug, "memory_id") != "" {
			out.suggestions = append(out.suggestions, curSug)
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
						out.title = val
					}
				case "status":
					if val != "" {
						out.status = strings.ToLower(val)
					}
				case "applied":
					if strings.EqualFold(val, "true") {
						out.applied = true
					}
				case "applied_memory_id":
					if val != "" && val != "null" && val != "~" {
						out.appliedMemID = val
					}
				case "created_at":
					if val != "" {
						out.createdAt = val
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
					out.tags = append(out.tags, t)
				}
			}
		case "related":
			if strings.HasPrefix(trimmed, "- ") {
				if r := trimYAMLQuote(strings.TrimPrefix(trimmed, "- ")); r != "" {
					out.related = append(out.related, r)
				}
			}
		case "suggestions":
			if strings.HasPrefix(trimmed, "- ") {
				flushSug()
				curSug = map[string]any{}
				if k, v, ok := strings.Cut(strings.TrimPrefix(trimmed, "- "), ":"); ok {
					curSug[strings.TrimSpace(k)] = trimYAMLQuote(v)
				}
			} else if curSug != nil {
				if k, v, ok := strings.Cut(trimmed, ":"); ok {
					key, val := strings.TrimSpace(k), trimYAMLQuote(v)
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
	return out
}

// parseRememberCandidateFile reads a memfw staged remember candidate directly
// from disk in ~1ms, avoiding Python CLI startup and SQLite lock contention.
func parseRememberCandidateFile(absPath, relPath string) (map[string]any, bool) {
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return nil, false
	}
	txt := string(raw)
	defaultTitle := strings.TrimSuffix(filepath.Base(absPath), ".md")
	meta := rememberFrontmatter{title: defaultTitle, status: "pending"}
	body := txt
	if strings.HasPrefix(txt, "---\n") || strings.HasPrefix(txt, "---\r\n") {
		rest := txt[4:]
		if idx := strings.Index(rest, "\n---\n"); idx >= 0 {
			meta = parseRememberFrontmatter(rest[:idx], defaultTitle)
			body = strings.TrimSpace(rest[idx+5:])
		}
	}
	isApplied := meta.applied || meta.status == "applied" || meta.appliedMemID != ""
	if isApplied {
		meta.status = "applied"
	}
	var updatedAt int64
	if meta.createdAt != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, meta.createdAt); err == nil {
			updatedAt = parsed.UnixMilli()
		} else if parsed, err := time.Parse(time.RFC3339, meta.createdAt); err == nil {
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
		"title":             meta.title,
		"body":              body,
		"status":            meta.status,
		"applied_memory_id": nil,
		"tags":              meta.tags,
		"related":           meta.related,
		"suggestions":       meta.suggestions,
		"updatedAt":         updatedAt,
	}
	if meta.appliedMemID != "" {
		item["applied_memory_id"] = meta.appliedMemID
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
