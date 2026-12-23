package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"homelab-agent/internal/insights"
)

func TestQueryHARecorderPresenceAndRoomMapping(t *testing.T) {
	dir := t.TempDir()
	storageDir := filepath.Join(dir, ".storage")
	if err := os.MkdirAll(storageDir, 0o755); err != nil {
		t.Fatal(err)
	}
	devReg := `{
		"data": {
			"devices": [
				{"identifiers": [["xiaomi_home", "cn_blt_3_test01"]], "name": "Presence Sensor A", "area_id": "area_room_a", "model": "xiaomi.sensor_occupy.03"},
				{"identifiers": [["xiaomi_home", "cn_blt_3_test02"]], "name": "Room-B Sensor", "area_id": "area_room_b", "model": "xiaomi.sensor_occupy.03"},
				{"identifiers": [["xiaomi_home", "cn_blt_3_test03"]], "name": "Room-C Sensor", "area_id": "area_room_c", "model": "xiaomi.sensor_occupy.03"},
				{"identifiers": [["xiaomi_home", "cn_blt_3_test04"]], "name": "Room-D Sensor", "area_id": "area_room_d", "model": "xiaomi.sensor_occupy.03"}
			]
		}
	}`
	areaReg := `{
		"data": {
			"areas": [
				{"area_id": "area_room_a", "name": "Room-A-Annex"},
				{"area_id": "area_room_b", "name": "Room-B"},
				{"area_id": "area_room_c", "name": "Room-C"},
				{"area_id": "area_room_d", "name": "Room-D"}
			]
		}
	}`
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
			(1, 'binary_sensor.xiaomi_cn_blt_3_test01_03_occupancy_status_p_2_1078'),
			(2, 'sensor.xiaomi_cn_blt_3_test01_03_illumination_p_2_1005'),
			(3, 'sensor.xiaomi_cn_blt_3_test01_03_battery_level_p_3_1003'),
			(4, 'binary_sensor.xiaomi_cn_blt_3_test02_03_occupancy_status_p_2_1078'),
			(5, 'binary_sensor.xiaomi_cn_blt_3_test03_03_occupancy_status_p_2_1078'),
			(6, 'sensor.xiaomi_cn_blt_3_test03_03_battery_level_p_3_1003'),
			(7, 'binary_sensor.xiaomi_cn_blt_3_test04_03_occupancy_status_p_2_1078');
		INSERT INTO states VALUES
			(10, 1, 'off', 1700000100.0, 1700000100.0),
			(11, 1, 'on', NULL, 1700000250.4),
			(12, 2, '17', NULL, 1700000250.0),
			(13, 3, '81', NULL, 1700000200.0),
			(14, 4, 'off', 1700000120.0, 1700000220.0),
			(15, 5, 'off', NULL, 1700000180.0),
			(16, 6, '33', NULL, 1700000180.0),
			(17, 7, 'on', 1700000260.0, 1700000260.0);
	`)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	installTestSite(t)
	res := insights.QueryHARecorderPresence(context.Background(), dbPath, storageDir, activeSite())
	if !res.OK || len(res.Sensors) != 4 {
		t.Fatalf("expected 4 sensors, got %+v", res)
	}
	// Ordered: room-a, room-b, room-c, room-d
	if res.Sensors[0].RoomID != "room-a" || !res.Sensors[0].Occupied || res.Sensors[0].ChangedAt != 1700000250 ||
		res.Sensors[0].Lux == nil || *res.Sensors[0].Lux != 17 || res.Sensors[0].BatteryPct == nil || *res.Sensors[0].BatteryPct != 81 {
		t.Fatalf("unexpected room-a sensor: %+v", res.Sensors[0])
	}
	if res.Sensors[1].RoomID != "room-b" || res.Sensors[1].Occupied {
		t.Fatalf("unexpected room-b sensor: %+v", res.Sensors[1])
	}
	if res.Sensors[2].RoomID != "room-c" || res.Sensors[2].BatteryPct == nil || *res.Sensors[2].BatteryPct != 33 {
		t.Fatalf("unexpected room-c sensor: %+v", res.Sensors[2])
	}
	if res.Sensors[3].RoomID != "room-d" || !res.Sensors[3].Occupied {
		t.Fatalf("unexpected room-d sensor: %+v", res.Sensors[3])
	}
}
