package main

import (
	"encoding/json"
	"os"
	"testing"

	"homelab-agent/internal/config"
)

// installTestSite configures an explicit synthetic SiteConfig fixture for tests
// that exercise LAN scope, allowed hosts, protected domains, infrastructure MACs,
// probe targets, and room mapping, and restores the neutral Default() config on cleanup.
func installTestSite(t *testing.T) *config.SiteConfig {
	t.Helper()
	prev := activeSite()
	site := &config.SiteConfig{
		HostName:         "Lab-Gateway",
		RouterLabel:      "Lab Router",
		GatewayIP:        "192.0.2.1",
		LANSubnet:        "192.0.2.0/24",
		ModemIP:          "198.51.100.1",
		AllowedHosts:     []string{"console.example", "homelab.example", "192.0.2.1"},
		SpeedHosts:       []string{"speed.example"},
		PrivateDomains:   []string{"home.example", "console.example"},
		ProtectedDomains: []string{"console.example", "homelab.example"},
		APNodes: []config.APNode{
			{
				ID:             "ap-main",
				Name:           "AP-Main",
				Model:          "AP-Main",
				IP:             "192.0.2.2",
				MAC:            "02:00:00:00:01:01",
				RadioMACPrefix: ":00:aa:bb:cc:",
			},
			{
				ID:             "ap-node",
				Name:           "AP-Node",
				Model:          "AP-Node",
				IP:             "192.0.2.3",
				MAC:            "02:00:00:00:01:02",
				IsMesh:         true,
				RadioMACPrefix: ":00:dd:ee:ff:",
			},
		},
		InfraMACs: []string{
			"02:00:00:00:01:01",
			"02:00:00:00:01:02",
			"02:00:00:00:01:03",
		},
		InfraMACMasks: [][2]string{
			{"00:ff:ff:ff:ff:00", "00:00:aa:bb:cc:00"},
			{"00:ff:ff:ff:ff:00", "00:00:dd:ee:ff:00"},
		},
		RoomPresence: map[string]config.RoomMapping{
			"Room-A":       {RoomID: "room-a", RoomName: "Room-A", Order: 1},
			"Room-A-Annex": {RoomID: "room-a", RoomName: "Room-A", Order: 1},
			"Room-B":       {RoomID: "room-b", RoomName: "Room-B", Order: 2},
			"Room-C":       {RoomID: "room-c", RoomName: "Room-C", Order: 3},
			"Room-D":       {RoomID: "room-d", RoomName: "Room-D", Order: 4},
		},
		StorageMounts: config.StorageMountsConfig{
			PrimaryMount:   "/mnt/app",
			SecondaryMount: "/mnt/data",
			OverlayMount:   "/overlay",
			PrimaryBlock:   "/dev/nvme0n1p4",
			SecondaryBlock: "/dev/sda1",
			RouterDataDir:  "/mnt/app/agent",
		},
		ProbeTargets: config.ProbeTargets{
			LocalDNS:    "127.0.0.1:53",
			PingHosts:   []string{"198.51.100.53"},
			ProxyGroups: []string{"Dev", "Core"},
		},
		SpeedTest: config.SpeedTestConfig{ProxyGroup: "Speedtest"},
	}
	site.Normalize()
	setActiveSite(site)
	t.Cleanup(func() {
		setActiveSite(prev)
	})
	return site
}

func NewClientAuditStore(dataDir string) *ClientAuditStore {
	return NewClientAuditStoreWithMode(dataDir, false)
}

func NewTrafficCollector(dataDir string) *TrafficCollector {
	return NewTrafficCollectorWithMode(dataDir, false)
}

func testAutopilotTopology(t testing.TB) config.AutopilotConfig {
	t.Helper()
	raw, err := os.ReadFile("testdata/autopilot.json")
	if err != nil {
		t.Fatal(err)
	}
	var topology config.AutopilotConfig
	if err := json.Unmarshal(raw, &topology); err != nil {
		t.Fatal(err)
	}
	return topology
}
