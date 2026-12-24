package main

import (
	"context"
	"crypto/tls"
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
		return out
	}

	if host == "" {
		return out
	}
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
