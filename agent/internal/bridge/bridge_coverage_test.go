package bridge

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"homelab-agent/internal/store"
	"homelab-agent/internal/traffic"
)

func TestBridgeHelpersCoverage(t *testing.T) {
	type box struct {
		val *int
	}
	n := 42
	if got := UnwrapPtr((*box)(nil), func(b *box) *int { return b.val }); got != nil {
		t.Fatalf("UnwrapPtr(nil) = %v, want nil", got)
	}
	if got := UnwrapPtr(&box{val: &n}, func(b *box) *int { return b.val }); got == nil || *got != 42 {
		t.Fatalf("UnwrapPtr(non-nil) = %v, want 42", got)
	}

	var mu sync.Mutex
	ipToMac := map[string]string{"192.0.2.10": "02:00:00:00:00:10"}
	macToIPv4 := map[string]string{"02:00:00:00:00:10": "192.0.2.10"}
	c1, c2 := CloneIPMaps(&mu, ipToMac, macToIPv4)
	c1["192.0.2.10"] = "02:00:00:00:00:99"
	c2["02:00:00:00:00:10"] = "192.0.2.99"
	if ipToMac["192.0.2.10"] != "02:00:00:00:00:10" || macToIPv4["02:00:00:00:00:10"] != "192.0.2.10" {
		t.Fatal("CloneIPMaps did not return isolated copies")
	}

	if got := LookupIP(&mu, ipToMac, "192.0.2.10"); got != "02:00:00:00:00:10" {
		t.Fatalf("LookupIP hit = %q", got)
	}
	if got := LookupIP(&mu, ipToMac, "192.0.2.99"); got != "" {
		t.Fatalf("LookupIP miss = %q", got)
	}

	var dst string
	SetLocked(&mu, &dst, "updated")
	if dst != "updated" {
		t.Fatalf("SetLocked dst = %q", dst)
	}

	dir := t.TempDir()
	db := InitStore(dir)
	if db == nil {
		t.Fatal("InitStore returned nil")
	}
	defer CloseStore(db)

	var aliasMu sync.Mutex
	aliases := map[string]string{"02:00:00:00:00:10": "LabNode01"}
	models := map[string]string{"02:00:00:00:00:10": "TestArch01", "02:00:00:00:00:11": "TestArch02"}

	// Also exercise nil DB guard on UpsertAliasesAndModels.
	UpsertAliasesAndModels(context.Background(), nil, aliases, models)

	migFn := MigrateAliasesFn(db, &aliasMu, &mu, ipToMac, macToIPv4, aliases, models)
	gotI2M, gotM2I := migFn(context.Background())
	if gotI2M["192.0.2.10"] != "02:00:00:00:00:10" || gotM2I["02:00:00:00:00:10"] != "192.0.2.10" {
		t.Fatalf("MigrateAliasesFn maps mismatch: %+v %+v", gotI2M, gotM2I)
	}

	// SyncPoliciesIfPresent / SyncPoliciesFn.
	type polHolder struct {
		mu sync.Mutex
		d  string
		z  string
	}
	called := 0
	SyncPoliciesIfPresent((*polHolder)(nil), func(p *polHolder) *sync.Mutex { return &p.mu }, func(p *polHolder) (string, string) { return p.d, p.z }, func(string, string) { called++ })
	if called != 0 {
		t.Fatal("SyncPoliciesIfPresent should skip nil pointer")
	}
	ph := &polHolder{d: "devs", z: "zones"}
	var gotD, gotZ string
	polFn := SyncPoliciesFn(ph, func(p *polHolder) *sync.Mutex { return &p.mu }, func(p *polHolder) (string, string) { return p.d, p.z }, func(d, z string) {
		called++
		gotD, gotZ = d, z
	})
	polFn(context.Background())
	if called != 1 || gotD != "devs" || gotZ != "zones" {
		t.Fatalf("SyncPoliciesFn unexpected: called=%d d=%q z=%q", called, gotD, gotZ)
	}

	// SyncSpeedsIfAny: error, empty, non-empty.
	speedCalls := 0
	SyncSpeedsIfAny(func() ([]int, error) { return nil, errors.New("io") }, func([]int) { speedCalls++ })
	SyncSpeedsIfAny(func() ([]int, error) { return []int{}, nil }, func([]int) { speedCalls++ })
	SyncSpeedsIfAny(func() ([]int, error) { return []int{1, 2}, nil }, func(xs []int) { speedCalls += len(xs) })
	if speedCalls != 2 {
		t.Fatalf("SyncSpeedsIfAny speedCalls = %d, want 2", speedCalls)
	}

	// WireAgentHooks with nil DB vs non-nil DB.
	var wiredTraffic, wiredAudit bool
	WireAgentHooks(Host{DB: nil}, true, true,
		func(func(*traffic.TrafficMinuteBucket) error, func(context.Context, int64, int64) ([]*traffic.HourlyTrafficRollup, error)) {
			wiredTraffic = true
		},
		func(func([]traffic.ClientEvent)) { wiredAudit = true },
	)
	if wiredTraffic || wiredAudit {
		t.Fatal("WireAgentHooks must not wire when DB is nil")
	}

	var gotOnSeal func(*traffic.TrafficMinuteBucket) error
	var gotHourLoader func(context.Context, int64, int64) ([]*traffic.HourlyTrafficRollup, error)
	var gotOnEvents func([]traffic.ClientEvent)
	WireAgentHooks(Host{DB: db}, true, true,
		func(onSeal func(*traffic.TrafficMinuteBucket) error, loader func(context.Context, int64, int64) ([]*traffic.HourlyTrafficRollup, error)) {
			wiredTraffic = true
			gotOnSeal, gotHourLoader = onSeal, loader
		},
		func(onEv func([]traffic.ClientEvent)) {
			wiredAudit = true
			gotOnEvents = onEv
		},
	)
	if !wiredTraffic || !wiredAudit || gotOnSeal == nil || gotHourLoader == nil || gotOnEvents == nil {
		t.Fatal("WireAgentHooks did not pass callbacks")
	}
	if err := gotOnSeal(nil); err != nil {
		t.Fatalf("onSeal(nil) err=%v", err)
	}
	if _, err := gotHourLoader(context.Background(), 0, 1); err != nil {
		t.Fatalf("hourLoader err=%v", err)
	}
	gotOnEvents(nil)
}

