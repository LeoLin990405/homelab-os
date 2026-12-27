package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/model"
)

func f64p(v float64) *float64 { return &v }

func buildV41TestAgent(t *testing.T) (*Agent, servicesRoutes) {
	t.Helper()
	site := config.Default()
	site.HostName = "lab-router-gw1"
	site.RouterLabel = "Main Gateway"
	site.GatewayIP = "192.0.2.1"
	site.LANSubnet = "192.0.2.0/24"
	site.ControlPlane = &config.ControlPlaneConfig{
		BlockedHosts: []string{"isolated-host"},
	}
	site.FleetNodes = []config.FleetNodeConfig{
		{ID: "modem-1", Name: "Optical Modem", Role: "Modem", Group: "路由与网络", Host: "198.51.100.1", Tags: []string{"modem"}},
		{ID: "fttr-a", Name: "FTTR Node A", Role: "AP", Group: "路由与网络", Host: "198.51.100.151", Tags: []string{"ap"}},
		{ID: "gw1", Name: "Gateway 1", Role: "Gateway", Group: "路由与网络", Host: "192.0.2.1", OS: "openwrt", SSHAlias: "gw1", Tags: []string{"openwrt", "router", "gateway"}},
		{ID: "ap-main", Name: "Main AP", Role: "AP", Group: "路由与网络", Host: "192.0.2.2", OS: "openwrt", SSHAlias: "ap-main", Tags: []string{"openwrt", "ap"}},
		{ID: "router-2", Name: "Downstairs Router", Role: "Router", Group: "路由与网络", Host: "203.0.113.1", OS: "openwrt", SSHAlias: "router-2-direct", Tags: []string{"openwrt", "router", "downstairs"}},
		{ID: "ap-down", Name: "Downstairs AP", Role: "AP", Group: "路由与网络", Host: "203.0.113.2", Tags: []string{"ap", "downstairs"}},
		{ID: "k3s-idle", Name: "K3s Idle", Role: "K3s", Group: "Compute", Host: "192.0.2.11", OS: "linux", Sweep: true},
		{ID: "k3s-hot", Name: "K3s Hot", Role: "K3s", Group: "Compute", Host: "192.0.2.12", OS: "linux", Sweep: true},
		{ID: "mac-1", Name: "Mac Studio", Role: "Workstation", Group: "Desktop", Host: "192.0.2.20", OS: "macos"},
		{ID: "win-standby", Name: "Win Standby", Role: "Desktop", Group: "Desktop", Host: "192.0.2.21", OS: "windows", PowerMode: "on-demand"},
		{ID: "nas-notel", Name: "NAS No Telemetry", Role: "NAS", Group: "NAS", Host: "192.0.2.25", OS: "linux", SSHAlias: "nas-notel"},
		{ID: "svc-probe", Name: "Status Probe", Role: "Service", Group: "Monitor", Host: "192.0.2.11:8080", Tags: []string{"service"}},
		{ID: "bmc-ilo", Name: "Server iLO", Role: "BMC", Group: "NAS", Host: "192.0.2.29", Tags: []string{"ilo"}},
		{ID: "vps-1", Name: "VPS Edge", Role: "VPS", Group: "Cloud", Host: "198.51.100.80", OS: "linux", Tags: []string{"vps"}},
		{ID: "phone-1", Name: "Phone", Role: "Phone", Group: "家庭终端与手机", Host: "192.0.2.50", Tags: []string{"phone"}},
		{ID: "isolated-host", Name: "Blocked", Role: "Desktop", Group: "Desktop", Host: "192.0.2.99", OS: "macos"},
	}
	site.Normalize()
	syncControlPlanePolicy(site)
	t.Cleanup(func() { cp.SetPolicy(nil, nil) })

	a := &Agent{}
	a.life.cfg.DataDir = t.TempDir()
	a.life.site = site
	a.cache.cachedSystem = SystemTelemetry{WanOnline: true, WanIP: "203.0.113.10", WanISP: "ExampleISP"}
	a.cache.fleetNodes = []FleetNodeTelemetry{
		{ID: "modem-1", Online: true},
		{ID: "fttr-a", Online: true},
		{ID: "gw1", Online: true},
		{ID: "ap-main", Online: true},
		{ID: "router-2", Online: true},
		{ID: "ap-down", Online: true},
		{ID: "k3s-idle", Online: true, Load1: f64p(0.4), MemTotalGB: f64p(32), MemUsedGB: f64p(8), TempC: f64p(45)},
		{ID: "k3s-hot", Online: true, Load1: f64p(7.5), MemTotalGB: f64p(16), MemUsedGB: f64p(14), TempC: f64p(79)},
		{ID: "mac-1", Online: true, Load1: f64p(2.0), MemTotalGB: f64p(64), MemUsedGB: f64p(20), TempC: f64p(52)},
		{ID: "win-standby", Online: false, PowerMode: "on-demand"},
		{ID: "nas-notel", Online: true},
		{ID: "svc-probe", Online: true},
		{ID: "bmc-ilo", Online: true},
		{ID: "vps-1", Online: true, Load1: f64p(0.2), MemTotalGB: f64p(4), MemUsedGB: f64p(1), TempC: f64p(40)},
	}
	a.cache.cachedClients = []ClientTelemetry{
		{MAC: "02:00:00:00:00:11", IP: "192.0.2.11", Hostname: "k3s-idle-eth0", MachineID: "k3s-idle", Online: true, Band: "wired"},
		{MAC: "02:00:00:00:00:12", IP: "192.0.2.111", Hostname: "k3s-idle-eth1", MachineID: "k3s-idle", Online: true, Band: "wired"},
		{MAC: "02:00:00:00:00:20", IP: "192.0.2.20", Hostname: "mac-1", MachineID: "mac-1", Online: true, Band: "5g", UplinkNode: "ap-main"},
		{MAC: "02:00:00:00:00:50", IP: "192.0.2.50", Hostname: "phone-1", MachineID: "phone-1", Online: true, Band: "5g", UplinkNode: "ap-main"},
	}
	a.cache.spoke = &model.SpokeSnapshot{
		Source:        "mac-1",
		UpdatedAt:     time.Now().UnixMilli(),
		StaleAfterSec: 3600,
		Hosts: []model.SpokeHostDetail{
			{HostID: "k3s-idle", OS: "linux", Cores: 8},
			{HostID: "k3s-hot", OS: "linux", Cores: 8, TopProcs: []model.SpokeHostProc{{PID: 4201, Name: "rustc", CPUPct: 88.0, MemPct: 18.0}}},
			{HostID: "mac-1", OS: "macos", Cores: 16, TopProcs: []model.SpokeHostProc{{PID: 7001, Name: "ollama", CPUPct: 25.0, MemPct: 15.0}}},
		},
		RouterClients: map[string][]model.SpokeRouterClient{
			"router-2": {
				{IP: "203.0.113.2", MAC: "02:00:00:00:00:02", Hostname: "ap-down", Online: true, Source: "arp"},
				{IP: "203.0.113.55", MAC: "02:00:00:00:00:55", Hostname: "living-tv", Online: true, Source: "dhcp"},
			},
		},
	}
	return a, servicesRoutes{a: a}
}

