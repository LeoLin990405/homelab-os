package store

import (
	"context"
	"math"
	"strings"
	"time"
)

// ClientThroughputPoint represents one chronologically aligned throughput bucket for a device.
type ClientThroughputPoint struct {
	Ts           int64   `json:"ts"`
	Label        string  `json:"label"`
	DownMbps     float64 `json:"downMbps"`     // average rate over this bucket
	UpMbps       float64 `json:"upMbps"`       // average rate over this bucket
	PeakDownMbps float64 `json:"peakDownMbps"` // true peak minute rate inside this bucket
	PeakUpMbps   float64 `json:"peakUpMbps"`
	DownBytes    uint64  `json:"downBytes"`
	UpBytes      uint64  `json:"upBytes"`
	ProxyBytes   uint64  `json:"proxyBytes"`
	DirectBytes  uint64  `json:"directBytes"`
	Conns        uint32  `json:"conns"`
}

// ClientThroughputResponse is returned by GET /api/v1/clients/throughput.
type ClientThroughputResponse struct {
	OK             bool                    `json:"ok"`
	Window         string                  `json:"window"`
	StepSec        int                     `json:"stepSec"`
	RetentionDays  int                     `json:"retentionDays"`
	ClientKey      string                  `json:"clientKey,omitempty"`
	MAC            string                  `json:"mac,omitempty"`
	IP             string                  `json:"ip,omitempty"`
	TotalDownBytes uint64                  `json:"totalDownBytes"`
	TotalUpBytes   uint64                  `json:"totalUpBytes"`
	PeakDownMbps   float64                 `json:"peakDownMbps"`
	PeakUpMbps     float64                 `json:"peakUpMbps"`
	Points         []ClientThroughputPoint `json:"points"`
}

type throughputWindowSpec struct {
	window      string
	granularity int
	stepSec     int
	labelFmt    string
	startTs     int64
	endTs       int64
	dayMode     bool
}

type throughputBucketAcc struct {
	pd, pu, dd, du uint64
	pkDown, pkUp   float64
	conns          uint32
}

func resolveThroughputWindow(window string, now time.Time) throughputWindowSpec {
	loc := now.Location()
	spec := throughputWindowSpec{window: window}
	switch window {
	case "1h":
		spec.granularity, spec.stepSec, spec.labelFmt = GranularityMinute, 60, "15:04"
		spec.endTs = (now.Unix() / 60) * 60
		spec.startTs = spec.endTs - 59*60
	case "6h":
		spec.granularity, spec.stepSec, spec.labelFmt = GranularityMinute, 300, "15:04"
		spec.endTs = (now.Unix() / 300) * 300
		spec.startTs = spec.endTs - 71*300
	case "7d":
		spec.granularity, spec.stepSec, spec.labelFmt = GranularityHour, 3600, "01-02 15:00"
		spec.endTs = (now.Unix() / 3600) * 3600
		spec.startTs = spec.endTs - (7*24-1)*3600
	case "30d":
		spec.granularity, spec.stepSec, spec.labelFmt, spec.dayMode = GranularityHour, 86400, "01-02", true
		today := localMidnight(now, loc)
		spec.endTs = today.Unix()
		spec.startTs = today.AddDate(0, 0, -29).Unix()
	case "90d":
		spec.granularity, spec.stepSec, spec.labelFmt, spec.dayMode = GranularityHour, 86400, "01-02", true
		today := localMidnight(now, loc)
		spec.endTs = today.Unix()
		spec.startTs = today.AddDate(0, 0, -89).Unix()
	default:
		spec.window = "24h"
		spec.granularity, spec.stepSec, spec.labelFmt = GranularityMinute, 900, "15:04"
		spec.endTs = (now.Unix() / 900) * 900
		spec.startTs = spec.endTs - 95*900
	}
	return spec
}

func (s *Store) loadThroughputBuckets(ctx context.Context, key string, spec throughputWindowSpec, loc *time.Location) (map[int64]*throughputBucketAcc, error) {
	queryEnd := spec.endTs + int64(spec.stepSec)
	rows, err := s.metrics.readDB.QueryContext(ctx, `
		SELECT ts, proxy_down, proxy_up, direct_down, direct_up, peak_down_bps, peak_up_bps, conns
		FROM client_traffic_series
		WHERE client_key = ? AND granularity = ? AND ts >= ? AND ts < ?
		ORDER BY ts ASC
	`, key, spec.granularity, spec.startTs, queryEnd)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	buckets := make(map[int64]*throughputBucketAcc)
	for rows.Next() {
		var (
			ts                 int64
			pd, pu, dd, du, cn int64
			pkD, pkU           float64
		)
		if err := rows.Scan(&ts, &pd, &pu, &dd, &du, &pkD, &pkU, &cn); err != nil {
			return nil, err
		}
		var slot int64
		if spec.dayMode {
			slot = localMidnight(time.Unix(ts, 0).In(loc), loc).Unix()
		} else {
			slot = (ts / int64(spec.stepSec)) * int64(spec.stepSec)
		}
		a := buckets[slot]
		if a == nil {
			a = &throughputBucketAcc{}
			buckets[slot] = a
		}
		if pd > 0 {
			a.pd += uint64(pd)
		}
		if pu > 0 {
			a.pu += uint64(pu)
		}
		if dd > 0 {
			a.dd += uint64(dd)
		}
		if du > 0 {
			a.du += uint64(du)
		}
		if pkD > a.pkDown {
			a.pkDown = pkD
		}
		if pkU > a.pkUp {
			a.pkUp = pkU
		}
		if cn > 0 {
			a.conns += uint32(cn)
		}
	}
	return buckets, rows.Err()
}

