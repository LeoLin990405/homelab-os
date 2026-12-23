package gateway

import (
	"math"
	"sort"
	"time"

	"homelab-agent/internal/sysx"
)

// PingSamples stores seconds into the hour and RTT in ms per target.
// -1 is confirmed packet loss. -2 breaks the jitter sequence without entering the loss rate.
type PingSamples map[string][][2]float64

func (h *HealthHistory) RecordPing(id string, at time.Time, ms float64, state string) {
	switch state {
	case PingOK:
		if math.IsNaN(ms) || math.IsInf(ms, 0) || ms < 0 {
			ms = -2
		}
	case PingTimeout:
		ms = -1
	default:
		ms = -2
	}
	ts := at.Unix()
	h.Mu.Lock()
	defer func() {
		h.pushLocked()
		h.Mu.Unlock()
	}()
	h.pullLocked()
	hour := h.HourLocked(ts / 3600 * 3600)
	if hour.Pings == nil {
		hour.Pings = PingSamples{}
	}
	samples := hour.Pings[id]
	if len(samples) < 125 {
		hour.Pings[id] = append(samples, [2]float64{float64(ts - hour.Ts), ms})
	}
}

type PingQuality struct {
	Target   string   `json:"target"`
	Measured int      `json:"measured"`
	Lost     int      `json:"lost"`
	LossPct  *float64 `json:"lossPct"`
	P95      *float64 `json:"p95Ms"`
	Jitter   *float64 `json:"jitterMs"`
}

func (h *HealthHistory) Quality(now time.Time, window string) []PingQuality {
	step, count, _ := HealthWindow(window)
	since := now.Unix() - step*int64(count)
	h.Mu.Lock()
	h.pullLocked()
	samples := PingSamples{}
	for _, hour := range h.Hours {
		if hour.Ts+3600 <= since {
			continue
		}
		for id, series := range hour.Pings {
			for _, s := range series {
				ts := float64(hour.Ts) + s[0]
				if int64(ts) > since && int64(ts) <= now.Unix() {
					samples[id] = append(samples[id], [2]float64{ts, s[1]})
				}
			}
		}
	}
	h.Mu.Unlock()
	result := make([]PingQuality, 0, 5)
	for _, id := range []string{"cn", "apple", "cloudflare", "google", "github"} {
		q := PingQuality{Target: id}
		var latencies []float64
		var prev, prevAt, delta float64
		pairs := 0
		for _, s := range samples[id] {
			if s[1] >= 0 {
				latencies = append(latencies, s[1])
				if prevAt > 0 && s[0] > prevAt && s[0]-prevAt <= 45 {
					pairs++
					delta += math.Abs(s[1] - prev)
				}
				prev, prevAt = s[1], s[0]
			} else {
				prevAt = 0
				if s[1] == -1 {
					q.Lost++
				}
			}
		}
		q.Measured = len(latencies) + q.Lost
		if q.Measured > 0 {
			q.LossPct = healthPtr(sysx.Round1(100 * float64(q.Lost) / float64(q.Measured)))
		}
		if len(latencies) > 0 {
			sort.Float64s(latencies)
			q.P95 = healthPtr(latencies[(95*len(latencies)+99)/100-1])
		}
		if pairs > 0 {
			q.Jitter = healthPtr(sysx.Round1(delta / float64(pairs)))
		}
		result = append(result, q)
	}
	return result
}
