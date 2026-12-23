package traffic

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/sysx"
)

// IPVendorInfo stores the discovered TLS certificate / vendor identity for a raw IPv4 or IPv6 address.
type IPVendorInfo struct {
	IP         string `json:"ip"`
	CertDomain string `json:"certDomain,omitempty"`
	CertOrg    string `json:"certOrg,omitempty"`
	PTR        string `json:"ptr,omitempty"`
	Vendor     string `json:"vendor"`
	VendorID   string `json:"vendorId"`
	Color      string `json:"color"`
	Source     string `json:"source"` // "tls443" | "ptr" | "known" | "none"
	UpdatedAt  int64  `json:"updatedAt"`
}

// IPVendorResolver periodically probes top raw IPv4/IPv6 addresses seen in Collector
// using lightweight 443 TLS certificate inspection + reverse DNS and persists results on NVMe.
type IPVendorResolver struct {
	path string

	mu        sync.RWMutex
	corrupt   bool
	cache     map[string]IPVendorInfo
	scanning  bool
	lastScan  int64
	scanNowCh chan struct{}
}

func NewIPVendorResolver(dataDir string) *IPVendorResolver {
	r := &IPVendorResolver{
		path:      filepath.Join(dataDir, "ip-vendors.json"),
		cache:     make(map[string]IPVendorInfo, 128),
		scanNowCh: make(chan struct{}, 1),
	}
	r.load()
	return r
}

func (r *IPVendorResolver) Corrupt() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.corrupt
}

func (r *IPVendorResolver) load() {
	raw, err := os.ReadFile(r.path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("ip-vendors.json read failed (%s): %v; locking writes", r.path, err)
			r.mu.Lock()
			r.corrupt = true
			r.mu.Unlock()
		}
		return
	}
	if len(raw) >= 4<<20 {
		sysx.BackupCorruptFile(r.path, fmt.Sprintf("size %d exceeds 4 MiB limit", len(raw)))
		r.mu.Lock()
		r.corrupt = true
		r.mu.Unlock()
		return
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return
	}
	var loaded map[string]IPVendorInfo
	if err := json.Unmarshal(raw, &loaded); err != nil {
		sysx.BackupCorruptFile(r.path, err.Error())
		r.mu.Lock()
		r.corrupt = true
		r.mu.Unlock()
		return
	}
	r.mu.Lock()
	for ip, info := range loaded {
		if info.IP == "" {
			info.IP = ip
		}
		r.cache[ip] = info
	}
	r.mu.Unlock()
}

func (r *IPVendorResolver) Save() error {
	r.mu.RLock()
	if r.corrupt {
		r.mu.RUnlock()
		return errors.New("ip-vendors.json 已损坏并备份，为防止覆盖历史记录已拒绝写入")
	}
	snap := make(map[string]IPVendorInfo, len(r.cache))
	for k, v := range r.cache {
		snap[k] = v
	}
	r.mu.RUnlock()

	data, err := json.Marshal(snap)
	if err != nil {
		log.Printf("ip_vendor marshal failed: %v", err)
		return err
	}
	if err := sysx.Replace(r.path, data, 0o644, false); err != nil {
		log.Printf("ip_vendor save failed (%s): %v", r.path, err)
		return err
	}
	return nil
}

func (r *IPVendorResolver) Snapshot() (map[string]IPVendorInfo, bool, int64) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]IPVendorInfo, len(r.cache))
	for k, v := range r.cache {
		// Only expose entries that actually identified a vendor or certificate domain
		if v.VendorID != "" && v.VendorID != "unknown" {
			out[k] = v
		}
	}
	return out, r.scanning, r.lastScan
}

func (r *IPVendorResolver) TriggerScan() {
	select {
	case r.scanNowCh <- struct{}{}:
	default:
	}
}

func (r *IPVendorResolver) Run(ctx context.Context, tc *Collector) {
	if tc == nil {
		return
	}
	// Initial warmup scan 12s after boot so telemetry & traffic segments are loaded
	select {
	case <-ctx.Done():
		return
	case <-time.After(12 * time.Second):
	case <-r.scanNowCh:
	}
	r.scanBatch(ctx, tc, 40)

	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.scanBatch(ctx, tc, 25)
		case <-r.scanNowCh:
			r.scanBatch(ctx, tc, 35)
		}
	}
}

