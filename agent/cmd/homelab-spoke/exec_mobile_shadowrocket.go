package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	shadowrocketConfName       = "homelab-ai-split.conf"
	shadowrocketUploadFilename = "homelab-ai-split-v2.conf"
	shadowrocketDefaultPort    = "8080"
)

var (
	srVersionRe        = regexp.MustCompile(`v\d+(?:\.\d+)+`)
	srGroupIntervalRe  = regexp.MustCompile(`interval=(\d+)`)
	srGroupToleranceRe = regexp.MustCompile(`tolerance=(\d+)`)
	srGroupRegexRe     = regexp.MustCompile(`policy-regex-filter=(.+)$`)
	srProtectedDomains = map[string]bool{
		"local":            true,
		"lan":              true,
		"ts.net":           true,
		"tailscale.com":    true,
		"tailscale.io":     true,
		"cdn.jsdelivr.net": true,
	}
)

type srProxyGroup struct {
	Name                 string `json:"name"`
	Type                 string `json:"type"`
	IntervalSec          int    `json:"intervalSec,omitempty"`
	ToleranceMs          int    `json:"toleranceMs,omitempty"`
	Regex                string `json:"regex,omitempty"`
	HasNegativeLookahead bool   `json:"hasNegativeLookahead"`
}

type srConfigSummary struct {
	Exists                 bool           `json:"exists"`
	Filename               string         `json:"filename"`
	DisplayPath            string         `json:"displayPath"`
	Version                string         `json:"version"`
	SizeBytes              int64          `json:"sizeBytes"`
	UpdatedAt              int64          `json:"updatedAt"`
	TotalLines             int            `json:"totalLines"`
	DNSDirectSystem        bool           `json:"dnsDirectSystem"`
	DNSDirectFallbackProxy bool           `json:"dnsDirectFallbackProxy"`
	IPv6Disabled           bool           `json:"ipv6Disabled"`
	DNSServer              string         `json:"dnsServer,omitempty"`
	Groups                 []srProxyGroup `json:"groups"`
	QuicRejectCount        int            `json:"quicRejectCount"`
	DirectCidrCount        int            `json:"directCidrCount"`
	AGYRuleCount           int            `json:"agyRuleCount"`
	AIRuleCount            int            `json:"aiRuleCount"`
	CNDirectDomainCount    int            `json:"cnDirectDomainCount"`
	HasGeoIPCN             bool           `json:"hasGeoipCn"`
	RuleSetURLs            []string       `json:"ruleSetUrls"`
	DirectPublicIPs        []string       `json:"directPublicIps"`
	CNDirectDomains        []string       `json:"cnDirectDomains"`
}

type srWiFiFile struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Size        int64  `json:"size"`
	Date        string `json:"date,omitempty"`
	AllowDelete bool   `json:"allowDelete"`
}

type srWiFiStatus struct {
	Host             string       `json:"host"`
	URL              string       `json:"url"`
	Reachable        bool         `json:"reachable"`
	LatencyMs        int64        `json:"latencyMs,omitempty"`
	Files            []srWiFiFile `json:"files,omitempty"`
	HasTargetConfig  bool         `json:"hasTargetConfig"`
	DuplicateTargets int          `json:"duplicateTargets"`
	Error            string       `json:"error,omitempty"`
	Hint             string       `json:"hint,omitempty"`
}

type srVerifyItem struct {
	ID        string `json:"id"`
	Category  string `json:"category"` // "config" | "ruleset" | "derp" | "agy" | "wifi"
	Label     string `json:"label"`
	Target    string `json:"target,omitempty"`
	Status    string `json:"status"` // "pass" | "warn" | "fail"
	HTTPCode  int    `json:"httpCode,omitempty"`
	LatencyMs int64  `json:"latencyMs,omitempty"`
	Detail    string `json:"detail"`
}

type srVerifyReport struct {
	CheckedAt int64          `json:"checkedAt"`
	Passed    int            `json:"passed"`
	Warned    int            `json:"warned"`
	Failed    int            `json:"failed"`
	AllPass   bool           `json:"allPass"`
	Checks    []srVerifyItem `json:"checks"`
}

func shadowrocketDocsDir() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, "Library", "Mobile Documents", "iCloud~com~liguangming~Shadowrocket", "Documents")
}

func hasMobileShadowrocketCapability() bool {
	dir := shadowrocketDocsDir()
	if dir == "" {
		return false
	}
	st, err := os.Stat(dir)
	return err == nil && st.IsDir()
}

func normalizePhoneHostPort(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, ":") {
		return s
	}
	return net.JoinHostPort(s, shadowrocketDefaultPort)
}