func TestBridgeHydrateRollupsAndErrorPaths(t *testing.T) {
	// InitStore empty and invalid path, CloseStore nil.
	if db := InitStore(""); db != nil {
		t.Fatal("InitStore(\"\") should return nil")
	}
	tmpFile := filepath.Join(t.TempDir(), "file-not-dir")
	if err := os.WriteFile(tmpFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if db := InitStore(tmpFile); db != nil {
		CloseStore(db)
		t.Fatal("InitStore on regular file should return nil")
	}
	CloseStore(nil)

	// Host.baseCtx variants.
	type testCtxKey struct{}
	ctxKey := testCtxKey{}
	customCtx := context.WithValue(context.Background(), ctxKey, "ok")
	if (Host{}).baseCtx() == nil {
		t.Fatal("default baseCtx nil")
	}
	if (Host{BaseContext: func() context.Context { return nil }}).baseCtx() == nil {
		t.Fatal("nil BaseContext return should fall back to Background")
	}
	if got := (Host{BaseContext: func() context.Context { return customCtx }}).baseCtx(); got.Value(ctxKey) != "ok" {
		t.Fatal("BaseContext custom value not preserved")
	}

	// LoadHourlyRollups & Hydrate with nil DB.
	if r, err := LoadHourlyRollups(context.Background(), nil, 0, 100); err != nil || r != nil {
		t.Fatalf("LoadHourlyRollups(nil) = (%v, %v)", r, err)
	}
	Hydrate(context.Background(), Host{DB: nil})

	// BuildHourlyRollupsFromRows + accumulateHourlyFlowRow + finalizeHourlyRollups truncation & sorting.
	h1 := int64(1800000000)
	h2 := h1 + 3600
	hcRows := []store.ClientTrafficRow{
		{Ts: h1, ClientKey: "02:00:00:00:00:21", ClientIP: "", ProxyDown: 100, DirectDown: 50, Conns: 2},
		{Ts: h1, ClientKey: "02:00:00:00:00:22", ClientIP: "198.51.100.22", ProxyDown: 200, Conns: 3},
		{Ts: h2, ClientKey: "02:00:00:00:00:21", ClientIP: "198.51.100.21", ProxyDown: 300, Conns: 4},
	}
	var hfRows []store.TrafficFlowRow
	// Add 35 distinct domains for client1 in h1 to trigger both hour (>30) and client (>24) truncation,
	// plus duplicate domain accumulation, "(other)" row, and Truncated flag.
	for i := 0; i < 35; i++ {
		dom := fmt.Sprintf("svc-%02d.example", i)
		hfRows = append(hfRows, store.TrafficFlowRow{
			Ts:        h1,
			ClientKey: "02:00:00:00:00:21",
			ClientIP:  "",
			Domain:    dom,
			Proxy:     "ProxyA",
			Rule:      "MATCH",
			IsProxy:   true,
			DownBytes: uint64(1000 + i*10),
			UpBytes:   uint64(100 + i),
			Conns:     1,
		})
	}
	hfRows = append(hfRows,
		store.TrafficFlowRow{
			Ts: h1, ClientKey: "02:00:00:00:00:21", Domain: "svc-00.example",
			Proxy: "ProxyA", Rule: "MATCH", IsProxy: true, DownBytes: 500, UpBytes: 50, Conns: 2,
		},
		store.TrafficFlowRow{
			Ts: h1, ClientKey: "02:00:00:00:00:22", ClientIP: "198.51.100.22", Domain: "(other)",
			Proxy: "Direct", DownBytes: 700, Conns: 1, Truncated: true,
		},
	)
	rollups := BuildHourlyRollupsFromRows(hcRows, hfRows)
	if len(rollups) != 2 || rollups[0].HourUnix != h2 || rollups[1].HourUnix != h1 {
		t.Fatalf("unexpected rollups order/len: %+v", rollups)
	}
	r1 := rollups[1]
	if !r1.DomainsTruncated || len(r1.TopDomains) != 30 {
		t.Fatalf("expected hour domains truncated to 30, got truncated=%v len=%d", r1.DomainsTruncated, len(r1.TopDomains))
	}
	c1 := r1.Clients["02:00:00:00:00:21"]
	if !c1.DomainsTruncated || len(c1.TopDomains) != 24 || c1.TopProxies["ProxyA"] == 0 {
		t.Fatalf("expected client domains truncated to 24 with proxy stats, got %+v", c1)
	}
	c2 := r1.Clients["198.51.100.22"]
	if c2.TopProxies["Direct"] != 700 {
		t.Fatalf("expected (other) flow to still credit proxy stats, got %+v", c2.TopProxies)
	}

	// Hydrate with real SQLite DB: past-hour freeze + dirty hour + non-destructive merge +
	// oversized hourly eviction + corrupt event payload fallback + liveCutoff + hooks.
	dir := t.TempDir()
	db := InitStore(dir)
	if db == nil {
		t.Fatal("InitStore returned nil")
	}
	defer CloseStore(db)

	ctx := context.Background()
	now := time.Now().Truncate(time.Minute)
	curHour := now.Truncate(time.Hour)
	pastMin := curHour.Add(-15 * time.Minute).Unix()
	curMin := now.Add(-1 * time.Minute).Unix()
	if curMin < curHour.Unix() {
		curMin = curHour.Unix()
	}
	hotHr := curHour.Add(-2 * time.Hour).Unix()
	hugeHr := curHour.Add(-3 * time.Hour).Unix()

	// Seed minute data (both past hour and current hour), including empty ClientIP fallback & empty Country.
	if err := db.UpsertTrafficBatch(ctx,
		[]store.ClientTrafficRow{
			{Granularity: store.GranularityMinute, Ts: pastMin, ClientMAC: "02:00:00:00:00:31", ClientIP: "", ProxyDown: 1000, Conns: 2},
			{Granularity: store.GranularityMinute, Ts: curMin, ClientMAC: "02:00:00:00:00:32", ClientIP: "198.51.100.32", DirectDown: 2000, Conns: 3},
		},
		[]store.TrafficFlowRow{
			{Granularity: store.GranularityMinute, Ts: pastMin, ClientMAC: "02:00:00:00:00:31", Domain: "a.example", Proxy: "ProxyA", Rule: "R1", IsProxy: true, DownBytes: 1000, Conns: 2},
		},
		[]store.CountryTrafficRow{
			{Granularity: store.GranularityMinute, Ts: pastMin, Country: "", DirectBytes: 10},
			{Granularity: store.GranularityMinute, Ts: pastMin, Country: "US", ProxyBytes: 1000, DownBytes: 1000, Conns: 2},
		},
	); err != nil {
		t.Fatalf("seed minute traffic: %v", err)
	}

	// Seed hot hourly rollup + one oversized (>128KB JSON) hourly rollup to hit EvictedHot.
	var hugeClients []store.ClientTrafficRow
	var hugeFlows []store.TrafficFlowRow
	for i := 0; i < 65; i++ {
		mac := fmt.Sprintf("02:00:00:00:%02x:%02x", i/256, i%256)
		ip := fmt.Sprintf("203.0.113.%d", (i%200)+1)
		hugeClients = append(hugeClients, store.ClientTrafficRow{
			Granularity: store.GranularityHour, Ts: hugeHr, ClientMAC: mac, ClientIP: ip, ProxyDown: 1000, Conns: 1,
		})
		for j := 0; j < 20; j++ {
			hugeFlows = append(hugeFlows, store.TrafficFlowRow{
				Granularity: store.GranularityHour, Ts: hugeHr, ClientMAC: mac, ClientIP: ip,
				Domain: fmt.Sprintf("long-service-name-%02d-%02d.subdomain.example", i, j),
				Proxy:  "ProxyGroupLongName", Rule: "DOMAIN-SUFFIX,subdomain.example", IsProxy: true,
				DownBytes: 500, UpBytes: 100, Conns: 1,
			})
		}
	}
	hugeClients = append(hugeClients, store.ClientTrafficRow{
		Granularity: store.GranularityHour, Ts: hotHr, ClientMAC: "02:00:00:00:00:31", ClientIP: "198.51.100.31", ProxyDown: 5000, Conns: 5,
	})
	if err := db.UpsertTrafficBatch(ctx, hugeClients, hugeFlows, nil); err != nil {
		t.Fatalf("seed hourly traffic: %v", err)
	}

	// Seed client events: valid payload, corrupt payload with EntityID, empty MAC+EntityID, and newer-than-liveCutoff event.
	liveTs := now.Unix() - 10
	validEvRaw, _ := json.Marshal(traffic.ClientEvent{
		Ts: liveTs - 200, MAC: "02:00:00:00:00:31", Name: "Lab01", Kind: "online", Detail: "up",
	})
	if err := db.InsertEventsBatch(ctx, []store.EventRow{
		{DedupKey: "k1", Ts: liveTs - 200, TsMs: (liveTs - 200) * 1000, Category: "client", Kind: "online", EntityID: "02:00:00:00:00:31", Summary: "up", PayloadJSON: string(validEvRaw)},
		{DedupKey: "k2", Ts: liveTs - 100, TsMs: (liveTs - 100) * 1000, Category: "client", Kind: "offline", EntityID: "02:00:00:00:00:31", Summary: "down", PayloadJSON: "{corrupt"},
		{DedupKey: "k3", Ts: liveTs - 50, TsMs: (liveTs - 50) * 1000, Category: "client", Kind: "noop", EntityID: "", Summary: "skip", PayloadJSON: "{}"},
		{DedupKey: "k4", Ts: liveTs + 5, TsMs: (liveTs + 5) * 1000, Category: "client", Kind: "online", EntityID: "02:00:00:00:00:31", Summary: "newer", PayloadJSON: ""},
	}); err != nil {
		t.Fatalf("seed events: %v", err)
	}

	tc := traffic.NewCollectorWithMode(dir, true)
	// Pre-populate existing Sealed[curMin] and Hourly[hotHr] to verify non-destructive merge.
	tc.Sealed[curMin] = traffic.NewActiveBucket(curMin)
	tc.Sealed[curMin].DirectDown = 7777
	tc.Hourly[hotHr] = &traffic.HourlyTrafficRollup{HourUnix: hotHr, ProxyDown: 8888}
	var beforeCount, changeCount int
	tc.BeforeLocked = func() { beforeCount++ }
	tc.OnChangeLocked = func() { changeCount++ }

	audit := traffic.NewClientAuditStoreWithMode(dir, true)
	audit.Events = []traffic.ClientEvent{{Ts: liveTs, MAC: "02:00:00:00:00:31", Kind: "online", Detail: "live"}}
	audit.BeforeLocked = func() { beforeCount++ }
	audit.OnChangeLocked = func() { changeCount++ }

	h := Host{DataDir: dir, DB: db, Traffic: tc, Audit: audit}
	Hydrate(ctx, h)

	if tc.Sealed[curMin].DirectDown != 7777 {
		t.Fatalf("existing live sealed bucket was overwritten: %d", tc.Sealed[curMin].DirectDown)
	}
	if tc.Hourly[hotHr].ProxyDown != 8888 {
		t.Fatalf("existing hourly rollup was overwritten: %d", tc.Hourly[hotHr].ProxyDown)
	}
	if !tc.EvictedHot[hugeHr] {
		t.Fatal("expected oversized hourly rollup to be recorded in EvictedHot")
	}
	pastHourTs := pastMin - pastMin%3600
	if !tc.DirtyHours[pastHourTs] {
		t.Fatalf("expected past completed hour %d marked dirty", pastHourTs)
	}
	if len(audit.Events) != 3 {
		t.Fatalf("expected 3 events (2 hydrated older + 1 live), got %d: %+v", len(audit.Events), audit.Events)
	}
	if beforeCount < 3 || changeCount < 3 {
		t.Fatalf("expected BeforeLocked/OnChangeLocked hooks invoked, got before=%d change=%d", beforeCount, changeCount)
	}

	// Close DB and verify error-logging paths in Hydrate & LoadHourlyRollups.
	CloseStore(db)
	if _, err := LoadHourlyRollups(ctx, db, 0, now.Unix()); err == nil {
		t.Fatal("expected error from LoadHourlyRollups on closed DB")
	}
	Hydrate(ctx, h)
}

func TestBridgeSyncAndHTTPCoverage(t *testing.T) {
	// ResolveClientKeyAndIP edge cases.
	if m, ip := ResolveClientKeyAndIP("  ", nil, nil); m != "" || ip != "" {
		t.Fatalf("empty key = (%q, %q)", m, ip)
	}
	if m, ip := ResolveClientKeyAndIP("02:00:00:00:00:aa", nil, nil); m != "02:00:00:00:00:AA" || ip != "" {
		t.Fatalf("mac without map = (%q, %q)", m, ip)
	}
	if m, ip := ResolveClientKeyAndIP("192.0.2.55", nil, nil); m != "" || ip != "192.0.2.55" {
		t.Fatalf("ip without map = (%q, %q)", m, ip)
	}

	// ConvertMinuteBucketForStore guards & nil/empty fields.
	if cs, fs, gs := ConvertMinuteBucketForStore(nil, nil, nil); cs != nil || fs != nil || gs != nil {
		t.Fatal("expected nil slices for nil bucket")
	}
	emptyBk := &traffic.TrafficMinuteBucket{
		MinuteUnix: 1800000000,
		Clients:    map[string]*traffic.ClientBucketStat{"": {Conns: 1}, "192.0.2.1": nil},
		ClientDomains: map[string]map[string]*traffic.DomainBucketStat{
			"192.0.2.1": {"": {Down: 1}, "a.example": nil},
		},
		Countries: map[string]traffic.CountryStat{"": {Down: 1}},
	}
	cs, fs, gs := ConvertMinuteBucketForStore(emptyBk, nil, nil)
	if len(cs) != 0 || len(fs) != 0 || len(gs) != 0 {
		t.Fatalf("expected skipped empty entries, got %d/%d/%d", len(cs), len(fs), len(gs))
	}

	// Nil DB no-ops.
	nilHost := Host{DB: nil}
	if err := SyncSealedBucket(nilHost, emptyBk); err != nil {
		t.Fatalf("SyncSealedBucket(nil DB): %v", err)
	}
	SyncClientEvents(nilHost, []traffic.ClientEvent{{Ts: 1, MAC: "02:00:00:00:00:01"}})
	SyncSpeedHistory(nilHost, []map[string]any{{"id": "1"}})
	SyncSpeedHistoryJSON(nilHost, []byte(`[]`))
	SyncAlias(nilHost, "02:00:00:00:00:01", "A")
	SyncPolicy6(nilHost, map[string]any{}, map[string]any{})
	SyncPolicy6JSON(nilHost, nil, nil)
	RefreshClientSparklinesLoop(context.Background(), nilHost)

	// HTTP routes with nil DB.
	muxNil := http.NewServeMux()
	RegisterRoutes(muxNil, nilHost)
	rec := httptest.NewRecorder()
	muxNil.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/clients/throughput?mac=02:00:00:00:00:01", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("nil DB throughput status = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	muxNil.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/system/db-stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("nil DB stats status = %d", rec.Code)
	}

	// With live SQLite DB.
	dir := t.TempDir()
	db := InitStore(dir)
	if db == nil {
		t.Fatal("InitStore returned nil")
	}
	tc := traffic.NewCollectorWithMode(dir, true)
	h := Host{
		DataDir: dir,
		DB:      db,
		Traffic: tc,
		SnapshotIPMaps: func() (map[string]string, map[string]string) {
			return map[string]string{"192.0.2.77": "02:00:00:00:00:77"},
				map[string]string{"02:00:00:00:00:77": "192.0.2.77"}
		},
	}

	// SyncSealedBucket with empty bucket returns nil without DB write.
	if err := SyncSealedBucket(h, emptyBk); err != nil {
		t.Fatalf("SyncSealedBucket(empty): %v", err)
	}

	// SyncClientEvents with empty MAC falls back to IP.
	SyncClientEvents(h, []traffic.ClientEvent{{Ts: time.Now().Unix(), IP: "192.0.2.77", Kind: "seen", Detail: "ip-only"}})

	// SyncSpeedHistory & SyncSpeedHistoryJSON edge cases (invalid JSON, empty ID, nil UpMbps, valid).
	SyncSpeedHistoryJSON(h, []byte(`not-json`))
	SyncSpeedHistoryJSON(h, []byte(`[]`))
	SyncSpeedHistoryJSON(h, []byte(`[{"id":""}, "bad-item"]`))
	SyncSpeedHistory(h, []map[string]any{
		{"id": "sp-nil-up", "type": "wan", "tsMs": int64(1700000001000), "downMbps": 300.5, "latencyMs": 9.2, "jitterMs": 1.1, "target": "node-a"},
	})

	// SyncPolicy6 & SyncPolicy6JSON with corrupt JSON + bad item entries + valid wrapper.
	SyncPolicy6JSON(h, []byte(`{corrupt-dev`), []byte(`{corrupt-zone`))
	SyncPolicy6JSON(h,
		[]byte(`{"antiRandomMac":false,"devices":{"02:00:00:00:00:77":"bad-device-entry"}}`),
		[]byte(`{"rules":["bad-rule-entry"]}`),
	)
	SyncPolicy6(h,
		map[string]any{"antiRandomMac": true, "devices": map[string]any{
			"02:00:00:00:00:77": map[string]any{"name": "Lab77", "ip": "192.0.2.77", "downMbps": 200, "upMbps": 100, "enabled": true},
		}},
		map[string]any{"rules": []any{
			map[string]any{"id": "z1", "srcZone": "zone-a", "dstZone": "zone-b", "action": "allow", "enabled": true},
		}},
	)

	// RefreshClientSparklinesLoop immediate cancel.
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	RefreshClientSparklinesLoop(cCtx, h)

	// foldLiveMinuteIntoThroughput direct edge-case coverage.
	foldLiveMinuteIntoThroughput(Host{Traffic: nil}, &store.ClientThroughputResponse{}, "02:00:00:00:00:77", "")
	foldLiveMinuteIntoThroughput(h, nil, "02:00:00:00:00:77", "")
	foldLiveMinuteIntoThroughput(h, &store.ClientThroughputResponse{}, "02:00:00:00:00:77", "")
	foldLiveMinuteIntoThroughput(h, &store.ClientThroughputResponse{Points: []store.ClientThroughputPoint{{Ts: 1}}}, "", "")
	// Current == nil.
	foldLiveMinuteIntoThroughput(h, &store.ClientThroughputResponse{Points: []store.ClientThroughputPoint{{Ts: 1}}}, "02:00:00:00:00:77", "")

	nowUnix := time.Now().Unix()
	var beforeFired bool
	tc.BeforeLocked = func() { beforeFired = true }
	// Zero traffic live minute -> early return.
	tc.Current = traffic.NewActiveBucket(nowUnix)
	tc.Current.Clients["192.0.2.77"] = &traffic.ClientBucketStat{}
	tc.Current.Clients["192.0.2.78"] = nil
	foldLiveMinuteIntoThroughput(h, &store.ClientThroughputResponse{
		StepSec: 60, Points: []store.ClientThroughputPoint{{Ts: nowUnix}},
	}, "02:00:00:00:00:77", "192.0.2.77")
	if !beforeFired {
		t.Fatal("expected BeforeLocked invoked in foldLiveMinuteIntoThroughput")
	}

	// elapsed < 5 and StepSec == 60 (live Mbps > step Mbps).
	tc.Current = traffic.NewActiveBucket(nowUnix)
	tc.Current.Clients["192.0.2.77"] = &traffic.ClientBucketStat{ProxyDown: 1_000_000, ProxyUp: 500_000, Conns: 2}
	resp60 := store.ClientThroughputResponse{
		StepSec: 60,
		Points:  []store.ClientThroughputPoint{{Ts: nowUnix}},
	}
	foldLiveMinuteIntoThroughput(h, &resp60, "02:00:00:00:00:77", "192.0.2.77")
	if resp60.TotalDownBytes != 1_000_000 || resp60.TotalUpBytes != 500_000 || resp60.PeakDownMbps <= 0 || resp60.PeakUpMbps <= 0 {
		t.Fatalf("unexpected resp60 after fold: %+v", resp60)
	}

	// elapsed > StepSec and StepSec == 300 (uses step Mbps).
	oldTs := nowUnix - 400
	tc.Current = traffic.NewActiveBucket(oldTs)
	tc.Current.Clients["192.0.2.77"] = &traffic.ClientBucketStat{DirectDown: 2_000_000, DirectUp: 1_000_000, Conns: 4}
	resp300 := store.ClientThroughputResponse{
		StepSec: 300,
		Points:  []store.ClientThroughputPoint{{Ts: oldTs}},
	}
	foldLiveMinuteIntoThroughput(h, &resp300, "02:00:00:00:00:77", "192.0.2.77")
	if resp300.TotalDownBytes != 2_000_000 || resp300.Points[0].DirectBytes != 3_000_000 {
		t.Fatalf("unexpected resp300 after fold: %+v", resp300)
	}

	// Close DB to cover error paths on SyncSealedBucket, SyncClientEvents, SyncAlias, HandleClientsThroughput (500).
	CloseStore(db)
	bkErr := traffic.NewActiveBucket(nowUnix - 60)
	bkErr.Clients["192.0.2.77"] = &traffic.ClientBucketStat{ProxyDown: 100, Conns: 1}
	if err := SyncSealedBucket(h, bkErr); err == nil {
		t.Fatal("expected SyncSealedBucket error on closed DB")
	}
	SyncClientEvents(h, []traffic.ClientEvent{{Ts: nowUnix, MAC: "02:00:00:00:00:77", Kind: "online", Detail: "err"}})
	SyncAlias(h, "02:00:00:00:00:77", "Lab77")

	muxClosed := http.NewServeMux()
	RegisterRoutes(muxClosed, h)
	rec = httptest.NewRecorder()
	muxClosed.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/clients/throughput?mac=02:00:00:00:00:77&window=1h", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on closed DB throughput query, got %d", rec.Code)
	}
}