func TestComputeCapacityScoringFilteringAndExclusions(t *testing.T) {
	_, h := buildV41TestAgent(t)

	rec := httptest.NewRecorder()
	h.handleV2ComputeCapacity(rec, httptest.NewRequest(http.MethodGet, "/api/v2/compute/capacity", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("compute/capacity want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK          bool                  `json:"ok"`
		Summary     map[string]int        `json:"summary"`
		Recommended []computeNodeCapacity `json:"recommended"`
		Nodes       []computeNodeCapacity `json:"nodes"`
		ActiveJobs  []computeActiveProc   `json:"activeJobs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.OK {
		t.Fatalf("decode compute/capacity: %v %s", err, rec.Body.String())
	}

	byID := make(map[string]computeNodeCapacity, len(resp.Nodes))
	for _, n := range resp.Nodes {
		byID[n.ID] = n
	}
	for _, excluded := range []string{"modem-1", "gw1", "ap-main", "router-2", "phone-1", "isolated-host"} {
		if _, found := byID[excluded]; found {
			t.Fatalf("non-compute or blocked host %q should be excluded", excluded)
		}
	}
	if byID["k3s-idle"].Status != "idle" || byID["k3s-hot"].Status != "hot" || byID["win-standby"].Status != "standby" {
		t.Fatalf("unexpected statuses: idle=%+v hot=%+v standby=%+v", byID["k3s-idle"], byID["k3s-hot"], byID["win-standby"])
	}
	if notel := byID["nas-notel"]; notel.Status == "idle" || notel.IdleScore > 45 {
		t.Fatalf("node without RAM telemetry must not be idle or score >45: %+v", notel)
	}
	for _, r := range resp.Recommended {
		if r.ID == "nas-notel" {
			t.Fatalf("node without RAM telemetry must not appear in recommended: %+v", resp.Recommended)
		}
	}
	if len(resp.ActiveJobs) != 2 || resp.ActiveJobs[0].Name != "rustc" || resp.ActiveJobs[0].Category != "compile" {
		t.Fatalf("expected detected compile/inference activeJobs, got %+v", resp.ActiveJobs)
	}
	if len(resp.Recommended) == 0 || resp.Recommended[0].ID != "k3s-idle" {
		t.Fatalf("expected k3s-idle top recommended, got %+v", resp.Recommended)
	}

	// Filter by ?os=macos&minMemGb=32
	rec = httptest.NewRecorder()
	h.handleV2ComputeCapacity(rec, httptest.NewRequest(http.MethodGet, "/api/v2/compute/capacity?os=macos&minMemGb=32", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered capacity want 200, got %d", rec.Code)
	}
	resp.Nodes = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || len(resp.Nodes) != 1 || resp.Nodes[0].ID != "mac-1" {
		t.Fatalf("expected only mac-1 for os=macos&minMemGb=32, got %+v", resp.Nodes)
	}
}

func TestJobsRunPersistAndCancel(t *testing.T) {
	a, h := buildV41TestAgent(t)
	readTok := &auth.TokenInfo{ID: "tok_r", Name: "Reader", Scopes: []string{auth.ScopeRead}}
	opsTok := &auth.TokenInfo{ID: "tok_o", Name: "Ops", Scopes: []string{auth.ScopeOps}}

	// 1. Auth checks
	if !auth.TokenRouteAllowed(http.MethodGet, "/api/v2/compute/capacity", readTok) || !auth.TokenRouteAllowed(http.MethodGet, "/api/v2/jobs", readTok) || !auth.TokenRouteAllowed(http.MethodGet, "/api/v2/topology/home", readTok) {
		t.Fatal("read token should access v4.1 GET routes")
	}
	if auth.TokenRouteAllowed(http.MethodPost, "/api/v2/jobs/run", readTok) || !auth.TokenRouteAllowed(http.MethodPost, "/api/v2/jobs/run", opsTok) || !auth.TokenRouteAllowed(http.MethodPost, "/api/v2/jobs/cancel", opsTok) {
		t.Fatal("POST /api/v2/jobs/* should require ScopeOps")
	}

	// 2. Blocked host -> 403, unknown host -> 400
	req := httptest.NewRequest(http.MethodPost, "/api/v2/jobs/run", bytes.NewBufferString(`{"host":"isolated-host","cmd":"uptime"}`))
	req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Ops", Token: opsTok}))
	rec := httptest.NewRecorder()
	h.handleV2JobsRun(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("blocked host want 403, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v2/jobs/run", bytes.NewBufferString(`{"host":"missing-host","cmd":"uptime"}`))
	req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Ops", Token: opsTok}))
	rec = httptest.NewRecorder()
	h.handleV2JobsRun(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown host want 400, got %d", rec.Code)
	}

	// 3. Local gateway job runs, completes, and persists to jobs-history.json
	req = httptest.NewRequest(http.MethodPost, "/api/v2/jobs/run", bytes.NewBufferString(`{"host":"gw1","label":"echo-test","cmd":"printf 'job-done'"}`))
	req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Ops", Token: opsTok}))
	rec = httptest.NewRecorder()
	h.handleV2JobsRun(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("jobs/run want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var runResp struct {
		OK  bool       `json:"ok"`
		Job ManagedJob `json:"job"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &runResp); err != nil || !strings.HasPrefix(runResp.Job.ID, "job_") {
		t.Fatalf("unexpected jobs/run response: %s", rec.Body.String())
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		jobs := globalJobStore.list(a.life.cfg.DataDir)
		if len(jobs) > 0 && jobs[0].ID == runResp.Job.ID && jobs[0].Status == "ok" {
			if strings.TrimSpace(jobs[0].Stdout) != "job-done" {
				t.Fatalf("unexpected job stdout: %q", jobs[0].Stdout)
			}
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(a.life.cfg.DataDir, "jobs-history.json")); err != nil {
		t.Fatalf("expected persisted jobs-history.json: %v", err)
	}

	// 4. Cancel a running long job
	req = httptest.NewRequest(http.MethodPost, "/api/v2/jobs/run", bytes.NewBufferString(`{"host":"gw1","label":"slow","cmd":"sleep 30"}`))
	req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Ops", Token: opsTok}))
	rec = httptest.NewRecorder()
	h.handleV2JobsRun(rec, req)
	var slowResp struct {
		Job ManagedJob `json:"job"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &slowResp); err != nil {
		t.Fatalf("decode slow job: %v", err)
	}
	cReq := httptest.NewRequest(http.MethodPost, "/api/v2/jobs/cancel", bytes.NewBufferString(`{"id":"`+slowResp.Job.ID+`"}`))
	cReq = cReq.WithContext(auth.WithDecision(cReq.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Ops", Token: opsTok}))
	cRec := httptest.NewRecorder()
	h.handleV2JobsCancel(cRec, cReq)
	if cRec.Code != http.StatusOK || !strings.Contains(cRec.Body.String(), `"cancelled"`) {
		t.Fatalf("jobs/cancel failed: %d %s", cRec.Code, cRec.Body.String())
	}
	// Let the cancelled worker finish writing before t.TempDir() cleans up.
	time.Sleep(120 * time.Millisecond)
}

func TestHomeTopologyMultiRouterTree(t *testing.T) {
	a, h := buildV41TestAgent(t)

	// Verify buildSpokePolicy includes router-2 in SecondaryRouters (excludes gw1 & ap-main)
	pol := buildSpokePolicy(a.life.site)
	if len(pol.SecondaryRouters) != 1 || pol.SecondaryRouters[0] != "router-2" {
		t.Fatalf("expected SecondaryRouters=[router-2], got %+v", pol.SecondaryRouters)
	}

	// Verify GET /api/v2/topology/home builds full multi-tier tree
	rec := httptest.NewRecorder()
	h.handleV2TopologyHome(rec, httptest.NewRequest(http.MethodGet, "/api/v2/topology/home", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("topology/home want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, "isolated-host") {
		t.Fatal("blocked host leaked in /api/v2/topology/home")
	}
	var resp struct {
		OK      bool           `json:"ok"`
		Summary map[string]int `json:"summary"`
		Tree    HomeTopoNode   `json:"tree"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.OK {
		t.Fatalf("decode topology/home: %v", err)
	}
	if resp.Tree.Kind != "internet" || len(resp.Tree.Children) != 1 || resp.Tree.Children[0].ID != "modem-1" {
		t.Fatalf("expected internet -> modem-1 root, got %+v", resp.Tree)
	}
	modem := resp.Tree.Children[0]
	if len(modem.Children) != 3 {
		t.Fatalf("expected 3 branches under modem (fttr-a, gw1, router-2), got %d: %+v", len(modem.Children), modem.Children)
	}
	if resp.Summary["secondaryClients"] != 1 || resp.Summary["vps"] != 1 {
		t.Fatalf("unexpected topology summary: %+v", resp.Summary)
	}
	// Verify multi-NIC aggregation, service/iLO filtering, secondary AP IP dedup, and hasTerminal accuracy
	if !strings.Contains(body, `"id":"k3s-idle"`) || !strings.Contains(body, `"interfaceCount":2`) || !strings.Contains(body, `"living-tv"`) {
		t.Fatalf("expected k3s-idle multi-NIC and router-2 downstream client in tree: %s", body)
	}
	if strings.Contains(body, `"id":"svc-probe"`) || strings.Contains(body, `"id":"bmc-ilo"`) {
		t.Fatalf("service probe or iLO should be filtered from physical topology tree: %s", body)
	}
	if strings.Contains(body, `"id":"router-2-client-203-0-113-2"`) {
		t.Fatalf("secondary AP IP 203.0.113.2 should be deduplicated from router-2 clients: %s", body)
	}
	if modem.HasTerminal {
		t.Fatal("modem-1 must have hasTerminal=false")
	}
	for _, ch := range modem.Children {
		if ch.ID == "fttr-a" && ch.HasTerminal {
			t.Fatal("ICMP-only AP fttr-a without sshAlias must have hasTerminal=false")
		}
		if ch.ID == "gw1" && !ch.HasTerminal {
			t.Fatal("local gateway gw1 must have hasTerminal=true")
		}
		if ch.ID == "router-2" && !ch.HasTerminal {
			t.Fatal("SSH-capable router-2 must have hasTerminal=true")
		}
	}
}
