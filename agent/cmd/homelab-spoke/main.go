package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/model"
)

type spokeConfig struct {
	HubURL    string
	Token     string
	SpokeID   string
	Priority  int
	Interval  time.Duration
	Profiles  []string
	Caps      []string
	NASProbes []nasHTTPProbeDef
}

var (
	remoteHostsMu   sync.Mutex
	remoteHostsLast time.Time
	remoteHostsData []model.SpokeHostDetail
)

const remoteHostsSweepTTL = 3 * time.Minute

func readEnvFileValue(path, key string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	prefix := key + "="
	for _, line := range strings.Split(string(raw), "\n") {
		s := strings.TrimSpace(line)
		if strings.HasPrefix(s, prefix) {
			return strings.Trim(strings.TrimSpace(strings.TrimPrefix(s, prefix)), `"'`)
		}
	}
	return ""
}

func loadConfig(hubFlag, idFlag string, priority, intervalSec int) (spokeConfig, error) {
	home, _ := os.UserHomeDir()
	envPath := filepath.Join(home, ".config", "homelab-os", "mcp.env")
	hub := strings.TrimSpace(hubFlag)
	if hub == "" {
		hub = strings.TrimSpace(os.Getenv("HOMELAB_HUB_URL"))
	}
	if hub == "" {
		mcpURL := strings.TrimSpace(os.Getenv("HOMELAB_MCP_URL"))
		if mcpURL == "" {
			mcpURL = readEnvFileValue(envPath, "HOMELAB_MCP_URL")
		}
		hub = strings.TrimSuffix(strings.TrimSuffix(mcpURL, "/"), "/mcp")
	}
	tok := strings.TrimSpace(os.Getenv("HOMELAB_API_TOKEN"))
	if tok == "" {
		tok = readEnvFileValue(envPath, "HOMELAB_API_TOKEN")
	}
	if hub == "" || tok == "" {
		return spokeConfig{}, errors.New("HOMELAB_HUB_URL/HOMELAB_MCP_URL and HOMELAB_API_TOKEN are required")
	}
	id := strings.TrimSpace(idFlag)
	if id == "" {
		if h, err := os.Hostname(); err == nil {
			id = strings.Split(h, ".")[0]
		}
	}
	if id == "" {
		id = "mac-spoke"
	}
	if intervalSec < 30 {
		intervalSec = 60
	}
	spokePolicy.initFromEnv(envPath)
	profiles := spokePolicy.nasProfiles()
	rawProbes := strings.TrimSpace(os.Getenv("HOMELAB_NAS_PROBES"))
	if rawProbes == "" {
		rawProbes = readEnvFileValue(envPath, "HOMELAB_NAS_PROBES")
	}
	if priority <= 0 {
		priority = 50
	}
	return spokeConfig{
		HubURL:    strings.TrimSuffix(hub, "/"),
		Token:     tok,
		SpokeID:   id,
		Priority:  priority,
		Interval:  time.Duration(intervalSec) * time.Second,
		Profiles:  profiles,
		Caps:      detectCapabilities(profiles),
		NASProbes: parseNASProbeDefs(rawProbes),
	}, nil
}

func (c spokeConfig) effectiveNASProfiles() []string {
	if p := spokePolicy.nasProfiles(); len(p) > 0 {
		return p
	}
	return c.Profiles
}