func TestBridgeMigrateComprehensivePaths(t *testing.T) {
	// Guards on MigrateLegacy and MigrateLegacyNow.
	MigrateLegacy(context.Background(), Host{DB: nil, DataDir: ""})
	MigrateLegacyNow(context.Background(), Host{DB: nil, DataDir: ""})

	dir := t.TempDir()
	db := InitStore(dir)
	if db == nil {
		t.Fatal("InitStore returned nil")
	}
	defer CloseStore(db)

	// Canceled ctx returns immediately from MigrateLegacy.
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	MigrateLegacy(cCtx, Host{DB: db, DataDir: dir})

	now := time.Now()
	// 1. client-events.ndjson: blank lines, corrupt JSON, expired (>90d), IP-only, and >200 valid lines (batch flush).
	var evLines []byte
	evLines = append(evLines, []byte("\n{corrupt-json}\n")...)
	oldEv, _ := json.Marshal(traffic.ClientEvent{Ts: now.Add(-100 * 24 * time.Hour).Unix(), MAC: "02:00:00:00:00:50", Kind: "online", Detail: "old"})
	evLines = append(evLines, append(oldEv, '\n')...)
	ipOnlyEv, _ := json.Marshal(traffic.ClientEvent{Ts: now.Unix() - 120, IP: "203.0.113.50", Kind: "online", Detail: "ip-only"})
	evLines = append(evLines, append(ipOnlyEv, '\n')...)
	for i := 0; i < 205; i++ {
		raw, _ := json.Marshal(traffic.ClientEvent{
			Ts: now.Unix() - int64(300+i), MAC: "02:00:00:00:00:51", IP: "203.0.113.51",
			Kind: "seen", Detail: fmt.Sprintf("ev-%d", i),
		})
		evLines = append(evLines, append(raw, '\n')...)
	}
	if err := os.WriteFile(filepath.Join(dir, "client-events.ndjson"), evLines, 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. Auxiliary metric files: port-history, radio-history, docker-history, health-hours.
	if err := os.WriteFile(filepath.Join(dir, "port-history.json"),
		[]byte(`{"wan":[{"ts":1800000000,"rxBytes":100,"txBytes":200,"peakRxMbps":10.5,"peakTxMbps":5.2,"crcErrors":1,"crcDelta":1}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "radio-history.json"),
		[]byte(`[{"ts":1800000000,"band":"5G"},{"ts":1800000060,"band":"2.4G"},"corrupt-entry"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docker-history.json"),
		[]byte(`{"series":{"svc-a":[{"t":1800000000000,"cpu":12.5,"mem":64.0,"rx":1024,"tx":2048},{"t":1800000060000,"cpu":8.0,"mem":60.0}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "health-hours.json"),
		[]byte(`{"hours":[{"t":1800000000,"n":60,"on":59,"ln":59,"ls":450.5},"corrupt-hour"]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. traffic/*.ndjson: non-ndjson ignored, subdir ignored, corrupt line, old (>48h) line, and >=200 client rows for batch flush.
	segDir := filepath.Join(dir, "traffic")
	if err := os.MkdirAll(filepath.Join(segDir, "ignored-subdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(segDir, "notes.txt"), []byte("ignore"), 0o600); err != nil {
		t.Fatal(err)
	}
	var segData []byte
	segData = append(segData, []byte("{bad-ndjson}\n")...)
	oldBk := traffic.NewActiveBucket(now.Add(-72 * time.Hour).Truncate(time.Minute).Unix())
	oldBk.Clients["203.0.113.51"] = &traffic.ClientBucketStat{DirectDown: 1}
	oldLine, _ := json.Marshal(oldBk)
	segData = append(segData, append(oldLine, '\n')...)

	bigBk := traffic.NewActiveBucket(now.Add(-10 * time.Minute).Truncate(time.Minute).Unix())
	for i := 1; i <= 205; i++ {
		bigBk.Clients[fmt.Sprintf("203.0.113.%d", (i%200)+1)] = &traffic.ClientBucketStat{ProxyDown: uint64(i * 100), Conns: 1}
	}
	bigLine, _ := json.Marshal(bigBk)
	segData = append(segData, append(bigLine, '\n')...)
	if err := os.WriteFile(filepath.Join(segDir, "2026-12-21.ndjson"), segData, 0o600); err != nil {
		t.Fatal(err)
	}

	// 4. traffic-hourly/*.json.gz: non-gz ignored, bad gzip, bad JSON, empty hours, old (>90d) hour, valid hour with TopDomains & empty key/host.
	hourlyDir := filepath.Join(dir, "traffic-hourly")
	if err := os.MkdirAll(filepath.Join(hourlyDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(hourlyDir, "readme.txt"), []byte("ignore"), 0o600)
	_ = os.WriteFile(filepath.Join(hourlyDir, "2026-12-10.json.gz"), []byte("not-gzip"), 0o600)

	writeGzip := func(name string, content []byte) {
		t.Helper()
		f, err := os.Create(filepath.Join(hourlyDir, name))
		if err != nil {
			t.Fatal(err)
		}
		gz := gzip.NewWriter(f)
		_, _ = gz.Write(content)
		_ = gz.Close()
		_ = f.Close()
	}
	writeGzip("2026-12-11.json.gz", []byte("{bad-json"))
	writeGzip("2026-12-12.json.gz", []byte(`{"date":"2026-12-12","hours":[]}`))

	hrRecent := now.Add(-24 * time.Hour).Truncate(time.Hour).Unix()
	hrExpired := now.Add(-100 * 24 * time.Hour).Truncate(time.Hour).Unix()
	dayBody, _ := json.Marshal(map[string]any{
		"date": now.Add(-24 * time.Hour).Format("2006-01-02"),
		"hours": []traffic.HourlyTrafficRollup{
			{HourUnix: hrExpired, Clients: map[string]traffic.HourlyClientRollup{"02:00:00:00:00:51": {ProxyDown: 1}}},
			{
				HourUnix: hrRecent,
				Clients: map[string]traffic.HourlyClientRollup{
					"": {ProxyDown: 1},
					"02:00:00:00:00:51": {
						ProxyDown: 55555,
						Conns:     4,
						TopDomains: []traffic.HourlyDomainStat{
							{Host: "", Down: 10},
							{Host: "api.example", Egress: "ProxyA", IsProxy: true, Down: 55555, Up: 1000, Conns: 4},
						},
					},
				},
			},
		},
	})
	dayName := now.Add(-24*time.Hour).Format("2006-01-02") + ".json.gz"
	writeGzip(dayName, dayBody)

	// Pre-seed last_hourly_day_v2 to an older day to also test skipping <= lastDay.
	writeGzip("2020-01-01.json.gz", dayBody)
	if err := db.SetKV(context.Background(), "migration:last_hourly_day_v2", "2020-01-02", 0); err != nil {
		t.Fatal(err)
	}

	var migAliasCalled, polCalled, speedCalled, sparkCalled int
	tc := traffic.NewCollectorWithMode(dir, true)
	audit := traffic.NewClientAuditStoreWithMode(dir, true)
	h := Host{
		DataDir: dir,
		DB:      db,
		Traffic: tc,
		Audit:   audit,
		MigrateAliases: func(ctx context.Context) (map[string]string, map[string]string) {
			migAliasCalled++
			return nil, nil
		},
		SyncInitialPolicies: func(context.Context) { polCalled++ },
		SyncInitialSpeeds:   func(context.Context) { speedCalled++ },
		SetSparklines:       func(map[string]store.ClientSparkline) { sparkCalled++ },
	}

	MigrateLegacyNow(context.Background(), h)
	if migAliasCalled != 1 || polCalled != 1 || speedCalled != 1 || sparkCalled != 1 {
		t.Fatalf("callbacks counts = %d/%d/%d/%d, want 1/1/1/1", migAliasCalled, polCalled, speedCalled, sparkCalled)
	}

	rollups, err := LoadHourlyRollups(context.Background(), db, hrRecent-3600, hrRecent+3600)
	if err != nil || len(rollups) != 1 || len(rollups[0].TopDomains) != 1 || rollups[0].TopDomains[0].Host != "api.example" {
		t.Fatalf("unexpected migrated hourly rollups: %+v err=%v", rollups, err)
	}

	// Idempotent re-run must short-circuit without invoking callbacks again.
	MigrateLegacyNow(context.Background(), h)
	if migAliasCalled != 1 || polCalled != 1 || speedCalled != 1 {
		t.Fatalf("idempotent re-run invoked callbacks again: %d/%d/%d", migAliasCalled, polCalled, speedCalled)
	}

	// Also verify SnapshotIPMaps fallback when MigrateAliases is nil on a fresh DB.
	dir2 := t.TempDir()
	db2 := InitStore(dir2)
	if db2 == nil {
		t.Fatal("InitStore dir2 returned nil")
	}
	defer CloseStore(db2)
	snapCalled := 0
	MigrateLegacyNow(context.Background(), Host{
		DataDir: dir2,
		DB:      db2,
		SnapshotIPMaps: func() (map[string]string, map[string]string) {
			snapCalled++
			return map[string]string{"203.0.113.80": "02:00:00:00:00:80"}, map[string]string{"02:00:00:00:00:80": "203.0.113.80"}
		},
	})
	if snapCalled != 1 {
		t.Fatalf("expected SnapshotIPMaps fallback called once, got %d", snapCalled)
	}
}