func isPublicIPv4(cidr string) (string, bool) {
	ipStr := strings.TrimSuffix(strings.TrimSpace(cidr), "/32")
	ip := net.ParseIP(ipStr)
	if ip == nil || ip.To4() == nil {
		return "", false
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return "", false
	}
	v4 := ip.To4()
	if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
		return "", false // CGNAT / Tailscale 100.64.0.0/10
	}
	return v4.String(), true
}

func parseShadowrocketConfig(path string) (srConfigSummary, error) {
	display := "~/Library/Mobile Documents/iCloud~com~liguangming~Shadowrocket/Documents/" + filepath.Base(path)
	summary := srConfigSummary{
		Filename:        filepath.Base(path),
		DisplayPath:     display,
		Groups:          []srProxyGroup{},
		RuleSetURLs:     []string{},
		DirectPublicIPs: []string{},
		CNDirectDomains: []string{},
	}
	st, err := os.Stat(path)
	if err != nil {
		return summary, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return summary, err
	}
	summary.Exists = true
	summary.SizeBytes = st.Size()
	summary.UpdatedAt = st.ModTime().UnixMilli()

	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	summary.TotalLines = len(lines)
	section := ""
	for idx, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if idx < 5 && summary.Version == "" && strings.HasPrefix(line, "#") {
			if m := srVersionRe.FindString(line); m != "" {
				summary.Version = m
			}
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		switch section {
		case "general":
			parseGeneralLine(&summary, line)
		case "proxy group":
			if g, ok := parseProxyGroupLine(line); ok {
				summary.Groups = append(summary.Groups, g)
			}
		case "rule":
			parseRuleLine(&summary, line)
		}
	}
	if summary.Version == "" {
		summary.Version = "custom"
	}
	return summary, nil
}

func parseGeneralLine(summary *srConfigSummary, line string) {
	k, v, ok := strings.Cut(line, "=")
	if !ok {
		return
	}
	key := strings.ToLower(strings.TrimSpace(k))
	val := strings.TrimSpace(v)
	switch key {
	case "dns-direct-system":
		summary.DNSDirectSystem = strings.EqualFold(val, "true")
	case "dns-direct-fallback-proxy":
		summary.DNSDirectFallbackProxy = strings.EqualFold(val, "true")
	case "ipv6":
		summary.IPv6Disabled = strings.EqualFold(val, "false")
	case "dns-server":
		summary.DNSServer = val
	}
}

func parseProxyGroupLine(line string) (srProxyGroup, bool) {
	name, rhs, ok := strings.Cut(line, "=")
	if !ok {
		return srProxyGroup{}, false
	}
	parts := strings.Split(rhs, ",")
	g := srProxyGroup{
		Name: strings.TrimSpace(name),
		Type: strings.TrimSpace(parts[0]),
	}
	if m := srGroupIntervalRe.FindStringSubmatch(rhs); len(m) == 2 {
		_, _ = fmt.Sscanf(m[1], "%d", &g.IntervalSec)
	}
	if m := srGroupToleranceRe.FindStringSubmatch(rhs); len(m) == 2 {
		_, _ = fmt.Sscanf(m[1], "%d", &g.ToleranceMs)
	}
	if m := srGroupRegexRe.FindStringSubmatch(rhs); len(m) == 2 {
		g.Regex = strings.TrimSpace(m[1])
		g.HasNegativeLookahead = strings.Contains(g.Regex, "(?!") || strings.Contains(g.Regex, "(?<!")
	}
	return g, g.Name != ""
}

func parseRuleLine(summary *srConfigSummary, line string) {
	if strings.HasPrefix(line, "AND,") && strings.Contains(line, "UDP") && strings.Contains(line, "443") && strings.Contains(line, "REJECT") {
		summary.QuicRejectCount++
		return
	}
	parts := strings.Split(line, ",")
	if len(parts) < 3 {
		return
	}
	kind := strings.ToUpper(strings.TrimSpace(parts[0]))
	target := strings.TrimSpace(parts[1])
	policy := strings.TrimSpace(parts[2])
	switch kind {
	case "IP-CIDR":
		if strings.EqualFold(policy, "DIRECT") {
			summary.DirectCidrCount++
			if strings.HasSuffix(target, "/32") {
				if pubIP, ok := isPublicIPv4(target); ok {
					summary.DirectPublicIPs = append(summary.DirectPublicIPs, pubIP)
				}
			}
		}
	case "RULE-SET":
		summary.RuleSetURLs = append(summary.RuleSetURLs, target)
	case "GEOIP":
		if strings.EqualFold(target, "CN") && strings.EqualFold(policy, "DIRECT") {
			summary.HasGeoIPCN = true
		}
	case "DOMAIN-SUFFIX", "DOMAIN":
		switch {
		case strings.Contains(policy, "AGY"):
			summary.AGYRuleCount++
		case strings.Contains(policy, "AI"):
			summary.AIRuleCount++
		case strings.EqualFold(policy, "DIRECT"):
			summary.CNDirectDomainCount++
			if kind == "DOMAIN-SUFFIX" && !srProtectedDomains[strings.ToLower(target)] {
				summary.CNDirectDomains = append(summary.CNDirectDomains, strings.ToLower(target))
			}
		}
	}
}

