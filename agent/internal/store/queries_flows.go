package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ==================== 4 & 5. Traffic Series, Flows, Countries & Gaps (homelab-metrics.db) ====================

type ClientTrafficRow struct {
	Granularity int
	Ts          int64
	ClientKey   string // optional; derived via CanonicalClientKey(ClientMAC, ClientIP) when empty
	ClientMAC   string
	ClientIP    string
	ProxyDown   uint64
	ProxyUp     uint64
	DirectDown  uint64
	DirectUp    uint64
	PeakDownBps float64 // optional; computed automatically from bytes/granularity when 0
	PeakUpBps   float64
	Conns       uint32
	TCPConns    uint32
	UDPConns    uint32
}

type TrafficFlowRow struct {
	Granularity int
	Ts          int64
	ClientKey   string
	ClientMAC   string
	ClientIP    string
	Domain      string
	Proxy       string
	Rule        string
	IsProxy     bool
	Truncated   bool
	DownBytes   uint64
	UpBytes     uint64
	Conns       uint32
}

type CountryTrafficRow struct {
	Granularity int
	Ts          int64
	Country     string
	DirectBytes uint64
	ProxyBytes  uint64
	DownBytes   uint64
	UpBytes     uint64
	Conns       uint32
}

type clientTrafficKey struct {
	gran int
	ts   int64
	key  string
}

type trafficFlowKey struct {
	gran   int
	ts     int64
	key    string
	domain string
	proxy  string
}

func mergeClientTrafficRows(clients []ClientTrafficRow, earliestMinuteTs int64) (map[clientTrafficKey]*ClientTrafficRow, int64) {
	merged := make(map[clientTrafficKey]*ClientTrafficRow, len(clients))
	for _, c := range clients {
		key := c.ClientKey
		if key == "" {
			key = CanonicalClientKey(c.ClientMAC, c.ClientIP)
		}
		if key == "" || c.Ts <= 0 {
			continue
		}
		c.ClientKey = key
		if c.Granularity == GranularityMinute && (earliestMinuteTs == 0 || c.Ts < earliestMinuteTs) {
			earliestMinuteTs = c.Ts
		}
		k := clientTrafficKey{c.Granularity, c.Ts, key}
		if cur, ok := merged[k]; ok {
			cur.ProxyDown += c.ProxyDown
			cur.ProxyUp += c.ProxyUp
			cur.DirectDown += c.DirectDown
			cur.DirectUp += c.DirectUp
			cur.Conns += c.Conns
			cur.TCPConns += c.TCPConns
			cur.UDPConns += c.UDPConns
			if c.PeakDownBps > cur.PeakDownBps {
				cur.PeakDownBps = c.PeakDownBps
			}
			if c.PeakUpBps > cur.PeakUpBps {
				cur.PeakUpBps = c.PeakUpBps
			}
			if cur.ClientIP == "" && c.ClientIP != "" {
				cur.ClientIP = c.ClientIP
			}
		} else {
			cp := c
			merged[k] = &cp
		}
	}
	return merged, earliestMinuteTs
}

func mergeTrafficFlowRows(flows []TrafficFlowRow, earliestMinuteTs int64) (map[trafficFlowKey]*TrafficFlowRow, int64) {
	merged := make(map[trafficFlowKey]*TrafficFlowRow, len(flows))
	for _, f := range flows {
		key := f.ClientKey
		if key == "" {
			key = CanonicalClientKey(f.ClientMAC, f.ClientIP)
		}
		dom := NormalizeFlowHost(f.Domain)
		if key == "" || dom == "" || f.Ts <= 0 {
			continue
		}
		f.ClientKey = key
		f.Domain = dom
		if f.Granularity == GranularityMinute && (earliestMinuteTs == 0 || f.Ts < earliestMinuteTs) {
			earliestMinuteTs = f.Ts
		}
		k := trafficFlowKey{f.Granularity, f.Ts, key, dom, f.Proxy}
		if cur, ok := merged[k]; ok {
			cur.DownBytes += f.DownBytes
			cur.UpBytes += f.UpBytes
			cur.Conns += f.Conns
			cur.IsProxy = cur.IsProxy || f.IsProxy
			cur.Truncated = cur.Truncated || f.Truncated
			if cur.Rule == "" && f.Rule != "" {
				cur.Rule = f.Rule
			}
		} else {
			cp := f
			merged[k] = &cp
		}
	}
	return merged, earliestMinuteTs
}

