package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

func delayScope(r io.Reader) (string, bool) {
	raw, err := io.ReadAll(r)
	var body map[string]string
	if err != nil || json.Unmarshal(raw, &body) != nil || body == nil {
		return "", false
	}
	if len(body) == 0 {
		return "", true
	}
	group := body["group"]
	return group, len(body) == 1 && strings.TrimSpace(group) != ""
}

func (a *Agent) measureMihomoNodeDelay(ctx context.Context, nodeName string) int {
	delayClient := &http.Client{Timeout: 5 * time.Second}
	base := strings.TrimRight(a.life.cfg.MihomoURL, "/")
	testQ := url.QueryEscape("http://www.gstatic.com/generate_204")

	tryEndpoint := func(ep string) (int, int) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep, nil)
		if err != nil {
			return 0, 0
		}
		if a.life.cfg.MihomoSecret != "" {
			req.Header.Set("Authorization", "Bearer "+a.life.cfg.MihomoSecret)
		}
		resp, err := delayClient.Do(req)
		if err != nil {
			return 0, 0
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return 0, resp.StatusCode
		}
		var dr struct {
			Delay int `json:"delay"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&dr)
		return dr.Delay, resp.StatusCode
	}

	// 1. Standard /proxies/<name>/delay
	d, status := tryEndpoint(fmt.Sprintf("%s/proxies/%s/delay?url=%s&timeout=4500", base, url.PathEscape(nodeName), testQ))
	if d > 0 {
		return d
	}
	if status != http.StatusNotFound {
		return 0
	}

	// 2. Fallback for proxy-provider nodes: /providers/proxies/<provider>/<name>/healthcheck
	if resp, err := (opsBridge{a}).mihomoReq("GET", "/providers/proxies", nil); err == nil {
		var pp struct {
			Providers map[string]struct {
				VehicleType string `json:"vehicleType"`
			} `json:"providers"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&pp)
		_ = resp.Body.Close()
		for provName, p := range pp.Providers {
			if strings.EqualFold(p.VehicleType, "Compatible") {
				continue
			}
			ep := fmt.Sprintf("%s/providers/proxies/%s/%s/healthcheck?url=%s&timeout=4500",
				base, url.PathEscape(provName), url.PathEscape(nodeName), testQ)
			if pd, _ := tryEndpoint(ep); pd > 0 {
				return pd
			}
		}
	}
	return 0
}

func (a *Agent) testDelays(ctx context.Context, group string) (map[string]int, int) {
	testClient := &http.Client{Timeout: 8 * time.Second}
	doGroupDelay := func(group string) map[string]int {
		u := fmt.Sprintf("%s/group/%s/delay?url=%s&timeout=5000",
			strings.TrimRight(a.life.cfg.MihomoURL, "/"),
			url.PathEscape(group),
			url.QueryEscape("http://www.gstatic.com/generate_204"),
		)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil
		}
		if a.life.cfg.MihomoSecret != "" {
			req.Header.Set("Authorization", "Bearer "+a.life.cfg.MihomoSecret)
		}
		resp, err := testClient.Do(req)
		if err != nil {
			return nil
		}
		defer resp.Body.Close()
		var res map[string]int
		if resp.StatusCode >= 200 && resp.StatusCode < 300 && json.NewDecoder(resp.Body).Decode(&res) == nil {
			return res
		}
		return nil
	}

	if group != "" {
		if delays := doGroupDelay(group); len(delays) > 0 {
			return delays, 0
		}
		return nil, 1
	}
	merged := make(map[string]int)
	failed := 0
	(opsBridge{a}).refreshMihomoMeta(false)
	mi := (opsBridge{a}).readMihomoCached()
	var groups []string
	for name, raw := range mi.Proxies {
		if name == "GLOBAL" {
			continue
		}
		var p struct {
			Type string   `json:"type"`
			All  []string `json:"all"`
		}
		if json.Unmarshal(raw, &p) == nil && len(p.All) > 0 {
			t := strings.ToLower(p.Type)
			if t == "selector" || t == "urltest" || t == "fallback" || t == "loadbalance" {
				groups = append(groups, name)
			}
		}
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, 6)
	for _, g := range groups {
		wg.Add(1)
		go func(gName string) {
			defer recoverTask("proxy_delay")
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			m := doGroupDelay(gName)
			mu.Lock()
			defer mu.Unlock()
			if len(m) == 0 {
				failed++
			}
			for k, v := range m {
				merged[k] = v
			}
		}(g)
	}
	wg.Wait()
	return merged, failed
}
