package store

import (
	"context"
	"database/sql"
)

// ==================== 6. WAN Health Series (homelab-metrics.db) ====================

type HealthRow struct {
	Granularity   int
	Ts            int64
	OnlineSamples int
	TotalSamples  int
	LatSum        float64
	LatCount      int
	PayloadJSON   string
}

func (s *Store) UpsertWANHealthBatch(ctx context.Context, rows []HealthRow) error {
	if s == nil || s.metrics == nil || len(rows) == 0 {
		return nil
	}
	return s.metrics.withTx(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO wan_health_series(granularity, ts, online_samples, total_samples, lat_sum, lat_count, payload_json)
			VALUES(?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(granularity, ts) DO UPDATE SET
				online_samples = excluded.online_samples,
				total_samples  = excluded.total_samples,
				lat_sum        = excluded.lat_sum,
				lat_count      = excluded.lat_count,
				payload_json   = excluded.payload_json
		`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, r := range rows {
			if _, err := stmt.ExecContext(ctx, r.Granularity, r.Ts, r.OnlineSamples, r.TotalSamples, r.LatSum, r.LatCount, r.PayloadJSON); err != nil {
				return err
			}
		}
		return nil
	})
}

// ==================== 7. Port Metrics (homelab-metrics.db) ====================

type PortMetricRow struct {
	PortID     string
	Ts         int64
	RxBytes    uint64
	TxBytes    uint64
	PeakRxMbps float64
	PeakTxMbps float64
	CRCErrors  uint64
	CRCDelta   uint64
}

func (s *Store) UpsertPortMetricsBatch(ctx context.Context, rows []PortMetricRow) error {
	if s == nil || s.metrics == nil || len(rows) == 0 {
		return nil
	}
	return s.metrics.withTx(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO port_metrics(port_id, ts, rx_bytes, tx_bytes, peak_rx_mbps, peak_tx_mbps, crc_errors, crc_delta)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(port_id, ts) DO UPDATE SET
				rx_bytes = excluded.rx_bytes,
				tx_bytes = excluded.tx_bytes,
				peak_rx_mbps = excluded.peak_rx_mbps,
				peak_tx_mbps = excluded.peak_tx_mbps,
				crc_errors = excluded.crc_errors,
				crc_delta = excluded.crc_delta
		`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, r := range rows {
			if _, err := stmt.ExecContext(ctx, r.PortID, r.Ts, int64(r.RxBytes), int64(r.TxBytes), r.PeakRxMbps, r.PeakTxMbps, int64(r.CRCErrors), int64(r.CRCDelta)); err != nil {
				return err
			}
		}
		return nil
	})
}

// ==================== 8. Radio Metrics (homelab-metrics.db) ====================

type RadioMetricRow struct {
	Ts          int64
	PayloadJSON string
}

func (s *Store) UpsertRadioMetricsBatch(ctx context.Context, rows []RadioMetricRow) error {
	if s == nil || s.metrics == nil || len(rows) == 0 {
		return nil
	}
	return s.metrics.withTx(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO radio_metrics(ts, payload_json) VALUES(?, ?)
			ON CONFLICT(ts) DO UPDATE SET payload_json = excluded.payload_json
		`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, r := range rows {
			if _, err := stmt.ExecContext(ctx, r.Ts, r.PayloadJSON); err != nil {
				return err
			}
		}
		return nil
	})
}

// ==================== 9. Docker Metrics (homelab-metrics.db) ====================

type DockerMetricRow struct {
	ContainerName string
	TsMs          int64
	CPUPct        float64
	MemMB         float64
	RxBytes       *int64
	TxBytes       *int64
}

func (s *Store) UpsertDockerMetricsBatch(ctx context.Context, rows []DockerMetricRow) error {
	if s == nil || s.metrics == nil || len(rows) == 0 {
		return nil
	}
	return s.metrics.withTx(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO docker_metrics(container_name, ts_ms, cpu_pct, mem_mb, rx_bytes, tx_bytes)
			VALUES(?, ?, ?, ?, ?, ?)
			ON CONFLICT(container_name, ts_ms) DO UPDATE SET
				cpu_pct = excluded.cpu_pct,
				mem_mb = excluded.mem_mb,
				rx_bytes = excluded.rx_bytes,
				tx_bytes = excluded.tx_bytes
		`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, r := range rows {
			var rx, tx sql.NullInt64
			if r.RxBytes != nil {
				rx = sql.NullInt64{Int64: *r.RxBytes, Valid: true}
			}
			if r.TxBytes != nil {
				tx = sql.NullInt64{Int64: *r.TxBytes, Valid: true}
			}
			if _, err := stmt.ExecContext(ctx, r.ContainerName, r.TsMs, r.CPUPct, r.MemMB, rx, tx); err != nil {
				return err
			}
		}
		return nil
	})
}
