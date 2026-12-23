package autopilot

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/sysx"
)

// ==================== LOW-LEVEL HTTP PROBES ====================

func makeLoopbackProxyTransport(port int, user, pass string, dialTimeout time.Duration) *http.Transport {
	proxyURL := &url.URL{
		Scheme: "http",
		Host:   fmt.Sprintf("127.0.0.1:%d", port),
	}
	if user != "" {
		proxyURL.User = url.UserPassword(user, pass)
	}
	return &http.Transport{
		Proxy:                 http.ProxyURL(proxyURL),
		DialContext:           (&net.Dialer{Timeout: dialTimeout, KeepAlive: 15 * time.Second}).DialContext,
		ForceAttemptHTTP2:     false,
		TLSNextProto:          make(map[string]func(authority string, c *tls.Conn) http.RoundTripper),
		DisableCompression:    true,
		MaxIdleConns:          2,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       15 * time.Second,
		TLSHandshakeTimeout:   dialTimeout,
		ResponseHeaderTimeout: dialTimeout,
	}
}

func validateExactByteRange(header string, start, end int64) bool {
	if !strings.HasPrefix(header, "bytes ") {
		return false
	}
	rest := strings.TrimPrefix(header, "bytes ")
	rangePart, totalPart, ok := strings.Cut(rest, "/")
	if !ok || totalPart == "" {
		return false
	}
	want := fmt.Sprintf("%d-%d", start, end)
	if rangePart != want {
		return false
	}
	if totalPart != "*" {
		tot, err := strconv.ParseInt(totalPart, 10, 64)
		if err != nil || tot <= end {
			return false
		}
	}
	return true
}

