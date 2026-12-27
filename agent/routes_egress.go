package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/httpx"
	"homelab-agent/internal/mcp"
)

const (
	egressCacheTTL        = 60 * time.Second
	egressPartialCacheTTL = 10 * time.Second
	egressProbeTimout     = 7 * time.Second
	egressDialTimeout     = 4500 * time.Millisecond
	egressColoTimeout     = 3500 * time.Millisecond
	egressMaxConcurrency  = 8
)

func classifyIPType(lane, org, isp, domain string) (string, int, string) {
	hay := strings.ToLower(org + " " + isp + " " + domain)
	if lane == "direct" {
		return "家宽直连", 96, "A"
	}
	dcMarkers := []string{
		"racknerd", "colocrossing", "hostpapa", "bandwagon", "it7", "digitalocean",
		"amazon", "aws", "google cloud", "microsoft", "azure", "vultr", "linode",
		"ovh", "hetzner", "choopa", "cloud", "hosting", "datacenter", "server",
		"hostodo", "virmach", "alibaba", "tencent", "oracle", "contabo",
	}
	for _, m := range dcMarkers {
		if strings.Contains(hay, m) {
			return "机房数据中心", 62, "C"
		}
	}
	resiMarkers := []string{
		"broadband", "telecom", "comcast", "verizon", "at&t", "charter", "spectrum",
		"cox", "t-mobile", "vodafone", "orange", "bt ", "virgin", "cable", "fiber",
		"residential", "isp", "mobile", "communications", "unicom", "chinanet",
	}
	for _, m := range resiMarkers {
		if strings.Contains(hay, m) {
			return "住宅 / ISP", 92, "A"
		}
	}
	return "原生 / 商业网络", 78, "B"
}

