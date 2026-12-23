package store

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestHelpersAndNilStoreGuards(t *testing.T) {
	if got := CanonicalClientKey("", "192.0.2.10"); got != "ip:192.0.2.10" {
		t.Fatalf("CanonicalClientKey ip = %q", got)
	}
	if got := CanonicalClientKey("", ""); got != "" {
		t.Fatalf("CanonicalClientKey empty = %q", got)
	}
	if got := CanonicalClientKey("02:00:00:00:00:aa", "192.0.2.10"); got != "02:00:00:00:00:AA" {
		t.Fatalf("CanonicalClientKey mac = %q", got)
	}

	if got := NormalizeFlowHost(""); got != "" {
		t.Fatalf("NormalizeFlowHost empty = %q", got)
	}
	if got := NormalizeFlowHost("192.0.2.77"); got != "192.0.2.0/24" {
		t.Fatalf("NormalizeFlowHost v4 = %q", got)
	}
	if got := NormalizeFlowHost("::ffff:192.0.2.77"); got != "192.0.2.0/24" {
		t.Fatalf("NormalizeFlowHost v4in6 = %q", got)
	}
	if got := NormalizeFlowHost("[2001:db8:1234:5678::9]"); got != "2001:db8:1234::/48" {
		t.Fatalf("NormalizeFlowHost v6 = %q", got)
	}
	if got := NormalizeFlowHost(" API.Example "); got != "api.example" {
		t.Fatalf("NormalizeFlowHost domain = %q", got)
	}
	if roundMbps(math.NaN()) != 0 || roundMbps(math.Inf(1)) != 0 || roundMbps(-1.5) != 0 {
		t.Fatal("roundMbps should clamp invalid/negative values to 0")
	}

	var nilStore *Store
	ctx := context.Background()
	if nilStore.ConfigPath() != "" || nilStore.MetricsPath() != "" {
		t.Fatal("nil store paths should be empty")
	}
	if err := nilStore.Close(); err != nil {
		t.Fatalf("nilStore.Close: %v", err)
	}
	if err := nilStore.SetDeviceAlias(ctx, "02:00:00:00:00:01", "lan", "x"); err != nil {
		t.Fatalf("nil SetDeviceAlias: %v", err)
	}
	if err := nilStore.SetDeviceRole(ctx, "02:00:00:00:00:01", "iot"); err != nil {
		t.Fatalf("nil SetDeviceRole: %v", err)
	}
	if _, err := nilStore.ListDevices(ctx, ""); err != nil {
		t.Fatalf("nil ListDevices: %v", err)
	}
	if err := nilStore.ReplaceDevicePolicies(ctx, nil); err != nil {
		t.Fatalf("nil ReplaceDevicePolicies: %v", err)
	}
	if _, err := nilStore.LoadDevicePolicies(ctx); err != nil {
		t.Fatalf("nil LoadDevicePolicies: %v", err)
	}
	if err := nilStore.ReplaceZoneRules(ctx, nil); err != nil {
		t.Fatalf("nil ReplaceZoneRules: %v", err)
	}
	if _, err := nilStore.LoadZoneRules(ctx); err != nil {
		t.Fatalf("nil LoadZoneRules: %v", err)
	}
	if err := nilStore.UpsertSpeedtestsBatch(ctx, nil); err != nil {
		t.Fatalf("nil UpsertSpeedtestsBatch: %v", err)
	}
	if _, err := nilStore.DeleteSpeedtest(ctx, "x"); err != nil {
		t.Fatalf("nil DeleteSpeedtest: %v", err)
	}
	if _, err := nilStore.ListSpeedtests(ctx, 10); err != nil {
		t.Fatalf("nil ListSpeedtests: %v", err)
	}
	if err := nilStore.SetKVRaw(ctx, "k", "{}", 0); err != nil {
		t.Fatalf("nil SetKVRaw: %v", err)
	}
	if _, ok, err := nilStore.GetKVRaw(ctx, "k"); err != nil || ok {
		t.Fatalf("nil GetKVRaw: ok=%v err=%v", ok, err)
	}
	if _, _, _, err := nilStore.LoadTrafficSeries(ctx, 60, 0); err != nil {
		t.Fatalf("nil LoadTrafficSeries: %v", err)
	}
	if err := nilStore.RecordCollectionGap(ctx, 60, 100, "x"); err != nil {
		t.Fatalf("nil RecordCollectionGap: %v", err)
	}
	if n, err := nilStore.CountCollectionGaps(ctx, 60, 0); err != nil || n != 0 {
		t.Fatalf("nil CountCollectionGaps: n=%d err=%v", n, err)
	}
	if err := nilStore.UpsertWANHealthBatch(ctx, nil); err != nil {
		t.Fatalf("nil UpsertWANHealthBatch: %v", err)
	}
	if _, err := nilStore.LoadWANHealth(ctx, 3600, 0, 10); err != nil {
		t.Fatalf("nil LoadWANHealth: %v", err)
	}
	if err := nilStore.UpsertPortMetricsBatch(ctx, nil); err != nil {
		t.Fatalf("nil UpsertPortMetricsBatch: %v", err)
	}
	if _, err := nilStore.LoadPortMetrics(ctx, 0, 10); err != nil {
		t.Fatalf("nil LoadPortMetrics: %v", err)
	}
	if err := nilStore.UpsertRadioMetricsBatch(ctx, nil); err != nil {
		t.Fatalf("nil UpsertRadioMetricsBatch: %v", err)
	}
	if _, err := nilStore.LoadRadioMetrics(ctx, 0, 10); err != nil {
		t.Fatalf("nil LoadRadioMetrics: %v", err)
	}
	if err := nilStore.UpsertDockerMetricsBatch(ctx, nil); err != nil {
		t.Fatalf("nil UpsertDockerMetricsBatch: %v", err)
	}
	if _, err := nilStore.LoadDockerMetrics(ctx, 0, 10); err != nil {
		t.Fatalf("nil LoadDockerMetrics: %v", err)
	}
	if resp, err := nilStore.QueryClientThroughput(ctx, "02:00:00:00:00:01", "", "1h", time.Now()); err != nil || len(resp.Points) != 0 {
		t.Fatalf("nil QueryClientThroughput: %+v err=%v", resp, err)
	}
	if sp, err := nilStore.QueryRecentClientSparklines(ctx, 10, time.Now()); err != nil || len(sp) != 0 {
		t.Fatalf("nil QueryRecentClientSparklines: %+v err=%v", sp, err)
	}
	nilStore.RunMaintenanceLoop(ctx)
}

