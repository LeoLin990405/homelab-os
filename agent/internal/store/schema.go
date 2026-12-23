package store

import (
	"database/sql"
	"fmt"
	"time"
)

type migration struct {
	version int
	name    string
	ddl     []string
}

var configTableNames = []string{
	"devices",
	"device_policies",
	"zone_firewall_rules",
	"speedtests",
	"settings_kv",
	"floorplan_surveys",
}

var metricsTableNames = []string{
	"client_traffic_series",
	"traffic_flow_agg",
	"dst_country_agg",
	"collection_gaps",
	"wan_health_series",
	"port_metrics",
	"radio_metrics",
	"docker_metrics",
	"events",
}

// configMigrations govern homelab-config.db (synchronous=FULL, standard rowid tables).
var configMigrations = []migration{
	{
		version: 1,
		name:    "001_config_initial",
		ddl: []string{
			// 1. Unified Device Registry (indexed by canonical uppercase MAC).
			// Note: per AGENTS.md, aliases.json & client-models.json stay synced as portable truth.
			`CREATE TABLE IF NOT EXISTS devices (
				mac TEXT PRIMARY KEY,
				kind TEXT NOT NULL DEFAULT 'lan',
				alias TEXT NOT NULL DEFAULT '',
				model TEXT NOT NULL DEFAULT '',
				role TEXT NOT NULL DEFAULT '',
				first_seen INTEGER NOT NULL DEFAULT 0,
				last_seen INTEGER NOT NULL DEFAULT 0,
				last_ip TEXT NOT NULL DEFAULT '',
				last_uplink TEXT NOT NULL DEFAULT '',
				last_ssid TEXT NOT NULL DEFAULT '',
				last_band TEXT NOT NULL DEFAULT '',
				meta_json TEXT NOT NULL DEFAULT '',
				updated_at INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE INDEX IF NOT EXISTS idx_devices_kind ON devices(kind)`,
			`CREATE INDEX IF NOT EXISTS idx_devices_last_ip ON devices(last_ip)`,

			// 2. Per-Device Rate Limit / Schedule / Quota / Override Policies
			`CREATE TABLE IF NOT EXISTS device_policies (
				mac TEXT PRIMARY KEY,
				name TEXT NOT NULL DEFAULT '',
				ip TEXT NOT NULL DEFAULT '',
				down_mbps INTEGER NOT NULL DEFAULT 0,
				up_mbps INTEGER NOT NULL DEFAULT 0,
				schedule_enabled INTEGER NOT NULL DEFAULT 0,
				daily_quota_gb REAL NOT NULL DEFAULT 0,
				override_until INTEGER NOT NULL DEFAULT 0,
				enabled INTEGER NOT NULL DEFAULT 0,
				payload_json TEXT NOT NULL,
				updated_at INTEGER NOT NULL DEFAULT 0
			)`,

			// 3. Zone-Based Firewall Rules
			`CREATE TABLE IF NOT EXISTS zone_firewall_rules (
				id TEXT PRIMARY KEY,
				src_zone TEXT NOT NULL,
				dst_zone TEXT NOT NULL,
				action TEXT NOT NULL,
				enabled INTEGER NOT NULL DEFAULT 1,
				builtin INTEGER NOT NULL DEFAULT 0,
				sort_order INTEGER NOT NULL DEFAULT 0,
				payload_json TEXT NOT NULL,
				updated_at INTEGER NOT NULL DEFAULT 0
			)`,

			// 4. Speedtest History (replaces speed-history.json + duplicate speedtest.json)
			`CREATE TABLE IF NOT EXISTS speedtests (
				id TEXT PRIMARY KEY,
				ts_ms INTEGER NOT NULL,
				mode TEXT NOT NULL DEFAULT 'wan',
				target TEXT NOT NULL DEFAULT '',
				down_mbps REAL NOT NULL DEFAULT 0,
				up_mbps REAL NOT NULL DEFAULT 0,
				ping_ms REAL NOT NULL DEFAULT 0,
				jitter_ms REAL NOT NULL DEFAULT 0,
				payload_json TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS idx_speedtests_ts ON speedtests(ts_ms DESC)`,

			// 5. Namespaced Settings & TTL Caches KV Store (extensibility slot for future modules)
			`CREATE TABLE IF NOT EXISTS settings_kv (
				key TEXT PRIMARY KEY,
				value_json TEXT NOT NULL,
				updated_at INTEGER NOT NULL DEFAULT 0,
				expires_at INTEGER
			)`,
			`CREATE INDEX IF NOT EXISTS idx_settings_exp ON settings_kv(expires_at) WHERE expires_at IS NOT NULL`,
		},
	},
	{
		version: 2,
		name:    "002_floorplan_surveys",
		ddl: []string{
			// 6. Walk-Test RF calibration survey samples (immutable ground truth, synchronous=FULL)
			`CREATE TABLE IF NOT EXISTS floorplan_surveys (
				id TEXT PRIMARY KEY,
				x_mm INTEGER NOT NULL,
				y_mm INTEGER NOT NULL,
				band TEXT NOT NULL,
				uplink_node TEXT NOT NULL,
				ifname TEXT NOT NULL DEFAULT '',
				ssid TEXT NOT NULL DEFAULT '',
				rssi_dbm INTEGER NOT NULL,
				noise_dbm INTEGER NOT NULL DEFAULT 0,
				snr_db INTEGER NOT NULL DEFAULT 0,
				tx_power_dbm INTEGER NOT NULL DEFAULT 0,
				client_mac TEXT NOT NULL DEFAULT '',
				client_name TEXT NOT NULL DEFAULT '',
				samples_json TEXT NOT NULL DEFAULT '[]',
				ap_x_mm INTEGER NOT NULL DEFAULT 0,
				ap_y_mm INTEGER NOT NULL DEFAULT 0,
				stale INTEGER NOT NULL DEFAULT 0,
				measured_at INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS idx_fp_surveys_band ON floorplan_surveys(band, measured_at DESC)`,
		},
	},
}

