package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestIdleTelemetryAndConcurrentCacheMiss(t *testing.T) {
	a := &Agent{sub: agentSubsystems{traffic: NewTrafficCollector(t.TempDir())}, cache: agentTelemetryCaches{cachedPorts: []PortTelemetry{{ID: "eth0"}}}}
	a.cache.cachedTelem.Store(encodeTelemetry(TelemetrySnapshot{Timestamp: time.Now().Add(-5 * time.Second).UnixMilli()}))
	if a.uiActive() {
		t.Fatal("idle marked active")
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := a.ensureTelemetryCached()
			if time.Since(time.UnixMilli(p.history.Timestamp)) > time.Second || len(p.render(true, true)) == 0 {
				t.Error("stale")
			}
		}()
	}
	wg.Wait()
	if len(a.cache.cachedTelem.Load().fullJSON) > 0 {
		t.Fatal("unrequested full render")
	}
}

func TestTelemetryProxyEncoding(t *testing.T) {
	snap := TelemetrySnapshot{Mode: "live", Timestamp: 123, Mihomo: MihomoTelemetry{Online: true, Connections: 2, Proxies: map[string]json.RawMessage{
		"A\"<": json.RawMessage("{\"now\":\"B\"}"), "B": json.RawMessage("{\"all\":[\"a\",\"b\"]}"),
	}}}
	data := marshalTelemetry(snap)
	var got TelemetrySnapshot
	if err := json.Unmarshal(data, &got); err != nil || strings.Count(string(data), "\"mihomo\":") != 1 || !got.Mihomo.Online || got.Mihomo.Connections != 2 || got.Mode != "live" || string(got.Mihomo.Proxies["A\"<"]) != "{\"now\":\"B\"}" {
		t.Fatalf("%v %s", err, data)
	}
}

func TestClientModelFollowsMACAndSurvivesRename(t *testing.T) {
	installTestSite(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if len(loadClientModels(dir)) != 0 {
		t.Fatal("an unconfigured gateway should use fallback detection")
	}
	path := filepath.Join(dir, "client-models.json")
	writeFixture(t, path, `{"02-01-02-03-04-af":" 美的干衣机 ","not-an-address":"ignored"}`)
	models := loadClientModels(dir)
	const mac = "02:01:02:03:04:AF"
	if len(models) != 1 || models[mac] != "美的干衣机" {
		t.Fatal("model normalization failed")
	}
	ip := filepath.Join(dir, "ip")
	writeFixture(t, ip, "#!/bin/sh\n[ \"$1\" = '-4' ] || exit 0\necho '192.0.2.23 lladdr 02:01:02:03:04:af REACHABLE'\n")
	if err := os.Chmod(ip, 0700); err != nil {
		t.Fatal(err)
	}
	a := &Agent{life: agentLifecycle{cfg: Config{DataDir: dir}}, clients: agentClientIdentity{clientModels: models, aliases: map[string]string{mac: "原名"}}}
	for _, name := range []string{"原名", "新别名"} {
		if err := a.setClientAlias(mac, name); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, client := range a.readClients(nil) {
			if client.MAC == mac {
				found = client.Model == "美的干衣机" && client.Alias == name
			}
		}
		if !found || loadClientModels(dir)[mac] != "美的干衣机" {
			t.Fatal("editing a name changed the hardware identity")
		}
	}
	writeFixture(t, path, `{"02:01:02:03:04:AF":"partial",`)
	if len(loadClientModels(dir)) != 0 {
		t.Fatal("a corrupt model table must be ignored")
	}
}
