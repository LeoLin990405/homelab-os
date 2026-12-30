package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
)

const (
	fleetProbeTimeout            = 5 * time.Second
	fleetRemoteProbeTimeout      = 10 * time.Second
	fleetRemoteGraceWindow       = 90 * time.Second
	fleetOnDemandTimeout         = 1500 * time.Millisecond
	fleetOnDemandOfflineInterval = 5 * time.Minute
	fleetProbeInterval           = 30 * time.Second
	fleetMaxConcurrency          = 10
	fleetDefaultTCPPort          = 22
	fleetHTTPClientLimit         = 64
	fleetMetricsMaxBytes         = 512 << 10
)

var (
	fleetRemoteGraceMu   sync.Mutex
	fleetRemoteGraceUsed = map[string]bool{}
)

func isRemoteFleetNode(cfg config.FleetNodeConfig) bool {
	if isRemoteProbeURL(cfg.MetricsURL) || isRemoteProbeURL(cfg.URL) {
		return true
	}
	h := strings.TrimSpace(cfg.Host)
	if h == "" {
		return false
	}
	if hostOnly, _, err := net.SplitHostPort(h); err == nil {
		h = hostOnly
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return true
	}
	return !ip.IsLoopback() && !ip.IsPrivate()
}

func applyRemoteFlapGrace(cfg config.FleetNodeConfig, prev FleetNodeTelemetry, hasPrev bool, got FleetNodeTelemetry, nowMs int64) FleetNodeTelemetry {
	id := strings.TrimSpace(cfg.ID)
	if id == "" || !isRemoteFleetNode(cfg) {
		return got
	}
	fleetRemoteGraceMu.Lock()
	defer fleetRemoteGraceMu.Unlock()
	if got.Online {
		delete(fleetRemoteGraceUsed, id)
		return got
	}
	if hasPrev && prev.Online && prev.CheckedAt > 0 && nowMs-prev.CheckedAt <= fleetRemoteGraceWindow.Milliseconds() && !fleetRemoteGraceUsed[id] {
		fleetRemoteGraceUsed[id] = true
		retained := prev
		retained.CheckedAt = nowMs
		return retained
	}
	return got
}

func isRemoteProbeURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() {
		return false
	}
	return true
}

func sanitizeHTTPURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return ""
	}
	return u.String()
}

