package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"
)

const (
	hourlyTopDomainsPerClient = 50
	maxRollupHoursPerRun      = 48
	pruneBatchSize            = 3000
	vacuumMinFreelistBytes    = 32 * 1024 * 1024 // 32 MiB
)

// MaintenanceReport summarizes one watermarked rollup + batched prune + compaction cycle.
type MaintenanceReport struct {
	RolledUpHours   int   `json:"rolledUpHours"`
	DeletedRows     int64 `json:"deletedRows"`
	WALCheckpointed bool  `json:"walCheckpointed"`
	Vacuumed        bool  `json:"vacuumed"`
	DurationMs      int64 `json:"durationMs"`
}

// Maintain performs watermarked per-hour downsampling (with Top-50 flow truncation),
// batched 90-day retention pruning, passive WAL checkpointing, and threshold-gated
// incremental vacuum — keeping every individual write lock short so live collectors
// never stall.
func (s *Store) Maintain(ctx context.Context, now time.Time) (MaintenanceReport, error) {
	var rep MaintenanceReport
	if s == nil || s.metrics == nil || s.metrics.writeDB == nil {
		return rep, nil
	}
	s.maintMu.Lock()
	defer s.maintMu.Unlock()

	start := time.Now()
	nowSec := now.Unix()
	nowMs := now.UnixMilli()
	currentHourStart := (nowSec / 3600) * 3600

	// 1. Watermarked per-hour rollup (each hour in its own short transaction).
	// Never short-circuit pruning or WAL checkpointing if a rollup step errors!
	var firstErr error
	rolled, err := s.rollupPendingHours(ctx, currentHourStart)
	if err != nil && firstErr == nil {
		firstErr = fmt.Errorf("rollup: %w", err)
	}
	rep.RolledUpHours = rolled

	// 2. Declarative batched retention pruning (releases writeMu between batches).
	cutoff24h := nowSec - 24*3600
	cutoff48h := nowSec - 48*3600
	cutoff7d := nowSec - 7*24*3600
	cutoff7dMs := nowMs - 7*24*3600*1000
	cutoff90d := nowSec - int64(RetentionDays)*24*3600
	cutoff90dMs := nowMs - int64(RetentionDays)*24*3600*1000

	// Guard minute-granularity tables against being pruned before rollup_watermark
	// has rolled them into hourly rows (bounded to 7 days max backlog so a stuck
	// watermark can never grow disk unbounded).
	var rollupWM int64
	var rawWM string
	if wErr := s.metrics.readDB.QueryRowContext(ctx, `SELECT val FROM metrics_meta WHERE key = 'rollup_watermark'`).Scan(&rawWM); wErr == nil {
		rollupWM, _ = strconv.ParseInt(rawWM, 10, 64)
	}
	minCutoff24h := cutoff24h
	minCutoff48h := cutoff48h
	if rollupWM > 0 {
		if rollupWM < minCutoff24h {
			minCutoff24h = max(rollupWM, cutoff7d)
		}
		if rollupWM < minCutoff48h {
			minCutoff48h = max(rollupWM, cutoff7d)
		}
	} else if err != nil {
		// Rollup failed before any watermark was ever written: keep up to 7d.
		minCutoff24h = cutoff7d
		minCutoff48h = cutoff7d
	}

	// Metrics DB batched prunes (WITHOUT ROWID tables delete by primary key subquery;
	// rowid tables delete by rowid subquery).
	metricsPrunes := []struct {
		query string
		arg   int64
	}{
		{`DELETE FROM client_traffic_series WHERE (granularity, ts, client_key) IN (
			SELECT granularity, ts, client_key FROM client_traffic_series WHERE granularity = 60 AND ts < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, minCutoff48h},
		{`DELETE FROM client_traffic_series WHERE (granularity, ts, client_key) IN (
			SELECT granularity, ts, client_key FROM client_traffic_series WHERE granularity = 3600 AND ts < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, cutoff90d},
		{`DELETE FROM traffic_flow_agg WHERE id IN (
			SELECT id FROM traffic_flow_agg WHERE granularity = 60 AND ts < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, minCutoff24h},
		{`DELETE FROM traffic_flow_agg WHERE id IN (
			SELECT id FROM traffic_flow_agg WHERE granularity = 3600 AND ts < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, cutoff90d},
		{`DELETE FROM dst_country_agg WHERE (granularity, ts, country) IN (
			SELECT granularity, ts, country FROM dst_country_agg WHERE granularity = 60 AND ts < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, minCutoff24h},
		{`DELETE FROM dst_country_agg WHERE (granularity, ts, country) IN (
			SELECT granularity, ts, country FROM dst_country_agg WHERE granularity = 3600 AND ts < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, cutoff90d},
		{`DELETE FROM collection_gaps WHERE (granularity, ts) IN (
			SELECT granularity, ts FROM collection_gaps WHERE ts < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, cutoff90d},
		{`DELETE FROM wan_health_series WHERE rowid IN (
			SELECT rowid FROM wan_health_series WHERE granularity = 60 AND ts < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, cutoff48h},
		{`DELETE FROM wan_health_series WHERE rowid IN (
			SELECT rowid FROM wan_health_series WHERE granularity = 3600 AND ts < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, cutoff90d},
		{`DELETE FROM port_metrics WHERE (port_id, ts) IN (
			SELECT port_id, ts FROM port_metrics WHERE ts < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, cutoff90d},
		{`DELETE FROM radio_metrics WHERE ts IN (
			SELECT ts FROM radio_metrics WHERE ts < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, cutoff90d},
		{`DELETE FROM docker_metrics WHERE (container_name, ts_ms) IN (
			SELECT container_name, ts_ms FROM docker_metrics WHERE ts_ms < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, cutoff7dMs},
		{`DELETE FROM events WHERE id IN (
			SELECT id FROM events WHERE ts < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, cutoff90d},
	}

	for _, p := range metricsPrunes {
		n, err := s.pruneInBatches(ctx, s.metrics, p.query, p.arg)
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("prune metrics: %w", err)
		}
		rep.DeletedRows += n
	}

	// Config DB batched prunes (expired TTL KV & >90d speedtests).
	if s.config != nil {
		cfgPrunes := []struct {
			query string
			arg   int64
		}{
			{`DELETE FROM speedtests WHERE rowid IN (
				SELECT rowid FROM speedtests WHERE ts_ms < ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, cutoff90dMs},
			{`DELETE FROM settings_kv WHERE rowid IN (
				SELECT rowid FROM settings_kv WHERE expires_at IS NOT NULL AND expires_at <= ? LIMIT ` + strconv.Itoa(pruneBatchSize) + `)`, nowSec},
		}
		for _, p := range cfgPrunes {
			n, err := s.pruneInBatches(ctx, s.config, p.query, p.arg)
			if err != nil && firstErr == nil {
				firstErr = fmt.Errorf("prune config: %w", err)
			}
			rep.DeletedRows += n
		}
	}

	// 3. NVMe-friendly PASSIVE WAL checkpoint + threshold-gated incremental vacuum.
	s.metrics.writeMu.Lock()
	if !s.metrics.closed {
		if _, err := s.metrics.writeDB.ExecContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)"); err == nil {
			rep.WALCheckpointed = true
		}
		if s.shouldIncrementalVacuumLocked(ctx, s.metrics) {
			if _, err := s.metrics.writeDB.ExecContext(ctx, "PRAGMA incremental_vacuum(200)"); err == nil {
				rep.Vacuumed = true
			}
		}
		_, _ = s.metrics.writeDB.ExecContext(ctx, "PRAGMA optimize")
	}
	s.metrics.writeMu.Unlock()

	if s.config != nil {
		s.config.writeMu.Lock()
		if !s.config.closed {
			_, _ = s.config.writeDB.ExecContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)")
			_, _ = s.config.writeDB.ExecContext(ctx, "PRAGMA optimize")
		}
		s.config.writeMu.Unlock()
	}

	s.lastCompactAt = nowSec
	rep.DurationMs = time.Since(start).Milliseconds()
	return rep, firstErr
}

func (s *Store) pruneInBatches(ctx context.Context, h *dbHandle, query string, cutoff int64) (int64, error) {
	var total int64
	const maxBatchesPerRun = 20 // cap per maintenance tick so giant backlogs spread cleanly
	for i := 0; i < maxBatchesPerRun; i++ {
		if ctx.Err() != nil {
			return total, ctx.Err()
		}
		var deleted int64
		err := h.withTx(ctx, func(tx *sql.Tx) error {
			r, err := tx.ExecContext(ctx, query, cutoff)
			if err != nil {
				return err
			}
			deleted, _ = r.RowsAffected()
			return nil
		})
		if err != nil {
			return total, err
		}
		total += deleted
		if deleted < pruneBatchSize {
			break
		}
	}
	return total, nil
}

func (s *Store) shouldIncrementalVacuumLocked(ctx context.Context, h *dbHandle) bool {
	var freelist, pages, pageSize int64
	if err := h.writeDB.QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&freelist); err != nil || freelist == 0 {
		return false
	}
	if err := h.writeDB.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil || pages == 0 {
		return false
	}
	if err := h.writeDB.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize); err != nil || pageSize <= 0 {
		return false
	}
	freeBytes := freelist * pageSize
	return freelist*4 > pages && freeBytes >= vacuumMinFreelistBytes
}

func (s *Store) rollupPendingHours(ctx context.Context, currentHourStart int64) (int, error) {
	var watermark int64
	var rawWM string
	if err := s.metrics.readDB.QueryRowContext(ctx, `SELECT val FROM metrics_meta WHERE key = 'rollup_watermark'`).Scan(&rawWM); err == nil {
		watermark, _ = strconv.ParseInt(rawWM, 10, 64)
	}

	// Discover distinct completed hours >= watermark across minute tables (bounded to maxRollupHoursPerRun).
	rows, err := s.metrics.readDB.QueryContext(ctx, `
		SELECT hour_ts FROM (
			SELECT DISTINCT (ts / 3600) * 3600 AS hour_ts FROM client_traffic_series
			WHERE granularity = 60 AND ts >= ? AND ts < ?
			UNION
			SELECT DISTINCT (ts / 3600) * 3600 AS hour_ts FROM traffic_flow_agg
			WHERE granularity = 60 AND ts >= ? AND ts < ?
			UNION
			SELECT DISTINCT (ts / 3600) * 3600 AS hour_ts FROM dst_country_agg
			WHERE granularity = 60 AND ts >= ? AND ts < ?
		)
		ORDER BY hour_ts ASC
		LIMIT ?
	`, watermark, currentHourStart, watermark, currentHourStart, watermark, currentHourStart, maxRollupHoursPerRun)
	if err != nil {
		return 0, err
	}
	var hours []int64
	for rows.Next() {
		var h int64
		if err := rows.Scan(&h); err != nil {
			_ = rows.Close()
			return 0, err
		}
		hours = append(hours, h)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(hours) == 0 {
		return 0, nil
	}

	rolled := 0
	for _, hourStart := range hours {
		if ctx.Err() != nil {
			return rolled, ctx.Err()
		}
		hourEnd := hourStart + 3600
		err := s.metrics.withTx(ctx, func(tx *sql.Tx) error {
			// A. Client hourly traffic (clean overwrite of this single hour — exact sums + true minute peaks).
			if _, err := tx.ExecContext(ctx, `DELETE FROM client_traffic_series WHERE granularity = 3600 AND ts = ?`, hourStart); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO client_traffic_series (
					granularity, ts, client_key, client_ip,
					proxy_down, proxy_up, direct_down, direct_up,
					peak_down_bps, peak_up_bps,
					conns, tcp_conns, udp_conns
				)
				SELECT
					3600,
					?,
					client_key,
					MAX(client_ip),
					SUM(proxy_down),
					SUM(proxy_up),
					SUM(direct_down),
					SUM(direct_up),
					MAX(CASE WHEN peak_down_bps > 0 THEN peak_down_bps ELSE (proxy_down + direct_down) * 8.0 / 60.0 END),
					MAX(CASE WHEN peak_up_bps > 0 THEN peak_up_bps ELSE (proxy_up + direct_up) * 8.0 / 60.0 END),
					SUM(conns),
					SUM(tcp_conns),
					SUM(udp_conns)
				FROM client_traffic_series
				WHERE granularity = 60 AND ts >= ? AND ts < ?
				GROUP BY client_key
			`, hourStart, hourStart, hourEnd); err != nil {
				return err
			}

			// B. Hourly flow aggregation strictly bounded to Top-50 per (hour, client_key),
			// folding remaining long-tail rows into domain="(other)" with truncated=1.
			if _, err := tx.ExecContext(ctx, `DELETE FROM traffic_flow_agg WHERE granularity = 3600 AND ts = ?`, hourStart); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
				WITH agg AS (
					SELECT
						client_key,
						MAX(client_ip) AS client_ip,
						domain,
						proxy,
						MAX(rule) AS rule,
						MAX(is_proxy) AS is_proxy,
						SUM(down_bytes) AS down_bytes,
						SUM(up_bytes) AS up_bytes,
						SUM(conns) AS conns,
						ROW_NUMBER() OVER (
							PARTITION BY client_key
							ORDER BY (SUM(down_bytes) + SUM(up_bytes)) DESC, SUM(conns) DESC, domain ASC
						) AS rn
					FROM traffic_flow_agg
					WHERE granularity = 60 AND ts >= ? AND ts < ?
					GROUP BY client_key, domain, proxy
				)
				INSERT INTO traffic_flow_agg (
					granularity, ts, client_key, client_ip, domain, proxy,
					rule, is_proxy, truncated, down_bytes, up_bytes, conns
				)
				SELECT 3600, ?, client_key, client_ip, domain, proxy, rule, is_proxy, 0, down_bytes, up_bytes, conns
				FROM agg WHERE rn <= %d
				UNION ALL
				SELECT 3600, ?, client_key, MAX(client_ip), '(other)', '', '', MAX(is_proxy), 1, SUM(down_bytes), SUM(up_bytes), SUM(conns)
				FROM agg WHERE rn > %d
				GROUP BY client_key
			`, hourlyTopDomainsPerClient, hourlyTopDomainsPerClient), hourStart, hourEnd, hourStart, hourStart); err != nil {
				return err
			}

			// C. Hourly destination country rollup (by original dst IP geo).
			if _, err := tx.ExecContext(ctx, `DELETE FROM dst_country_agg WHERE granularity = 3600 AND ts = ?`, hourStart); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO dst_country_agg (granularity, ts, country, direct_bytes, proxy_bytes, down_bytes, up_bytes, conns)
				SELECT 3600, ?, country, SUM(direct_bytes), SUM(proxy_bytes), SUM(down_bytes), SUM(up_bytes), SUM(conns)
				FROM dst_country_agg
				WHERE granularity = 60 AND ts >= ? AND ts < ?
				GROUP BY country
			`, hourStart, hourStart, hourEnd); err != nil {
				return err
			}

			// D. Advance watermark atomically inside this hour's transaction.
			_, err := tx.ExecContext(ctx, `
				INSERT INTO metrics_meta(key, val, updated_at) VALUES('rollup_watermark', ?, ?)
				ON CONFLICT(key) DO UPDATE SET val = excluded.val, updated_at = excluded.updated_at
			`, strconv.FormatInt(hourEnd, 10), time.Now().Unix())
			return err
		})
		if err != nil {
			return rolled, err
		}
		rolled++
	}
	return rolled, nil
}
