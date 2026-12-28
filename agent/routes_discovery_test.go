package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"homelab-agent/internal/config"
)

func TestMachineInterfaceCorrelationGroupsMultipleNICs(t *testing.T) {
	site := &config.SiteConfig{
		GatewayIP: "198.51.100.1",
		FleetNodes: []config.FleetNodeConfig{
			{
				ID:       "workstation-a",
				Name:     "Workstation A",
				Group:    "Desktop",
				Host:     "198.51.100.20",
				ExtraIPs: []string{"198.51.100.21"},
			},
			{
				ID:    "workstation-a-ilo",
				Name:  "Workstation A OOB",
				Group: "Desktop",
				Host:  "198.51.100.29",
			},
		},
	}
	nodes := []FleetNodeTelemetry{
		{ID: "workstation-a", Name: "Workstation A", Host: "198.51.100.20", Online: true},
		{ID: "workstation-a-ilo", Name: "Workstation A OOB", Host: "198.51.100.29", Online: true},
	}
	clients := []ClientTelemetry{
		{MAC: "02:00:00:00:00:20", IP: "198.51.100.20", Hostname: "ws-a", Band: "wired", LinkSpeedMbps: 2500, Online: true},
		{MAC: "02:00:00:00:00:21", IP: "198.51.100.21", Hostname: "ws-a-nic2", Band: "wired", LinkSpeedMbps: 1000, Online: true},
		{MAC: "02:00:00:00:00:99", IP: "198.51.100.99", Hostname: "unknown-box", Band: "wired", Online: true},
	}
	tsPeers := []tailscalePeerEntry{
		{HostName: "ts-workstation-a", TailscaleIP: "100.64.0.20", DirectIP: "198.51.100.21", Online: true},
		{HostName: "ts-new-nas", OS: "linux", TailscaleIP: "100.64.0.99", DirectIP: "198.51.100.99", Online: true},
	}

	attachMachineInterfaces(site, nodes, clients, tsPeers)

	if len(nodes[0].Interfaces) != 4 {
		t.Fatalf("expected 4 interfaces (2 LAN + 1 Tailscale + 1 OOB), got %d: %+v", len(nodes[0].Interfaces), nodes[0].Interfaces)
	}
	if clients[0].MachineID != "workstation-a" || clients[1].MachineID != "workstation-a" {
		t.Fatalf("expected both NICs tagged with workstation-a, got %q and %q", clients[0].MachineID, clients[1].MachineID)
	}
	if clients[2].MachineID != "" {
		t.Fatalf("expected unknown client untagged, got %q", clients[2].MachineID)
	}

	// Auto-discovery should merge unknown-box (LAN) + ts-new-nas (Tailscale) into 1 machine with 2 interfaces.
	discovered := buildDiscoveredMachines(site, nodes, clients, tsPeers, map[string]bool{})
	if len(discovered) != 1 {
		t.Fatalf("expected 1 merged discovered machine, got %d: %+v", len(discovered), discovered)
	}
	if len(discovered[0].Interfaces) != 2 {
		t.Fatalf("expected merged discovered machine to carry 2 interfaces, got %d", len(discovered[0].Interfaces))
	}
}