func probeShadowrocketWiFi(ctx context.Context, hostPort string) srWiFiStatus {
	hp := normalizePhoneHostPort(hostPort)
	res := srWiFiStatus{
		Host: hp,
		Hint: "请在 iPhone Shadowrocket 打开「配置 → Wi-Fi 上传」并保持亮屏",
	}
	if hp == "" {
		res.Error = "未配置手机局域网地址"
		return res
	}
	res.URL = "http://" + hp
	client := &http.Client{Timeout: 2500 * time.Millisecond}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, res.URL+"/list?path=%2F", nil)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	resp, err := client.Do(req)
	if err != nil {
		res.Error = "Wi-Fi 上传服务未开启或手机已锁屏"
		return res
	}
	defer resp.Body.Close()
	res.LatencyMs = time.Since(start).Milliseconds()
	if resp.StatusCode != http.StatusOK {
		res.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return res
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		res.Error = err.Error()
		return res
	}
	var rawFiles []struct {
		Path        string `json:"path"`
		Name        string `json:"name"`
		Size        int64  `json:"size"`
		Date        string `json:"date"`
		AllowDelete bool   `json:"allow_delete"`
	}
	if err := json.Unmarshal(body, &rawFiles); err != nil {
		res.Error = "无法解析 Shadowrocket 文件列表"
		return res
	}
	res.Reachable = true
	res.Hint = "Wi-Fi 上传服务在线，可直接一键推送最新配置"
	targetCount := 0
	for _, f := range rawFiles {
		res.Files = append(res.Files, srWiFiFile{
			Name:        f.Name,
			Path:        f.Path,
			Size:        f.Size,
			Date:        f.Date,
			AllowDelete: f.AllowDelete,
		})
		if f.Name == shadowrocketUploadFilename {
			res.HasTargetConfig = true
			targetCount++
		}
	}
	if targetCount > 1 {
		res.DuplicateTargets = targetCount - 1
	}
	return res
}

func uploadShadowrocketToWiFi(ctx context.Context, confPath, hostPort string) (map[string]any, error) {
	hp := normalizePhoneHostPort(hostPort)
	if hp == "" {
		return nil, errors.New("phoneHost is required")
	}
	raw, err := os.ReadFile(confPath)
	if err != nil {
		return nil, fmt.Errorf("read local shadowrocket config: %w", err)
	}
	before := probeShadowrocketWiFi(ctx, hp)
	if !before.Reachable {
		return nil, errors.New("无法连接手机 Wi-Fi 上传端口（请先在 Shadowrocket 打开「配置 → Wi-Fi 上传」并保持亮屏）")
	}
	oldPaths := make(map[string]bool)
	for _, f := range before.Files {
		if f.Name == shadowrocketUploadFilename && f.AllowDelete {
			oldPaths[f.Path] = true
		}
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("path", "/"); err != nil {
		return nil, err
	}
	part, err := mw.CreateFormFile("files[]", shadowrocketUploadFilename)
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(raw); err != nil {
		return nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	client := &http.Client{Timeout: 10 * time.Second}
	uploadURL := "http://" + hp + "/upload"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("wifi upload failed: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("wifi upload rejected with HTTP %d", resp.StatusCode)
	}

	cleaned := 0
	for oldPath := range oldPaths {
		if err := deleteWiFiConfigPath(ctx, client, hp, oldPath); err == nil {
			cleaned++
		}
	}
	after := probeShadowrocketWiFi(ctx, hp)
	return map[string]any{
		"ok":           true,
		"uploadedFile": shadowrocketUploadFilename,
		"bytes":        len(raw),
		"cleanedOld":   cleaned,
		"wifi":         after,
	}, nil
}

func deleteWiFiConfigPath(ctx context.Context, client *http.Client, hostPort, remotePath string) error {
	form := url.Values{}
	form.Set("path", remotePath)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+hostPort+"/delete", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("delete HTTP %d", resp.StatusCode)
	}
	return nil
}

func cleanWiFiDuplicates(ctx context.Context, hostPort string) (map[string]any, error) {
	hp := normalizePhoneHostPort(hostPort)
	st := probeShadowrocketWiFi(ctx, hp)
	if !st.Reachable {
		return nil, errors.New("无法连接手机 Wi-Fi 上传端口")
	}
	var matching []srWiFiFile
	for _, f := range st.Files {
		if f.Name == shadowrocketUploadFilename && f.AllowDelete {
			matching = append(matching, f)
		}
	}
	if len(matching) <= 1 {
		return map[string]any{"ok": true, "cleaned": 0, "wifi": st}, nil
	}
	sort.Slice(matching, func(i, j int) bool { return matching[i].Date > matching[j].Date })
	client := &http.Client{Timeout: 5 * time.Second}
	cleaned := 0
	for _, dup := range matching[1:] {
		if err := deleteWiFiConfigPath(ctx, client, hp, dup.Path); err == nil {
			cleaned++
		}
	}
	after := probeShadowrocketWiFi(ctx, hp)
	return map[string]any{"ok": true, "cleaned": cleaned, "wifi": after}, nil
}

func mutateShadowrocketDirectDomain(confPath, domain string, add bool) (bool, error) {
	d := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(domain), "."))
	if !add && srProtectedDomains[d] {
		return false, fmt.Errorf("domain %q is protected and cannot be removed", d)
	}
	raw, err := os.ReadFile(confPath)
	if err != nil {
		return false, err
	}
	ruleLine := "DOMAIN-SUFFIX," + d + ",DIRECT"
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")

	existingIdx := -1
	for i, l := range lines {
		if strings.EqualFold(strings.TrimSpace(l), ruleLine) {
			existingIdx = i
			break
		}
	}
	if add {
		if existingIdx >= 0 {
			return false, nil
		}
		insertAt := len(lines)
		for i, l := range lines {
			t := strings.TrimSpace(l)
			if strings.Contains(t, "完整 10 万") || strings.HasPrefix(t, "RULE-SET,") {
				insertAt = i
				break
			}
		}
		updated := make([]string, 0, len(lines)+1)
		updated = append(updated, lines[:insertAt]...)
		updated = append(updated, ruleLine)
		updated = append(updated, lines[insertAt:]...)
		lines = updated
	} else {
		if existingIdx < 0 {
			return false, nil
		}
		lines = append(lines[:existingIdx], lines[existingIdx+1:]...)
	}

	backupShadowrocketConfig(confPath, raw)
	out := strings.Join(lines, "\n")
	tmpPath := confPath + ".tmp"
	if err := os.WriteFile(tmpPath, []byte(out), 0o644); err != nil {
		return false, err
	}
	if err := os.Rename(tmpPath, confPath); err != nil {
		_ = os.Remove(tmpPath)
		return false, err
	}
	return true, nil
}

