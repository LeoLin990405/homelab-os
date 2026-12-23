package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAutoVacuumActiveOnFreshDB(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	var avCfg, avMet int
	if err := st.config.readDB.QueryRow("PRAGMA auto_vacuum").Scan(&avCfg); err != nil {
		t.Fatalf("read config auto_vacuum: %v", err)
	}
	if err := st.metrics.readDB.QueryRow("PRAGMA auto_vacuum").Scan(&avMet); err != nil {
		t.Fatalf("read metrics auto_vacuum: %v", err)
	}
	if avCfg != 2 || avMet != 2 {
		t.Fatalf("expected auto_vacuum=2 on both DBs, got config=%d metrics=%d", avCfg, avMet)
	}
}

func TestDHCPIPReuseAndSameHourSwapIsolation(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	now := time.Date(2026, 12, 17, 17, 0, 0, 0, time.UTC)
	sharedIP := "192.0.2.88"
	macA := "02:00:00:00:01:01"
	macB := "02:00:00:00:01:02"

	// Device A and Device B use the exact same IP in the same hour AND in the recent 1h window.
	if err := st.UpsertTrafficBatch(ctx, []ClientTrafficRow{
		{Granularity: GranularityMinute, Ts: now.Add(-20 * time.Minute).Unix(), ClientMAC: macA, ClientIP: sharedIP, DirectDown: 30_000, DirectUp: 10_000, Conns: 2},
		{Granularity: GranularityMinute, Ts: now.Add(-10 * time.Minute).Unix(), ClientMAC: macB, ClientIP: sharedIP, DirectDown: 999_000, DirectUp: 200_000, Conns: 9},
		// Same-hour swap in a completed hour (15:00)
		{Granularity: GranularityMinute, Ts: now.Add(-110 * time.Minute).Unix(), ClientMAC: macA, ClientIP: sharedIP, DirectDown: 500_000, DirectUp: 100_000, Conns: 5},
		{Granularity: GranularityMinute, Ts: now.Add(-105 * time.Minute).Unix(), ClientMAC: macB, ClientIP: sharedIP, DirectDown: 800_000, DirectUp: 150_000, Conns: 8},
	}, nil, nil); err != nil {
		t.Fatalf("UpsertTrafficBatch: %v", err)
	}

	// Query A's recent 1h: MUST be 30,000 (NOT 1,029,000!)
	tpA1h, err := st.QueryClientThroughput(ctx, macA, sharedIP, "1h", now)
	if err != nil {
		t.Fatalf("QueryClientThroughput A 1h: %v", err)
	}
	if tpA1h.TotalDownBytes != 30_000 {
		t.Fatalf("DHCP IP reuse leaked B into A: got %d want 30000", tpA1h.TotalDownBytes)
	}

	// Roll up completed hours: A and B MUST remain separate rows in 7d query!
	if _, err := st.Maintain(ctx, now); err != nil {
		t.Fatalf("Maintain: %v", err)
	}
	tpA7d, err := st.QueryClientThroughput(ctx, macA, sharedIP, "7d", now)
	if err != nil {
		t.Fatalf("QueryClientThroughput A 7d: %v", err)
	}
	tpB7d, err := st.QueryClientThroughput(ctx, macB, sharedIP, "7d", now)
	if err != nil {
		t.Fatalf("QueryClientThroughput B 7d: %v", err)
	}
	if tpA7d.TotalDownBytes != 530_000 {
		t.Fatalf("A 7d rollup corrupted: got %d want 530000", tpA7d.TotalDownBytes)
	}
	if tpB7d.TotalDownBytes != 1_799_000 {
		t.Fatalf("B 7d rollup corrupted: got %d want 1799000", tpB7d.TotalDownBytes)
	}
}

