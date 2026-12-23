package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab-agent/internal/config"
	"homelab-agent/internal/policy"
)

// The published template must load and pass the same validation as a real site.
func TestSiteExampleIsValid(t *testing.T) {
	site, err := config.LoadFromFile("site.example.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := site.Autopilot.Validate(); err != nil {
		t.Fatalf("autopilot example: %v", err)
	}
	if len(site.Autopilot.Hosts) == 0 || len(site.Containers) == 0 || site.EscapeInterface == "" {
		t.Fatal("the template must show every optional section")
	}
}

func TestEscapeInterfaceIsOptional(t *testing.T) {
	for _, iface := range []string{"", "eth9"} {
		site := &config.SiteConfig{EscapeInterface: iface}
		topo := policy.DefaultTopology(func() *config.SiteConfig { return site })
		script := policy.BuildCtlScript(topo, policy.Ruleset{Paused: []policy.Elem{{MAC: "02:00:00:00:00:31", Permanent: true}}})
		if strings.Contains(script, `iifname ""`) || strings.Contains(script, "eth9") != (iface != "") {
			t.Fatalf("escape interface %q rendered wrongly:\n%s", iface, script)
		}
	}
}

func TestContainerLinksComeFromSite(t *testing.T) {
	site := &config.SiteConfig{Containers: map[string]config.ContainerInfo{
		"files": {Role: "网盘", WebURL: "https://files.example"},
		"bad":   {WebURL: "javascript:alert(1)"},
	}}
	got := describeContainers(site, []DockerTelemetry{{Name: "files"}, {Name: "bad"}, {Name: "other"}})
	if got[0].WebURL != "https://files.example" || got[0].Role != "网盘" || got[1].WebURL != "" || got[2].Role != "" {
		t.Fatalf("%+v", got)
	}
}

func TestShutdownSavesLatestWANHours(t *testing.T) {
	dir := t.TempDir()
	a := &Agent{life: agentLifecycle{cfg: Config{DataDir: dir}}}
	a.cache.cachedTelem.Store(encodeTelemetry(TelemetrySnapshot{WANHours: []WANHour{{Hour: 1, Samples: 1}}}))
	a.rates.wanHours = []WANHour{{Hour: 1, Samples: 9}, {Hour: 2, Samples: 3}}
	a.saveRates()
	raw, err := os.ReadFile(filepath.Join(dir, "rate-cache.json"))
	if err != nil || !strings.Contains(string(raw), `"samples":9`) || !strings.Contains(string(raw), `"hour":2`) {
		t.Fatalf("stale hours were saved: %s %v", raw, err)
	}
}
