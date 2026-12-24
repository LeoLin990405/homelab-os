package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
)

const (
	fleetProbeTimeout    = 2 * time.Second
	fleetProbeInterval   = 30 * time.Second
	fleetMaxConcurrency  = 6
	fleetDefaultTCPPort  = 22
	fleetHTTPClientLimit = 64
	fleetMetricsMaxBytes = 512 << 10
)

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
	Timeout: fleetProbeTimeout,
	Transport: &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   fleetProbeTimeout,
			KeepAlive: 0,
		}).DialContext,
		DisableKeepAlives: true,
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true},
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

func scrapeNodeExporterMetrics(ctx context.Context, rawURL string, out *FleetNodeTelemetry) {
	metricsURL := sanitizeHTTPURL(rawURL)
	if metricsURL == "" {
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, fleetProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, metricsURL, nil)
	if err != nil {
		return
	}
	resp, err := fleetHTTPClient.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}

	var (
		hasLoad1            bool
		load1               float64
		memTotal, memAvail  float64
		diskSize, diskAvail float64
		bootTime            float64
		tempPrio            int // 3=coretemp, 2=thermal_zone0, 1=other hwmon
		tempVal             float64
	)

	sc := bufio.NewScanner(io.LimitReader(resp.Body, fleetMetricsMaxBytes))
	sc.Buffer(make([]byte, 0, 16*1024), 64*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		switch {
		case strings.HasPrefix(line, "node_load1 "):
			if v, ok := parsePrometheusFloat(line); ok && v >= 0 {
				load1, hasLoad1 = v, true
			}
		case strings.HasPrefix(line, "node_memory_MemTotal_bytes "):
			if v, ok := parsePrometheusFloat(line); ok && v > 0 {
				memTotal = v
			}
		case strings.HasPrefix(line, "node_memory_MemAvailable_bytes "):
			if v, ok := parsePrometheusFloat(line); ok && v >= 0 {
				memAvail = v
			}
		case strings.HasPrefix(line, "node_boot_time_seconds "):
			if v, ok := parsePrometheusFloat(line); ok && v > 0 {
				bootTime = v
			}
		case strings.HasPrefix(line, "node_filesystem_size_bytes{") && strings.Contains(line, `mountpoint="/"`):
			if v, ok := parsePrometheusFloat(line); ok && v > diskSize {
				diskSize = v
			}
		case strings.HasPrefix(line, "node_filesystem_avail_bytes{") && strings.Contains(line, `mountpoint="/"`):
			if v, ok := parsePrometheusFloat(line); ok && v > diskAvail {
				diskAvail = v
			}
		case strings.HasPrefix(line, "node_hwmon_temp_celsius{"):
			v, ok := parsePrometheusFloat(line)
			if !ok || v <= 0 || v >= 120 {
				continue
			}
			prio := 1
			if strings.Contains(line, "coretemp") {
				prio = 3
			} else if strings.Contains(line, "thermal_zone0") {
				prio = 2
			}
			if prio > tempPrio {
				tempPrio = prio
				tempVal = v
			}
		}
	}

	if hasLoad1 {
		v := round2(load1)
		out.Load1 = &v
	}
	if memTotal > 0 {
		tot := round1(memTotal / (1024 * 1024 * 1024))
		out.MemTotalGB = &tot
		if memAvail > 0 && memAvail <= memTotal {
			used := round1((memTotal - memAvail) / (1024 * 1024 * 1024))
			out.MemUsedGB = &used
		}
	}
	if diskSize > 0 {
		tot := round1(diskSize / (1024 * 1024 * 1024))
		out.DiskTotalGB = &tot
		if diskAvail >= 0 && diskAvail <= diskSize {
			used := round1((diskSize - diskAvail) / (1024 * 1024 * 1024))
			out.DiskUsedGB = &used
		}
	}
	if tempPrio > 0 {
		t := round1(tempVal)
		out.TempC = &t
	}
	if bootTime > 0 {
		if up := int64(time.Now().Unix()) - int64(bootTime); up > 0 {
			out.UptimeSec = up
		}
	}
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
		Host:      host,
		MAC:       strings.ToUpper(strings.TrimSpace(node.MAC)),
		WebURL:    sanitizeHTTPURL(node.WebURL),
		CheckedAt: time.Now().UnixMilli(),
	}

	probeURL := sanitizeHTTPURL(node.URL)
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
	} else if host != "" {
		port := node.Port
		if port <= 0 || port > 65535 {
			port = fleetDefaultTCPPort
		}
		start := time.Now()
		dialer := net.Dialer{Timeout: fleetProbeTimeout}
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err == nil {
			_ = conn.Close()
			ms := math.Round(float64(time.Since(start).Microseconds())/100.0) / 10.0
			out.Online = true
			out.LatencyMs = &ms
		}
	}

	if out.Online && strings.TrimSpace(node.MetricsURL) != "" {
		scrapeNodeExporterMetrics(ctx, node.MetricsURL, &out)
	}
	return out
}

func probeFleetNodes(ctx context.Context, nodes []config.FleetNodeConfig) []FleetNodeTelemetry {
	if len(nodes) == 0 {
		return nil
	}
	if len(nodes) > fleetHTTPClientLimit {
		nodes = nodes[:fleetHTTPClientLimit]
	}
	out := make([]FleetNodeTelemetry, len(nodes))
	sem := make(chan struct{}, fleetMaxConcurrency)
	var wg sync.WaitGroup
	for i, n := range nodes {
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
			out[idx] = probeSingleFleetNode(ctx, cfg)
		}(i, n)
	}
	wg.Wait()
	return out
}