func (tc *Collector) TopRawIPs(windowDur time.Duration, limit int) []string {
	tc.syncIn()
	now := time.Now().Truncate(time.Minute)
	startUnix := now.Add(-windowDur).Unix()

	tc.Mu.RLock()
	bks := make([]*TrafficMinuteBucket, 0, len(tc.Sealed)+1)
	for mUnix, bk := range tc.Sealed {
		if mUnix >= startUnix {
			bks = append(bks, bk)
		}
	}
	if tc.Current != nil && tc.Current.MinuteUnix >= startUnix {
		bks = append(bks, cloneBucket(tc.Current))
	}
	tc.Mu.RUnlock()

	// Round-robin the busiest raw destinations of each device, then fill
	// remaining slots from the global destination-IP ranking.
	totals := map[string]uint64{}
	clients := map[string]map[string]uint64{}
	var view minuteView
	for _, bk := range bks {
		bk = view.read(bk, nil, "", true)
		for ip, st := range bk.DstIPs {
			if !isPrivateOrSpecialIP(ip) {
				totals[ip] += st.Down + st.Up
			}
		}
		for ip, st := range bk.Domains {
			if !isPrivateOrSpecialIP(ip) {
				totals[ip] = max(totals[ip], st.Down+st.Up)
			}
		}
		for key, dm := range bk.ClientDomains {
			for ip, st := range dm {
				if isPrivateOrSpecialIP(ip) {
					continue
				}
				if clients[key] == nil {
					clients[key] = map[string]uint64{}
				}
				clients[key][ip] += st.Down + st.Up
			}
		}
	}
	rank := func(m map[string]uint64) []string {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			a, b := keys[i], keys[j]
			if m[a] != m[b] {
				return m[a] > m[b]
			}
			return a < b
		})
		return keys
	}
	order := make([]string, 0, len(clients))
	for k := range clients {
		order = append(order, k)
	}
	sort.Strings(order)
	var out []string
	used := map[string]bool{}
	push := func(ip string) {
		if !used[ip] && (limit <= 0 || len(out) < limit) {
			out = append(out, ip)
			used[ip] = true
		}
	}
	groups := make([][]string, 0, len(order))
	for _, key := range order {
		groups = append(groups, rank(clients[key]))
	}
	for i := 0; i < 3; i++ {
		for _, g := range groups {
			if i < len(g) {
				push(g[i])
			}
		}
	}
	for _, ip := range rank(totals) {
		push(ip)
	}
	return out
}

func (r *IPVendorResolver) scanBatch(ctx context.Context, tc *Collector, maxProbes int) {
	r.mu.Lock()
	if r.scanning {
		r.mu.Unlock()
		return
	}
	r.scanning = true
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.scanning = false
		r.lastScan = time.Now().Unix()
		r.mu.Unlock()
	}()

	candidates := tc.TopRawIPs(24*time.Hour, 160)
	if len(candidates) == 0 {
		return
	}

	nowUnix := time.Now().Unix()
	const resolvedTTL = int64(7 * 24 * 3600)
	const retryTTL = int64(6 * 3600)

	var todo []string
	r.mu.RLock()
	for _, ip := range candidates {
		if entry, ok := r.cache[ip]; ok {
			ttl := resolvedTTL
			if entry.VendorID == "" || entry.VendorID == "unknown" {
				ttl = retryTTL
			}
			if nowUnix-entry.UpdatedAt < ttl {
				continue
			}
		}
		todo = append(todo, ip)
		if len(todo) >= maxProbes {
			break
		}
	}
	r.mu.RUnlock()

	if len(todo) == 0 {
		return
	}

	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	results := make([]IPVendorInfo, 0, len(todo))

loop:
	for _, ip := range todo {
		select {
		case <-ctx.Done():
			break loop
		case sem <- struct{}{}:
		}
		wg.Add(1)
		go func(target string) {
			defer sysx.RecoverTask("ip_vendor")
			defer wg.Done()
			defer func() { <-sem }()
			info := probeSingleIPVendor(ctx, target)
			if ctx.Err() != nil {
				return
			}
			mu.Lock()
			results = append(results, info)
			mu.Unlock()
		}(ip)
	}
	wg.Wait()

	r.mu.Lock()
	for _, info := range results {
		r.cache[info.IP] = info
	}
	// Cap cache size to 1000 entries
	if len(r.cache) > 1000 {
		type item struct {
			ip string
			ts int64
		}
		all := make([]item, 0, len(r.cache))
		for k, v := range r.cache {
			all = append(all, item{ip: k, ts: v.UpdatedAt})
		}
		sort.Slice(all, func(i, j int) bool { return all[i].ts < all[j].ts })
		for i := 0; i < len(all)-800; i++ {
			delete(r.cache, all[i].ip)
		}
	}
	r.mu.Unlock()
	if err := r.Save(); err != nil {
		log.Printf("ip_vendor persist skipped: %v", err)
	}
}

