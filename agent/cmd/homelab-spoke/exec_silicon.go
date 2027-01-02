package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

func (c spokeConfig) execSiliconAction(ctx context.Context, action string, args map[string]any) (any, error) {
	switch action {
	case "silicon.status":
		return c.collectSiliconStatus(ctx, args), nil
	case "silicon.media_search":
		return c.execSiliconMediaSearch(ctx, args)
	default:
		return nil, fmt.Errorf("unsupported silicon action: %s", action)
	}
}

func (c spokeConfig) collectSiliconStatus(ctx context.Context, args map[string]any) map[string]any {
	verify, _ := args["verify"].(bool)
	nucboxHost := strField(args, "nucboxHost")
	m4aHost := strField(args, "m4aHost")

	var (
		wg         sync.WaitGroup
		m5Info     map[string]any
		m4aInfo    map[string]any
		nucboxInfo map[string]any
		flashQSV   map[string]any
		ha500QSV   map[string]any
		a1706QSV   map[string]any
		mediaInfo  map[string]any
		vfInfo     map[string]any
		fleetTune  map[string]any
		tidalInfo  map[string]any
		flashRerank map[string]any
		nucboxMicro map[string]any
	)

	wg.Add(12)
	go func() {
		defer recoverTask("silicon.m5")
		defer wg.Done()
		m5Info = probeM5Silicon(ctx)
	}()
	go func() {
		defer recoverTask("silicon.m4a")
		defer wg.Done()
		m4aInfo = probeM4aSmallModelHub(ctx, m4aHost)
	}()
	go func() {
		defer recoverTask("silicon.nucbox")
		defer wg.Done()
		nucboxInfo = probeNucBoxQSV(ctx, nucboxHost, verify)
	}()
	go func() {
		defer recoverTask("silicon.flashqsv")
		defer wg.Done()
		flashQSV = probeFlashQSV(ctx, verify)
	}()
	go func() {
		defer recoverTask("silicon.ha500qsv")
		defer wg.Done()
		ha500QSV = probeNamedQSV(ctx, "ha500", verify)
	}()
	go func() {
		defer recoverTask("silicon.a1706qsv")
		defer wg.Done()
		a1706QSV = probeNamedQSV(ctx, "a1706", verify)
	}()
	go func() {
		defer recoverTask("silicon.media")
		defer wg.Done()
		mediaInfo = probeMediaIndexStatus(ctx)
	}()
	go func() {
		defer recoverTask("silicon.vf")
		defer wg.Done()
		vfInfo = readFormalVerificationSummary()
	}()
	go func() {
		defer recoverTask("silicon.fleettune")
		defer wg.Done()
		fleetTune = probeFleetTuningAudit(ctx, verify)
	}()
	go func() {
		defer recoverTask("silicon.tidal")
		defer wg.Done()
		tidalInfo = probeTidalStatus(ctx)
	}()
	go func() {
		defer recoverTask("silicon.flashrerank")
		defer wg.Done()
		flashRerank = probePeerHealthEndpoint(ctx, "flash", "18120")
	}()
	go func() {
		defer recoverTask("silicon.nucboxmicro")
		defer wg.Done()
		nucboxMicro = probePeerHealthEndpoint(ctx, "nucbox", "18125")
	}()
	wg.Wait()

	return map[string]any{
		"ok":             true,
		"checkedAt":      time.Now().UnixMilli(),
		"verified":       verify,
		"m5":             m5Info,
		"m4a":            m4aInfo,
		"nucbox":         nucboxInfo,
		"flashQsv":       flashQSV,
		"ha500Qsv":       ha500QSV,
		"a1706Qsv":       a1706QSV,
		"flashCpuRerank": flashRerank,
		"nucboxCpuMicro": nucboxMicro,
		"mediaIndex":     mediaInfo,
		"verification":   vfInfo,
		"fleetTune":      fleetTune,
		"tidal":          tidalInfo,
	}
}

func probePeerHealthEndpoint(ctx context.Context, needle, port string) map[string]any {
	target := resolveTailscalePeerHostPort(ctx, needle, port)
	out := map[string]any{"online": false, "host": target}
	if target == "" {
		out["error"] = needle + " host not resolved"
		return out
	}
	url := "http://" + target + "/health"
	out["url"] = url
	client := directSiliconHTTPClient(4 * time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		out["error"] = err.Error()
		return out
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		out["error"] = needle + ":" + port + " 不可达"
		return out
	}
	defer resp.Body.Close()
	out["latencyMs"] = time.Since(start).Milliseconds()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		out["error"] = "invalid health JSON"
		return out
	}
	out["online"] = resp.StatusCode == http.StatusOK
	out["health"] = doc
	return out
}

