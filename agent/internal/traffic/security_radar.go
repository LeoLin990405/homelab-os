package traffic

import (
	"context"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/sysx"
)

type SecurityAlert struct {
	ID         string  `json:"id"`
	Severity   string  `json:"severity"` // "high" | "medium"
	Kind       string  `json:"kind"`     // "spike" | "upload" | "fanout" | "blocked"
	Title      string  `json:"title"`
	Detail     string  `json:"detail"`
	ClientIP   string  `json:"clientIp,omitempty"`
	ClientMAC  string  `json:"clientMac,omitempty"`
	ClientName string  `json:"clientName,omitempty"`
	Metric     string  `json:"metric"`
	Ratio      float64 `json:"ratio,omitempty"`
}

type BlockedDomainRow struct {
	Domain  string `json:"domain"`
	Rule    string `json:"rule"`
	Egress  string `json:"egress"`
	Hits    uint32 `json:"hits"`
	Bytes   uint64 `json:"bytes"`
	IsProxy bool   `json:"isProxy"`
}

type DirectPublicIPRow struct {
	IP         string `json:"ip"`
	Host       string `json:"host,omitempty"`
	Country    string `json:"country,omitempty"`
	Vendor     string `json:"vendor,omitempty"`
	VendorID   string `json:"vendorId,omitempty"`
	Color      string `json:"color,omitempty"`
	CertDomain string `json:"certDomain,omitempty"`
	CertOrg    string `json:"certOrg,omitempty"`
	PTR        string `json:"ptr,omitempty"`
	Source     string `json:"source,omitempty"`
	Identified bool   `json:"identified"`
	Proto      string `json:"proto,omitempty"`
	Egress     string `json:"egress,omitempty"`
	IsProxy    bool   `json:"isProxy"`
	Down       uint64 `json:"down"`
	Up         uint64 `json:"up"`
	Total      uint64 `json:"total"`
	Conns      uint32 `json:"conns"`
}

type SecurityRadarResponse struct {
	OK                  bool                `json:"ok"`
	Window              string              `json:"window"`
	GeneratedAt         int64               `json:"generatedAt"`
	AlertCount          int                 `json:"alertCount"`
	BlockedHits         uint32              `json:"blockedHits"`
	BlockedUnique       int                 `json:"blockedUnique"`
	RawIPCount          int                 `json:"rawIpCount"`
	IdentifiedIPCount   int                 `json:"identifiedIpCount"`
	UnidentifiedIPCount int                 `json:"unidentifiedIpCount"`
	VendorScanning      bool                `json:"vendorScanning"`
	LastVendorScan      int64               `json:"lastVendorScan"`
	Alerts              []SecurityAlert     `json:"alerts"`
	BlockedDomains      []BlockedDomainRow  `json:"blockedDomains"`
	DirectPublicIPs     []DirectPublicIPRow `json:"directPublicIps"`
}

type radarCacheEntry struct {
	version        uint64
	lastVendorScan int64
	vendorScanning bool
	builtAt        time.Time
	resp           SecurityRadarResponse
}

var (
	radarCacheMu sync.RWMutex
	radarCache   = make(map[string]radarCacheEntry, 3)
)

func isRejectEntry(egress, rule string) bool {
	eu := strings.ToUpper(strings.TrimSpace(egress))
	if eu == "REJECT" || eu == "REJECT-DROP" || strings.HasPrefix(eu, "REJECT-") {
		return true
	}
	ru := strings.ToUpper(strings.TrimSpace(rule))
	return ru == "REJECT" || strings.HasPrefix(ru, "REJECT,") || strings.HasPrefix(ru, "REJECT-")
}

var excludedSpecialPrefixes = func() []netip.Prefix {
	raw := []string{
		"0.0.0.0/8",       // RFC1122 this host
		"100.64.0.0/10",   // RFC6598 CGNAT / Tailscale
		"192.0.0.0/24",    // IETF protocol assignments
		"192.0.2.0/24",    // TEST-NET-1
		"198.18.0.0/15",   // Benchmarking / Mihomo Fake-IP
		"198.51.100.0/24", // TEST-NET-2
		"203.0.113.0/24",  // TEST-NET-3
		"240.0.0.0/4",     // Reserved / broadcast
		"2001:db8::/32",   // IPv6 documentation
		"fc00::/7",        // IPv6 ULA
		"ff00::/8",        // IPv6 multicast
	}
	out := make([]netip.Prefix, 0, len(raw))
	for _, s := range raw {
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p)
		}
	}
	return out
}()