func probeSingleIPVendor(ctx context.Context, ip string) IPVendorInfo {
	nowUnix := time.Now().Unix()

	// Fast-path well-known static DNS / IoT endpoints
	switch ip {
	case "223.5.5.5", "223.6.6.6", "2400:3200::1", "2400:3200:baba::1":
		return IPVendorInfo{IP: ip, CertDomain: "dns.alidns.com", Vendor: "阿里 DNS", VendorID: "alibaba", Color: "#ea580c", Source: "known", UpdatedAt: nowUnix}
	case "119.29.29.29", "120.53.53.53":
		return IPVendorInfo{IP: ip, CertDomain: "doh.pub", Vendor: "腾讯 DNSPod", VendorID: "tencent", Color: "#10b981", Source: "known", UpdatedAt: nowUnix}
	case "1.1.1.1", "1.0.0.1", "2606:4700:4700::1111":
		return IPVendorInfo{IP: ip, CertDomain: "one.one.one.one", Vendor: "Cloudflare DNS", VendorID: "cloudflare", Color: "#f59e0b", Source: "known", UpdatedAt: nowUnix}
	case "8.8.8.8", "8.8.4.4", "2001:4860:4860::8888":
		return IPVendorInfo{IP: ip, CertDomain: "dns.google", Vendor: "Google DNS", VendorID: "google", Color: "#3b82f6", Source: "known", UpdatedAt: nowUnix}
	case "47.116.178.210", "47.116.198.59":
		return IPVendorInfo{IP: ip, CertDomain: "m2.tuyacn.com", Vendor: "涂鸦智能云", VendorID: "tuya", Color: "#f97316", Source: "known", UpdatedAt: nowUnix}
	}

	var certDomain, certOrg, ptrName string
	var sans []string
	source := "none"

	// 1. Direct TLS 443 certificate inspection (fast, reliable for domestic & global CDN/edge IPs)
	dialer := &net.Dialer{Timeout: 2200 * time.Millisecond}
	addr := net.JoinHostPort(ip, "443")
	d := tls.Dialer{NetDialer: dialer, Config: &tls.Config{
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS12,
	}}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err == nil {
		state := conn.(*tls.Conn).ConnectionState()
		if len(state.PeerCertificates) > 0 {
			cert := state.PeerCertificates[0]
			certDomain = strings.TrimSpace(cert.Subject.CommonName)
			if len(cert.Subject.Organization) > 0 {
				certOrg = strings.TrimSpace(cert.Subject.Organization[0])
			}
			for _, d := range cert.DNSNames {
				d = strings.TrimSpace(d)
				if d != "" {
					sans = append(sans, d)
				}
			}
			if certDomain == "" && len(sans) > 0 {
				certDomain = sans[0]
			}
			source = "tls443"
		}
		_ = conn.Close()
	}

	// 2. Fallback reverse DNS (PTR) with short timeout if TLS yielded no cert
	if source == "none" {
		ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		names, ptrErr := net.DefaultResolver.LookupAddr(ctx, ip)
		cancel()
		if ptrErr == nil && len(names) > 0 {
			ptrName = strings.TrimSuffix(strings.TrimSpace(names[0]), ".")
			if ptrName != "" {
				source = "ptr"
			}
		}
	}

	vendorID, vendorLabel, color, bestHost := classifyIPMetadata(certDomain, certOrg, sans, ptrName)
	if bestHost != "" {
		certDomain = bestHost
	}

	return IPVendorInfo{
		IP:         ip,
		CertDomain: certDomain,
		CertOrg:    certOrg,
		PTR:        ptrName,
		Vendor:     vendorLabel,
		VendorID:   vendorID,
		Color:      color,
		Source:     source,
		UpdatedAt:  nowUnix,
	}
}