func (c *spokeConfig) syncHeartbeat(ctx context.Context, client *http.Client) error {
	path := fmt.Sprintf("/api/v2/spokes/heartbeat?spokeId=%s&caps=%s&priority=%d",
		url.QueryEscape(c.SpokeID), url.QueryEscape(strings.Join(c.Caps, ",")), c.Priority)
	code, body, err := c.doJSON(ctx, client, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if code >= 400 {
		return fmt.Errorf("heartbeat HTTP %d: %s", code, strings.TrimSpace(string(body)))
	}
	var resp struct {
		OK     bool              `json:"ok"`
		Policy model.SpokePolicy `json:"policy"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return err
	}
	spokePolicy.updateFromHub(resp.Policy)
	c.Profiles = c.effectiveNASProfiles()
	c.Caps = detectCapabilities(c.Profiles)
	return nil
}

func hasFnosSession(bin string, profiles []string) bool {
	if bin == "" || len(profiles) == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_, err := runCmd(ctx, bin, "--allow-insecure-http", "--profile", profiles[0], "system", "info")
	return err == nil
}

func detectCapabilities(profiles []string) []string {
	var caps []string
	if bin := findFnosCLI(); bin != "" && hasFnosSession(bin, profiles) {
		caps = append(caps, "fnos")
	}
	if findKubectl() != "" {
		caps = append(caps, "k3s")
	}
	if findHomeTool(".local/bin/fleet-thermal") != "" {
		caps = append(caps, "thermal")
	}
	if findHomeTool("bin/homelab-cooler") != "" {
		caps = append(caps, "cooler")
	}
	if findHomeTool("bin/m5-screen") != "" {
		caps = append(caps, "display")
	}
	if findHomeTool("bin/homelab-pipeline") != "" {
		caps = append(caps, "pipeline")
	}
	if _, err := os.Stat("/usr/local/libexec/homelab-fanctl"); err == nil {
		caps = append(caps, "fanctl")
	} else if _, err := os.Stat("/usr/local/libexec/macos-smc-fanctl"); err == nil {
		caps = append(caps, "fanctl")
	}
	if findHomeTool("bin/homelab-status") != "" || findHomeTool("bin/fleet-ego") != "" {
		caps = append(caps, "ops")
	}
	if findMemfwBin() != "" && findMemfwVaultDir() != "" {
		caps = append(caps, "memfw")
	}
	if hasMobileShadowrocketCapability() {
		caps = append(caps, "mobile")
	}
	if findHomeTool("bin/homelab-media-index") != "" {
		caps = append(caps, "silicon")
	}
	caps = append(caps, "knowledge")
	return caps
}

func (c spokeConfig) doJSON(ctx context.Context, client *http.Client, method, path string, body any) (int, []byte, error) {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.HubURL+path, r)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	return resp.StatusCode, out, err
}

func (c spokeConfig) buildSnapshot(ctx context.Context) model.SpokeSnapshot {
	var wg sync.WaitGroup
	var nas []model.SpokeNASSnapshot
	var k3s *model.SpokeK3sSnapshot
	var thermal []model.SpokeThermalHost
	var ops []model.SpokeOpsHost
	var knowledge *model.SpokeKnowledgeSnapshot
	var storageTiers []model.SpokeStorageTier
	var localHost *model.SpokeHostDetail

	wg.Add(7)
	go func() {
		defer recoverTask("collect.storage_tiers")
		defer wg.Done()
		storageTiers = collectStorageTiers(ctx)
	}()
	go func() {
		defer recoverTask("collect.nas")
		defer wg.Done()
		nas = collectAllNAS(ctx, c.effectiveNASProfiles(), spokePolicy.sshNASHosts(), c.NASProbes)
	}()
	go func() {
		defer recoverTask("collect.k3s")
		defer wg.Done()
		k3s = collectK3sOverview(ctx)
	}()
	go func() {
		defer recoverTask("collect.thermal")
		defer wg.Done()
		thermal = collectThermal(ctx, c.SpokeID)
	}()
	go func() {
		defer recoverTask("collect.ops")
		defer wg.Done()
		ops = collectOps(ctx)
	}()
	go func() {
		defer recoverTask("collect.knowledge")
		defer wg.Done()
		knowledge = c.collectKnowledge(ctx)
	}()
	go func() {
		defer recoverTask("collect.host")
		defer wg.Done()
		localHost = collectLocalHost(ctx, c.SpokeID)
	}()
	wg.Wait()

	var hosts []model.SpokeHostDetail
	if localHost != nil {
		hosts = append(hosts, *localHost)
	}
	// Primary 24x7 Spoke (priority <= 15) periodically sweeps remote cluster hosts
	// every 3 minutes so every OS machine has automatic live services, ports, and disk/RAM.
	if c.Priority <= 15 {
		sweepTTL := spokePolicy.effectiveSweepTTL(remoteHostsSweepTTL)
		remoteHostsMu.Lock()
		needSweep := len(remoteHostsData) == 0 || time.Since(remoteHostsLast) >= sweepTTL
		cached := append([]model.SpokeHostDetail(nil), remoteHostsData...)
		remoteHostsMu.Unlock()
		if needSweep {
			swept := c.collectRemoteHostsSweep(ctx)
			if len(swept) > 0 {
				remoteHostsMu.Lock()
				remoteHostsData = swept
				remoteHostsLast = time.Now()
				remoteHostsMu.Unlock()
				cached = swept
			}
		}
		hosts = append(hosts, cached...)
	}

	var routerClients map[string][]model.SpokeRouterClient
	if routers := spokePolicy.secondaryRouters(); len(routers) > 0 {
		routerClients = collectSecondaryRouterClients(ctx, routers)
	}

	effInterval := spokePolicy.effectiveSyncInterval(c.Interval)
	return model.SpokeSnapshot{
		Source:        c.SpokeID,
		UpdatedAt:     time.Now().UnixMilli(),
		StaleAfterSec: max(180, int(effInterval.Seconds())*3),
		NAS:           nas,
		K3s:           k3s,
		Thermal:       thermal,
		Ops:           ops,
		Hosts:         hosts,
		RouterClients: routerClients,
		Knowledge:     knowledge,
		StorageTiers:  storageTiers,
	}
}

func (c spokeConfig) pushSnapshot(ctx context.Context, client *http.Client) error {
	snap := c.buildSnapshot(ctx)
	code, body, err := c.doJSON(ctx, client, http.MethodPost, "/api/v1/spokes/ingest", snap)
	if err != nil {
		return err
	}
	if code >= 400 {
		return fmt.Errorf("ingest HTTP %d: %s", code, strings.TrimSpace(string(body)))
	}
	var resp struct {
		Policy *model.SpokePolicy `json:"policy"`
	}
	if err := json.Unmarshal(body, &resp); err == nil && resp.Policy != nil {
		spokePolicy.updateFromHub(*resp.Policy)
	}
	log.Printf("[spoke] telemetry synced: nas=%d k3s=%v thermal=%d ops=%d", len(snap.NAS), snap.K3s != nil && snap.K3s.Online, len(snap.Thermal), len(snap.Ops))
	return nil
}

func (c spokeConfig) pollLoop(ctx context.Context, client *http.Client) {
	defer recoverTask("pollLoop")
	pollPath := fmt.Sprintf("/api/v2/spokes/poll?spokeId=%s&caps=%s&priority=%d&wait=20",
		url.QueryEscape(c.SpokeID), url.QueryEscape(strings.Join(c.Caps, ",")), c.Priority)
	backoff := 2 * time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		code, body, err := c.doJSON(ctx, client, http.MethodGet, pollPath, nil)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("[spoke] poll error: %v (retry %v)", err, backoff)
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return
			}
			backoff = min(backoff*2, 15*time.Second)
			continue
		}
		backoff = 2 * time.Second
		if code == http.StatusNoContent || len(bytes.TrimSpace(body)) == 0 {
			continue
		}
		if code >= 400 {
			log.Printf("[spoke] poll HTTP %d: %s", code, strings.TrimSpace(string(body)))
			select {
			case <-time.After(5 * time.Second):
			case <-ctx.Done():
				return
			}
			continue
		}
		var job cp.ActionJob
		if err := json.Unmarshal(body, &job); err != nil || job.ID == "" {
			continue
		}
		go c.executeAndReply(ctx, client, job)
	}
}

func (c spokeConfig) executeAndReply(ctx context.Context, client *http.Client, job cp.ActionJob) {
	defer recoverTask("execute." + job.Action)
	timeout := 35 * time.Second
	if job.Deadline > 0 {
		if rem := time.Until(time.UnixMilli(job.Deadline)) - 2*time.Second; rem > timeout {
			timeout = min(rem, 295*time.Second)
		}
	}
	if job.Action == "machine.upgrade" && timeout < 290*time.Second {
		timeout = 295 * time.Second
	}
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := c.executeAction(execCtx, job.Action, job.Args)
	payload := map[string]any{
		"jobId":   job.ID,
		"spokeId": c.SpokeID,
		"ok":      err == nil,
	}
	if err != nil {
		payload["error"] = err.Error()
	} else {
		raw, _ := json.Marshal(res)
		payload["result"] = json.RawMessage(raw)
	}
	code, body, postErr := c.doJSON(ctx, client, http.MethodPost, "/api/v2/spokes/result", payload)
	if postErr != nil || code >= 400 {
		log.Printf("[spoke] result post failed for %s: err=%v code=%d body=%s", job.ID, postErr, code, string(body))
	} else {
		log.Printf("[spoke] completed action %s (%s) ok=%v", job.Action, job.ID, err == nil)
	}
}

func recoverTask(name string) {
	if r := recover(); r != nil {
		log.Printf("[spoke] recovered panic in %s: %v", name, r)
	}
}

func acquireSpokeLock(spokeID string) (*os.File, error) {
	dir := os.TempDir()
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		cdir := filepath.Join(home, "Library", "Caches")
		if st, err := os.Stat(cdir); err == nil && st.IsDir() {
			dir = cdir
		}
	}
	lockPath := filepath.Join(dir, "homelab-spoke-"+strings.ToLower(spokeID)+".lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("another homelab-spoke instance already holds %s", lockPath)
	}
	return f, nil
}

func main() {
	hubFlag := flag.String("hub", "", "Hub base URL (defaults to HOMELAB_MCP_URL from ~/.config/homelab-os/mcp.env)")
	idFlag := flag.String("spoke-id", "", "Spoke ID (defaults to local hostname)")
	priorityFlag := flag.Int("priority", 50, "Spoke routing priority (lower = preferred, e.g. 10 for 24x7 primary)")
	intervalSec := flag.Int("interval", 60, "Telemetry sync interval seconds")
	once := flag.Bool("once", false, "Push telemetry once and exit")
	flag.Parse()

	cfg, err := loadConfig(*hubFlag, *idFlag, *priorityFlag, *intervalSec)
	if err != nil {
		log.Fatalf("[spoke] config error: %v", err)
	}
	if !*once {
		lockFile, err := acquireSpokeLock(cfg.SpokeID)
		if err != nil {
			log.Fatalf("[spoke] %v", err)
		}
		defer lockFile.Close()
	}
	log.Printf("[spoke] starting id=%s priority=%d hub=%s caps=%v", cfg.SpokeID, cfg.Priority, cfg.HubURL, cfg.Caps)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	client := &http.Client{Timeout: 35 * time.Second}

	if err := cfg.syncHeartbeat(ctx, client); err != nil {
		log.Printf("[spoke] initial heartbeat policy sync warning: %v", err)
	}
	log.Printf("[spoke] policy ready id=%s caps=%v profiles=%v sweep=%d", cfg.SpokeID, cfg.Caps, cfg.effectiveNASProfiles(), len(spokePolicy.sweepHosts()))

	if *once {
		if err := cfg.pushSnapshot(ctx, client); err != nil {
			log.Fatalf("[spoke] sync failed: %v", err)
		}
		return
	}

	go cfg.pollLoop(ctx, client)

	if err := cfg.pushSnapshot(ctx, client); err != nil {
		log.Printf("[spoke] initial sync error: %v", err)
	}
	curInterval := spokePolicy.effectiveSyncInterval(cfg.Interval)
	timer := time.NewTimer(curInterval)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			if err := cfg.pushSnapshot(ctx, client); err != nil {
				log.Printf("[spoke] sync error: %v", err)
			}
			nextInterval := spokePolicy.effectiveSyncInterval(cfg.Interval)
			if nextInterval != curInterval {
				log.Printf("[spoke] adaptive telemetry interval switched: %v -> %v (lowPower=%v)", curInterval, nextInterval, spokePolicy.isLowPowerMode())
				curInterval = nextInterval
			}
			timer.Reset(curInterval)
		case <-ctx.Done():
			log.Printf("[spoke] shutting down")
			return
		}
	}
}
