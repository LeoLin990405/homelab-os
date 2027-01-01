package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

func runShadowrocketVerification(ctx context.Context, cfg srConfigSummary, wifi srWiFiStatus) srVerifyReport {
	var checks []srVerifyItem
	checks = append(checks, runStaticConfigChecks(cfg)...)

	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		netItems []srVerifyItem
	)
	addItem := func(it srVerifyItem) {
		mu.Lock()
		netItems = append(netItems, it)
		mu.Unlock()
	}

	httpClient := &http.Client{Timeout: 6 * time.Second}
	for i, ruleURL := range cfg.RuleSetURLs {
		idx := i
		u := ruleURL
		wg.Add(1)
		go func() {
			defer recoverTask("mobile.verify.ruleset")
			defer wg.Done()
			addItem(checkRuleSetURL(ctx, httpClient, idx, u))
		}()
	}

	if len(cfg.DirectPublicIPs) > 0 {
		derpIP := cfg.DirectPublicIPs[0]
		wg.Add(1)
		go func() {
			defer recoverTask("mobile.verify.derp")
			defer wg.Done()
			addItem(checkPrivateDERP(ctx, derpIP))
		}()
	}

	wg.Add(1)
	go func() {
		defer recoverTask("mobile.verify.agy")
		defer wg.Done()
		addItem(checkAGYEndpoint(ctx, httpClient))
	}()

	wg.Wait()
	sort.Slice(netItems, func(i, j int) bool { return netItems[i].ID < netItems[j].ID })
	checks = append(checks, netItems...)
	checks = append(checks, buildWiFiVerifyItem(wifi))

	report := srVerifyReport{
		CheckedAt: time.Now().UnixMilli(),
		Checks:    checks,
	}
	for _, c := range checks {
		switch c.Status {
		case "pass":
			report.Passed++
		case "warn":
			report.Warned++
		default:
			report.Failed++
		}
	}
	report.AllPass = report.Failed == 0
	return report
}

func runStaticConfigChecks(cfg srConfigSummary) []srVerifyItem {
	var items []srVerifyItem
	if !cfg.Exists {
		return []srVerifyItem{{
			ID: "01_config", Category: "config", Label: "iCloud 主配置文件", Status: "fail",
			Detail: "未找到 " + shadowrocketConfName,
		}}
	}
	dnsOK := cfg.DNSDirectSystem && !cfg.DNSDirectFallbackProxy
	dnsStatus, dnsDetail := "pass", "dns-direct-system=true · 国内域名直连运营商最近 CDN"
	if !dnsOK {
		dnsStatus, dnsDetail = "fail", "建议开启 dns-direct-system=true 且关闭 dns-direct-fallback-proxy"
	}
	items = append(items, srVerifyItem{
		ID: "01_dns", Category: "config", Label: "国内原生 DNS 加速", Status: dnsStatus, Detail: dnsDetail,
	})

	negGroups := []string{}
	for _, g := range cfg.Groups {
		if g.HasNegativeLookahead {
			negGroups = append(negGroups, g.Name)
		}
	}
	regexStatus, regexDetail := "pass", fmt.Sprintf("%d 个策略组全部使用兼容正则", len(cfg.Groups))
	if len(negGroups) > 0 {
		regexStatus = "fail"
		regexDetail = "含 Shadowrocket 不支持的负向预查 (?!): " + strings.Join(negGroups, ", ")
	}
	items = append(items, srVerifyItem{
		ID: "02_regex", Category: "config", Label: "策略组正则兼容性", Status: regexStatus, Detail: regexDetail,
	})

	quicStatus, quicDetail := "pass", fmt.Sprintf("已屏蔽 %d 条 Google/AGY/AI UDP 443 QUIC", cfg.QuicRejectCount)
	if cfg.QuicRejectCount < 5 {
		quicStatus, quicDetail = "warn", fmt.Sprintf("仅 %d 条 QUIC 屏蔽规则，建议保留完整防假死列表", cfg.QuicRejectCount)
	}
	items = append(items, srVerifyItem{
		ID: "03_quic", Category: "config", Label: "QUIC UDP 443 防假死", Status: quicStatus, Detail: quicDetail,
	})

	cnStatus, cnDetail := "pass", fmt.Sprintf("内置 %d 条国内秒开域名 + %d 条规则集 + GEOIP,CN", cfg.CNDirectDomainCount, len(cfg.RuleSetURLs))
	if !cfg.HasGeoIPCN || len(cfg.RuleSetURLs) == 0 {
		cnStatus, cnDetail = "warn", "缺少 GEOIP,CN,DIRECT 或远端国内规则集"
	}
	items = append(items, srVerifyItem{
		ID: "04_cn_split", Category: "config", Label: "国内 App 分流完整度", Status: cnStatus, Detail: cnDetail,
	})
	return items
}

