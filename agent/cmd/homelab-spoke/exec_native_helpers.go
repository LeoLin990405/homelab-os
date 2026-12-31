package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var uciSecretKeyRe = regexp.MustCompile(`(?i)(pass|password|secret|token|psk|private|privkey|key|credential|auth|pwd)`)

func extractJSONObject(raw string) string {
	s := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	if start := strings.IndexByte(s, '{'); start >= 0 {
		s = s[start:]
	}
	if end := strings.LastIndexByte(s, '}'); end >= 0 {
		s = s[:end+1]
	}
	return s
}

func stringSliceField(args map[string]any, key string) []string {
	if args == nil {
		return nil
	}
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil
	}
	var out []string
	switch v := raw.(type) {
	case []string:
		out = append(out, v...)
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				s = strings.TrimSpace(s)
				if s != "" {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

func parseSafeUCISummary(raw string) (map[string]any, []map[string]any, string) {
	counts := map[string]int{}
	var items []map[string]any
	var safeLines []string
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || !strings.Contains(s, "=") {
			continue
		}
		k, v, _ := strings.Cut(s, "=")
		if uciSecretKeyRe.MatchString(k) {
			continue
		}
		sec := strings.SplitN(k, ".", 2)[0]
		counts[sec]++
		safeLines = append(safeLines, s)
		if len(items) < 40 {
			items = append(items, map[string]any{"section": sec, "key": k, "value": strings.Trim(v, "'\"")})
		}
	}
	sections := make(map[string]any, len(counts))
	for k, v := range counts {
		sections[k] = v
	}
	return sections, items, strings.Join(safeLines, "\n")
}

func parseBrewOutdated(raw []byte) []map[string]any {
	var doc struct {
		Formulae []struct {
			Name              string   `json:"name"`
			InstalledVersions []string `json:"installed_versions"`
			CurrentVersion    string   `json:"current_version"`
		} `json:"formulae"`
		Casks []struct {
			Name              string `json:"name"`
			InstalledVersions any    `json:"installed_versions"`
			CurrentVersion    string `json:"current_version"`
		} `json:"casks"`
	}
	if err := json.Unmarshal([]byte(extractJSONObject(string(raw))), &doc); err != nil {
		return nil
	}
	items := make([]map[string]any, 0, len(doc.Formulae)+len(doc.Casks))
	for _, f := range doc.Formulae {
		cur := ""
		if len(f.InstalledVersions) > 0 {
			cur = f.InstalledVersions[0]
		}
		items = append(items, map[string]any{"name": f.Name, "kind": "formula", "current": cur, "target": f.CurrentVersion})
	}
	for _, c := range doc.Casks {
		cur := ""
		if s, ok := c.InstalledVersions.(string); ok {
			cur = s
		} else if list, ok := c.InstalledVersions.([]any); ok && len(list) > 0 {
			cur = fmt.Sprint(list[0])
		}
		items = append(items, map[string]any{"name": c.Name, "kind": "cask", "current": cur, "target": c.CurrentVersion})
	}
	return items
}

func parsePmsetOutput(raw string) (map[string]any, []map[string]any) {
	settings := map[string]any{}
	var items []map[string]any
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasSuffix(s, ":") {
			continue
		}
		if fields := strings.Fields(s); len(fields) >= 2 {
			k, v := fields[0], strings.Join(fields[1:], " ")
			settings[k] = v
			items = append(items, map[string]any{"key": k, "value": v})
		}
	}
	return settings, items
}

func parseWSLList(raw string) []map[string]any {
	clean := strings.ReplaceAll(strings.ReplaceAll(strings.TrimPrefix(raw, "\ufeff"), "\x00", ""), "\r", "")
	var items []map[string]any
	for _, line := range strings.Split(clean, "\n") {
		s := strings.TrimSpace(line)
		upper := strings.ToUpper(s)
		if s == "" || strings.HasPrefix(s, "**") || strings.HasPrefix(s, "#<") || (strings.Contains(upper, "NAME") && strings.Contains(upper, "STATE") && strings.Contains(upper, "VERSION")) {
			continue
		}
		isDefault := strings.HasPrefix(s, "*")
		fields := strings.Fields(strings.TrimSpace(strings.TrimPrefix(s, "*")))
		if len(fields) >= 3 {
			if _, err := strconv.Atoi(fields[2]); err == nil {
				items = append(items, map[string]any{"name": fields[0], "state": fields[1], "version": fields[2], "default": isDefault})
			}
		}
	}
	return items
}

func parseKeyValueLines(raw string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return out
}