func TestDualStackIPv4AndIPv6Merge(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	now := time.Date(2026, 12, 17, 17, 10, 0, 0, time.UTC)
	ts := now.Add(-5 * time.Minute).Truncate(time.Minute).Unix()
	mac := "02:00:00:00:01:03"

	// Same MAC with IPv4 + two temporary IPv6 addresses in the same minute must merge into 1 row.
	if err := st.UpsertTrafficBatch(ctx, []ClientTrafficRow{
		{Granularity: GranularityMinute, Ts: ts, ClientMAC: mac, ClientIP: "192.0.2.119", DirectDown: 1_000_000, Conns: 3},
		{Granularity: GranularityMinute, Ts: ts, ClientMAC: mac, ClientIP: "2001:db8:1::a1", DirectDown: 2_000_000, Conns: 4},
		{Granularity: GranularityMinute, Ts: ts, ClientMAC: mac, ClientIP: "2001:db8:1::b2", ProxyDown: 3_000_000, Conns: 5},
	}, nil, nil); err != nil {
		t.Fatalf("UpsertTrafficBatch: %v", err)
	}

	tp, err := st.QueryClientThroughput(ctx, mac, "192.0.2.119", "1h", now)
	if err != nil {
		t.Fatalf("QueryClientThroughput: %v", err)
	}
	if tp.TotalDownBytes != 6_000_000 {
		t.Fatalf("dual-stack merge mismatch: got %d want 6000000", tp.TotalDownBytes)
	}
}

func TestWatermarkedIdempotentMaintainAndLateArrival(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	now := time.Date(2026, 12, 17, 17, 0, 0, 0, time.UTC)
	h15 := now.Add(-2 * time.Hour).Truncate(time.Hour)
	mac := "02:00:00:00:01:04"

	if err := st.UpsertTrafficBatch(ctx, []ClientTrafficRow{
		{Granularity: GranularityMinute, Ts: h15.Unix(), ClientMAC: mac, ClientIP: "192.0.2.10", DirectDown: 10_000_000},
		{Granularity: GranularityHour, Ts: now.Add(-95 * 24 * time.Hour).Unix(), ClientMAC: mac, ClientIP: "192.0.2.10", DirectDown: 1},
	}, nil, nil); err != nil {
		t.Fatalf("UpsertTrafficBatch: %v", err)
	}

	rep1, err := st.Maintain(ctx, now)
	if err != nil {
		t.Fatalf("Maintain #1: %v", err)
	}
	if rep1.RolledUpHours != 1 || rep1.DeletedRows < 1 {
		t.Fatalf("expected 1 rolled hour + pruned ancient row, got %+v", rep1)
	}

	// Second Maintain with no new data MUST roll up 0 hours (zero wasted NVMe writes!)
	rep2, err := st.Maintain(ctx, now)
	if err != nil {
		t.Fatalf("Maintain #2: %v", err)
	}
	if rep2.RolledUpHours != 0 {
		t.Fatalf("expected 0 rolled hours on idempotent rerun, got %+v", rep2)
	}

	// Late-arriving minute in h15 rewinds watermark and re-aggregates accurately.
	if err := st.UpsertTrafficBatch(ctx, []ClientTrafficRow{
		{Granularity: GranularityMinute, Ts: h15.Add(time.Minute).Unix(), ClientMAC: mac, ClientIP: "192.0.2.10", DirectDown: 5_000_000},
	}, nil, nil); err != nil {
		t.Fatalf("late UpsertTrafficBatch: %v", err)
	}
	rep3, err := st.Maintain(ctx, now)
	if err != nil {
		t.Fatalf("Maintain #3: %v", err)
	}
	if rep3.RolledUpHours != 1 {
		t.Fatalf("expected late minute to re-rollup 1 hour, got %+v", rep3)
	}
	tp, err := st.QueryClientThroughput(ctx, mac, "", "7d", now)
	if err != nil {
		t.Fatalf("QueryClientThroughput: %v", err)
	}
	if tp.TotalDownBytes != 15_000_000 {
		t.Fatalf("late-arrival rollup mismatch: got %d want 15000000", tp.TotalDownBytes)
	}
}