func probeM5Silicon(ctx context.Context) map[string]any {
	out := map[string]any{
		"chip":           "Apple M5 Max",
		"omlxOnline":     false,
		"videoToolbox":   false,
		"models":         []string{},
		"turboquant":     false,
		"mtpEnabled":     false,
		"dflashEnabled":  false,
		"aneCompile":     false,
		"chunkedPrefill": false,
		"hotCacheMax":    "0",
	}
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		if raw, err := os.ReadFile(filepath.Join(home, ".omlx", "settings.json")); err == nil {
			var doc struct {
				Cache struct {
					Enabled              bool   `json:"enabled"`
					HotCacheMaxSize      string `json:"hot_cache_max_size"`
					HotCacheWriteThrough bool   `json:"hot_cache_write_through"`
					ANECompileCache      bool   `json:"ane_compile_cache"`
				} `json:"cache"`
				Scheduler struct {
					MaxConcurrent  int  `json:"max_concurrent_requests"`
					ChunkedPrefill bool `json:"chunked_prefill"`
				} `json:"scheduler"`
				Integrations struct {
					SplashKVFormat   string `json:"splash_kv_format"`
					SplashANEPrefill bool   `json:"splash_ane_prefill"`
				} `json:"integrations"`
			}
			if err := json.Unmarshal(raw, &doc); err == nil {
				out["cacheEnabled"] = doc.Cache.Enabled
				out["hotCacheMax"] = doc.Cache.HotCacheMaxSize
				out["hotCacheWriteThrough"] = doc.Cache.HotCacheWriteThrough
				out["aneCompile"] = doc.Cache.ANECompileCache
				out["chunkedPrefill"] = doc.Scheduler.ChunkedPrefill
				out["maxConcurrent"] = doc.Scheduler.MaxConcurrent
				out["kvFormat"] = doc.Integrations.SplashKVFormat
				out["anePrefill"] = doc.Integrations.SplashANEPrefill
			}
		}
		if raw, err := os.ReadFile(filepath.Join(home, ".omlx", "model_settings.json")); err == nil {
			var mdoc struct {
				Models map[string]struct {
					TurboQuant bool `json:"turboquant_kv_enabled"`
					MTP        bool `json:"mtp_enabled"`
					DFlash     bool `json:"dflash_enabled"`
					Hidden     bool `json:"is_hidden"`
				} `json:"models"`
			}
			if err := json.Unmarshal(raw, &mdoc); err == nil {
				for _, m := range mdoc.Models {
					if m.Hidden {
						continue
					}
					if m.TurboQuant {
						out["turboquant"] = true
					}
					if m.MTP {
						out["mtpEnabled"] = true
					}
					if m.DFlash {
						out["dflashEnabled"] = true
					}
				}
			}
		}
	}

	// Probe live oMLX HTTP endpoint
	client := directSiliconHTTPClient(3 * time.Second)
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:11450/v1/models", nil); err == nil {
		if resp, err := client.Do(req); err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
				var list struct {
					Data []struct {
						ID string `json:"id"`
					} `json:"data"`
				}
				if err := json.Unmarshal(body, &list); err == nil {
					names := make([]string, 0, len(list.Data))
					for _, item := range list.Data {
						names = append(names, item.ID)
					}
					out["omlxOnline"] = true
					out["models"] = names
				}
			}
		}
	}

	// Probe live Splash (DFlash2) HTTP endpoint (:11455)
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:11455/v1/models", nil); err == nil {
		if resp, err := client.Do(req); err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
				var list struct {
					Data []struct {
						ID string `json:"id"`
					} `json:"data"`
				}
				if err := json.Unmarshal(body, &list); err == nil {
					names := make([]string, 0, len(list.Data))
					for _, item := range list.Data {
						if item.ID != "" && !strings.HasPrefix(item.ID, "local/") {
							names = append(names, item.ID)
						}
					}
					out["splashOnline"] = true
					out["splashModels"] = names
					out["dflashEnabled"] = true
				}
			}
		}
	}

	if ff, err := exec.LookPath("ffmpeg"); err == nil {
		if raw, err := runCmd(ctx, ff, "-hide_banner", "-encoders"); err == nil {
			txt := string(raw)
			var vt []string
			for _, enc := range []string{"h264_videotoolbox", "hevc_videotoolbox", "prores_videotoolbox"} {
				if strings.Contains(txt, enc) {
					vt = append(vt, enc)
				}
			}
			out["videoToolbox"] = len(vt) > 0
			out["videoToolboxEncoders"] = vt
		}
	}
	return out
}

func directSiliconHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{Proxy: nil},
	}
}

func resolveTailscalePeerHostPort(ctx context.Context, needle, port string) string {
	tsBin, err := exec.LookPath("tailscale")
	if err != nil {
		if _, stErr := os.Stat("/Applications/Tailscale.app/Contents/MacOS/Tailscale"); stErr == nil {
			tsBin = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
		} else {
			return ""
		}
	}
	raw, err := runCmd(ctx, tsBin, "status", "--json")
	if err != nil {
		return ""
	}
	var doc struct {
		Peer map[string]struct {
			HostName     string   `json:"HostName"`
			DNSName      string   `json:"DNSName"`
			TailscaleIPs []string `json:"TailscaleIPs"`
		} `json:"Peer"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	want := strings.ToLower(strings.TrimSpace(needle))
	for _, p := range doc.Peer {
		hn := strings.ToLower(p.HostName)
		dns := strings.ToLower(p.DNSName)
		if (strings.Contains(hn, want) || strings.Contains(dns, want)) && len(p.TailscaleIPs) > 0 {
			return p.TailscaleIPs[0] + ":" + port
		}
	}
	return ""
}

func probeM4aSmallModelHub(ctx context.Context, hostPort string) map[string]any {
	target := resolveTailscalePeerHostPort(ctx, "m4a", "18090")
	if target == "" {
		target = hostPort
	}
	return probeM4aSmallModelHubWithTarget(ctx, target)
}

func probeM4aSmallModelHubWithTarget(ctx context.Context, target string) map[string]any {
	out := map[string]any{"online": false, "host": target}
	if target == "" {
		out["error"] = "m4a host not configured"
		return out
	}
	url := "http://" + target + "/health"
	out["url"] = url
	client := directSiliconHTTPClient(4 * time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		out["error"] = err.Error()
		return out
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		out["error"] = "M4a small-model-hub 不可达"
		return out
	}
	defer resp.Body.Close()
	out["latencyMs"] = time.Since(start).Milliseconds()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		out["error"] = "invalid health JSON"
		return out
	}
	out["online"] = resp.StatusCode == http.StatusOK
	out["health"] = doc
	return out
}

func probeNucBoxQSV(ctx context.Context, hostPort string, runSelftest bool) map[string]any {
	target := resolveTailscalePeerHostPort(ctx, "nucbox", "18110")
	if target == "" {
		target = hostPort
	}
	return probeNucBoxQSVWithTarget(ctx, target, runSelftest)
}

func probeNucBoxQSVWithTarget(ctx context.Context, target string, runSelftest bool) map[string]any {
	out := map[string]any{"online": false, "host": target}
	if target == "" {
		out["error"] = "nucbox host not configured"
		return out
	}
	base := "http://" + target
	out["url"] = base
	client := directSiliconHTTPClient(20 * time.Second)
	if runSelftest {
		if req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/media/selftest", bytes.NewReader([]byte("{}"))); err == nil {
			req.Header.Set("Content-Type", "application/json")
			if resp, err := client.Do(req); err == nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 32<<10))
				resp.Body.Close()
			}
		}
	}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/health", nil)
	if err != nil {
		out["error"] = err.Error()
		return out
	}
	resp, err := client.Do(req)
	if err != nil {
		out["error"] = "NucBox QSV 媒体服务不可达"
		return out
	}
	defer resp.Body.Close()
	out["latencyMs"] = time.Since(start).Milliseconds()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		out["error"] = "invalid qsv health JSON"
		return out
	}
	out["online"] = resp.StatusCode == http.StatusOK
	out["health"] = doc
	return out
}

func probeNamedQSV(ctx context.Context, peerNeedle string, runSelftest bool) map[string]any {
	target := resolveTailscalePeerHostPort(ctx, peerNeedle, "18110")
	return probeNucBoxQSVWithTarget(ctx, target, runSelftest)
}

func probeFlashQSV(ctx context.Context, runSelftest bool) map[string]any {
	return probeNamedQSV(ctx, "flash", runSelftest)
}

func probeTidalStatus(ctx context.Context) map[string]any {
	bin := findHomeTool("bin/homelab-tidal-night")
	if bin == "" {
		return map[string]any{"available": false}
	}
	raw, err := runCmd(ctx, bin, "--status")
	if err != nil {
		return map[string]any{"available": false, "error": err.Error()}
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return map[string]any{"available": false, "error": "invalid tidal status JSON"}
	}
	doc["available"] = true
	return doc
}

var (
	fleetTuneCacheMu   sync.Mutex
	fleetTuneCacheAt   time.Time
	fleetTuneCacheData map[string]any
)

func probeFleetTuningAudit(ctx context.Context, force bool) map[string]any {
	fleetTuneCacheMu.Lock()
	if !force && fleetTuneCacheData != nil && time.Since(fleetTuneCacheAt) < 90*time.Second {
		cached := fleetTuneCacheData
		fleetTuneCacheMu.Unlock()
		return cached
	}
	fleetTuneCacheMu.Unlock()

	bin := findHomeTool("bin/homelab-fleet-tune")
	if bin == "" {
		return map[string]any{"available": false, "error": "homelab-fleet-tune not installed"}
	}
	raw, err := runCmd(ctx, bin, "audit")
	if err != nil {
		return map[string]any{"available": false, "error": err.Error()}
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return map[string]any{"available": false, "error": "invalid fleet tune audit JSON"}
	}
	doc["available"] = true
	fleetTuneCacheMu.Lock()
	fleetTuneCacheData = doc
	fleetTuneCacheAt = time.Now()
	fleetTuneCacheMu.Unlock()
	return doc
}

func probeMediaIndexStatus(ctx context.Context) map[string]any {
	bin := findHomeTool("bin/homelab-media-index")
	if bin == "" {
		return map[string]any{"available": false, "error": "homelab-media-index CLI not installed"}
	}
	raw, err := runCmd(ctx, bin, "status")
	if err != nil {
		return map[string]any{"available": false, "error": err.Error()}
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return map[string]any{"available": false, "error": "invalid media index json"}
	}
	doc["available"] = true
	return doc
}

func readFormalVerificationSummary() map[string]any {
	out := map[string]any{"available": false}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return out
	}
	reportPath := filepath.Join(home, ".gemini", "antigravity", "scratch", "homelab-os", "verify", "verification_report.json")
	raw, err := os.ReadFile(reportPath)
	if err != nil {
		return out
	}
	var doc struct {
		Project         string  `json:"project"`
		Verdict         string  `json:"verdict"`
		Timestamp       string  `json:"timestamp"`
		TotalDurationMs float64 `json:"total_duration_ms"`
		Checks          []struct {
			Tool         string  `json:"tool"`
			Target       string  `json:"target"`
			Status       string  `json:"status"`
			ExpectedFail bool    `json:"expected_fail"`
			Passed       bool    `json:"passed"`
			DurationMs   float64 `json:"duration_ms"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return out
	}
	var passed, witnesses, failed, z3Cnt, quintCnt, tlcCnt, hypCnt int
	results := make([]map[string]any, 0, len(doc.Checks))
	for _, r := range doc.Checks {
		st := "FAIL"
		if r.ExpectedFail && r.Passed {
			st = "WITN"
			witnesses++
		} else if r.Passed || strings.EqualFold(r.Status, "pass") {
			st = "PASS"
			passed++
		} else {
			failed++
		}
		switch {
		case strings.HasPrefix(r.Tool, "z3"):
			z3Cnt++
		case strings.HasPrefix(r.Tool, "quint"):
			quintCnt++
		case strings.HasPrefix(r.Tool, "tlc"):
			tlcCnt++
		case strings.HasPrefix(r.Tool, "hypothesis"):
			hypCnt++
		}
		results = append(results, map[string]any{
			"kind":   r.Tool,
			"target": r.Target,
			"status": st,
			"ms":     r.DurationMs,
		})
	}
	return map[string]any{
		"available":       true,
		"verdict":         strings.ToUpper(doc.Verdict),
		"timestamp":       doc.Timestamp,
		"totalMs":         doc.TotalDurationMs,
		"passed":          passed,
		"witnesses":       witnesses,
		"failed":          failed,
		"z3Checks":        z3Cnt,
		"quintChecks":     quintCnt,
		"tlcChecks":       tlcCnt,
		"hypothesisCount": hypCnt,
		"results":         results,
	}
}

func (c spokeConfig) execSiliconMediaSearch(ctx context.Context, args map[string]any) (any, error) {
	bin := findHomeTool("bin/homelab-media-index")
	if bin == "" {
		return nil, errors.New("homelab-media-index CLI not installed on this spoke")
	}
	q := strings.TrimSpace(strField(args, "query"))
	if q == "" {
		return nil, errors.New("query is required")
	}
	limit := 12
	if rawLim, ok := args["limit"].(float64); ok && rawLim >= 1 && rawLim <= 50 {
		limit = int(rawLim)
	}
	raw, err := runCmd(ctx, bin, "search", q, "--limit", strconv.Itoa(limit))
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("invalid media search JSON: %w", err)
	}
	return doc, nil
}