var fleetHTTPClient = &http.Client{
	Timeout: 12 * time.Second,
	Transport: &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   fleetProbeTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     45 * time.Second,
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
	},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func parsePrometheusFloat(line string) (float64, bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0, false
	}
	v, err := strconv.ParseFloat(fields[len(fields)-1], 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func extractPromLabel(line, key string) string {
	needle := key + `="`
	i := strings.Index(line, needle)
	if i < 0 {
		return ""
	}
	rest := line[i+len(needle):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return ""
	}
	return rest[:end]
}

func isNotableSystemdService(unit string) bool {
	if !strings.HasSuffix(unit, ".service") {
		return false
	}
	low := strings.ToLower(strings.TrimSuffix(unit, ".service"))
	keywords := []string{
		"k3s", "docker", "containerd", "tailscale", "sing-box", "xray", "mihomo",
		"nginx", "caddy", "ssh", "fleet-", "memfw", "qmd", "lancedb",
		"postgres", "redis", "minio", "node_exporter", "prometheus", "crossdesk",
		"gitea", "cloudflared", "frp", "hysteria", "v2ray", "smb", "nfs",
		"dockermgr", "ai_manager", "chrony", "fail2ban", "ufw", "ollama", "qdrant",
	}
	for _, kw := range keywords {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

type scrapedNodeMetrics struct {
	hasLoad1                                    bool
	load1                                       float64
	memTotal, memAvail                          float64
	darwinTotal, darwinAct, darwinWir, darwinCp float64
	bootTime                                    float64
	tempPrio                                    int
	tempVal, maxTemp                            float64
	failedUnits                                 int
	services                                    map[string]string
	volSize                                     map[string]float64
	volAvail                                    map[string]float64
}

func parsePrometheusBody(r io.Reader, wantMounts map[string]bool) scrapedNodeMetrics {
	m := scrapedNodeMetrics{
		services: make(map[string]string, 16),
		volSize:  make(map[string]float64, len(wantMounts)),
		volAvail: make(map[string]float64, len(wantMounts)),
	}
	sc := bufio.NewScanner(io.LimitReader(r, fleetMetricsMaxBytes))
	sc.Buffer(make([]byte, 0, 16*1024), 64*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		switch {
		case strings.HasPrefix(line, "node_load1 "):
			if v, ok := parsePrometheusFloat(line); ok && v >= 0 {
				m.load1, m.hasLoad1 = v, true
			}
		case strings.HasPrefix(line, "node_memory_MemTotal_bytes "):
			if v, ok := parsePrometheusFloat(line); ok && v > 0 {
				m.memTotal = v
			}
		case strings.HasPrefix(line, "node_memory_MemAvailable_bytes "):
			if v, ok := parsePrometheusFloat(line); ok && v >= 0 {
				m.memAvail = v
			}
		case strings.HasPrefix(line, "node_memory_total_bytes "):
			if v, ok := parsePrometheusFloat(line); ok && v > 0 {
				m.darwinTotal = v
			}
		case strings.HasPrefix(line, "node_memory_active_bytes "):
			if v, ok := parsePrometheusFloat(line); ok && v >= 0 {
				m.darwinAct = v
			}
		case strings.HasPrefix(line, "node_memory_wired_bytes "):
			if v, ok := parsePrometheusFloat(line); ok && v >= 0 {
				m.darwinWir = v
			}
		case strings.HasPrefix(line, "node_memory_compressed_bytes "):
			if v, ok := parsePrometheusFloat(line); ok && v >= 0 {
				m.darwinCp = v
			}
		case strings.HasPrefix(line, "node_boot_time_seconds "):
			if v, ok := parsePrometheusFloat(line); ok && v > 0 {
				m.bootTime = v
			}
		case strings.HasPrefix(line, "node_filesystem_size_bytes{"):
			mp := extractPromLabel(line, "mountpoint")
			if wantMounts[mp] {
				if v, ok := parsePrometheusFloat(line); ok && v > m.volSize[mp] {
					m.volSize[mp] = v
				}
			}
		case strings.HasPrefix(line, "node_filesystem_avail_bytes{"):
			mp := extractPromLabel(line, "mountpoint")
			if wantMounts[mp] {
				if v, ok := parsePrometheusFloat(line); ok && v > m.volAvail[mp] {
					m.volAvail[mp] = v
				}
			}
		case strings.HasPrefix(line, "node_hwmon_temp_celsius{"):
			// NVMe drives expose Composite (temp1) plus secondary ASIC controller-die sensors (temp2/temp3)
			// that legitimately run 70-85°C even when Composite is 55°C with zero thermal throttling.
			if strings.Contains(line, "nvme") && !strings.Contains(line, `sensor="temp1"`) {
				continue
			}
			v, ok := parsePrometheusFloat(line)
			if !ok || v <= 0 || v >= 120 {
				continue
			}
			if v > m.maxTemp {
				m.maxTemp = v
			}
			prio := 1
			if strings.Contains(line, "coretemp") {
				prio = 3
			} else if strings.Contains(line, "thermal_zone0") {
				prio = 2
			}
			if prio > m.tempPrio {
				m.tempPrio = prio
				m.tempVal = v
			}
		case strings.HasPrefix(line, "node_systemd_unit_state{"):
			v, ok := parsePrometheusFloat(line)
			if !ok || v < 1 {
				continue
			}
			unit := extractPromLabel(line, "name")
			state := extractPromLabel(line, "state")
			if state == "failed" {
				m.failedUnits++
				if unit != "" {
					m.services[unit] = "failed"
				}
			} else if state == "active" && isNotableSystemdService(unit) {
				if m.services[unit] != "failed" {
					m.services[unit] = "active"
				}
			}
		case strings.HasPrefix(line, "windows_"):
			parseWindowsMetricLine(line, &m)
		}
	}
	return m
}

func parseWindowsMetricLine(line string, m *scrapedNodeMetrics) {
	switch {
	case strings.HasPrefix(line, "windows_memory_physical_total_bytes "):
		if v, ok := parsePrometheusFloat(line); ok && v > 0 {
			m.memTotal = v
		}
	case strings.HasPrefix(line, "windows_memory_physical_free_bytes "),
		strings.HasPrefix(line, "windows_memory_available_bytes "):
		if v, ok := parsePrometheusFloat(line); ok && v >= 0 {
			m.memAvail = v
		}
	case strings.HasPrefix(line, "windows_system_boot_time_timestamp "),
		strings.HasPrefix(line, "windows_system_system_up_time "):
		if v, ok := parsePrometheusFloat(line); ok && v > 0 {
			m.bootTime = v
		}
	case strings.HasPrefix(line, "windows_system_processor_queue_length "):
		if v, ok := parsePrometheusFloat(line); ok && v >= 0 {
			m.load1, m.hasLoad1 = v, true
		}
	case strings.HasPrefix(line, "windows_logical_disk_size_bytes{"):
		vol := extractPromLabel(line, "volume")
		if len(vol) == 2 && vol[1] == ':' {
			if v, ok := parsePrometheusFloat(line); ok && v > m.volSize[vol] {
				m.volSize[vol] = v
			}
		}
	case strings.HasPrefix(line, "windows_logical_disk_free_bytes{"):
		vol := extractPromLabel(line, "volume")
		if len(vol) == 2 && vol[1] == ':' {
			if v, ok := parsePrometheusFloat(line); ok && v > m.volAvail[vol] {
				m.volAvail[vol] = v
			}
		}
	}
}

func applyScrapedMetrics(m scrapedNodeMetrics, mountOrder []string, out *FleetNodeTelemetry) {
	if m.hasLoad1 {
		v := round2(m.load1)
		out.Load1 = &v
	}
	if m.memTotal > 0 {
		tot := round1(m.memTotal / (1024 * 1024 * 1024))
		out.MemTotalGB = &tot
		if m.memAvail > 0 && m.memAvail <= m.memTotal {
			used := round1((m.memTotal - m.memAvail) / (1024 * 1024 * 1024))
			out.MemUsedGB = &used
		}
	} else if m.darwinTotal > 0 {
		tot := round1(m.darwinTotal / (1024 * 1024 * 1024))
		out.MemTotalGB = &tot
		usedBytes := m.darwinAct + m.darwinWir + m.darwinCp
		if usedBytes > 0 && usedBytes <= m.darwinTotal {
			used := round1(usedBytes / (1024 * 1024 * 1024))
			out.MemUsedGB = &used
		}
	}
	rootKey := "/"
	if m.volSize[rootKey] <= 0 && m.volSize["C:"] > 0 {
		rootKey = "C:"
	}
	if sz := m.volSize[rootKey]; sz > 0 {
		tot := round1(sz / (1024 * 1024 * 1024))
		out.DiskTotalGB = &tot
		if av := m.volAvail[rootKey]; av >= 0 && av <= sz {
			used := round1((sz - av) / (1024 * 1024 * 1024))
			out.DiskUsedGB = &used
		}
	}
	var vols []model.FleetVolumeTelemetry
	seenVol := make(map[string]bool, len(mountOrder))
	for _, mp := range mountOrder {
		sz := m.volSize[mp]
		if sz <= 0 {
			continue
		}
		seenVol[mp] = true
		av := m.volAvail[mp]
		if av < 0 || av > sz {
			av = 0
		}
		used := sz - av
		vols = append(vols, model.FleetVolumeTelemetry{
			Mount:   mp,
			UsedGB:  round1(used / (1024 * 1024 * 1024)),
			TotalGB: round1(sz / (1024 * 1024 * 1024)),
			UsedPct: round1(used * 100.0 / sz),
		})
	}
	if len(vols) == 0 && len(m.volSize) > 0 {
		keys := make([]string, 0, len(m.volSize))
		for k := range m.volSize {
			if !seenVol[k] && m.volSize[k] > 0 {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, mp := range keys {
			sz := m.volSize[mp]
			av := m.volAvail[mp]
			if av < 0 || av > sz {
				av = 0
			}
			used := sz - av
			vols = append(vols, model.FleetVolumeTelemetry{
				Mount:   mp,
				UsedGB:  round1(used / (1024 * 1024 * 1024)),
				TotalGB: round1(sz / (1024 * 1024 * 1024)),
				UsedPct: round1(used * 100.0 / sz),
			})
		}
	}
	if len(vols) > 0 {
		out.Volumes = vols
	}
	if m.tempPrio > 0 {
		t := round1(m.tempVal)
		out.TempC = &t
	}
	if m.maxTemp > 0 {
		mt := round1(m.maxTemp)
		out.MaxTempC = &mt
	}
	out.FailedUnits = m.failedUnits
	if len(m.services) > 0 {
		svcs := make([]model.FleetServiceStatus, 0, len(m.services))
		for name, st := range m.services {
			svcs = append(svcs, model.FleetServiceStatus{
				Name:   strings.TrimSuffix(name, ".service"),
				State:  st,
				Kind:   "systemd",
				Source: "node_exporter",
			})
		}
		sort.Slice(svcs, func(i, j int) bool {
			if svcs[i].State != svcs[j].State {
				return svcs[i].State == "failed"
			}
			return svcs[i].Name < svcs[j].Name
		})
		if len(svcs) > 28 {
			svcs = svcs[:28]
		}
		out.Services = svcs
	}
	if m.bootTime > 0 {
		if up := int64(time.Now().Unix()) - int64(m.bootTime); up > 0 {
			out.UptimeSec = up
		}
	}
}

func scrapeNodeExporterMetrics(ctx context.Context, rawURL string, volumes []string, out *FleetNodeTelemetry) bool {
	metricsURL := sanitizeHTTPURL(rawURL)
	if metricsURL == "" {
		return false
	}
	mountOrder := make([]string, 0, len(volumes)+1)
	wantMounts := make(map[string]bool, len(volumes)+1)
	for _, v := range volumes {
		mp := strings.TrimSpace(v)
		if mp != "" && !wantMounts[mp] {
			wantMounts[mp] = true
			mountOrder = append(mountOrder, mp)
		}
	}
	if !wantMounts["/"] {
		wantMounts["/"] = true
		mountOrder = append([]string{"/"}, mountOrder...)
	}

	remote := isRemoteProbeURL(metricsURL)
	timeout := fleetProbeTimeout
	attempts := 1
	if remote {
		timeout = fleetRemoteProbeTimeout
		attempts = 2
	}
	var resp *http.Response
	var connectMs float64
	var start time.Time
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(300 * time.Millisecond):
			}
		}
		start = time.Now()
		var connStart time.Time
		connectMs = 0
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		trace := &httptrace.ClientTrace{
			ConnectStart: func(_, _ string) { connStart = time.Now() },
			ConnectDone: func(_, _ string, err error) {
				if err == nil && !connStart.IsZero() {
					connectMs = math.Round(float64(time.Since(connStart).Microseconds())/100.0) / 10.0
				}
			},
		}
		req, err := http.NewRequestWithContext(httptrace.WithClientTrace(reqCtx, trace), http.MethodGet, metricsURL, nil)
		if err != nil {
			cancel()
			return false
		}
		if remote {
			// Avoid reusing stale pooled TCP sockets across Tailscale DERP re-handshakes.
			req.Close = true
		}
		r, err := fleetHTTPClient.Do(req)
		if err != nil {
			cancel()
			continue
		}
		if r.StatusCode != http.StatusOK {
			_ = r.Body.Close()
			cancel()
			continue
		}
		resp = r
		defer cancel()
		break
	}
	if resp == nil {
		return false
	}
	defer resp.Body.Close()
	if !out.Online {
		ms := connectMs
		if ms <= 0 {
			ms = math.Round(float64(time.Since(start).Microseconds())/100.0) / 10.0
		}
		out.Online = true
		out.LatencyMs = &ms
	}
	m := parsePrometheusBody(resp.Body, wantMounts)
	applyScrapedMetrics(m, mountOrder, out)
	return true
}

func probeICMPHost(ctx context.Context, target string, timeout time.Duration) (bool, float64) {
	ip := net.ParseIP(strings.TrimSpace(target))
	if ip == nil {
		return false, 0
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := sysx.Command(reqCtx, "ping", "-c", "1", "-W", "2", ip.String()).Output()
	if err != nil {
		return false, 0
	}
	s := string(out)
	if idx := strings.Index(s, "time="); idx >= 0 {
		rest := s[idx+5:]
		if sp := strings.IndexAny(rest, " \t\r\n"); sp > 0 {
			if ms, e := strconv.ParseFloat(rest[:sp], 64); e == nil && ms >= 0 {
				return true, math.Round(ms*10) / 10
			}
		}
	}
	return true, 1.0
}

func probeSingleFleetNode(ctx context.Context, node config.FleetNodeConfig) FleetNodeTelemetry {
	id := strings.TrimSpace(node.ID)
	name := strings.TrimSpace(node.Name)
	host := strings.TrimSpace(node.Host)
	if name == "" {
		name = id
	}
	if id == "" {
		id = host
	}
	out := FleetNodeTelemetry{
		ID:        id,
		Name:      name,
		Role:      strings.TrimSpace(node.Role),
		Group:     strings.TrimSpace(node.Group),
		Tags:      append([]string(nil), node.Tags...),
		Host:      host,
		MAC:          strings.ToUpper(strings.TrimSpace(node.MAC)),
		WolMAC:       strings.ToUpper(strings.TrimSpace(node.WolMAC)),
		PowerMode:    strings.ToLower(strings.TrimSpace(node.PowerMode)),
		SleepMethod:  strings.ToLower(strings.TrimSpace(node.SleepMethod)),
		OS:           strings.ToLower(strings.TrimSpace(node.OS)),
		CrossDeskID:  strings.TrimSpace(node.CrossDeskID),
		Provider:     strings.TrimSpace(node.Provider),
		RenewalDate:  strings.TrimSpace(node.RenewalDate),
		BillingCycle: strings.TrimSpace(node.BillingCycle),
		WebURL:       sanitizeHTTPURL(node.WebURL),
		CheckedAt: time.Now().UnixMilli(),
	}

	rawNodeURL := strings.TrimSpace(node.URL)
	if strings.HasPrefix(strings.ToLower(rawNodeURL), "icmp://") {
		icmpHost := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(rawNodeURL, "icmp://"), "ICMP://"))
		if icmpHost == "" {
			icmpHost = host
		}
		timeout := 3 * time.Second
		if out.PowerMode == "on-demand" {
			timeout = 2 * time.Second
		}
		if ok, ms := probeICMPHost(ctx, icmpHost, timeout); ok {
			out.Online = true
			out.LatencyMs = &ms
		}
		return out
	}

	probeURL := sanitizeHTTPURL(rawNodeURL)
	metricsURL := sanitizeHTTPURL(node.MetricsURL)
	if probeURL != "" {
		start := time.Now()
		reqCtx, cancel := context.WithTimeout(ctx, fleetProbeTimeout)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, probeURL, nil)
		if err == nil {
			resp, err := fleetHTTPClient.Do(req)
			if err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode >= 100 && resp.StatusCode < 500 {
					ms := math.Round(float64(time.Since(start).Microseconds())/100.0) / 10.0
					out.Online = true
					out.LatencyMs = &ms
				}
			}
		}
		if out.Online && metricsURL != "" {
			scrapeNodeExporterMetrics(ctx, metricsURL, node.Volumes, &out)
		}
		return out
	}

	if metricsURL != "" {
		scrapeNodeExporterMetrics(ctx, metricsURL, node.Volumes, &out)
		return out
	}

	if host != "" {
		port := node.Port
		if port <= 0 || port > 65535 {
			port = fleetDefaultTCPPort
		}
		timeout := fleetProbeTimeout
		if out.PowerMode == "on-demand" {
			timeout = fleetOnDemandTimeout
		}
		start := time.Now()
		dialer := net.Dialer{Timeout: timeout}
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err == nil {
			_ = conn.Close()
			ms := math.Round(float64(time.Since(start).Microseconds())/100.0) / 10.0
			out.Online = true
			out.LatencyMs = &ms
		}
	}
	return out
}

