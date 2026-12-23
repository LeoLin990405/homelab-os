package insights

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"homelab-agent/internal/config"
)

func TestClassifyAppCategory(t *testing.T) {
	site := &config.SiteConfig{
		PrivateDomains: []string{"lab.example.test"},
	}
	site.Normalize()

	cases := map[string]string{
		"api.openai.com":                    "ai",
		"claude.ai:443":                     "ai",
		"generativelanguage.googleapis.com": "ai",
		"rr3---sn-test.googlevideo.com.":    "streaming",
		"raw.githubusercontent.com":         "dev",
		"gateway.icloud.com":                "apple",
		"szshort.weixin.qq.com":             "social",
		"console.lab.example.test":          "homelab",
		"io.mi.com":                         "smart",
		"cache1.steamcontent.com":           "gaming",
		"random-unknown-host.example":       "other",
		"":                                  "other",
	}
	for host, want := range cases {
		if got := ClassifyAppCategory(host, site); got != want {
			t.Errorf("ClassifyAppCategory(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestAppInsightsAggregator(t *testing.T) {
	site := config.Default()
	order := []int64{1000, 4600}
	labels := map[int64]string{1000: "10:00", 4600: "11:00"}
	agg := NewAppInsightsAggregator(order, labels, site)
	agg.AddDomain(1000, "api.openai.com", 4000, 1000, 5, "ProxyA", "AI", true)
	agg.AddDomain(1000, "rr1.googlevideo.com", 9000, 500, 2, "ProxyB", "Video", true)
	agg.AddDomain(4600, "api.openai.com", 1000, 500, 1, "ProxyA", "AI", false)
	agg.AddClientDomain("192.0.2.10", "02:00:00:00:00:01", "api.openai.com", 5000, 1500, 6, true)
	agg.AddClientDomain("192.0.2.20", "02:00:00:00:00:02", "rr1.googlevideo.com", 9000, 500, 2, true)

	out := agg.Build(order, map[string]string{
		"192.0.2.10": "Workstation",
		"192.0.2.20": "Tablet",
	})
	if len(out.Categories) != 2 {
		t.Fatalf("got %d categories, want 2", len(out.Categories))
	}
	if out.Categories[0].ID != "streaming" || out.Categories[0].Total != 9500 {
		t.Fatalf("top category = %+v, want streaming 9500", out.Categories[0])
	}
	if out.Categories[1].ID != "ai" || out.Categories[1].ProxyBytes != 5000 || out.Categories[1].DirectBytes != 1500 {
		t.Fatalf("ai category = %+v", out.Categories[1])
	}
	if len(out.Categories[1].TopClients) != 1 || out.Categories[1].TopClients[0].Label != "Workstation" {
		t.Fatalf("ai top clients = %+v", out.Categories[1].TopClients)
	}
	if out.Timeline[0].ByCategory["ai"] != 5000 || out.Timeline[0].ByCategory["streaming"] != 9500 {
		t.Fatalf("timeline[0] = %+v", out.Timeline[0])
	}
	if out.Timeline[1].ByCategory["ai"] != 1500 {
		t.Fatalf("timeline[1] = %+v", out.Timeline[1])
	}
}

func TestNormalizeDIDAndQueryHARecorderPresence(t *testing.T) {
	if got := NormalizeDIDFromEntitySlug("blt_3_abc123"); got != "blt.3.abc123" {
		t.Fatalf("NormalizeDIDFromEntitySlug = %q", got)
	}
	dir := t.TempDir()
	storageDir := filepath.Join(dir, ".storage")
	if err := os.MkdirAll(storageDir, 0o755); err != nil {
		t.Fatal(err)
	}
	devReg := `{"data":{"devices":[
		{"identifiers":[["xiaomi_home","cn_blt_3_sensor001"]],"name":"Hall Sensor","area_id":"area_hall","model":"sensor.v1"},
		{"identifiers":[["xiaomi_home","cn_blt_3_sensor002"]],"name":"Study Sensor","area_id":"area_study","model":"sensor.v1"}
	]}}`
	areaReg := `{"data":{"areas":[
		{"area_id":"area_hall","name":"Hall"},
		{"area_id":"area_study","name":"Study"}
	]}}`
	if err := os.WriteFile(filepath.Join(storageDir, "core.device_registry"), []byte(devReg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(storageDir, "core.area_registry"), []byte(areaReg), 0o644); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(dir, "home-assistant_v2.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE states_meta (metadata_id INTEGER PRIMARY KEY, entity_id TEXT);
		CREATE TABLE states (state_id INTEGER PRIMARY KEY, metadata_id INTEGER, state TEXT, last_changed_ts REAL, last_updated_ts REAL);
		INSERT INTO states_meta VALUES
			(1, 'binary_sensor.xiaomi_cn_blt_3_sensor001_01_occupancy_status_p_2_1'),
			(2, 'sensor.xiaomi_cn_blt_3_sensor001_01_illumination_p_2_2'),
			(3, 'sensor.xiaomi_cn_blt_3_sensor001_01_battery_level_p_3_3'),
			(4, 'binary_sensor.xiaomi_cn_blt_3_sensor002_01_occupancy_status_p_2_1');
		INSERT INTO states VALUES
			(10, 1, 'on', 1700000250.0, 1700000250.0),
			(11, 2, '24', NULL, 1700000250.0),
			(12, 3, '88', NULL, 1700000200.0),
			(13, 4, 'off', 1700000100.0, 1700000150.0);
	`)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	site := &config.SiteConfig{
		RoomPresence: map[string]config.RoomMapping{
			"Hall":  {RoomID: "hall", RoomName: "Hall", Order: 1},
			"Study": {RoomID: "study", RoomName: "Study", Order: 2},
		},
	}
	site.Normalize()

	res := QueryHARecorderPresence(context.Background(), dbPath, storageDir, site)
	if !res.OK || len(res.Sensors) != 2 {
		t.Fatalf("unexpected presence response: %+v", res)
	}
	if res.Sensors[0].RoomID != "hall" || !res.Sensors[0].Occupied || res.Sensors[0].Lux == nil || *res.Sensors[0].Lux != 24 || res.Sensors[0].BatteryPct == nil || *res.Sensors[0].BatteryPct != 88 {
		t.Fatalf("unexpected first sensor: %+v", res.Sensors[0])
	}
	if res.Sensors[1].RoomID != "study" || res.Sensors[1].Occupied {
		t.Fatalf("unexpected second sensor: %+v", res.Sensors[1])
	}
}