func TestConfigQueriesCRUD(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	if !strings.HasSuffix(st.ConfigPath(), "homelab-config.db") || !strings.HasSuffix(st.MetricsPath(), "homelab-metrics.db") {
		t.Fatalf("unexpected paths: %s / %s", st.ConfigPath(), st.MetricsPath())
	}

	// Devices: alias, role, list with & without kind filter
	if err := st.UpsertDevice(ctx, DeviceRecord{
		MAC: "02:00:00:00:01:01", Kind: "lan", Alias: "Workstation", Model: "LabBox",
		Role: "lan", FirstSeen: 100, LastSeen: 200, LastIP: "192.0.2.21",
	}); err != nil {
		t.Fatalf("UpsertDevice: %v", err)
	}
	if err := st.SetDeviceAlias(ctx, "02:00:00:00:01:01", "", "Renamed-Box"); err != nil {
		t.Fatalf("SetDeviceAlias: %v", err)
	}
	if err := st.SetDeviceRole(ctx, "02:00:00:00:01:02", "iot"); err != nil {
		t.Fatalf("SetDeviceRole: %v", err)
	}
	if err := st.SetDeviceAlias(ctx, "02:00:00:00:01:03", "bluetooth", "Sensor-BT"); err != nil {
		t.Fatalf("SetDeviceAlias bt: %v", err)
	}
	// Empty MAC is no-op
	_ = st.SetDeviceAlias(ctx, "", "lan", "ignored")
	_ = st.SetDeviceRole(ctx, "", "iot")

	allDevs, err := st.ListDevices(ctx, "")
	if err != nil || len(allDevs) != 3 {
		t.Fatalf("ListDevices all = %d err=%v", len(allDevs), err)
	}
	btDevs, err := st.ListDevices(ctx, "bluetooth")
	if err != nil || len(btDevs) != 1 || btDevs[0].Alias != "Sensor-BT" {
		t.Fatalf("ListDevices bt = %+v err=%v", btDevs, err)
	}

	// Device policies
	if err := st.ReplaceDevicePolicies(ctx, []PolicyRow{
		{MAC: "02:00:00:00:01:01", Name: "Box", IP: "192.0.2.21", DownMbps: 50, UpMbps: 10, ScheduleEnabled: true, Enabled: true, PayloadJSON: `{"mac":"02:00:00:00:01:01"}`, UpdatedAt: 1000},
		{MAC: "02:00:00:00:01:02", Name: "Cam", IP: "192.0.2.22", DownMbps: 10, UpMbps: 5, PayloadJSON: `{"mac":"02:00:00:00:01:02"}`, UpdatedAt: 1001},
	}); err != nil {
		t.Fatalf("ReplaceDevicePolicies: %v", err)
	}
	pols, err := st.LoadDevicePolicies(ctx)
	if err != nil || len(pols) != 2 {
		t.Fatalf("LoadDevicePolicies = %v err=%v", pols, err)
	}

	// Zone rules
	if err := st.ReplaceZoneRules(ctx, []ZoneRuleRow{
		{ID: "z2", SrcZone: "iot", DstZone: "vpn", Action: "block", Enabled: true, Builtin: true, SortOrder: 2, PayloadJSON: `{"id":"z2"}`, UpdatedAt: 10},
		{ID: "z1", SrcZone: "iot", DstZone: "internal", Action: "allow", Enabled: false, Builtin: false, SortOrder: 1, PayloadJSON: `{"id":"z1"}`, UpdatedAt: 11},
	}); err != nil {
		t.Fatalf("ReplaceZoneRules: %v", err)
	}
	zrs, err := st.LoadZoneRules(ctx)
	if err != nil || len(zrs) != 2 || zrs[0] != `{"id":"z1"}` {
		t.Fatalf("LoadZoneRules = %v err=%v", zrs, err)
	}

	// Speedtests
	if err := st.UpsertSpeedtestsBatch(ctx, []SpeedtestRow{
		{ID: "", TsMs: 1}, // skipped
		{ID: "st-1", TsMs: 1000, Mode: "auto", Target: "node-a.example", DownMbps: 800, UpMbps: 100, PingMs: 8, JitterMs: 1, PayloadJSON: `{"id":"st-1"}`},
		{ID: "st-2", TsMs: 2000, Mode: "manual", Target: "node-b.example", DownMbps: 900, UpMbps: 120, PingMs: 6, JitterMs: 0.5, PayloadJSON: `{"id":"st-2"}`},
	}); err != nil {
		t.Fatalf("UpsertSpeedtestsBatch: %v", err)
	}
	sts, err := st.ListSpeedtests(ctx, 0) // defaults to 200
	if err != nil || len(sts) != 2 || sts[0] != `{"id":"st-2"}` {
		t.Fatalf("ListSpeedtests = %v err=%v", sts, err)
	}
	delOK, err := st.DeleteSpeedtest(ctx, "st-1")
	if err != nil || !delOK {
		t.Fatalf("DeleteSpeedtest st-1: ok=%v err=%v", delOK, err)
	}
	delMissing, err := st.DeleteSpeedtest(ctx, "no-such-id")
	if err != nil || delMissing {
		t.Fatalf("DeleteSpeedtest missing: ok=%v err=%v", delMissing, err)
	}

	// KV + TTL
	type kvObj struct {
		Name string `json:"name"`
		N    int    `json:"n"`
	}
	if err := st.SetKV(ctx, "cfg.sample", kvObj{Name: "alpha", N: 7}, time.Hour); err != nil {
		t.Fatalf("SetKV: %v", err)
	}
	var gotKV kvObj
	ok, err := st.GetKV(ctx, "cfg.sample", &gotKV)
	if err != nil || !ok || gotKV.Name != "alpha" || gotKV.N != 7 {
		t.Fatalf("GetKV = %+v ok=%v err=%v", gotKV, ok, err)
	}
	// Expired KV
	if err := st.SetKVRaw(ctx, "cfg.expired", `{"name":"old"}`, -10*time.Second); err != nil {
		t.Fatalf("SetKVRaw expired: %v", err)
	}
	if _, ok, err := st.GetKVRaw(ctx, "cfg.expired"); err != nil || ok {
		t.Fatalf("expected expired KV to miss: ok=%v err=%v", ok, err)
	}
	// Missing KV
	if ok, err := st.GetKV(ctx, "cfg.missing", &gotKV); err != nil || ok {
		t.Fatalf("expected missing KV: ok=%v err=%v", ok, err)
	}
	// Invalid JSON in KV
	if err := st.SetKVRaw(ctx, "cfg.badjson", `{bad`, 0); err != nil {
		t.Fatalf("SetKVRaw badjson: %v", err)
	}
	if _, err := st.GetKV(ctx, "cfg.badjson", &gotKV); err == nil {
		t.Fatal("expected unmarshal error on bad json")
	}
	// Unmarshalable value to SetKV
	if err := st.SetKV(ctx, "cfg.ch", make(chan int), 0); err == nil {
		t.Fatal("expected marshal error on chan")
	}

	// Floorplan ClearFloorplanSurveys
	if err := st.InsertFloorplanSurvey(ctx, FloorplanSurveyRow{
		ID: "fp-1", XMm: 1000, YMm: 2000, Band: "5g", MeasuredAt: 100,
	}); err != nil {
		t.Fatalf("InsertFloorplanSurvey: %v", err)
	}
	cleared, err := st.ClearFloorplanSurveys(ctx)
	if err != nil || cleared != 1 {
		t.Fatalf("ClearFloorplanSurveys = %d err=%v", cleared, err)
	}
}