func makeEgressClient(proxyURL string, localIP string) *http.Client {
	dialer := &net.Dialer{Timeout: egressDialTimeout}
	if ip := net.ParseIP(strings.TrimSpace(localIP)); ip != nil {
		dialer.LocalAddr = &net.TCPAddr{IP: ip}
	}
	tr := &http.Transport{
		DialContext:         dialer.DialContext,
		TLSHandshakeTimeout: egressDialTimeout,
		DisableKeepAlives:   true,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
	}
	if proxyURL != "" {
		if u, err := url.Parse(proxyURL); err == nil {
			tr.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{
		Timeout:   egressProbeTimout,
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func fetchCFColo(ctx context.Context, client *http.Client) string {
	coloCtx, cancel := context.WithTimeout(ctx, egressColoTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(coloCtx, http.MethodGet, "https://www.cloudflare.com/cdn-cgi/trace", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "HomeLabOS/3")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "colo="); ok {
			return v
		}
	}
	return ""
}

func probeLaneIPWho(ctx context.Context, id, label, proxyURL, localIP string) mcp.EgressLaneResult {
	out := mcp.EgressLaneResult{ID: id, Label: label}
	client := makeEgressClient(proxyURL, localIP)
	start := time.Now()

	if id == "direct" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://myip.ipip.net/json", nil)
		if err == nil {
			req.Header.Set("User-Agent", "HomeLabOS/3")
			resp, err := client.Do(req)
			if err == nil {
				defer resp.Body.Close()
				raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
				var doc struct {
					Ret  string `json:"ret"`
					Data struct {
						IP       string   `json:"ip"`
						Location []string `json:"location"`
					} `json:"data"`
				}
				if json.Unmarshal(raw, &doc) == nil && doc.Data.IP != "" {
					out.Online = true
					out.IP = doc.Data.IP
					out.LatencyMs = round1(float64(time.Since(start).Milliseconds()))
					if len(doc.Data.Location) >= 1 {
						out.Country = doc.Data.Location[0]
						if out.Country == "中国" {
							out.CountryCode = "CN"
						}
					}
					if len(doc.Data.Location) >= 3 {
						out.City = strings.TrimSpace(doc.Data.Location[1] + " " + doc.Data.Location[2])
					}
					if len(doc.Data.Location) >= 5 {
						out.ISP = doc.Data.Location[4]
						out.Org = doc.Data.Location[4]
					}
					out.IPType, out.PurityScore, out.Grade = classifyIPType("direct", out.Org, out.ISP, "")
					return out
				}
			}
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://ipwho.is/?fields=ip,success,country,country_code,city,connection", nil)
	if err == nil {
		req.Header.Set("User-Agent", "HomeLabOS/3")
		if resp, err := client.Do(req); err == nil {
			defer resp.Body.Close()
			if raw, err := io.ReadAll(io.LimitReader(resp.Body, 16384)); err == nil {
				var doc struct {
					IP          string `json:"ip"`
					Success     bool   `json:"success"`
					Country     string `json:"country"`
					CountryCode string `json:"country_code"`
					City        string `json:"city"`
					Connection  struct {
						ASN    int    `json:"asn"`
						Org    string `json:"org"`
						ISP    string `json:"isp"`
						Domain string `json:"domain"`
					} `json:"connection"`
				}
				if json.Unmarshal(raw, &doc) == nil && doc.Success && doc.IP != "" {
					out.Online = true
					out.IP = doc.IP
					out.Country = doc.Country
					out.CountryCode = doc.CountryCode
					out.City = doc.City
					out.ASN = doc.Connection.ASN
					out.Org = doc.Connection.Org
					out.ISP = doc.Connection.ISP
					out.LatencyMs = round1(float64(time.Since(start).Milliseconds()))
					out.IPType, out.PurityScore, out.Grade = classifyIPType(id, out.Org, out.ISP, doc.Connection.Domain)
					out.Colo = fetchCFColo(ctx, client)
					return out
				}
			}
		}
	}
	if probeIPInfoFallback(ctx, client, id, start, &out) {
		return out
	}
	if probeIPAPIFallback(ctx, client, id, start, &out) {
		return out
	}
	out.Error = "ipwho/ipinfo/ip-api lookup unavailable"
	return out
}

func probeIPAPIFallback(ctx context.Context, client *http.Client, id string, start time.Time, out *mcp.EgressLaneResult) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://ip-api.com/json/?fields=status,country,countryCode,city,isp,org,as,query", nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "HomeLabOS/3")
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16384))
	if err != nil {
		return false
	}
	var doc struct {
		Status      string `json:"status"`
		Query       string `json:"query"`
		Country     string `json:"country"`
		CountryCode string `json:"countryCode"`
		City        string `json:"city"`
		ISP         string `json:"isp"`
		Org         string `json:"org"`
		AS          string `json:"as"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Status != "success" || doc.Query == "" {
		return false
	}
	asn, _ := parseIPInfoOrg(doc.AS)
	out.Online = true
	out.IP = doc.Query
	out.Country = doc.Country
	out.CountryCode = doc.CountryCode
	out.City = doc.City
	out.ASN = asn
	out.Org = doc.Org
	out.ISP = doc.ISP
	out.LatencyMs = round1(float64(time.Since(start).Milliseconds()))
	out.IPType, out.PurityScore, out.Grade = classifyIPType(id, out.Org, out.ISP, "")
	out.Colo = fetchCFColo(ctx, client)
	return true
}

func parseIPInfoOrg(raw string) (int, string) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(strings.ToUpper(raw), "AS") {
		return 0, raw
	}
	fields := strings.SplitN(raw, " ", 2)
	asn, err := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(fields[0]), "AS"))
	if err != nil {
		return 0, raw
	}
	if len(fields) == 2 {
		return asn, strings.TrimSpace(fields[1])
	}
	return asn, raw
}

func probeIPInfoFallback(ctx context.Context, client *http.Client, id string, start time.Time, out *mcp.EgressLaneResult) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://ipinfo.io/json", nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "HomeLabOS/3")
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16384))
	if err != nil {
		return false
	}
	var doc struct {
		IP      string `json:"ip"`
		City    string `json:"city"`
		Country string `json:"country"`
		Org     string `json:"org"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.IP == "" {
		return false
	}
	asn, org := parseIPInfoOrg(doc.Org)
	out.Online = true
	out.IP = doc.IP
	out.Country = doc.Country
	out.CountryCode = doc.Country
	out.City = doc.City
	out.ASN = asn
	out.Org = org
	out.ISP = org
	out.LatencyMs = round1(float64(time.Since(start).Milliseconds()))
	out.IPType, out.PurityScore, out.Grade = classifyIPType(id, out.Org, out.ISP, "")
	out.Colo = fetchCFColo(ctx, client)
	return true
}

func probeSplitTarget(ctx context.Context, name, category, lane, targetURL, proxyURL, localIP string) mcp.EgressTargetResult {
	out := mcp.EgressTargetResult{Name: name, Category: category, Lane: lane, URL: targetURL}
	client := makeEgressClient(proxyURL, localIP)
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36")
	resp, err := client.Do(req)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	defer resp.Body.Close()
	bodySnippet, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	out.HTTPStatus = resp.StatusCode
	out.LatencyMs = round1(float64(time.Since(start).Milliseconds()))
	out.Reachable = resp.StatusCode > 0 && resp.StatusCode < 500
	if cfRay := strings.TrimSpace(resp.Header.Get("cf-ray")); cfRay != "" {
		if idx := strings.LastIndexByte(cfRay, '-'); idx >= 0 && idx+1 < len(cfRay) {
			out.ExitHint = "CF-" + cfRay[idx+1:]
		}
	} else if strings.Contains(targetURL, "/cdn-cgi/trace") {
		for _, line := range strings.Split(string(bodySnippet), "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "colo="); ok {
				out.ExitHint = "CF-" + v
				break
			}
		}
	}
	if resp.StatusCode == 403 {
		if strings.EqualFold(strings.TrimSpace(resp.Header.Get("cf-mitigated")), "challenge") {
			out.RiskFlag = "cf_challenge"
		} else {
			out.RiskFlag = "blocked"
		}
	} else if resp.StatusCode == 429 {
		out.RiskFlag = "rate_limit"
	}
	return out
}

func inspectHomeBroadbandGuards(lanIP string) mcp.EgressGuardrails {
	g := mcp.EgressGuardrails{}
	if raw, err := os.ReadFile("/etc/sing-box/config.json"); err == nil {
		s := string(raw)
		g.StunReject = strings.Contains(s, `"stun"`) && strings.Contains(s, `"reject"`)
		g.ResiConfigured = strings.Contains(s, `"resi-ny"`) || strings.Contains(s, `"resi-in"`)
	}
	if raw, err := os.ReadFile("/etc/crontabs/root"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			t := strings.TrimSpace(line)
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			if strings.Contains(t, "leo-ai-failover") {
				g.FailoverCronActive = true
			}
			if strings.Contains(t, "leo-peer-watch") {
				g.PeerWatchActive = true
			}
			if strings.Contains(t, "leo-weekly-audit") {
				g.WeeklyAuditActive = true
			}
		}
	}
	if lanIP != "" {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(lanIP, "7899"), 1*time.Second)
		if err == nil {
			_ = conn.Close()
			g.ResiProxyListening = true
		}
	}
	return g
}

