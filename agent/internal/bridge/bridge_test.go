package bridge

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"homelab-agent/internal/store"
	"homelab-agent/internal/traffic"
)

func TestBridgeSyncHydrateAndRoutes(t *testing.T) {
	dir := t.TempDir()
	db := InitStore(dir)
	if db == nil {
		t.Fatal("InitStore returned nil")
	}
	defer CloseStore(db)

	ctx := context.Background()
	tc := traffic.NewCollectorWithMode(dir, true)
	audit := traffic.NewClientAuditStoreWithMode(dir, true)
	ipToMac := map[string]string{"192.0.2.119": "02:00:00:00:01:03"}
	macToIPv4 := map[string]string{"02:00:00:00:01:03": "192.0.2.119"}

	h := Host{
		DataDir: dir,
		DB:      db,
		Traffic: tc,
		Audit:   audit,
		SnapshotIPMaps: func() (map[string]string, map[string]string) {
			return ipToMac, macToIPv4
		},
		LookupIPToMAC: func(ip string) string { return ipToMac[ip] },
	}
	WireHooks(h)

	now := time.Now().Truncate(time.Minute)
	minTs := now.Add(-2 * time.Minute).Unix()
	bk := traffic.NewActiveBucket(minTs)
	bk.ProxyDown = 5_000_000
	bk.DirectDown = 2_000_000
	bk.Clients["192.0.2.119"] = &traffic.ClientBucketStat{ProxyDown: 5_000_000, DirectDown: 2_000_000, Conns: 12}
	bk.ClientDomains["192.0.2.119"] = map[string]*traffic.DomainBucketStat{
		"example.org": {Down: 5_000_000, Conns: 8, Egress: "ProxyA", Rule: "MATCH", IsProxy: true},
	}
	bk.Countries["US"] = traffic.CountryStat{Proxy: 5_000_000, Down: 5_000_000, Conns: 8}

	if err := SyncSealedBucket(h, bk); err != nil {
		t.Fatalf("SyncSealedBucket: %v", err)
	}
	SyncClientEvents(h, []traffic.ClientEvent{{
		Ts:     now.Unix() - 30,
		Time:   now.Format("2006-01-02 15:04:05"),
		MAC:    "02:00:00:00:01:03",
		IP:     "192.0.2.119",
		Name:   "Test Box",
		Kind:   "online",
		Detail: "设备上线",
	}})
	SyncAlias(h, "02:00:00:00:01:03", "Lab Box")
	SyncSpeedHistoryJSON(h, []byte(`[{"id":"sp1","type":"wan","tsMs":1700000000000,"downMbps":500,"upMbps":50,"latencyMs":8,"jitterMs":1,"target":"isp"}]`))
	SyncPolicy6JSON(h,
		[]byte(`{"antiRandomMac":true,"devices":{"02:00:00:00:01:03":{"name":"Lab","ip":"192.0.2.119","downMbps":100,"upMbps":50,"enabled":true}}}`),
		[]byte(`{"rules":[{"id":"r1","srcZone":"iot","dstZone":"internal","action":"block","enabled":true}]}`),
	)

	// Hydrate into fresh collectors and verify non-destructive merge + live throughput folding.
	tc2 := traffic.NewCollectorWithMode(dir, true)
	audit2 := traffic.NewClientAuditStoreWithMode(dir, true)
	h2 := h
	h2.Traffic = tc2
	h2.Audit = audit2
	Hydrate(ctx, h2)

	tc2.Mu.RLock()
	gotBk := tc2.Sealed[minTs]
	tc2.Mu.RUnlock()
	if gotBk == nil || gotBk.ProxyDown != 5_000_000 || gotBk.Countries["US"].Proxy != 5_000_000 {
		t.Fatalf("unexpected hydrated bucket: %+v", gotBk)
	}
	evs, _ := audit2.QueryEvents("02:00:00:00:01:03", "", now.Unix()-3600, 10)
	if len(evs) != 1 || evs[0].Kind != "online" {
		t.Fatalf("expected 1 hydrated client event, got %+v", evs)
	}

	// Test HTTP routes with live minute folding.
	curMin := time.Now().Truncate(time.Minute).Unix()
	liveCur := traffic.NewActiveBucket(curMin)
	liveCur.Clients["192.0.2.119"] = &traffic.ClientBucketStat{ProxyDown: 1_000_000, ProxyUp: 500_000, Conns: 3}
	tc2.Mu.Lock()
	tc2.Current = liveCur
	tc2.Mu.Unlock()

	mux := http.NewServeMux()
	RegisterRoutes(mux, h2)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/clients/throughput?ip=192.0.2.119&window=1h", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("throughput status %d: %s", rec.Code, rec.Body.String())
	}
	var tp store.ClientThroughputResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &tp); err != nil || !tp.OK || tp.TotalDownBytes < 6_000_000 {
		t.Fatalf("unexpected throughput response: %+v err=%v", tp, err)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/system/db-stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("db-stats status %d", rec.Code)
	}
}

