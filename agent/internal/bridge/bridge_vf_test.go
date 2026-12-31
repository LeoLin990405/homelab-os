package bridge

import (
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"homelab-agent/internal/traffic"
	_ "modernc.org/sqlite"
)

func TestVF_CorruptPolicyJSONDoesNotWipeSQLite(t *testing.T) {
	dir := t.TempDir()
	db := InitStore(dir)
	if db == nil {
		t.Fatal("InitStore returned nil")
	}
	defer CloseStore(db)

	h := Host{DataDir: dir, DB: db}
	// Seed valid policies & zone rules first.
	SyncPolicy6JSON(h,
		[]byte(`{"antiRandomMac":true,"devices":{"02:00:00:00:01:01":{"name":"NAS","ip":"192.0.2.10","downMbps":500,"upMbps":200,"enabled":true}}}`),
		[]byte(`{"rules":[{"id":"r1","srcZone":"iot","dstZone":"lan","action":"block","enabled":true}]}`),
	)

	// Counterexample from Quint v1: corrupt / empty / null JSON payloads MUST NOT wipe SQLite!
	SyncPolicy6JSON(h, []byte(`{corrupt`), []byte(`{corrupt`))
	SyncPolicy6JSON(h, nil, []byte(`null`))
	SyncPolicy6JSON(h, []byte(`null`), []byte{})

	ctx := context.Background()
	st := db.Stats(ctx)
	if st.TableCounts["device_policies"] != 1 {
		t.Fatalf("corrupt SyncPolicy6JSON wiped persisted device_policies: got count=%d, want 1", st.TableCounts["device_policies"])
	}
	if st.TableCounts["zone_firewall_rules"] != 1 {
		t.Fatalf("corrupt SyncPolicy6JSON wiped persisted zone_firewall_rules: got count=%d, want 1", st.TableCounts["zone_firewall_rules"])
	}
	var antiRand bool
	if ok, err := db.GetKV(ctx, "policy6:anti_random_mac", &antiRand); err != nil || !ok || !antiRand {
		t.Fatalf("corrupt SyncPolicy6JSON reset anti_random_mac: ok=%v val=%v err=%v", ok, antiRand, err)
	}
}

func TestVF_MigrateLegacyDoesNotMarkDoneOnMetricsWriteFailure(t *testing.T) {
	dir := t.TempDir()
	db := InitStore(dir)
	if db == nil {
		t.Fatal("InitStore returned nil")
	}
	defer CloseStore(db)

	now := time.Now()
	hourlyDir := filepath.Join(dir, "traffic-hourly")
	if err := os.MkdirAll(hourlyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dayStr := now.Add(-24 * time.Hour).Format("2006-01-02")
	hrTs := now.Add(-24 * time.Hour).Truncate(time.Hour).Unix()
	f, err := os.Create(filepath.Join(hourlyDir, dayStr+".json.gz"))
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	_ = json.NewEncoder(gz).Encode(map[string]any{
		"date": dayStr,
		"hours": []traffic.HourlyTrafficRollup{{
			HourUnix: hrTs,
			Clients:  map[string]traffic.HourlyClientRollup{"02:00:00:00:01:09": {ProxyDown: 42424, Conns: 3}},
		}},
	})
	_ = gz.Close()
	_ = f.Close()

	// Inject a real SQLite metrics-DB write error via an ABORT trigger on traffic_client_series
	// while homelab-config.db (KV store) stays completely healthy and writable!
	rawMetrics, err := sql.Open("sqlite", filepath.Join(dir, "homelab-metrics.db"))
	if err != nil {
		t.Fatalf("open raw metrics db: %v", err)
	}
	if _, err := rawMetrics.Exec(`CREATE TRIGGER vf_fail_write BEFORE INSERT ON client_traffic_series BEGIN SELECT RAISE(ABORT, 'injected write failure'); END;`); err != nil {
		_ = rawMetrics.Close()
		t.Fatalf("create fault trigger: %v", err)
	}

	MigrateLegacyNow(context.Background(), Host{DataDir: dir, DB: db})

	var done bool
	if ok, _ := db.GetKV(context.Background(), "migration:legacy_v2_done", &done); ok && done {
		_ = rawMetrics.Close()
		t.Fatal("legacy_v2_done was marked true despite metrics DB write failure")
	}
	var lastDay string
	if ok, _ := db.GetKV(context.Background(), "migration:last_hourly_day_v2", &lastDay); ok && lastDay == dayStr {
		_ = rawMetrics.Close()
		t.Fatalf("last_hourly_day_v2 advanced to %q despite metrics DB write failure", lastDay)
	}

	// Remove fault trigger and verify recovery retry succeeds, imports data, and sets legacy_v2_done=true!
	if _, err := rawMetrics.Exec(`DROP TRIGGER vf_fail_write;`); err != nil {
		_ = rawMetrics.Close()
		t.Fatalf("drop fault trigger: %v", err)
	}
	_ = rawMetrics.Close()

	MigrateLegacyNow(context.Background(), Host{DataDir: dir, DB: db})
	rollups, err := LoadHourlyRollups(context.Background(), db, hrTs-3600, hrTs+3600)
	if err != nil || len(rollups) != 1 || rollups[0].ProxyDown != 42424 {
		t.Fatalf("expected recovery migration to import hourly rollup, got %+v err=%v", rollups, err)
	}
	if ok, _ := db.GetKV(context.Background(), "migration:legacy_v2_done", &done); !ok || !done {
		t.Fatalf("expected legacy_v2_done=true after clean recovery retry, ok=%v done=%v", ok, done)
	}
}