func probeFleetNodes(ctx context.Context, nodes []config.FleetNodeConfig) []FleetNodeTelemetry {
	return probeFleetNodesWithPrev(ctx, nodes, nil)
}

func probeFleetNodesWithPrev(ctx context.Context, nodes []config.FleetNodeConfig, prev []FleetNodeTelemetry) []FleetNodeTelemetry {
	if len(nodes) == 0 {
		return nil
	}
	if len(nodes) > fleetHTTPClientLimit {
		nodes = nodes[:fleetHTTPClientLimit]
	}
	prevByID := make(map[string]FleetNodeTelemetry, len(prev))
	for _, p := range prev {
		prevByID[p.ID] = p
	}
	nowMs := time.Now().UnixMilli()
	out := make([]FleetNodeTelemetry, len(nodes))
	sem := make(chan struct{}, fleetMaxConcurrency)
	var wg sync.WaitGroup
	for i, n := range nodes {
		if strings.EqualFold(strings.TrimSpace(n.PowerMode), "on-demand") {
			if p, ok := prevByID[strings.TrimSpace(n.ID)]; ok && !p.Online && p.CheckedAt > 0 && nowMs-p.CheckedAt < fleetOnDemandOfflineInterval.Milliseconds() {
				out[i] = p
				continue
			}
		}
		wg.Add(1)
		go func(idx int, cfg config.FleetNodeConfig) {
			defer recoverTask("fleet.probe")
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			got := probeSingleFleetNode(ctx, cfg)
			p, hasPrev := prevByID[strings.TrimSpace(cfg.ID)]
			out[idx] = applyRemoteFlapGrace(cfg, p, hasPrev, got, nowMs)
		}(i, n)
	}
	wg.Wait()
	return out
}
