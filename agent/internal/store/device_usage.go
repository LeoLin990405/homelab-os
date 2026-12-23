package store

import (
	"context"
	"errors"
	"strings"
	"time"
)

// DeviceDayBytes uses only sealed minutes from the current local day. Rollups
// duplicate those minutes. An IP without a MAC is never charged to a later tenant.
func (s *Store) DeviceDayBytes(ctx context.Context, now time.Time, macs []string) (map[string]int64, error) {
	result := make(map[string]int64, len(macs))
	if len(macs) == 0 {
		return result, nil
	}
	if s == nil || s.metrics == nil || s.metrics.readDB == nil {
		return nil, errors.New("流量库不可用")
	}
	args := []any{localMidnight(now, now.Location()).Unix(), now.Truncate(time.Minute).Unix()}
	for _, mac := range macs {
		key := normMAC(mac)
		if key == "" {
			return nil, errors.New("无效的设备标识")
		}
		args = append(args, key)
		result[key] = 0
	}
	rows, err := s.metrics.readDB.QueryContext(ctx, `
 SELECT client_key, SUM(proxy_down+proxy_up+direct_down+direct_up)
 FROM client_traffic_series WHERE granularity=60 AND ts>=? AND ts<?
 AND client_key IN (?`+strings.Repeat(",?", len(macs)-1)+`) GROUP BY client_key`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var n int64
		if err := rows.Scan(&key, &n); err != nil {
			return nil, err
		}
		result[key] = n
	}
	return result, rows.Err()
}