func (p *liveProber) ProbeLiveness(ctx context.Context, port int, targetURL string) LivenessResult {
	u, pw := p.authFn()
	tr := makeLoopbackProxyTransport(port, u, pw, 3500*time.Millisecond)
	defer tr.CloseIdleConnections()

	pCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	client := &http.Client{
		Transport: tr,
		Timeout:   4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(pCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return LivenessResult{Target: targetURL, Err: err.Error()}
	}
	req.Header.Set("User-Agent", "HomeLab-Autopilot/1.0")
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return LivenessResult{Target: targetURL, Err: err.Error()}
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	lat := sysx.Round1(float64(time.Since(start).Microseconds()) / 1000.0)
	if resp.StatusCode != http.StatusNoContent {
		return LivenessResult{OK: false, LatencyMs: lat, Status: resp.StatusCode, Target: targetURL, Err: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	return LivenessResult{OK: true, LatencyMs: lat, Status: resp.StatusCode, Target: targetURL}
}

func (p *liveProber) ProbeWarm(ctx context.Context, port int, useFallback bool) WarmProbeResult {
	u, pw := p.authFn()
	tr := makeLoopbackProxyTransport(port, u, pw, 5*time.Second)
	defer tr.CloseIdleConnections()

	wCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	client := &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	targetName := "vultr"
	warmURL := warmPrimaryURL
	measURL := warmPrimaryURL
	if useFallback {
		targetName = "cloudflare"
		warmURL = fmt.Sprintf("%s?bytes=%d", warmFallbackBaseURL, warmProbeWarmupBytes)
		measURL = fmt.Sprintf("%s?bytes=%d", warmFallbackBaseURL, warmProbeMeasureBytes)
	}

	n1, errRes := runWarmupStage(wCtx, client, targetName, warmURL, useFallback)
	if errRes != nil {
		return *errRes
	}
	return runMeasureStage(wCtx, client, targetName, measURL, useFallback, n1)
}

func runWarmupStage(ctx context.Context, client *http.Client, targetName, warmURL string, useFallback bool) (int64, *WarmProbeResult) {
	req1, err := http.NewRequestWithContext(ctx, http.MethodGet, warmURL, nil)
	if err != nil {
		return 0, &WarmProbeResult{Target: targetName, Err: err.Error()}
	}
	req1.Header.Set("User-Agent", "HomeLab-Autopilot/1.0")
	if !useFallback {
		req1.Header.Set("Range", fmt.Sprintf("bytes=0-%d", warmProbeWarmupBytes-1))
	}
	resp1, err := client.Do(req1)
	if err != nil {
		return 0, &WarmProbeResult{Target: targetName, Err: "warmup: " + err.Error()}
	}
	if !useFallback {
		if resp1.StatusCode != http.StatusPartialContent || !validateExactByteRange(resp1.Header.Get("Content-Range"), 0, warmProbeWarmupBytes-1) {
			_ = resp1.Body.Close()
			return 0, &WarmProbeResult{Target: targetName, Err: fmt.Sprintf("warmup bad status/range (%d %q)", resp1.StatusCode, resp1.Header.Get("Content-Range"))}
		}
	} else if resp1.StatusCode != http.StatusOK {
		_ = resp1.Body.Close()
		return 0, &WarmProbeResult{Target: targetName, Err: fmt.Sprintf("warmup expected 200 got %d", resp1.StatusCode)}
	}
	n1, rerr1 := io.Copy(io.Discard, io.LimitReader(resp1.Body, warmProbeWarmupBytes+1))
	_ = resp1.Body.Close()
	if rerr1 != nil {
		return n1, &WarmProbeResult{Target: targetName, Bytes: n1, Err: "warmup read: " + rerr1.Error()}
	}
	if n1 != warmProbeWarmupBytes {
		return n1, &WarmProbeResult{Target: targetName, Bytes: n1, Err: fmt.Sprintf("warmup size mismatch %d", n1)}
	}
	return n1, nil
}

func runMeasureStage(ctx context.Context, client *http.Client, targetName, measURL string, useFallback bool, n1 int64) WarmProbeResult {
	var reused bool
	var firstByteAt time.Time
	trace := &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			reused = info.Reused
		},
		GotFirstResponseByte: func() {
			firstByteAt = time.Now()
		},
	}
	req2, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, measURL, nil)
	if err != nil {
		return WarmProbeResult{Target: targetName, Bytes: n1, Err: err.Error()}
	}
	req2.Header.Set("User-Agent", "HomeLab-Autopilot/1.0")
	if !useFallback {
		req2.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", warmProbeWarmupBytes, warmProbeWarmupBytes+warmProbeMeasureBytes-1))
	}

	req2Start := time.Now()
	resp2, err := client.Do(req2)
	if err != nil {
		return WarmProbeResult{Target: targetName, Bytes: n1, Err: "measure: " + err.Error()}
	}
	if !useFallback {
		if resp2.StatusCode != http.StatusPartialContent || !validateExactByteRange(resp2.Header.Get("Content-Range"), warmProbeWarmupBytes, warmProbeWarmupBytes+warmProbeMeasureBytes-1) {
			_ = resp2.Body.Close()
			return WarmProbeResult{Target: targetName, Bytes: n1, Err: fmt.Sprintf("measure bad status/range (%d %q)", resp2.StatusCode, resp2.Header.Get("Content-Range"))}
		}
	} else if resp2.StatusCode != http.StatusOK {
		_ = resp2.Body.Close()
		return WarmProbeResult{Target: targetName, Bytes: n1, Err: fmt.Sprintf("measure expected 200 got %d", resp2.StatusCode)}
	}

	n2, rerr2 := io.Copy(io.Discard, io.LimitReader(resp2.Body, warmProbeMeasureBytes+1))
	_ = resp2.Body.Close()
	totalDur := time.Since(req2Start)
	totalBytes := n1 + n2

	if rerr2 != nil {
		return WarmProbeResult{Target: targetName, Bytes: totalBytes, Err: "measure read: " + rerr2.Error()}
	}
	if n2 != warmProbeMeasureBytes {
		return WarmProbeResult{Target: targetName, Bytes: totalBytes, Err: fmt.Sprintf("measure size mismatch %d", n2)}
	}
	if !reused {
		return WarmProbeResult{Target: targetName, Reused: false, Bytes: totalBytes, Err: "cold_reconnect"}
	}
	if firstByteAt.IsZero() {
		return WarmProbeResult{Target: targetName, Reused: true, Bytes: totalBytes, Err: "missing_ttfb"}
	}
	ttfbDur := max(firstByteAt.Sub(req2Start), time.Millisecond)
	bodyDur := max(totalDur-ttfbDur, time.Millisecond)
	bodyMbps := (float64(n2) * 8.0) / bodyDur.Seconds() / 1e6
	return WarmProbeResult{
		Valid:    true,
		Reused:   true,
		Target:   targetName,
		TTFBMs:   sysx.Round1(float64(ttfbDur.Microseconds()) / 1000.0),
		BodyMbps: sysx.Round1(bodyMbps),
		TotalMs:  sysx.Round1(float64(totalDur.Microseconds()) / 1000.0),
		Bytes:    totalBytes,
	}
}

// ==================== MIHOMO API & BIDIRECTIONAL BANDWIDTH MUTEX ====================

type GroupInfo struct {
	Name string   `json:"name"`
	Type string   `json:"type"`
	Now  string   `json:"now"`
	All  []string `json:"all"`
}

// TryAcquireBandwidthSlot shares proxyTestSem + speedTesting bidirectionally with
// manual proxy speedtest AND both WAN speedtest endpoints (manual speedtests have priority).
func TryAcquireBandwidthSlot(mu *sync.Mutex, testing *bool, sem chan struct{}) bool {
	if mu == nil || testing == nil || sem == nil {
		return true
	}
	mu.Lock()
	wanBusy := *testing
	mu.Unlock()
	if wanBusy {
		return false
	}
	select {
	case sem <- struct{}{}:
		mu.Lock()
		wanBusy = *testing
		mu.Unlock()
		if wanBusy {
			<-sem
			return false
		}
		return true
	default:
		return false
	}
}

func ReleaseBandwidthSlot(sem chan struct{}) {
	if sem == nil {
		return
	}
	select {
	case <-sem:
	default:
	}
}