func isPublicIP(ipStr string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	for _, p := range excludedSpecialPrefixes {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}

func formatCompactBytes(b uint64) string {
	const (
		kb = 1024.0
		mb = 1024.0 * 1024.0
		gb = 1024.0 * 1024.0 * 1024.0
	)
	v := float64(b)
	switch {
	case v >= gb:
		return fmt.Sprintf("%.2f GB", v/gb)
	case v >= mb:
		return fmt.Sprintf("%.1f MB", v/mb)
	case v >= kb:
		return fmt.Sprintf("%.0f KB", v/kb)
	default:
		return fmt.Sprintf("%d B", b)
	}
}

type radarClientPerf struct {
	mac      string
	bytes24h uint64
	bytes15m uint64
	up1h     uint64
	down1h   uint64
}

type radarAggregation struct {
	cliMap            map[string]*radarClientPerf
	blockedMap        map[string]*BlockedDomainRow
	dipMap            map[string]*DstIPBucketStat
	priorObservedMins map[int64]struct{}
	blockedHits1h     uint32
	totalBlockedHits  uint32
}

func parseRadarWindow(windowStr string) (string, time.Duration) {
	switch windowStr {
	case "1h":
		return "1h", 1 * time.Hour
	case "6h":
		return "6h", 6 * time.Hour
	default:
		return "24h", 24 * time.Hour
	}
}

func resolveRadarClient(rawKey string, ipToMac, macToIPv4 map[string]string) (string, string) {
	if norm := sysx.NormalizeMAC(rawKey); norm != "" {
		m := strings.ToUpper(norm)
		if v4 := macToIPv4[m]; v4 != "" {
			return v4, m
		}
		return m, m
	}
	if m := ipToMac[rawKey]; m != "" {
		if v4 := macToIPv4[m]; v4 != "" {
			return v4, m
		}
		return rawKey, m
	}
	return rawKey, ""
}

func aggregateRadarBuckets(
	ctx context.Context,
	bks []*TrafficMinuteBucket,
	winStart, cutoff15m, cutoff1h int64,
	ipToMac, macToIPv4 map[string]string,
) (radarAggregation, bool) {
	agg := radarAggregation{
		cliMap:            make(map[string]*radarClientPerf, 32),
		blockedMap:        make(map[string]*BlockedDomainRow, 32),
		dipMap:            make(map[string]*DstIPBucketStat, 64),
		priorObservedMins: make(map[int64]struct{}, 256),
	}
	var view minuteView

	for _, rawBk := range bks {
		if ctx.Err() != nil {
			return agg, false
		}
		bk := view.read(rawBk, nil, "", false)
		mUnix := bk.MinuteUnix
		if mUnix < cutoff15m {
			agg.priorObservedMins[mUnix] = struct{}{}
		}

		// Client anomaly accumulation across 24h / 1h / 15m
		for rawKey, cs := range bk.Clients {
			ck, mac := resolveRadarClient(rawKey, ipToMac, macToIPv4)
			cp := agg.cliMap[ck]
			if cp == nil {
				cp = &radarClientPerf{mac: mac}
				agg.cliMap[ck] = cp
			} else if cp.mac == "" && mac != "" {
				cp.mac = mac
			}
			tot := cs.ProxyDown + cs.ProxyUp + cs.DirectDown + cs.DirectUp
			cp.bytes24h += tot
			if mUnix >= cutoff15m {
				cp.bytes15m += tot
			}
			if mUnix >= cutoff1h {
				cp.up1h += cs.ProxyUp + cs.DirectUp
				cp.down1h += cs.ProxyDown + cs.DirectDown
			}
		}

		// Window-scoped blocked domains & public IPs
		if mUnix >= winStart {
			accumulateRadarWindowBucket(&agg, bk, mUnix >= cutoff1h)
		}
	}
	return agg, true
}

func accumulateRadarWindowBucket(agg *radarAggregation, bk *TrafficMinuteBucket, inLastHour bool) {
	for host, d := range bk.Domains {
		if !isRejectEntry(d.Egress, d.Rule) || d.Conns == 0 {
			continue
		}
		hits := d.Conns
		agg.totalBlockedHits += hits
		if inLastHour {
			agg.blockedHits1h += hits
		}
		row := agg.blockedMap[host]
		if row == nil {
			agg.blockedMap[host] = &BlockedDomainRow{
				Domain:  host,
				Rule:    d.Rule,
				Egress:  d.Egress,
				Hits:    hits,
				Bytes:   d.Down + d.Up,
				IsProxy: d.IsProxy,
			}
		} else {
			row.Hits += hits
			row.Bytes += d.Down + d.Up
			if row.Rule == "" {
				row.Rule = d.Rule
			}
		}
	}
	for ip, d := range bk.DstIPs {
		if !isPublicIP(ip) {
			continue
		}
		cur := agg.dipMap[ip]
		if cur == nil {
			cp := *d
			agg.dipMap[ip] = &cp
		} else {
			cur.Down += d.Down
			cur.Up += d.Up
			cur.Conns += d.Conns
			if cur.Host == "" {
				cur.Host = d.Host
			}
			if cur.Egress == "" {
				cur.Egress = d.Egress
			}
		}
	}
}

func buildRadarAlerts(
	agg radarAggregation,
	ipNames, ipToMac map[string]string,
	liveConnsByIP map[string]int,
) []SecurityAlert {
	alerts := make([]SecurityAlert, 0, 12)
	// Require at least 60 observed prior minutes (4 fifteen-minute slots) before computing a spike baseline.
	observedPriorSlots := float64(len(agg.priorObservedMins)) / 15.0

	// 1. Per-client spike & high-upload checks
	for ck, cp := range agg.cliMap {
		name := ipNames[ck]
		if name == "" {
			name = ck
		}
		const minSpikeBytes = 80 * 1024 * 1024
		if observedPriorSlots >= 4.0 && cp.bytes15m >= minSpikeBytes && cp.bytes24h > cp.bytes15m {
			baseline15m := float64(cp.bytes24h-cp.bytes15m) / observedPriorSlots
			if baseline15m < 4*1024*1024 {
				baseline15m = 4 * 1024 * 1024
			}
			ratio := float64(cp.bytes15m) / baseline15m
			if ratio >= 3.5 {
				sev := "medium"
				if ratio >= 6.0 || cp.bytes15m >= 500*1024*1024 {
					sev = "high"
				}
				alerts = append(alerts, SecurityAlert{
					ID:         "spike-" + ck,
					Severity:   sev,
					Kind:       "spike",
					Title:      fmt.Sprintf("%s 流量突增", name),
					Detail:     fmt.Sprintf("15 分钟 %s / 基线 %.1fx", formatCompactBytes(cp.bytes15m), ratio),
					ClientIP:   ck,
					ClientMAC:  cp.mac,
					ClientName: name,
					Metric:     formatCompactBytes(cp.bytes15m),
					Ratio:      ratio,
				})
			}
		}

		// High Upload: >= 30MB upload in last 1h AND upload >= 45% of 1h total
		const minUpBytes = 30 * 1024 * 1024
		tot1h := cp.up1h + cp.down1h
		if cp.up1h >= minUpBytes && tot1h > 0 {
			upRatio := float64(cp.up1h) / float64(tot1h)
			if upRatio >= 0.45 {
				sev := "medium"
				if cp.up1h >= 200*1024*1024 {
					sev = "high"
				}
				alerts = append(alerts, SecurityAlert{
					ID:         "upload-" + ck,
					Severity:   sev,
					Kind:       "upload",
					Title:      fmt.Sprintf("%s 持续高上行", name),
					Detail:     fmt.Sprintf("1 小时上传占比 %.0f%%", upRatio*100),
					ClientIP:   ck,
					ClientMAC:  cp.mac,
					ClientName: name,
					Metric:     fmt.Sprintf("↑%s", formatCompactBytes(cp.up1h)),
					Ratio:      upRatio,
				})
			}
		}
	}

	// 2. High concurrent connection fanout check
	for ip, conns := range liveConnsByIP {
		if conns < 65 {
			continue
		}
		name := ipNames[ip]
		if name == "" {
			name = ip
		}
		sev := "medium"
		if conns >= 150 {
			sev = "high"
		}
		alerts = append(alerts, SecurityAlert{
			ID:         "fanout-" + ip,
			Severity:   sev,
			Kind:       "fanout",
			Title:      fmt.Sprintf("%s 并发连接偏高", name),
			Detail:     "活跃代理与转发连接",
			ClientIP:   ip,
			ClientMAC:  ipToMac[ip],
			ClientName: name,
			Metric:     fmt.Sprintf("%d 连接", conns),
		})
	}

	// 3. High blocked-domain burst in last 1h
	if agg.blockedHits1h >= 25 {
		alerts = append(alerts, SecurityAlert{
			ID:       "blocked-burst",
			Severity: "medium",
			Kind:     "blocked",
			Title:    "规则拦截命中偏高",
			Detail:   "近 1 小时触发拒绝规则",
			Metric:   fmt.Sprintf("%d 次", agg.blockedHits1h),
		})
	}

	sort.Slice(alerts, func(i, j int) bool {
		if alerts[i].Severity != alerts[j].Severity {
			return alerts[i].Severity == "high"
		}
		return alerts[i].Ratio > alerts[j].Ratio
	})
	return alerts
}

func buildBlockedDomainRows(blockedMap map[string]*BlockedDomainRow) []BlockedDomainRow {
	blockedRows := make([]BlockedDomainRow, 0, len(blockedMap))
	for _, r := range blockedMap {
		blockedRows = append(blockedRows, *r)
	}
	sort.Slice(blockedRows, func(i, j int) bool {
		if blockedRows[i].Hits != blockedRows[j].Hits {
			return blockedRows[i].Hits > blockedRows[j].Hits
		}
		return blockedRows[i].Bytes > blockedRows[j].Bytes
	})
	if len(blockedRows) > 25 {
		blockedRows = blockedRows[:25]
	}
	return blockedRows
}

func (tc *Collector) buildDirectPublicIPRows(
	ctx context.Context,
	dipMap map[string]*DstIPBucketStat,
	vendors map[string]IPVendorInfo,
) ([]DirectPublicIPRow, int, int, int, bool) {
	// Build IP rows WITHOUT MMDB lookups first, rank Top 25, then lookup Country ONLY for the displayed Top 25.
	ipRows := make([]DirectPublicIPRow, 0, len(dipMap))
	identifiedCount := 0
	for ip, d := range dipMap {
		tot := d.Down + d.Up
		if tot == 0 && d.Conns == 0 {
			continue
		}
		row := DirectPublicIPRow{
			IP:      ip,
			Host:    d.Host,
			Proto:   d.Proto,
			Egress:  d.Egress,
			IsProxy: d.IsProxy,
			Down:    d.Down,
			Up:      d.Up,
			Total:   tot,
			Conns:   d.Conns,
		}
		if vi, ok := vendors[ip]; ok && vi.VendorID != "" && vi.VendorID != "unknown" {
			row.Vendor = vi.Vendor
			row.VendorID = vi.VendorID
			row.Color = vi.Color
			row.CertDomain = vi.CertDomain
			row.CertOrg = vi.CertOrg
			row.PTR = vi.PTR
			row.Source = vi.Source
			row.Identified = true
			identifiedCount++
		} else if d.Host != "" && d.Host != ip {
			row.Identified = true
			identifiedCount++
		}
		ipRows = append(ipRows, row)
	}
	if ctx.Err() != nil {
		return nil, 0, 0, 0, false
	}
	sort.Slice(ipRows, func(i, j int) bool {
		if ipRows[i].Total != ipRows[j].Total {
			return ipRows[i].Total > ipRows[j].Total
		}
		return ipRows[i].Conns > ipRows[j].Conns
	})
	rawIPCount := len(ipRows)
	unidentifiedCount := rawIPCount - identifiedCount
	if len(ipRows) > 25 {
		ipRows = ipRows[:25]
	}
	if cr := tc.countries.Load(); cr != nil {
		for i := range ipRows {
			if ctx.Err() != nil {
				return nil, 0, 0, 0, false
			}
			if addr, err := netip.ParseAddr(ipRows[i].IP); err == nil {
				ipRows[i].Country = cr.lookup(addr.Unmap())
			}
		}
	}
	return ipRows, rawIPCount, identifiedCount, unidentifiedCount, true
}

func (tc *Collector) BuildSecurityRadar(
	ctx context.Context,
	windowStr string,
	ipNames map[string]string,
	ipToMac map[string]string,
	macToIPv4 map[string]string,
	vendors map[string]IPVendorInfo,
	vendorScanning bool,
	lastVendorScan int64,
	liveConnsByIP map[string]int,
) SecurityRadarResponse {
	tc.syncIn()
	if ctx.Err() != nil {
		return SecurityRadarResponse{OK: false}
	}
	windowStr, dur := parseRadarWindow(windowStr)

	tc.Mu.RLock()
	curVer := tc.Version
	tc.Mu.RUnlock()

	cacheKey := fmt.Sprintf("%p:%s", tc, windowStr)
	radarCacheMu.RLock()
	if ent, ok := radarCache[cacheKey]; ok &&
		ent.version == curVer &&
		ent.lastVendorScan == lastVendorScan &&
		ent.vendorScanning == vendorScanning &&
		time.Since(ent.builtAt) < 10*time.Second {
		radarCacheMu.RUnlock()
		return ent.resp
	}
	radarCacheMu.RUnlock()

	now := time.Now().Truncate(time.Minute)
	nowUnix := now.Unix()
	winStart := now.Add(-dur).Unix()
	cutoff24h := now.Add(-24 * time.Hour).Unix()
	cutoff15m := now.Add(-15 * time.Minute).Unix()
	cutoff1h := now.Add(-1 * time.Hour).Unix()

	tc.Mu.RLock()
	ver := tc.Version
	bks := make([]*TrafficMinuteBucket, 0, len(tc.Sealed)+1)
	for mUnix, bk := range tc.Sealed {
		if mUnix >= cutoff24h {
			bks = append(bks, bk)
		}
	}
	if tc.Current != nil && tc.Current.MinuteUnix >= cutoff24h {
		bks = append(bks, cloneBucket(tc.Current))
	}
	tc.Mu.RUnlock()

	agg, ok := aggregateRadarBuckets(ctx, bks, winStart, cutoff15m, cutoff1h, ipToMac, macToIPv4)
	if !ok || ctx.Err() != nil {
		return SecurityRadarResponse{OK: false}
	}

	alerts := buildRadarAlerts(agg, ipNames, ipToMac, liveConnsByIP)
	blockedRows := buildBlockedDomainRows(agg.blockedMap)
	ipRows, rawIPCount, identifiedCount, unidentifiedCount, ok := tc.buildDirectPublicIPRows(ctx, agg.dipMap, vendors)
	if !ok {
		return SecurityRadarResponse{OK: false}
	}

	resp := SecurityRadarResponse{
		OK:                  true,
		Window:              windowStr,
		GeneratedAt:         nowUnix,
		AlertCount:          len(alerts),
		BlockedHits:         agg.totalBlockedHits,
		BlockedUnique:       len(agg.blockedMap),
		RawIPCount:          rawIPCount,
		IdentifiedIPCount:   identifiedCount,
		UnidentifiedIPCount: unidentifiedCount,
		VendorScanning:      vendorScanning,
		LastVendorScan:      lastVendorScan,
		Alerts:              alerts,
		BlockedDomains:      blockedRows,
		DirectPublicIPs:     ipRows,
	}

	radarCacheMu.Lock()
	if len(radarCache) > 16 {
		clear(radarCache)
	}
	radarCache[cacheKey] = radarCacheEntry{
		version:        ver,
		lastVendorScan: lastVendorScan,
		vendorScanning: vendorScanning,
		builtAt:        time.Now(),
		resp:           resp,
	}
	radarCacheMu.Unlock()

	return resp
}