func TestMetricsTrafficThroughputAndSparklines(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	now := time.Date(2026, 6, 15, 14, 30, 0, 0, time.UTC)
	minTs := (now.Unix() / 60) * 60
	hourTs := (now.Unix() / 3600) * 3600
	mac := "02:00:00:00:02:11"

	// Upsert traffic batch with duplicate rows (IPv4 + IPv6 merging), flows, countries.
	err := st.UpsertTrafficBatch(ctx,
		[]ClientTrafficRow{
			{Granularity: GranularityMinute, Ts: minTs - 60, ClientMAC: mac, ClientIP: "192.0.2.30", ProxyDown: 1_500_000, ProxyUp: 300_000, DirectDown: 500_000, DirectUp: 100_000, Conns: 5, TCPConns: 4, UDPConns: 1},
			{Granularity: GranularityMinute, Ts: minTs - 60, ClientMAC: mac, ClientIP: "", ProxyDown: 500_000, PeakDownBps: 500_000, PeakUpBps: 100_000, Conns: 2},
			{Granularity: GranularityMinute, Ts: minTs, ClientIP: "192.0.2.31", DirectDown: 750_000, DirectUp: 250_000, Conns: 3},
			{Granularity: GranularityHour, Ts: hourTs - 3600, ClientMAC: mac, ClientIP: "192.0.2.30", ProxyDown: 10_000_000, DirectUp: 2_000_000, Conns: 40},
		},
		[]TrafficFlowRow{
			{Granularity: GranularityMinute, Ts: minTs - 60, ClientMAC: mac, ClientIP: "192.0.2.30", Domain: "api.example", Proxy: "DIRECT", Rule: "MATCH", IsProxy: false, DownBytes: 1000, UpBytes: 500, Conns: 2},
			{Granularity: GranularityMinute, Ts: minTs - 60, ClientMAC: mac, Domain: "API.EXAMPLE", Proxy: "DIRECT", Rule: "R2", IsProxy: true, Truncated: true, DownBytes: 2000, UpBytes: 300, Conns: 1},
		},
		[]CountryTrafficRow{
			{Granularity: GranularityMinute, Ts: minTs - 60, Country: "us", DirectBytes: 100, ProxyBytes: 200, DownBytes: 250, UpBytes: 50, Conns: 3},
			{Granularity: GranularityMinute, Ts: minTs - 60, Country: "", Conns: 1}, // skipped
		},
	)
	if err != nil {
		t.Fatalf("UpsertTrafficBatch: %v", err)
	}

	// LoadTrafficSeries & LoadTrafficSeriesRange
	cls, fls, cts, err := st.LoadTrafficSeries(ctx, GranularityMinute, minTs-120)
	if err != nil || len(cls) != 2 || len(fls) != 1 || len(cts) != 1 {
		t.Fatalf("LoadTrafficSeries: cls=%d fls=%d cts=%d err=%v", len(cls), len(fls), len(cts), err)
	}
	if fls[0].DownBytes != 3000 || !fls[0].IsProxy || !fls[0].Truncated {
		t.Fatalf("expected merged flow row, got %+v", fls[0])
	}
	clsR, _, _, err := st.LoadTrafficSeriesRange(ctx, GranularityMinute, minTs-120, minTs)
	if err != nil || len(clsR) != 1 {
		t.Fatalf("LoadTrafficSeriesRange: cls=%d err=%v", len(clsR), err)
	}

	// Collection gaps
	if err := st.RecordCollectionGap(ctx, GranularityMinute, minTs-180, "restart"); err != nil {
		t.Fatalf("RecordCollectionGap: %v", err)
	}
	gaps, err := st.CountCollectionGaps(ctx, GranularityMinute, minTs-300)
	if err != nil || gaps != 1 {
		t.Fatalf("CountCollectionGaps = %d err=%v", gaps, err)
	}

	// WAN health
	if err := st.UpsertWANHealthBatch(ctx, []HealthRow{
		{Granularity: GranularityHour, Ts: hourTs - 3600, OnlineSamples: 59, TotalSamples: 60, LatSum: 480, LatCount: 59, PayloadJSON: `{"ok":true}`},
	}); err != nil {
		t.Fatalf("UpsertWANHealthBatch: %v", err)
	}
	wh, err := st.LoadWANHealth(ctx, GranularityHour, hourTs-7200, 0)
	if err != nil || len(wh) != 1 || wh[0].OnlineSamples != 59 {
		t.Fatalf("LoadWANHealth = %+v err=%v", wh, err)
	}

	// Port metrics
	if err := st.UpsertPortMetricsBatch(ctx, []PortMetricRow{
		{PortID: "eth0", Ts: minTs, RxBytes: 1024, TxBytes: 2048, PeakRxMbps: 12.5, PeakTxMbps: 8.2, CRCErrors: 1, CRCDelta: 1},
	}); err != nil {
		t.Fatalf("UpsertPortMetricsBatch: %v", err)
	}
	pm, err := st.LoadPortMetrics(ctx, minTs-60, 0)
	if err != nil || len(pm) != 1 || pm[0].PortID != "eth0" || pm[0].RxBytes != 1024 {
		t.Fatalf("LoadPortMetrics = %+v err=%v", pm, err)
	}

	// Radio metrics
	if err := st.UpsertRadioMetricsBatch(ctx, []RadioMetricRow{
		{Ts: minTs, PayloadJSON: `{"ch":36}`},
	}); err != nil {
		t.Fatalf("UpsertRadioMetricsBatch: %v", err)
	}
	rm, err := st.LoadRadioMetrics(ctx, minTs-60, 0)
	if err != nil || len(rm) != 1 || rm[0].PayloadJSON != `{"ch":36}` {
		t.Fatalf("LoadRadioMetrics = %+v err=%v", rm, err)
	}

	// Docker metrics (with and without nullable rx/tx)
	rxv, txv := int64(5000), int64(3000)
	if err := st.UpsertDockerMetricsBatch(ctx, []DockerMetricRow{
		{ContainerName: "svc-a", TsMs: now.UnixMilli(), CPUPct: 4.2, MemMB: 128.5, RxBytes: &rxv, TxBytes: &txv},
		{ContainerName: "svc-b", TsMs: now.UnixMilli(), CPUPct: 1.0, MemMB: 32.0},
	}); err != nil {
		t.Fatalf("UpsertDockerMetricsBatch: %v", err)
	}
	dm, err := st.LoadDockerMetrics(ctx, now.UnixMilli()-1000, 0)
	if err != nil || len(dm) != 2 || dm[0].RxBytes == nil || *dm[0].RxBytes != 5000 || dm[1].RxBytes != nil {
		t.Fatalf("LoadDockerMetrics = %+v err=%v", dm, err)
	}

	// QueryClientThroughput across every window
	for _, win := range []string{"1h", "6h", "24h", "7d", "30d", "90d", "unknown"} {
		resp, err := st.QueryClientThroughput(ctx, mac, "192.0.2.30", win, now)
		if err != nil || !resp.OK || len(resp.Points) == 0 {
			t.Fatalf("QueryClientThroughput(%s): err=%v len=%d", win, err, len(resp.Points))
		}
	}

	// QueryRecentClientSparklines
	sp, err := st.QueryRecentClientSparklines(ctx, 200, now) // capped to 120
	if err != nil || len(sp) != 2 {
		t.Fatalf("QueryRecentClientSparklines: len=%d err=%v", len(sp), err)
	}
	if len(sp[mac].Rx) != 120 || sp[mac].Rx[118] <= 0 {
		t.Fatalf("unexpected sparkline for %s: len=%d val=%v", mac, len(sp[mac].Rx), sp[mac].Rx[118])
	}

	// RunMaintenanceLoop exits promptly on canceled context
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	st.RunMaintenanceLoop(cctx)
}