// AcquireWANBandwidthSlot is called by BOTH WAN speedtest handlers so WAN speedtest waits for
// any in-flight 0.5-3s Autopilot warm probe to finish (instead of colliding!) and blocks new ones.
func AcquireWANBandwidthSlot(ctx context.Context, mu *sync.Mutex, testing *bool, sem chan struct{}) bool {
	if mu == nil || testing == nil || sem == nil {
		return true
	}
	mu.Lock()
	if *testing {
		mu.Unlock()
		return false
	}
	*testing = true
	mu.Unlock()

	waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	select {
	case sem <- struct{}{}:
		return true
	case <-waitCtx.Done():
		mu.Lock()
		*testing = false
		mu.Unlock()
		return false
	}
}

func ReleaseWANBandwidthSlot(mu *sync.Mutex, testing *bool, sem chan struct{}) {
	if mu == nil || testing == nil || sem == nil {
		return
	}
	select {
	case <-sem:
	default:
	}
	mu.Lock()
	*testing = false
	mu.Unlock()
}

func fetchMihomoGroups(mihomoReq func(method, path string, body io.Reader) (*http.Response, error)) (map[string]GroupInfo, error) {
	resp, err := mihomoReq(http.MethodGet, "/proxies", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("mihomo /proxies HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Proxies map[string]GroupInfo `json:"proxies"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	return payload.Proxies, nil
}

func selectMihomoGroupVerified(mihomoReq func(method, path string, body io.Reader) (*http.Response, error), group, target string) error {
	payload, _ := json.Marshal(map[string]string{"name": target})
	resp, err := mihomoReq(http.MethodPut, "/proxies/"+url.PathEscape(group), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("select %s -> %s HTTP %d", group, target, resp.StatusCode)
	}
	groups, err := fetchMihomoGroups(mihomoReq)
	if err != nil {
		return err
	}
	g, ok := groups[group]
	if !ok || g.Now != target {
		return fmt.Errorf("verify %s expected %q got %q", group, target, g.Now)
	}
	return nil
}

// protectedGroups names the groups whose connections are never cut: lanes pinned to one
// host, the probe groups, and the group reserved for manual speed tests.
func (e *Engine) protectedGroups(speedTestGroup string) map[string]bool {
	out := make(map[string]bool, 8)
	if speedTestGroup != "" {
		out[speedTestGroup] = true
	}
	for _, ls := range e.lanes {
		if ls.PinnedHost != "" {
			out[ls.GroupName] = true
		}
	}
	config.AutopilotConfig{Hosts: e.hosts}.ProbeGroups(out)
	return out
}

// closeDeadProtocolConnections surgically closes ONLY connections matching BOTH switchedScopeGroup
// AND deadLeafNode that started strictly BEFORE switchTime (unparseable Start is skipped safely!).
// P0-1: Checks shouldContinue() before EVERY single DELETE so concurrent pause/dry_run aborts immediately!
func closeDeadProtocolConnections(mihomoReq func(method, path string, body io.Reader) (*http.Response, error), switchedScopeGroup, deadLeafNode string, protected map[string]bool, switchTime time.Time, shouldContinue func() bool) int {
	if mihomoReq == nil || switchedScopeGroup == "" || deadLeafNode == "" {
		return 0
	}
	if shouldContinue != nil && !shouldContinue() {
		return 0
	}
	resp, err := mihomoReq(http.MethodGet, "/connections", nil)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0
	}
	var payload struct {
		Connections []struct {
			ID       string   `json:"id"`
			Start    string   `json:"start"`
			Chains   []string `json:"chains"`
			Metadata struct {
				Host string `json:"host"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if json.NewDecoder(resp.Body).Decode(&payload) != nil {
		return 0
	}
	closed := 0
	for _, c := range payload.Connections {
		if shouldContinue != nil && !shouldContinue() {
			break
		}
		if c.ID == "" {
			continue
		}
		hasDead, hasScope, skipProtected := false, false, false
		for _, ch := range c.Chains {
			if ch == deadLeafNode {
				hasDead = true
			}
			if ch == switchedScopeGroup {
				hasScope = true
			}
			if protected[ch] {
				skipProtected = true
			}
		}
		if !hasDead || !hasScope || skipProtected {
			continue
		}
		host := strings.ToLower(c.Metadata.Host)
		if host == "lax-ca-us-ping.vultr.com" || host == "speed.cloudflare.com" || host == "cachefly.cachefly.net" {
			continue
		}
		st, err := time.Parse(time.RFC3339Nano, c.Start)
		if err != nil || !st.Before(switchTime) {
			continue
		}
		if shouldContinue != nil && !shouldContinue() {
			break
		}
		delResp, delErr := mihomoReq(http.MethodDelete, "/connections/"+url.PathEscape(c.ID), nil)
		if delErr == nil {
			_ = delResp.Body.Close()
			if delResp.StatusCode < 400 {
				closed++
			}
		}
	}
	return closed
}