func TestDiscoveryAdoptAndIgnoreRoutes(t *testing.T) {
	dir := t.TempDir()
	siteRaw := `{"gatewayIp":"198.51.100.1","controlPlane":{"blockedHosts":["isolated-mac"]},"fleetNodes":[{"id":"node-1","name":"Node 1","host":"198.51.100.10"}]}`
	if err := os.WriteFile(filepath.Join(dir, "site.json"), []byte(siteRaw), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &Agent{}
	a.life.cfg.DataDir = dir
	a.life.site = config.Load(dir)
	h := servicesRoutes{a: a}

	// Blocked host must be rejected.
	bodyBlocked := bytes.NewBufferString(`{"id":"isolated-mac","name":"Blocked","host":"198.51.100.55"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v2/fleet/adopt", bodyBlocked)
	rec := httptest.NewRecorder()
	h.handleV2FleetAdopt(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for blocked host, got %d %s", rec.Code, rec.Body.String())
	}

	// Valid adopt should persist to site.json and reload.
	bodyOK := bytes.NewBufferString(`{"id":"nas-extra","name":"Extra NAS","group":"NAS 与存储","host":"198.51.100.60","tags":["nas"]}`)
	req2 := httptest.NewRequest(http.MethodPost, "/api/v2/fleet/adopt", bodyOK)
	rec2 := httptest.NewRecorder()
	h.handleV2FleetAdopt(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 for adopt, got %d %s", rec2.Code, rec2.Body.String())
	}
	if len(a.siteConfig().FleetNodes) != 2 {
		t.Fatalf("expected reloaded siteConfig to have 2 nodes, got %d", len(a.siteConfig().FleetNodes))
	}

	// Ignore toggle should persist.
	bodyIgn := bytes.NewBufferString(`{"key":"mac:02:00:00:00:00:aa","ignored":true}`)
	req3 := httptest.NewRequest(http.MethodPost, "/api/v2/fleet/ignore", bodyIgn)
	rec3 := httptest.NewRecorder()
	h.handleV2FleetIgnore(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 for ignore, got %d %s", rec3.Code, rec3.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec3.Body.Bytes(), &resp); err != nil || resp["ok"] != true {
		t.Fatalf("unexpected ignore response: %s", rec3.Body.String())
	}
}

func TestDiscoveryDeduplicatesSleepingTailscalePeerViaMetricsURL(t *testing.T) {
	site := &config.SiteConfig{
		FleetNodes: []config.FleetNodeConfig{
			{
				ID:         "k3s-a",
				Name:       "Ubuntu K3s-A",
				Host:       "192.0.2.10",
				MetricsURL: "http://100.64.0.10:9100/metrics",
				WolMAC:     "02:00:00:00:00:10",
			},
		},
	}
	// Sleeping peer has no DirectIP, only TailscaleIP matching metricsUrl.
	peers := []tailscalePeerEntry{
		{HostName: "lab-k3s-a", TailscaleIP: "100.64.0.10", OS: "linux", Online: false},
		{HostName: "new-box", TailscaleIP: "100.64.0.99", OS: "linux", Online: true},
	}
	got := buildDiscoveredMachines(site, nil, nil, peers, map[string]bool{})
	if len(got) != 1 || got[0].PrimaryIP != "100.64.0.99" {
		t.Fatalf("expected sleeping peer matching metricsUrl to be deduplicated, got %+v", got)
	}
}

func TestAutoRegisterBlocksUnnamedNICsAndAttachesWolMACInterfaces(t *testing.T) {
	site := &config.SiteConfig{
		AutoRegisterClients: true,
		FleetNodes: []config.FleetNodeConfig{
			{
				ID:        "n305",
				Name:      "Win11 N305",
				Host:      "192.0.2.20",
				MAC:       "02:00:00:00:00:20",
				WolMAC:    "02:00:00:00:00:21",
				ExtraMACs: []string{"02:00:00:00:00:22"},
			},
		},
	}
	existing := map[string]bool{"n305": true}

	// Unnamed new wired NIC (e.g. second USB adapter on an existing NAS) must NOT auto-register as a ghost host.
	unnamed := DiscoveredMachine{
		SuggestedID: "147",
		Name:        "未命名有线设备 #147",
		Hostname:    "*",
		PrimaryIP:   "192.0.2.147",
		PrimaryMAC:  "02:00:00:00:01:47",
		Sources:     []string{"lan"},
		Online:      true,
		Priority:    "recommended",
	}
	if shouldAutoRegisterDiscovered(site, unnamed, existing) {
		t.Fatalf("expected unnamed NIC %+v to be blocked from auto-register", unnamed)
	}

	// Named host with explicit hostname is still eligible.
	named := DiscoveredMachine{
		SuggestedID: "mac-studio",
		Name:        "Mac-Studio",
		Hostname:    "Mac-Studio",
		PrimaryIP:   "192.0.2.88",
		PrimaryMAC:  "02:00:00:00:00:88",
		Sources:     []string{"lan"},
		Online:      true,
		Priority:    "recommended",
	}
	if !shouldAutoRegisterDiscovered(site, named, existing) {
		t.Fatalf("expected explicitly named host %+v to remain eligible", named)
	}

	// Multi-NIC attachMachineInterfaces must match MAC, WolMAC, and ExtraMACs and extract alias port labels.
	nodes := []FleetNodeTelemetry{{ID: "n305", Name: "Win11 N305", Host: "192.0.2.20", MAC: "02:00:00:00:00:20", Online: true}}
	clients := []ClientTelemetry{
		{IP: "192.0.2.20", MAC: "02:00:00:00:00:20", Alias: "Win11 N305（USB 2.5G）", Band: "wired", Online: true},
		{IP: "192.0.2.21", MAC: "02:00:00:00:00:21", Alias: "Win11 N305（板载 WoL）", Band: "wired", Online: true},
		{IP: "192.0.2.22", MAC: "02:00:00:00:00:22", Alias: "Win11 N305（备口）", Band: "wired", Online: false},
	}
	attachMachineInterfaces(site, nodes, clients, nil)
	if len(nodes[0].Interfaces) != 3 {
		t.Fatalf("expected 3 attached interfaces (MAC + WolMAC + ExtraMAC), got %d: %+v", len(nodes[0].Interfaces), nodes[0].Interfaces)
	}
	wantLabels := []string{"USB 2.5G", "板载 WoL", "备口"}
	for i, want := range wantLabels {
		if nodes[0].Interfaces[i].Label != want {
			t.Fatalf("interface[%d].Label = %q, want %q", i, nodes[0].Interfaces[i].Label, want)
		}
	}
}