func backupShadowrocketConfig(confPath string, raw []byte) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return
	}
	dir := filepath.Join(home, ".local", "state", "homelab-ci", "backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	name := fmt.Sprintf("%s.%d.bak", filepath.Base(confPath), time.Now().Unix())
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
		return
	}
}

func (c spokeConfig) execMobileAction(ctx context.Context, action string, args map[string]any) (any, error) {
	dir := shadowrocketDocsDir()
	if dir == "" {
		return nil, errors.New("shadowrocket iCloud directory not available on this spoke")
	}
	confPath := filepath.Join(dir, shadowrocketConfName)
	phoneHost := strField(args, "phoneHost")

	switch action {
	case "mobile.shadowrocket_status":
		cfg, err := parseShadowrocketConfig(confPath)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		wifi := probeShadowrocketWiFi(ctx, phoneHost)
		out := map[string]any{
			"ok":     true,
			"config": cfg,
			"wifi":   wifi,
		}
		if verify, _ := args["verify"].(bool); verify {
			out["verification"] = runShadowrocketVerification(ctx, cfg, wifi)
		}
		return out, nil

	case "mobile.shadowrocket_action":
		op := strings.ToLower(strField(args, "op"))
		switch op {
		case "push_wifi":
			return uploadShadowrocketToWiFi(ctx, confPath, phoneHost)
		case "clean_wifi_dups":
			return cleanWiFiDuplicates(ctx, phoneHost)
		case "add_direct_domain", "remove_direct_domain":
			add := op == "add_direct_domain"
			domain := strings.ToLower(strings.TrimPrefix(strField(args, "domain"), "."))
			changed, err := mutateShadowrocketDirectDomain(confPath, domain, add)
			if err != nil {
				return nil, err
			}
			cfg, _ := parseShadowrocketConfig(confPath)
			res := map[string]any{
				"ok":      true,
				"op":      op,
				"domain":  domain,
				"changed": changed,
				"config":  cfg,
			}
			if pushWifi, _ := args["pushWifi"].(bool); pushWifi && phoneHost != "" {
				pushRes, pushErr := uploadShadowrocketToWiFi(ctx, confPath, phoneHost)
				if pushErr != nil {
					res["wifiPushError"] = pushErr.Error()
				} else {
					res["wifiPush"] = pushRes
				}
			}
			return res, nil
		default:
			return nil, fmt.Errorf("unsupported mobile op: %s", op)
		}
	default:
		return nil, fmt.Errorf("unsupported mobile action: %s", action)
	}
}
