package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/httpx"
	"homelab-agent/internal/mcp"
)

var reValidPingTarget = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,126}[a-zA-Z0-9]$`)

func nonEmptyOr(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

func inspectLocalResolvers() []mcp.DNSResolverCheck {
	checks := []mcp.DNSResolverCheck{}
	seen := map[string]bool{}
	for _, path := range []string{"/etc/resolv.conf", "/tmp/resolv.conf.d/resolv.conf.auto"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			t := strings.TrimSpace(line)
			if !strings.HasPrefix(t, "nameserver ") {
				continue
			}
			addr := strings.TrimSpace(strings.TrimPrefix(t, "nameserver "))
			if addr == "" || seen[addr] {
				continue
			}
			seen[addr] = true
			scope := "local"
			detail := "本机分流解析器"
			if ip := net.ParseIP(addr); ip != nil && !ip.IsLoopback() && !ip.IsPrivate() {
				scope = "direct"
				detail = "公网直连上游 DNS"
			}
			checks = append(checks, mcp.DNSResolverCheck{
				Name:    path,
				Address: addr,
				Scope:   scope,
				Status:  "ok",
				Detail:  detail,
			})
		}
	}
	return checks
}

func buildDNSLeakReport(lanes []mcp.EgressLaneResult, guards mcp.EgressGuardrails) *mcp.DNSLeakReport {
	resolvers := inspectLocalResolvers()
	var directCC, proxyCC, resiCC string
	for _, l := range lanes {
		switch l.ID {
		case "direct":
			directCC = strings.ToUpper(strings.TrimSpace(l.CountryCode))
			if directCC == "" && strings.Contains(l.Country, "中国") {
				directCC = "CN"
			}
		case "proxy":
			proxyCC = strings.ToUpper(strings.TrimSpace(l.CountryCode))
		case "residential":
			resiCC = strings.ToUpper(strings.TrimSpace(l.CountryCode))
		}
	}
	effectiveProxyCC := resiCC
	if effectiveProxyCC == "" {
		effectiveProxyCC = proxyCC
	}

	if guards.StunReject {
		resolvers = append(resolvers, mcp.DNSResolverCheck{
			Name:    "sing-box STUN/DNS 分流护栏",
			Address: "rule: stun->reject",
			Scope:   "proxy",
			Status:  "ok",
			Detail:  "已阻断 WebRTC STUN 直连探测",
		})
	}
	if effectiveProxyCC != "" {
		resolvers = append(resolvers, mcp.DNSResolverCheck{
			Name:    "海外代理出口归属校验",
			Address: effectiveProxyCC,
			Scope:   "proxy",
			Status:  "ok",
			Detail:  fmt.Sprintf("AI / 海外流量落地 %s，与家宽 %s 隔离", effectiveProxyCC, nonEmptyOr(directCC, "CN")),
		})
	}

	leaking := false
	summary := "DNS 解析分流与出口归属隔离正常，未发现直连泄露风险"
	if effectiveProxyCC == "" {
		leaking = true
		summary = "海外代理出口未就绪，部分域名可能回退至本地家宽 DNS"
	} else if directCC != "" && effectiveProxyCC == directCC {
		leaking = true
		summary = fmt.Sprintf("检测到海外代理出口（%s）与家宽直连同区，请检查代理分流规则", effectiveProxyCC)
	}
	return &mcp.DNSLeakReport{
		Leaking:       leaking,
		Summary:       summary,
		DirectCountry: directCC,
		ProxyCountry:  effectiveProxyCC,
		Resolvers:     resolvers,
	}
}

func selectPrimaryAILane(lanes []mcp.EgressLaneResult) *mcp.EgressLaneResult {
	for i := range lanes {
		if lanes[i].ID == "residential" && lanes[i].Online {
			return &lanes[i]
		}
	}
	for i := range lanes {
		if lanes[i].ID == "proxy" && lanes[i].Online {
			return &lanes[i]
		}
	}
	return nil
}

func evalIPTrustFactor(aiLane *mcp.EgressLaneResult) mcp.ClaudeTrustFactor {
	if aiLane == nil {
		return mcp.ClaudeTrustFactor{
			ID: "ip_type", Label: "AI 出口 IP 性质", Status: "fail",
			Detail: "未检测到在线 AI 出口（住宅专线与代理出口均离线）", Delta: -45,
		}
	}
	if aiLane.PurityScore >= 88 {
		return mcp.ClaudeTrustFactor{
			ID: "ip_type", Label: "AI 出口 IP 性质", Status: "pass",
			Detail: fmt.Sprintf("%s（%s · AS%d %s）", aiLane.IPType, aiLane.IP, aiLane.ASN, aiLane.Org), Delta: 0,
		}
	}
	if aiLane.PurityScore >= 75 {
		return mcp.ClaudeTrustFactor{
			ID: "ip_type", Label: "AI 出口 IP 性质", Status: "warn",
			Detail: fmt.Sprintf("%s（%s · 商业网络，偶发人机质询）", aiLane.IPType, aiLane.IP), Delta: -12,
		}
	}
	return mcp.ClaudeTrustFactor{
		ID: "ip_type", Label: "AI 出口 IP 性质", Status: "fail",
		Detail: fmt.Sprintf("%s（%s · 机房段易触发 Claude 风控）", aiLane.IPType, aiLane.IP), Delta: -28,
	}
}

func evalTargetTrustFactors(targets []mcp.EgressTargetResult) []mcp.ClaudeTrustFactor {
	var apiTarget, webTarget *mcp.EgressTargetResult
	for i := range targets {
		switch targets[i].Name {
		case "Anthropic API":
			apiTarget = &targets[i]
		case "Claude Web":
			webTarget = &targets[i]
		}
	}
	out := make([]mcp.ClaudeTrustFactor, 0, 2)
	if apiTarget != nil && apiTarget.Reachable && apiTarget.RiskFlag != "blocked" {
		out = append(out, mcp.ClaudeTrustFactor{
			ID: "anthropic_api", Label: "Anthropic API 端点", Status: "pass",
			Detail: fmt.Sprintf("HTTP %d · %.0f ms，API 直连无封禁", apiTarget.HTTPStatus, apiTarget.LatencyMs), Delta: 0,
		})
	} else {
		detail := "Anthropic API 探测超时或不可达"
		if apiTarget != nil && apiTarget.HTTPStatus > 0 {
			detail = fmt.Sprintf("HTTP %d（%s）", apiTarget.HTTPStatus, nonEmptyOr(apiTarget.RiskFlag, "异常"))
		}
		out = append(out, mcp.ClaudeTrustFactor{
			ID: "anthropic_api", Label: "Anthropic API 端点", Status: "fail", Detail: detail, Delta: -25,
		})
	}
	if webTarget != nil {
		switch webTarget.RiskFlag {
		case "":
			if webTarget.Reachable {
				out = append(out, mcp.ClaudeTrustFactor{
					ID: "claude_web", Label: "Claude Web / CF 风险", Status: "pass",
					Detail: fmt.Sprintf("HTTP %d · %.0f ms，未触发拦截", webTarget.HTTPStatus, webTarget.LatencyMs), Delta: 0,
				})
			} else {
				out = append(out, mcp.ClaudeTrustFactor{
					ID: "claude_web", Label: "Claude Web / CF 风险", Status: "warn",
					Detail: "Claude Web 探针超时", Delta: -15,
				})
			}
		case "cf_challenge":
			out = append(out, mcp.ClaudeTrustFactor{
				ID: "claude_web", Label: "Claude Web / CF 风险", Status: "warn",
				Detail: "裸探针触发 CF 浏览器 JS 质询（正常浏览器通常可过）", Delta: -4,
			})
		default:
			out = append(out, mcp.ClaudeTrustFactor{
				ID: "claude_web", Label: "Claude Web / CF 风险", Status: "fail",
				Detail: fmt.Sprintf("HTTP %d（%s，出口 IP 可能已被限流或封禁）", webTarget.HTTPStatus, webTarget.RiskFlag), Delta: -22,
			})
		}
	}
	return out
}

func buildClaudeTrustReport(lanes []mcp.EgressLaneResult, targets []mcp.EgressTargetResult, guards mcp.EgressGuardrails, dnsLeak *mcp.DNSLeakReport) *mcp.ClaudeTrustReport {
	aiLane := selectPrimaryAILane(lanes)
	factors := make([]mcp.ClaudeTrustFactor, 0, 6)
	factors = append(factors, evalIPTrustFactor(aiLane))
	factors = append(factors, evalTargetTrustFactors(targets)...)

	if guards.ResiProxyListening {
		factors = append(factors, mcp.ClaudeTrustFactor{
			ID: "resi_isolation", Label: "住宅专线独立端口 (:7899)", Status: "pass",
			Detail: "AI 流量与普通代理通道物理隔离", Delta: 0,
		})
	} else {
		factors = append(factors, mcp.ClaudeTrustFactor{
			ID: "resi_isolation", Label: "住宅专线独立端口 (:7899)", Status: "warn",
			Detail: "未检测到 :7899 独立住宅通道，当前回退普通代理", Delta: -8,
		})
	}
	if guards.StunReject {
		factors = append(factors, mcp.ClaudeTrustFactor{
			ID: "stun_guard", Label: "STUN / WebRTC 护栏", Status: "pass",
			Detail: "网关层已启用 STUN Reject，避免真实家宽 IP 泄露", Delta: 0,
		})
	} else {
		factors = append(factors, mcp.ClaudeTrustFactor{
			ID: "stun_guard", Label: "STUN / WebRTC 护栏", Status: "warn",
			Detail: "未检测到网关级 STUN Reject 规则", Delta: -8,
		})
	}
	if dnsLeak != nil && !dnsLeak.Leaking {
		factors = append(factors, mcp.ClaudeTrustFactor{
			ID: "dns_consistency", Label: "DNS 与出口国一致性", Status: "pass",
			Detail: dnsLeak.Summary, Delta: 0,
		})
	} else {
		detail := "DNS 与代理出口可能存在不一致"
		if dnsLeak != nil && dnsLeak.Summary != "" {
			detail = dnsLeak.Summary
		}
		factors = append(factors, mcp.ClaudeTrustFactor{
			ID: "dns_consistency", Label: "DNS 与出口国一致性", Status: "warn",
			Detail: detail, Delta: -10,
		})
	}

	score := 100
	for _, f := range factors {
		score += f.Delta
	}
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}

	grade, verdict := "D", "高风控风险，建议立即切换住宅专线或检查代理节点"
	switch {
	case score >= 92:
		grade, verdict = "A+", "极佳纯净度，适合 Claude Code / ChatGPT 长期稳定使用"
	case score >= 84:
		grade, verdict = "A", "纯净度良好，日常使用 Claude / OpenAI / Gemini 顺畅"
	case score >= 70:
		grade, verdict = "B", "基本可用，偶发 Cloudflare 质询，建议优先走住宅专线"
	case score >= 50:
		grade, verdict = "C", "机房特征偏明显，重度 Claude 对话存在风控风险"
	}

	rep := &mcp.ClaudeTrustReport{Score: score, Grade: grade, Verdict: verdict, Factors: factors}
	if aiLane != nil {
		rep.LaneID = aiLane.ID
		rep.ExitIP = aiLane.IP
	}
	return rep
}

func validatePublicPingTarget(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("请输入域名或公网 IP")
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			s = u.Hostname()
		}
	}
	s = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
	if s == "localhost" || strings.HasSuffix(s, ".local") || strings.HasSuffix(s, ".lan") || strings.HasSuffix(s, ".internal") {
		return "", fmt.Errorf("仅支持探测公网域名或公网 IP")
	}
	if ip := net.ParseIP(s); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return "", fmt.Errorf("禁止探测私网或回环地址")
		}
		if ip4 := ip.To4(); ip4 != nil && tailscaleCGNAT.Contains(ip4) {
			return "", fmt.Errorf("禁止探测私网或 CGNAT 地址")
		}
		return s, nil
	}
	if !reValidPingTarget.MatchString(s) || !strings.Contains(s, ".") {
		return "", fmt.Errorf("无效的目标域名格式")
	}
	return s, nil
}

func probeSinglePingLane(ctx context.Context, id, label, host, proxyURL, localIP string) mcp.EgressPingLane {
	out := mcp.EgressPingLane{ID: id, Label: label}
	if id == "residential" && proxyURL == "" {
		out.Error = "住宅专线 :7899 未运行"
		return out
	}
	if proxyURL == "" {
		dialer := &net.Dialer{Timeout: egressDialTimeout}
		if ip := net.ParseIP(strings.TrimSpace(localIP)); ip != nil {
			dialer.LocalAddr = &net.TCPAddr{IP: ip}
		}
		t0 := time.Now()
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, "443"))
		if err == nil {
			out.TCPMs = round1(float64(time.Since(t0).Milliseconds()))
			_ = conn.Close()
		}
	}

	client := makeEgressClient(proxyURL, localIP)
	t1 := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+host+"/", nil)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	req.Header.Set("User-Agent", "HomeLabOS/3")
	resp, err := client.Do(req)
	if err != nil {
		reqGet, gErr := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/", nil)
		if gErr == nil {
			reqGet.Header.Set("User-Agent", "HomeLabOS/3")
			t1 = time.Now()
			resp, err = client.Do(reqGet)
		}
	}
	if err != nil {
		out.Error = err.Error()
		return out
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	out.HTTPMs = round1(float64(time.Since(t1).Milliseconds()))
	out.HTTPStatus = resp.StatusCode
	out.Reachable = resp.StatusCode > 0 && resp.StatusCode < 500
	return out
}

func (h servicesRoutes) handleV2EgressPing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	target, err := validatePublicPingTarget(r.URL.Query().Get("target"))
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}

	h.a.cache.mu.RLock()
	sys := h.a.cache.cachedSystem
	h.a.cache.mu.RUnlock()
	lanIP := strings.TrimSpace(sys.LanIP)
	if lanIP == "" {
		lanIP = readLanIPv4(h.a.siteConfig())
	}
	wanIP := strings.TrimSpace(sys.WanIP)
	guards := inspectHomeBroadbandGuards(lanIP)
	resiProxy := ""
	if lanIP != "" && guards.ResiProxyListening {
		resiProxy = "http://" + net.JoinHostPort(lanIP, "7899")
	}

	lanes := make([]mcp.EgressPingLane, 3)
	specs := []struct {
		idx               int
		id, label, p, lip string
	}{
		{0, "direct", "家宽直连 (Direct)", "", wanIP},
		{1, "proxy", "VPS 代理出口 (Auto)", "", ""},
		{2, "residential", "AI 住宅专线 (:7899)", resiProxy, ""},
	}
	var wg sync.WaitGroup
	for _, sp := range specs {
		wg.Add(1)
		go func(idx int, id, label, proxy, lip string) {
			defer recoverTask("egress.ping")
			defer wg.Done()
			lanes[idx] = probeSinglePingLane(r.Context(), id, label, target, proxy, lip)
		}(sp.idx, sp.id, sp.label, sp.p, sp.lip)
	}
	wg.Wait()

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, mcp.EgressPingResult{
		Target:    target,
		CheckedAt: time.Now().UnixMilli(),
		Lanes:     lanes,
	})
}