func TestBridgeMigrateLegacyNow(t *testing.T) {
	dir := t.TempDir()
	db := InitStore(dir)
	if db == nil {
		t.Fatal("InitStore returned nil")
	}
	defer CloseStore(db)

	now := time.Now()
	// Seed legacy client-events.ndjson, port-history.json, traffic/*.ndjson, traffic-hourly/*.json.gz
	evRaw, _ := json.Marshal(traffic.ClientEvent{
		Ts: now.Unix() - 60, MAC: "02:00:00:00:01:09", IP: "192.0.2.150", Kind: "online", Detail: "上线",
	})
	if err := os.WriteFile(filepath.Join(dir, "client-events.ndjson"), append(evRaw, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "port-history.json"), []byte(`{"wan":[{"ts":1700000000,"rxBytes":100,"txBytes":200}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "traffic"), 0o755); err != nil {
		t.Fatal(err)
	}
	segBk := traffic.NewActiveBucket(now.Add(-5 * time.Minute).Truncate(time.Minute).Unix())
	segBk.Clients["192.0.2.150"] = &traffic.ClientBucketStat{DirectDown: 12345, Conns: 2}
	segLine, _ := json.Marshal(segBk)
	if err := os.WriteFile(filepath.Join(dir, "traffic", "2026-12-20.ndjson"), append(segLine, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "traffic-hourly"), 0o755); err != nil {
		t.Fatal(err)
	}
	gzPath := filepath.Join(dir, "traffic-hourly", now.Add(-48*time.Hour).Format("2006-01-02")+".json.gz")
	f, err := os.Create(gzPath)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	hrTs := now.Add(-48 * time.Hour).Truncate(time.Hour).Unix()
	_ = json.NewEncoder(gz).Encode(map[string]any{
		"date": now.Add(-48 * time.Hour).Format("2006-01-02"),
		"hours": []traffic.HourlyTrafficRollup{{
			HourUnix: hrTs,
			Clients: map[string]traffic.HourlyClientRollup{
				"02:00:00:00:01:09": {ProxyDown: 99999, Conns: 5},
			},
		}},
	})
	_ = gz.Close()
	_ = f.Close()

	tc := traffic.NewCollectorWithMode(dir, true)
	audit := traffic.NewClientAuditStoreWithMode(dir, true)
	h := Host{DataDir: dir, DB: db, Traffic: tc, Audit: audit}
	MigrateLegacyNow(context.Background(), h)

	rollups, err := LoadHourlyRollups(context.Background(), db, hrTs-3600, hrTs+3600)
	if err != nil || len(rollups) != 1 || rollups[0].ProxyDown != 99999 {
		t.Fatalf("expected migrated hourly rollup, got %+v err=%v", rollups, err)
	}
}