func (a *Agent) runEgressAudit(ctx context.Context, force bool) mcp.EgressAuditResult {
	a.cache.mu.RLock()
	cached := a.cache.egressAudit
	cachedAt := a.cache.egressChecked
	sys := a.cache.cachedSystem
	a.cache.mu.RUnlock()

	if !force && cached != nil {
		allOnline := true
		for _, l := range cached.Lanes {
			if !l.Online {
				allOnline = false
				break
			}
		}
		ttl := egressCacheTTL
		if !allOnline {
			ttl = egressPartialCacheTTL
		}
		if time.Since(cachedAt) < ttl {
			return *cached
		}
	}

	lanIP := strings.TrimSpace(sys.LanIP)
	if lanIP == "" {
		lanIP = readLanIPv4(a.siteConfig())
	}
	if lanIP == "" {
		if u, err := url.Parse(strings.TrimSpace(a.life.cfg.MihomoURL)); err == nil && u.Hostname() != "" {
			lanIP = u.Hostname()
		}
	}
	wanIP := strings.TrimSpace(sys.WanIP)
	resiProxy := ""
	if lanIP != "" {
		resiProxy = "http://" + net.JoinHostPort(lanIP, "7899")
	}

	guards := inspectHomeBroadbandGuards(lanIP)
	aiProxy := resiProxy
	if !guards.ResiProxyListening {
		aiProxy = ""
	}

	type targetSpec struct {
		name, category, lane, url, proxy, localIP string
	}
	targetSpecs := []targetSpec{
		{"Claude Web", "ai", "residential", "https://claude.ai/login", aiProxy, ""},
		{"Anthropic API", "ai", "residential", "https://api.anthropic.com/v1/messages", aiProxy, ""},
		{"ChatGPT Web", "ai", "residential", "https://chatgpt.com/", aiProxy, ""},
		{"OpenAI API", "ai", "residential", "https://api.openai.com/v1/models", aiProxy, ""},
		{"Google Gemini", "ai", "residential", "https://generativelanguage.googleapis.com/", aiProxy, ""},
		{"Perplexity", "ai", "residential", "https://www.perplexity.ai/", aiProxy, ""},
		{"GitHub Copilot", "ai", "proxy", "https://api.githubcopilot.com/_ping", "", ""},
		{"HuggingFace", "ai", "proxy", "https://huggingface.co/", "", ""},
		{"GitHub", "dev", "proxy", "https://github.com/robots.txt", "", ""},
		{"Cloudflare Edge", "dev", "proxy", "https://www.cloudflare.com/cdn-cgi/trace", "", ""},
		{"npm Registry", "dev", "proxy", "https://registry.npmjs.org/-/ping", "", ""},
		{"PyPI", "dev", "proxy", "https://pypi.org/simple/", "", ""},
		{"Docker Hub", "dev", "proxy", "https://hub.docker.com/", "", ""},
		{"Vercel", "dev", "proxy", "https://vercel.com/", "", ""},
		{"GitHub Container (GHCR)", "dev", "proxy", "https://ghcr.io/v2/", "", ""},
		{"YouTube", "media", "proxy", "https://www.youtube.com/generate_204", "", ""},
		{"Netflix", "media", "proxy", "https://www.netflix.com/", "", ""},
		{"Spotify", "media", "proxy", "https://open.spotify.com/", "", ""},
		{"Discord", "media", "proxy", "https://discord.com/api/v10/gateway", "", ""},
		{"Telegram Web", "media", "proxy", "https://web.telegram.org/", "", ""},
		{"X (Twitter)", "media", "proxy", "https://x.com/", "", ""},
		{"Reddit", "media", "proxy", "https://www.reddit.com/robots.txt", "", ""},
		{"国内出口 (IPIP)", "cn", "direct", "https://myip.ipip.net/json", "", wanIP},
		{"哔哩哔哩", "cn", "direct", "https://www.bilibili.com/", "", wanIP},
		{"微信公众平台", "cn", "direct", "https://mp.weixin.qq.com/", "", wanIP},
		{"淘宝", "cn", "direct", "https://www.taobao.com/", "", wanIP},
		{"阿里 DoH", "cn", "direct", "https://dns.alidns.com/resolve?name=taobao.com&type=A", "", wanIP},
		{"百度", "cn", "direct", "https://www.baidu.com/", "", wanIP},
	}

	res := mcp.EgressAuditResult{
		CheckedAt:  time.Now().UnixMilli(),
		Guardrails: guards,
		Lanes:      make([]mcp.EgressLaneResult, 3),
		Targets:    make([]mcp.EgressTargetResult, len(targetSpecs)),
	}

	var wg sync.WaitGroup
	laneSpecs := []struct {
		idx               int
		id, label, p, lip string
	}{
		{0, "direct", "家宽直连 (Direct)", "", wanIP},
		{1, "proxy", "VPS 代理出口 (Auto)", "", ""},
		{2, "residential", "AI 住宅专线 (:7899)", resiProxy, ""},
	}
	for _, ls := range laneSpecs {
		wg.Add(1)
		go func(idx int, id, label, proxy, lip string) {
			defer recoverTask("egress.lane")
			defer wg.Done()
			if id == "residential" && proxy == "" {
				res.Lanes[idx] = mcp.EgressLaneResult{ID: id, Label: label, Error: "resi proxy not configured"}
				return
			}
			res.Lanes[idx] = probeLaneIPWho(ctx, id, label, proxy, lip)
		}(ls.idx, ls.id, ls.label, ls.p, ls.lip)
	}

	sem := make(chan struct{}, egressMaxConcurrency)
	for i, ts := range targetSpecs {
		wg.Add(1)
		go func(idx int, spec targetSpec) {
			defer recoverTask("egress.target")
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res.Targets[idx] = probeSplitTarget(ctx, spec.name, spec.category, spec.lane, spec.url, spec.proxy, spec.localIP)
		}(i, ts)
	}
	wg.Wait()

	res.DNSLeak = buildDNSLeakReport(res.Lanes, res.Guardrails)
	res.ClaudeTrust = buildClaudeTrustReport(res.Lanes, res.Targets, res.Guardrails, res.DNSLeak)

	a.cache.mu.Lock()
	cpRes := res
	a.cache.egressAudit = &cpRes
	a.cache.egressChecked = time.Now()
	a.cache.mu.Unlock()
	return res
}

func (h servicesRoutes) handleV2EgressAudit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	force := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
	res := h.a.runEgressAudit(r.Context(), force)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}