func upsertClientTrafficTx(ctx context.Context, tx *sql.Tx, merged map[clientTrafficKey]*ClientTrafficRow) error {
	if len(merged) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO client_traffic_series(
			granularity, ts, client_key, client_ip,
			proxy_down, proxy_up, direct_down, direct_up,
			peak_down_bps, peak_up_bps,
			conns, tcp_conns, udp_conns
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(granularity, ts, client_key) DO UPDATE SET
			client_ip     = CASE WHEN excluded.client_ip != '' THEN excluded.client_ip ELSE client_traffic_series.client_ip END,
			proxy_down    = excluded.proxy_down,
			proxy_up      = excluded.proxy_up,
			direct_down   = excluded.direct_down,
			direct_up     = excluded.direct_up,
			peak_down_bps = MAX(client_traffic_series.peak_down_bps, excluded.peak_down_bps),
			peak_up_bps   = MAX(client_traffic_series.peak_up_bps,   excluded.peak_up_bps),
			conns         = excluded.conns,
			tcp_conns     = excluded.tcp_conns,
			udp_conns     = excluded.udp_conns
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, c := range merged {
		div := float64(c.Granularity)
		if div <= 0 {
			div = 60
		}
		pkDown := c.PeakDownBps
		if pkDown <= 0 {
			pkDown = float64(c.ProxyDown+c.DirectDown) * 8.0 / div
		}
		pkUp := c.PeakUpBps
		if pkUp <= 0 {
			pkUp = float64(c.ProxyUp+c.DirectUp) * 8.0 / div
		}
		if _, err := stmt.ExecContext(ctx, c.Granularity, c.Ts, c.ClientKey, c.ClientIP,
			int64(c.ProxyDown), int64(c.ProxyUp), int64(c.DirectDown), int64(c.DirectUp),
			pkDown, pkUp, int64(c.Conns), int64(c.TCPConns), int64(c.UDPConns)); err != nil {
			return err
		}
	}
	return nil
}

func upsertTrafficFlowsTx(ctx context.Context, tx *sql.Tx, merged map[trafficFlowKey]*TrafficFlowRow) error {
	if len(merged) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO traffic_flow_agg(
			granularity, ts, client_key, client_ip, domain, proxy,
			rule, is_proxy, truncated, down_bytes, up_bytes, conns
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(granularity, ts, client_key, domain, proxy) DO UPDATE SET
			client_ip  = CASE WHEN excluded.client_ip != '' THEN excluded.client_ip ELSE traffic_flow_agg.client_ip END,
			rule       = CASE WHEN excluded.rule != '' THEN excluded.rule ELSE traffic_flow_agg.rule END,
			is_proxy   = excluded.is_proxy,
			truncated  = excluded.truncated,
			down_bytes = excluded.down_bytes,
			up_bytes   = excluded.up_bytes,
			conns      = excluded.conns
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, f := range merged {
		iprx, trunc := 0, 0
		if f.IsProxy {
			iprx = 1
		}
		if f.Truncated {
			trunc = 1
		}
		if _, err := stmt.ExecContext(ctx, f.Granularity, f.Ts, f.ClientKey, f.ClientIP, f.Domain, f.Proxy,
			f.Rule, iprx, trunc, int64(f.DownBytes), int64(f.UpBytes), int64(f.Conns)); err != nil {
			return err
		}
	}
	return nil
}

func upsertCountryTrafficTx(ctx context.Context, tx *sql.Tx, countries []CountryTrafficRow, earliestMinuteTs int64) (int64, error) {
	if len(countries) == 0 {
		return earliestMinuteTs, nil
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO dst_country_agg(granularity, ts, country, direct_bytes, proxy_bytes, down_bytes, up_bytes, conns)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(granularity, ts, country) DO UPDATE SET
			direct_bytes = excluded.direct_bytes,
			proxy_bytes  = excluded.proxy_bytes,
			down_bytes   = excluded.down_bytes,
			up_bytes     = excluded.up_bytes,
			conns        = excluded.conns
	`)
	if err != nil {
		return earliestMinuteTs, err
	}
	defer stmt.Close()
	for _, g := range countries {
		cc := strings.ToUpper(strings.TrimSpace(g.Country))
		if cc == "" || g.Ts <= 0 {
			continue
		}
		if g.Granularity == GranularityMinute && (earliestMinuteTs == 0 || g.Ts < earliestMinuteTs) {
			earliestMinuteTs = g.Ts
		}
		if _, err := stmt.ExecContext(ctx, g.Granularity, g.Ts, cc, int64(g.DirectBytes), int64(g.ProxyBytes), int64(g.DownBytes), int64(g.UpBytes), int64(g.Conns)); err != nil {
			return earliestMinuteTs, err
		}
	}
	return earliestMinuteTs, nil
}

func rewindRollupWatermarkTx(ctx context.Context, tx *sql.Tx, earliestMinuteTs int64) {
	if earliestMinuteTs <= 0 {
		return
	}
	lateHour := (earliestMinuteTs / 3600) * 3600
	var rawWM string
	if err := tx.QueryRowContext(ctx, `SELECT val FROM metrics_meta WHERE key = 'rollup_watermark'`).Scan(&rawWM); err == nil {
		if wm, err := strconv.ParseInt(rawWM, 10, 64); err == nil && lateHour < wm {
			_, _ = tx.ExecContext(ctx, `UPDATE metrics_meta SET val = ?, updated_at = ? WHERE key = 'rollup_watermark'`,
				strconv.FormatInt(lateHour, 10), time.Now().Unix())
		}
	}
}

// UpsertTrafficBatch merges same-device IPv4/IPv6 rows in Go before writing to SQLite,
// ensuring one canonical row per (granularity, ts, client_key), and rewinds rollup_watermark
// if late-arriving minute rows land in an already-rolled-up hour.
func (s *Store) UpsertTrafficBatch(ctx context.Context, clients []ClientTrafficRow, flows []TrafficFlowRow, countries []CountryTrafficRow) error {
	if s == nil || s.metrics == nil || (len(clients) == 0 && len(flows) == 0 && len(countries) == 0) {
		return nil
	}
	mergedClients, earliestMinuteTs := mergeClientTrafficRows(clients, 0)
	mergedFlows, earliestMinuteTs := mergeTrafficFlowRows(flows, earliestMinuteTs)

	return s.metrics.withTx(ctx, func(tx *sql.Tx) error {
		if err := upsertClientTrafficTx(ctx, tx, mergedClients); err != nil {
			return err
		}
		if err := upsertTrafficFlowsTx(ctx, tx, mergedFlows); err != nil {
			return err
		}
		var err error
		earliestMinuteTs, err = upsertCountryTrafficTx(ctx, tx, countries, earliestMinuteTs)
		if err != nil {
			return err
		}
		rewindRollupWatermarkTx(ctx, tx, earliestMinuteTs)
		return nil
	})
}

// LoadTrafficSeries reads persisted traffic rows for a granularity (60 or 3600) since sinceTs.
func (s *Store) LoadTrafficSeries(ctx context.Context, granularity int, sinceTs int64) ([]ClientTrafficRow, []TrafficFlowRow, []CountryTrafficRow, error) {
	return s.LoadTrafficSeriesRange(ctx, granularity, sinceTs, 0)
}

// LoadTrafficSeriesRange reads persisted traffic rows in [startTs, endTs) (or >= startTs if endTs <= 0).
func (s *Store) LoadTrafficSeriesRange(ctx context.Context, granularity int, startTs, endTs int64) ([]ClientTrafficRow, []TrafficFlowRow, []CountryTrafficRow, error) {
	if s == nil || s.metrics == nil || s.metrics.readDB == nil {
		return nil, nil, nil, nil
	}
	whereClause := "WHERE granularity = ? AND ts >= ?"
	args := []any{granularity, startTs}
	if endTs > 0 {
		whereClause = "WHERE granularity = ? AND ts >= ? AND ts < ?"
		args = []any{granularity, startTs, endTs}
	}

	clients, err := s.queryClientTrafficRows(ctx, granularity, whereClause, args)
	if err != nil {
		return nil, nil, nil, err
	}
	flows, err := s.queryTrafficFlowRows(ctx, granularity, whereClause, args)
	if err != nil {
		return nil, nil, nil, err
	}
	countries, err := s.queryCountryTrafficRows(ctx, granularity, whereClause, args)
	if err != nil {
		return nil, nil, nil, err
	}
	return clients, flows, countries, nil
}

func (s *Store) queryClientTrafficRows(ctx context.Context, granularity int, whereClause string, args []any) ([]ClientTrafficRow, error) {
	rows, err := s.metrics.readDB.QueryContext(ctx, `SELECT ts, client_key, client_ip, proxy_down, proxy_up, direct_down, direct_up,
		peak_down_bps, peak_up_bps, conns, tcp_conns, udp_conns
		FROM client_traffic_series `+whereClause+` ORDER BY ts ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("load client_traffic_series: %w", err)
	}
	defer rows.Close()
	var clients []ClientTrafficRow
	for rows.Next() {
		var r ClientTrafficRow
		r.Granularity = granularity
		if err := rows.Scan(&r.Ts, &r.ClientKey, &r.ClientIP, &r.ProxyDown, &r.ProxyUp,
			&r.DirectDown, &r.DirectUp, &r.PeakDownBps, &r.PeakUpBps, &r.Conns, &r.TCPConns, &r.UDPConns); err != nil {
			return nil, err
		}
		if !strings.HasPrefix(r.ClientKey, "ip:") {
			r.ClientMAC = r.ClientKey
		}
		clients = append(clients, r)
	}
	return clients, rows.Err()
}

func (s *Store) queryTrafficFlowRows(ctx context.Context, granularity int, whereClause string, args []any) ([]TrafficFlowRow, error) {
	rows, err := s.metrics.readDB.QueryContext(ctx, `SELECT ts, client_key, client_ip, domain, proxy, rule, is_proxy, truncated, down_bytes, up_bytes, conns
		FROM traffic_flow_agg `+whereClause+` ORDER BY ts ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("load traffic_flow_agg: %w", err)
	}
	defer rows.Close()
	var flows []TrafficFlowRow
	for rows.Next() {
		var r TrafficFlowRow
		var isProxy, trunc int
		r.Granularity = granularity
		if err := rows.Scan(&r.Ts, &r.ClientKey, &r.ClientIP, &r.Domain, &r.Proxy, &r.Rule,
			&isProxy, &trunc, &r.DownBytes, &r.UpBytes, &r.Conns); err != nil {
			return nil, err
		}
		r.IsProxy = isProxy != 0
		r.Truncated = trunc != 0
		if !strings.HasPrefix(r.ClientKey, "ip:") {
			r.ClientMAC = r.ClientKey
		}
		flows = append(flows, r)
	}
	return flows, rows.Err()
}

func (s *Store) queryCountryTrafficRows(ctx context.Context, granularity int, whereClause string, args []any) ([]CountryTrafficRow, error) {
	rows, err := s.metrics.readDB.QueryContext(ctx, `SELECT ts, country, direct_bytes, proxy_bytes, down_bytes, up_bytes, conns
		FROM dst_country_agg `+whereClause+` ORDER BY ts ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("load dst_country_agg: %w", err)
	}
	defer rows.Close()
	var countries []CountryTrafficRow
	for rows.Next() {
		var r CountryTrafficRow
		r.Granularity = granularity
		if err := rows.Scan(&r.Ts, &r.Country, &r.DirectBytes, &r.ProxyBytes, &r.DownBytes, &r.UpBytes, &r.Conns); err != nil {
			return nil, err
		}
		countries = append(countries, r)
	}
	return countries, rows.Err()
}