func classifyIPMetadata(cn, org string, sans []string, ptr string) (vendorID, label, color, bestHost string) {
	allHosts := make([]string, 0, len(sans)+2)
	if cn != "" {
		allHosts = append(allHosts, cn)
	}
	allHosts = append(allHosts, sans...)
	if ptr != "" {
		allHosts = append(allHosts, ptr)
	}
	haystack := strings.ToLower(strings.Join(allHosts, " ") + " " + org)

	pickHost := func(keywords ...string) string {
		for _, h := range allHosts {
			lh := strings.ToLower(h)
			if strings.Contains(lh, "certfallback") {
				continue
			}
			for _, kw := range keywords {
				if strings.Contains(lh, kw) {
					return h
				}
			}
		}
		for _, h := range allHosts {
			if !strings.Contains(strings.ToLower(h), "certfallback") {
				return h
			}
		}
		return cn
	}

	type matcher struct {
		id       string
		label    string
		color    string
		keywords []string
	}
	matchers := []matcher{
		{"bytedance", "抖音 / 字节", "#f43f5e", []string{"snssdk", "douyin", "bytedance", "byteimg", "bytetos", "bytedns", "larksuite", "feishu", "volcengine", "toutiao", "pstatp", "tiktok", "zijieapi", "doubao"}},
		{"tencent", "微信 / 腾讯", "#10b981", []string{"tencent", "qq.com", "wechat", "weixin", "myqcloud", "gtimg", "qpic", "qlogo", "dnspod"}},
		{"alibaba", "阿里 / 淘宝 / 夸克", "#ea580c", []string{"alibaba", "aliyun", "alicdn", "taobao", "tmall", "alipay", "quark", "ucweb", "tbcdn", "amap", "dingtalk", "youku", "alipan"}},
		{"huawei", "华为云 CDN", "#ef4444", []string{"huawei", "cdnhwc", "dbankcdn", "hicloud"}},
		{"xiaomi", "小米 / 米家", "#f97316", []string{"xiaomi", "miwifi", "mijia", "miot", ".mi.com", "miui"}},
		{"apple", "Apple / iCloud", "#64748b", []string{"apple", "icloud", "mzstatic", "aaplimg", "cdn-apple"}},
		{"bilibili", "B站 / Bilibili", "#ec4899", []string{"bilibili", "hdslb", "bilivideo", "biliapi"}},
		{"baidu", "百度", "#2563eb", []string{"baidu", "bdstatic", "bcebos", "baidubce"}},
		{"google", "Google", "#3b82f6", []string{"google", "gstatic", "1e100", "youtube", "googlevideo", "ytimg"}},
		{"cloudflare", "Cloudflare", "#f59e0b", []string{"cloudflare", "workers.dev", "pages.dev"}},
		{"microsoft", "Microsoft", "#0284c7", []string{"microsoft", "azure", "msedge", "office", "live.com", "windows"}},
		{"social", "社交 / X / TG", "#0ea5e9", []string{"twitter", "x.com", "twimg", "telegram", "xiaohongshu", "xhscdn", "weibo", "sina", "zhihu", "discord", "reddit"}},
		{"streaming", "流媒体 / 影音", "#e11d48", []string{"mgtv", "iqiyi", "netflix", "spotify", "xgimi", "kugou", "netease", "music.163"}},
		{"ai", "AI / LLM", "#8b5cf6", []string{"openai", "anthropic", "claude", "cursor", "deepseek", "moonshot", "kimi"}},
		{"ecommerce", "京东 / 拼多多 / 美团", "#f59e0b", []string{"jd.com", "360buy", "pinduoduo", "yangkeduo", "meituan", "dianping", "kuaishou", "kwai"}},
	}

	for _, m := range matchers {
		for _, kw := range m.keywords {
			if strings.Contains(haystack, kw) {
				bh := pickHost(m.keywords...)
				if strings.Contains(strings.ToLower(bh), "certfallback") && org != "" {
					bh = org
				}
				return m.id, m.label, m.color, bh
			}
		}
	}

	if cn != "" && !strings.Contains(strings.ToLower(cn), "certfallback") {
		return "cert-other", cn, "#0ea5e9", cn
	}
	if org != "" {
		return "cert-other", org, "#0ea5e9", org
	}
	if ptr != "" {
		return "cert-other", ptr, "#0ea5e9", ptr
	}
	return "unknown", "", "", ""
}