func buildThroughputPoints(spec throughputWindowSpec, buckets map[int64]*throughputBucketAcc, loc *time.Location, resp *ClientThroughputResponse) []ClientThroughputPoint {
	var slots []int64
	if spec.dayMode {
		for cur := time.Unix(spec.startTs, 0).In(loc); !cur.After(time.Unix(spec.endTs, 0).In(loc)); cur = cur.AddDate(0, 0, 1) {
			slots = append(slots, cur.Unix())
		}
	} else {
		for sl := spec.startTs; sl <= spec.endTs; sl += int64(spec.stepSec) {
			slots = append(slots, sl)
		}
	}

	pts := make([]ClientThroughputPoint, 0, len(slots))
	for _, slot := range slots {
		pt := ClientThroughputPoint{
			Ts:    slot,
			Label: time.Unix(slot, 0).In(loc).Format(spec.labelFmt),
		}
		if a := buckets[slot]; a != nil {
			pt.DownBytes = a.pd + a.dd
			pt.UpBytes = a.pu + a.du
			pt.ProxyBytes = a.pd + a.pu
			pt.DirectBytes = a.dd + a.du
			pt.Conns = a.conns
			pt.DownMbps = roundMbps(float64(pt.DownBytes) * 8.0 / float64(spec.stepSec) / 1e6)
			pt.UpMbps = roundMbps(float64(pt.UpBytes) * 8.0 / float64(spec.stepSec) / 1e6)
			pt.PeakDownMbps = roundMbps(a.pkDown / 1e6)
			if pt.PeakDownMbps < pt.DownMbps {
				pt.PeakDownMbps = pt.DownMbps
			}
			pt.PeakUpMbps = roundMbps(a.pkUp / 1e6)
			if pt.PeakUpMbps < pt.UpMbps {
				pt.PeakUpMbps = pt.UpMbps
			}
			resp.TotalDownBytes += pt.DownBytes
			resp.TotalUpBytes += pt.UpBytes
			if pt.PeakDownMbps > resp.PeakDownMbps {
				resp.PeakDownMbps = pt.PeakDownMbps
			}
			if pt.PeakUpMbps > resp.PeakUpMbps {
				resp.PeakUpMbps = pt.PeakUpMbps
			}
		}
		pts = append(pts, pt)
	}
	return pts
}

// QueryClientThroughput returns chronological, local-timezone-aligned, gap-filled persisted
// throughput buckets for a single client across 1h / 6h / 24h / 7d / 30d / 90d.
// Uses pure index lookup on canonical client_key (never OR client_ip) so DHCP reuse never mixes devices.
func (s *Store) QueryClientThroughput(ctx context.Context, mac, ip, window string, now time.Time) (ClientThroughputResponse, error) {
	key := CanonicalClientKey(mac, ip)
	loc := now.Location()
	spec := resolveThroughputWindow(window, now)

	resp := ClientThroughputResponse{
		OK:            true,
		Window:        spec.window,
		StepSec:       spec.stepSec,
		RetentionDays: RetentionDays,
		ClientKey:     key,
		MAC:           normMAC(mac),
		IP:            strings.TrimSpace(ip),
	}
	if s == nil || s.metrics == nil || s.metrics.readDB == nil || key == "" {
		resp.Points = []ClientThroughputPoint{}
		return resp, nil
	}

	buckets, err := s.loadThroughputBuckets(ctx, key, spec, loc)
	if err != nil {
		return resp, err
	}
	resp.Points = buildThroughputPoints(spec, buckets, loc, &resp)
	return resp, nil
}

func localMidnight(t time.Time, loc *time.Location) time.Time {
	lt := t.In(loc)
	return time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, loc)
}

// ClientSparkline holds recent persisted minute-level RX/TX Mbps arrays for UI hydration.
type ClientSparkline struct {
	Rx []float64
	Tx []float64
}

// QueryRecentClientSparklines returns the last N minutes (capped at 120) of persisted RX/TX Mbps
// keyed strictly by canonical client_key (uppercase MAC or "ip:<addr>").
func (s *Store) QueryRecentClientSparklines(ctx context.Context, minutes int, now time.Time) (map[string]ClientSparkline, error) {
	out := make(map[string]ClientSparkline)
	if s == nil || s.metrics == nil || s.metrics.readDB == nil || minutes <= 0 {
		return out, nil
	}
	if minutes > 120 {
		minutes = 120
	}
	endMin := (now.Unix() / 60) * 60
	startMin := endMin - int64(minutes-1)*60

	rows, err := s.metrics.readDB.QueryContext(ctx, `
		SELECT ts, client_key, proxy_down + direct_down, proxy_up + direct_up
		FROM client_traffic_series
		WHERE granularity = 60 AND ts >= ? AND ts <= ?
	`, startMin, endMin)
	if err != nil {
		return out, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			ts       int64
			key      string
			down, up int64
		)
		if err := rows.Scan(&ts, &key, &down, &up); err != nil {
			return out, err
		}
		idx := int((ts - startMin) / 60)
		if key == "" || idx < 0 || idx >= minutes {
			continue
		}
		sp, ok := out[key]
		if !ok {
			sp = ClientSparkline{
				Rx: make([]float64, minutes),
				Tx: make([]float64, minutes),
			}
			out[key] = sp
		}
		sp.Rx[idx] = roundMbps(float64(down) * 8.0 / 60.0 / 1e6)
		sp.Tx[idx] = roundMbps(float64(up) * 8.0 / 60.0 / 1e6)
	}
	return out, rows.Err()
}

func roundMbps(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return math.Round(v*1000) / 1000
}