func checkRuleSetURL(ctx context.Context, client *http.Client, idx int, rawURL string) srVerifyItem {
	name := filepath.Base(rawURL)
	item := srVerifyItem{
		ID:       fmt.Sprintf("10_ruleset_%02d", idx),
		Category: "ruleset",
		Label:    "国内规则集 · " + name,
		Target:   rawURL,
	}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		item.Status = "fail"
		item.Detail = err.Error()
		return item
	}
	resp, err := client.Do(req)
	item.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		item.Status = "fail"
		item.Detail = "拉取超时或网络不可达: " + err.Error()
		return item
	}
	defer resp.Body.Close()
	item.HTTPCode = resp.StatusCode
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	lines := bytes.Count(body, []byte{'\n'})
	if resp.StatusCode == http.StatusOK && len(body) > 128 {
		item.Status = "pass"
		item.Detail = fmt.Sprintf("HTTP 200 · %d 行 · %.1f KB", lines, float64(len(body))/1024.0)
	} else {
		item.Status = "fail"
		item.Detail = fmt.Sprintf("HTTP %d · 返回体过小 (%d B)", resp.StatusCode, len(body))
	}
	return item
}

func checkPrivateDERP(ctx context.Context, ip string) srVerifyItem {
	target := "https://" + net.JoinHostPort(ip, "34433") + "/"
	item := srVerifyItem{
		ID:       "20_derp",
		Category: "derp",
		Label:    "私有 CN2 GIA DERP 节点",
		Target:   target,
	}
	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		item.Status = "fail"
		item.Detail = err.Error()
		return item
	}
	resp, err := client.Do(req)
	item.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		item.Status = "fail"
		item.Detail = "DERP 端口不可达: " + err.Error()
		return item
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16<<10))
	item.HTTPCode = resp.StatusCode
	if resp.StatusCode >= 200 && resp.StatusCode < 500 {
		item.Status = "pass"
		item.Detail = fmt.Sprintf("TLS/HTTPS 可达 (HTTP %d · %dms)", resp.StatusCode, item.LatencyMs)
	} else {
		item.Status = "warn"
		item.Detail = fmt.Sprintf("DERP 返回 HTTP %d", resp.StatusCode)
	}
	return item
}

func checkAGYEndpoint(ctx context.Context, client *http.Client) srVerifyItem {
	target := "https://antigravity.google/"
	item := srVerifyItem{
		ID:       "30_agy",
		Category: "agy",
		Label:    "AGY 纯 TCP 远程入口",
		Target:   target,
	}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, target, nil)
	if err != nil {
		item.Status = "fail"
		item.Detail = err.Error()
		return item
	}
	resp, err := client.Do(req)
	item.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		item.Status = "warn"
		item.Detail = "当前出口探活失败: " + err.Error()
		return item
	}
	defer resp.Body.Close()
	item.HTTPCode = resp.StatusCode
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		item.Status = "pass"
		item.Detail = fmt.Sprintf("HTTP %d · %dms", resp.StatusCode, item.LatencyMs)
	} else {
		item.Status = "warn"
		item.Detail = fmt.Sprintf("HTTP %d · %dms", resp.StatusCode, item.LatencyMs)
	}
	return item
}

func buildWiFiVerifyItem(wifi srWiFiStatus) srVerifyItem {
	item := srVerifyItem{
		ID:        "40_wifi",
		Category:  "wifi",
		Label:     "iPhone Wi-Fi 上传端口",
		Target:    wifi.URL,
		LatencyMs: wifi.LatencyMs,
	}
	if !wifi.Reachable {
		item.Status = "warn"
		item.Detail = "未开启（平时可关闭；需一键推送时再打开 Shadowrocket Wi-Fi 上传）"
		return item
	}
	if wifi.HasTargetConfig && wifi.DuplicateTargets == 0 {
		item.Status = "pass"
		item.Detail = fmt.Sprintf("在线 · 已安装 %s（共 %d 个配置文件）", shadowrocketUploadFilename, len(wifi.Files))
	} else if wifi.DuplicateTargets > 0 {
		item.Status = "warn"
		item.Detail = fmt.Sprintf("在线 · 存在 %d 个重复旧副本，可一键清理或重推", wifi.DuplicateTargets)
	} else {
		item.Status = "warn"
		item.Detail = fmt.Sprintf("在线 · 手机尚未推送 %s", shadowrocketUploadFilename)
	}
	return item
}