// metricsMigrations govern homelab-metrics.db (synchronous=NORMAL, self-healing on corruption).
var metricsMigrations = []migration{
	{
		version: 1,
		name:    "001_metrics_initial",
		ddl: []string{
			// Internal metadata for rollup watermarks & migration cursors
			`CREATE TABLE IF NOT EXISTS metrics_meta (
				key TEXT PRIMARY KEY,
				val TEXT NOT NULL,
				updated_at INTEGER NOT NULL DEFAULT 0
			)`,

			// 6. Per-Client Throughput & Byte Series (Minute 48h + Hour 90d).
			// PK uses canonical client_key (uppercase MAC; "ip:<addr>" only when MAC unavailable),
			// completely eliminating cross-device pollution on DHCP IP reuse.
			// Tracks true minute peak_down_bps / peak_up_bps through hourly rollups.
			`CREATE TABLE IF NOT EXISTS client_traffic_series (
				granularity INTEGER NOT NULL,
				ts INTEGER NOT NULL,
				client_key TEXT NOT NULL,
				client_ip TEXT NOT NULL DEFAULT '',
				proxy_down INTEGER NOT NULL DEFAULT 0,
				proxy_up INTEGER NOT NULL DEFAULT 0,
				direct_down INTEGER NOT NULL DEFAULT 0,
				direct_up INTEGER NOT NULL DEFAULT 0,
				peak_down_bps REAL NOT NULL DEFAULT 0,
				peak_up_bps REAL NOT NULL DEFAULT 0,
				conns INTEGER NOT NULL DEFAULT 0,
				tcp_conns INTEGER NOT NULL DEFAULT 0,
				udp_conns INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY (granularity, ts, client_key)
			) WITHOUT ROWID`,
			`CREATE INDEX IF NOT EXISTS idx_cts_client ON client_traffic_series(client_key, granularity, ts)`,

			// 7. Normalized Traffic Flow Fact Table (standard rowid table so secondary indexes stay small).
			// Minute rows retained 24h; hourly rows strictly capped at Top-50 domains per (hour, client_key)
			// with remainder folded into domain="(other)" and truncated=1.
			`CREATE TABLE IF NOT EXISTS traffic_flow_agg (
				id INTEGER PRIMARY KEY,
				granularity INTEGER NOT NULL,
				ts INTEGER NOT NULL,
				client_key TEXT NOT NULL,
				client_ip TEXT NOT NULL DEFAULT '',
				domain TEXT NOT NULL,
				proxy TEXT NOT NULL DEFAULT '',
				rule TEXT NOT NULL DEFAULT '',
				is_proxy INTEGER NOT NULL DEFAULT 0,
				truncated INTEGER NOT NULL DEFAULT 0,
				down_bytes INTEGER NOT NULL DEFAULT 0,
				up_bytes INTEGER NOT NULL DEFAULT 0,
				conns INTEGER NOT NULL DEFAULT 0,
				UNIQUE (granularity, ts, client_key, domain, proxy)
			)`,
			`CREATE INDEX IF NOT EXISTS idx_tfa_client ON traffic_flow_agg(granularity, client_key, ts)`,
			`CREATE INDEX IF NOT EXISTS idx_tfa_domain ON traffic_flow_agg(granularity, domain, ts)`,

			// 8. Destination Country Traffic Aggregation (keyed by original dst IP geo, per AGENTS.md)
			`CREATE TABLE IF NOT EXISTS dst_country_agg (
				granularity INTEGER NOT NULL,
				ts INTEGER NOT NULL,
				country TEXT NOT NULL,
				direct_bytes INTEGER NOT NULL DEFAULT 0,
				proxy_bytes INTEGER NOT NULL DEFAULT 0,
				conns INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY (granularity, ts, country)
			) WITHOUT ROWID`,

			// 9. Collection Gaps Ledger (honestly tracks missing hours/minutes per AGENTS.md)
			`CREATE TABLE IF NOT EXISTS collection_gaps (
				granularity INTEGER NOT NULL,
				ts INTEGER NOT NULL,
				reason TEXT NOT NULL DEFAULT '',
				PRIMARY KEY (granularity, ts)
			) WITHOUT ROWID`,

			// 10. WAN Health & Gateway Telemetry Series (Minute 48h + Hour 90d, reboot-safe)
			`CREATE TABLE IF NOT EXISTS wan_health_series (
				granularity INTEGER NOT NULL,
				ts INTEGER NOT NULL,
				online_samples INTEGER NOT NULL DEFAULT 0,
				total_samples INTEGER NOT NULL DEFAULT 0,
				lat_sum REAL NOT NULL DEFAULT 0,
				lat_count INTEGER NOT NULL DEFAULT 0,
				payload_json TEXT NOT NULL,
				PRIMARY KEY (granularity, ts)
			)`,

			// 11. Physical Port Throughput & CRC Metrics (5-min buckets, retained 90d)
			`CREATE TABLE IF NOT EXISTS port_metrics (
				port_id TEXT NOT NULL,
				ts INTEGER NOT NULL,
				rx_bytes INTEGER NOT NULL DEFAULT 0,
				tx_bytes INTEGER NOT NULL DEFAULT 0,
				peak_rx_mbps REAL NOT NULL DEFAULT 0,
				peak_tx_mbps REAL NOT NULL DEFAULT 0,
				crc_errors INTEGER NOT NULL DEFAULT 0,
				crc_delta INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY (port_id, ts)
			) WITHOUT ROWID`,
			`CREATE INDEX IF NOT EXISTS idx_port_ts ON port_metrics(ts)`,

			// 12. Wi-Fi RF & Noise Floor Metrics (5-min buckets, retained 90d)
			`CREATE TABLE IF NOT EXISTS radio_metrics (
				ts INTEGER NOT NULL PRIMARY KEY,
				payload_json TEXT NOT NULL
			)`,

			// 13. Docker Container Resource Metrics (5-min buckets, retained 7d)
			`CREATE TABLE IF NOT EXISTS docker_metrics (
				container_name TEXT NOT NULL,
				ts_ms INTEGER NOT NULL,
				cpu_pct REAL NOT NULL DEFAULT 0,
				mem_mb REAL NOT NULL DEFAULT 0,
				rx_bytes INTEGER,
				tx_bytes INTEGER,
				PRIMARY KEY (container_name, ts_ms)
			) WITHOUT ROWID`,
			`CREATE INDEX IF NOT EXISTS idx_docker_ts ON docker_metrics(ts_ms)`,

			// 14. Unified Indexed Event Bus (no AUTOINCREMENT; dedup_key UNIQUE for idempotent replay)
			`CREATE TABLE IF NOT EXISTS events (
				id INTEGER PRIMARY KEY,
				dedup_key TEXT UNIQUE,
				ts INTEGER NOT NULL,
				ts_ms INTEGER NOT NULL DEFAULT 0,
				category TEXT NOT NULL,
				kind TEXT NOT NULL,
				entity_id TEXT NOT NULL DEFAULT '',
				summary TEXT NOT NULL DEFAULT '',
				payload_json TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS idx_events_cat_ts ON events(category, ts DESC, id DESC)`,
			`CREATE INDEX IF NOT EXISTS idx_events_entity_ts ON events(category, entity_id, ts DESC, id DESC)`,
			`CREATE INDEX IF NOT EXISTS idx_events_ts ON events(ts)`,
		},
	},
	{
		version: 2,
		name:    "002_country_down_up",
		ddl: []string{
			`ALTER TABLE dst_country_agg ADD COLUMN down_bytes INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE dst_country_agg ADD COLUMN up_bytes INTEGER NOT NULL DEFAULT 0`,
		},
	},
}

func applyMigrations(db *sql.DB, migs []migration, targetVer int) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	var current int
	if err := db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if current > targetVer {
		return fmt.Errorf("%w: schema_migrations=%d binary=%d", ErrSchemaTooNew, current, targetVer)
	}

	for _, m := range migs {
		if m.version <= current {
			continue
		}
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration v%d: %w", m.version, err)
		}
		for i, stmt := range m.ddl {
			if _, err := tx.Exec(stmt); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("migration v%d (%s) stmt %d: %w", m.version, m.name, i, err)
			}
		}
		if _, err := tx.Exec(
			`INSERT INTO schema_migrations(version, name, applied_at) VALUES(?, ?, ?)`,
			m.version, m.name, time.Now().Unix(),
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration v%d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration v%d: %w", m.version, err)
		}
		if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
			return fmt.Errorf("set user_version=%d: %w", m.version, err)
		}
		current = m.version
	}
	return nil
}