func TestHighCardinalityTop50TruncationAndIPFold(t *testing.T) {
	if got := NormalizeFlowHost("198.51.100.36"); got != "198.51.100.0/24" {
		t.Fatalf("expected IPv4 /24 fold, got %s", got)
	}
	if got := NormalizeFlowHost("2001:db8:8e00:505:8000:0:b00:18"); got != "2001:db8:8e00::/48" {
		t.Fatalf("expected IPv6 /48 fold, got %s", got)
	}

	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	now := time.Date(2026, 12, 17, 17, 0, 0, 0, time.UTC)
	h15 := now.Add(-2 * time.Hour).Truncate(time.Hour).Unix()
	mac := "02:00:00:00:01:05"

	flows := make([]TrafficFlowRow, 0, 75)
	for i := 1; i <= 75; i++ {
		flows = append(flows, TrafficFlowRow{
			Granularity: GranularityMinute,
			Ts:          h15,
			ClientMAC:   mac,
			ClientIP:    "192.0.2.20",
			Domain:      fmt.Sprintf("sub-%03d.example.com", i),
			Proxy:       "DIRECT",
			DownBytes:   uint64(i * 1000),
			Conns:       1,
		})
	}
	if err := st.UpsertTrafficBatch(ctx, nil, flows, []CountryTrafficRow{
		{Granularity: GranularityMinute, Ts: h15, Country: "CN", DirectBytes: 1000, DownBytes: 700, UpBytes: 300, Conns: 5},
	}); err != nil {
		t.Fatalf("UpsertTrafficBatch: %v", err)
	}

	if _, err := st.Maintain(ctx, now); err != nil {
		t.Fatalf("Maintain: %v", err)
	}

	var count, truncCount int
	if err := st.metrics.readDB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(truncated), 0) FROM traffic_flow_agg WHERE granularity = 3600`).Scan(&count, &truncCount); err != nil {
		t.Fatalf("query hourly flow count: %v", err)
	}
	// 50 top domains + 1 "(other)" tail row = 51
	if count != 51 || truncCount != 1 {
		t.Fatalf("expected 51 hourly rows with 1 truncated (other), got count=%d trunc=%d", count, truncCount)
	}
	var cDown, cUp int64
	if err := st.metrics.readDB.QueryRow(`SELECT down_bytes, up_bytes FROM dst_country_agg WHERE granularity = 3600 AND country = 'CN'`).Scan(&cDown, &cUp); err != nil {
		t.Fatalf("query hourly country down/up: %v", err)
	}
	if cDown != 700 || cUp != 300 {
		t.Fatalf("expected hourly country down=700 up=300, got down=%d up=%d", cDown, cUp)
	}
}

func TestMetricsCorruptionAutoRecoveryPreservesConfig(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open #1: %v", err)
	}
	ctx := context.Background()
	if err := st.UpsertDevice(ctx, DeviceRecord{MAC: "02:00:00:00:01:06", Alias: "Protected Device"}); err != nil {
		t.Fatalf("UpsertDevice: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Corrupt homelab-metrics.db with random garbage bytes
	metPath := filepath.Join(dir, MetricsDBFilename)
	if err := os.WriteFile(metPath, []byte("THIS IS NOT A VALID SQLITE DATABASE FILE AT ALL!!!"), 0o644); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}

	st2, err := Open(dir)
	if err != nil {
		t.Fatalf("Open #2 after corruption failed: %v", err)
	}
	defer st2.Close()

	stats := st2.Stats(ctx)
	if !stats.RecoveredCorruption {
		t.Fatalf("expected RecoveredCorruption=true")
	}
	devs, err := st2.ListDevices(ctx, "lan")
	if err != nil || len(devs) != 1 || devs[0].Alias != "Protected Device" {
		t.Fatalf("config DB must survive metrics corruption: %+v err=%v", devs, err)
	}
	evs, err := st2.QueryEvents(ctx, "system", MetricsDBFilename, 0, 10)
	if err != nil || len(evs) == 0 {
		t.Fatalf("expected system recovery event, got %+v err=%v", evs, err)
	}
	// Verify corrupt file was rotated
	entries, _ := os.ReadDir(dir)
	foundCorrupt := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), MetricsDBFilename+".corrupt-") {
			foundCorrupt = true
		}
	}
	if !foundCorrupt {
		t.Fatalf("expected rotated .corrupt-* snapshot in %s", dir)
	}
}

func TestDowngradeProtectionAndEventDeduplication(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	ctx := context.Background()

	// Duplicate events must collapse via dedup_key + INSERT OR IGNORE
	ev := EventRow{
		Ts:          1797495000,
		TsMs:        1797495000000,
		Category:    "client",
		Kind:        "roam",
		EntityID:    "02:00:00:00:01:07",
		Summary:     "roam test",
		PayloadJSON: `{"kind":"roam"}`,
	}
	if err := st.InsertEventsBatch(ctx, []EventRow{ev, ev}); err != nil {
		t.Fatalf("InsertEventsBatch #1: %v", err)
	}
	if err := st.InsertEventsBatch(ctx, []EventRow{ev}); err != nil {
		t.Fatalf("InsertEventsBatch #2: %v", err)
	}
	gotEvs, err := st.QueryEvents(ctx, "client", "02:00:00:00:01:07", 0, 10)
	if err != nil || len(gotEvs) != 1 {
		t.Fatalf("expected 1 deduplicated event, got %d err=%v", len(gotEvs), err)
	}

	// Simulate newer binary writing schema version 99 -> current binary must refuse
	if _, err := st.config.writeDB.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatalf("bump user_version: %v", err)
	}
	_ = st.Close()

	_, err = Open(dir)
	if !errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("expected ErrSchemaTooNew on downgrade, got %v", err)
	}
}

func TestLocalTimezoneMidnightAlignmentAndConcurrentMaintain(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	cst := time.FixedZone("Asia/Shanghai", 8*3600)
	now := time.Date(2026, 12, 17, 17, 0, 0, 0, cst)
	ctx := context.Background()
	mac := "02:00:00:00:01:08"

	// Put traffic at 01:00 CST (17:00 UTC previous day) — MUST fall into Dec 17 local bucket, NOT Dec 16!
	ts01CST := time.Date(2026, 12, 17, 1, 0, 0, 0, cst).Unix()
	if err := st.UpsertTrafficBatch(ctx, []ClientTrafficRow{
		{Granularity: GranularityHour, Ts: ts01CST, ClientMAC: mac, ClientIP: "192.0.2.50", DirectDown: 4_000_000},
	}, nil, nil); err != nil {
		t.Fatalf("UpsertTrafficBatch: %v", err)
	}
	tp30d, err := st.QueryClientThroughput(ctx, mac, "", "30d", now)
	if err != nil {
		t.Fatalf("QueryClientThroughput 30d: %v", err)
	}
	last := tp30d.Points[len(tp30d.Points)-1]
	if last.Label != "12-17" || last.DownBytes != 4_000_000 {
		t.Fatalf("expected 01:00 CST traffic in 12-17 local day bucket, got label=%s bytes=%d", last.Label, last.DownBytes)
	}

	// Concurrent reads + writes + Maintain under -race
	var wg sync.WaitGroup
	errCh := make(chan error, 30)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				if err := st.UpsertTrafficBatch(ctx, []ClientTrafficRow{
					{Granularity: GranularityMinute, Ts: now.Add(-time.Duration(id*5+j) * time.Minute).Truncate(time.Minute).Unix(), ClientMAC: mac, DirectDown: 1000},
				}, nil, nil); err != nil {
					errCh <- err
					return
				}
				if _, err := st.QueryClientThroughput(ctx, mac, "", "1h", now); err != nil {
					errCh <- err
					return
				}
			}
		}(i)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 3; i++ {
			if _, err := st.Maintain(ctx, now); err != nil {
				errCh <- err
				return
			}
		}
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent error: %v", err)
	}
}

func TestMetricsV1ToV2MigrationPreservesRows(t *testing.T) {
	dir := t.TempDir()
	metPath := filepath.Join(dir, "homelab-metrics.db")
	// Bootstrap a genuine v1 metrics database (only migration 1 applied, no down_bytes/up_bytes).
	h1, err := openHandle(metPath, false, metricsMigrations[:1], 1)
	if err != nil {
		t.Fatalf("open v1 handle: %v", err)
	}
	if _, err := h1.writeDB.Exec(`INSERT INTO dst_country_agg(granularity, ts, country, direct_bytes, proxy_bytes, conns) VALUES(3600, 1700000000, 'US', 100, 400, 9)`); err != nil {
		t.Fatalf("insert v1 row: %v", err)
	}
	_ = h1.close()

	// Reopen with current Store (schema v2) and confirm existing row survives with defaults.
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen upgraded v2 store: %v", err)
	}
	defer st.Close()

	var direct, proxy, down, up int64
	var conns int
	if err := st.metrics.readDB.QueryRow(`SELECT direct_bytes, proxy_bytes, down_bytes, up_bytes, conns FROM dst_country_agg WHERE country = 'US'`).Scan(&direct, &proxy, &down, &up, &conns); err != nil {
		t.Fatalf("read migrated row: %v", err)
	}
	if direct != 100 || proxy != 400 || down != 0 || up != 0 || conns != 9 {
		t.Fatalf("unexpected migrated row: direct=%d proxy=%d down=%d up=%d conns=%d", direct, proxy, down, up, conns)
	}
	if err := st.UpsertTrafficBatch(context.Background(), nil, nil, []CountryTrafficRow{
		{Granularity: GranularityMinute, Ts: 1700003600, Country: "JP", ProxyBytes: 800, DownBytes: 600, UpBytes: 200, Conns: 4},
	}); err != nil {
		t.Fatalf("upsert v2 row after migration: %v", err)
	}
}

func TestConfigV1ToV2FloorplanSurveysMigrationAndCRUD(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ConfigDBFilename)
	h1, err := openHandle(cfgPath, true, configMigrations[:1], 1)
	if err != nil {
		t.Fatalf("open v1 config handle: %v", err)
	}
	if _, err := h1.writeDB.Exec(`INSERT INTO settings_kv(key, value_json, updated_at) VALUES('test.k', '"v"', 1700000000)`); err != nil {
		t.Fatalf("seed v1 setting: %v", err)
	}
	_ = h1.close()

	st, err := Open(dir)
	if err != nil {
		t.Fatalf("open upgraded v2 config store: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	row := FloorplanSurveyRow{
		ID:          "sv_1",
		XMm:         5200,
		YMm:         7100,
		Band:        "5g",
		UplinkNode:  "ap-main",
		Ifname:      "wl0",
		SSID:        "LabWiFi (5G)",
		RSSIDbm:     -52,
		NoiseDbm:    -96,
		SNRDb:       44,
		TxPowerDbm:  31,
		ClientMAC:   "02:00:00:00:01:07",
		ClientName:  "Test Phone",
		SamplesJSON: "[-51,-52,-53]",
		APXMm:       3580,
		APYMm:       9650,
		MeasuredAt:  1700001000,
	}
	if err := st.InsertFloorplanSurvey(ctx, row); err != nil {
		t.Fatalf("insert survey: %v", err)
	}
	list, err := st.ListFloorplanSurveys(ctx)
	if err != nil || len(list) != 1 || list[0].RSSIDbm != -52 || list[0].Stale {
		t.Fatalf("unexpected surveys list: err=%v list=%+v", err, list)
	}
	if n, err := st.MarkFloorplanSurveysStale(ctx); err != nil || n != 1 {
		t.Fatalf("mark stale failed: n=%d err=%v", n, err)
	}
	list, _ = st.ListFloorplanSurveys(ctx)
	if len(list) != 1 || !list[0].Stale {
		t.Fatalf("expected stale=true, got %+v", list)
	}
	if n, err := st.DeleteFloorplanSurvey(ctx, "sv_1"); err != nil || n != 1 {
		t.Fatalf("delete survey failed: n=%d err=%v", n, err)
	}
	if list, _ := st.ListFloorplanSurveys(ctx); len(list) != 0 {
		t.Fatalf("expected empty surveys after delete, got %+v", list)
	}
}
