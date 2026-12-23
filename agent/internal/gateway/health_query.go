package gateway

import (
	"time"

	"homelab-agent/internal/sysx"
	"homelab-agent/internal/traffic"
)

type HealthPoint struct {
	Ts int64 `json:"ts"` // unix seconds, bucket start
	// Bytes; absent when no traffic record covers the bucket.
	Down       *uint64  `json:"down,omitempty"`
	Up         *uint64  `json:"up,omitempty"`
	Proxy      *uint64  `json:"proxy,omitempty"`
	NewConns   *uint32  `json:"newConns,omitempty"`
	Kernel     *int     `json:"kernel,omitempty"` // average conntrack entries
	KernelMax  *int     `json:"kernelMax,omitempty"`
	Mihomo     *int     `json:"mihomo,omitempty"` // average live Mihomo connections
	MihomoMax  *int     `json:"mihomoMax,omitempty"`
	Probes     int      `json:"probes,omitempty"`
	ProbesOK   int      `json:"probesOk,omitempty"`
	LatencyMs  *float64 `json:"latencyMs,omitempty"`
	LatencyMax *float64 `json:"latencyMax,omitempty"`
	Snr5       *int     `json:"snr5,omitempty"`
	Snr24      *int     `json:"snr24,omitempty"`
	Clients5   *float64 `json:"clients5,omitempty"`
	Clients24  *float64 `json:"clients24,omitempty"`
	Weak       *float64 `json:"weak,omitempty"`
}

type HealthAcc struct {
	HealthHour
	Traffic bool
}

func (acc *HealthAcc) Add(x HealthHour) {
	acc.HealthHour.Add(x)
	if x.HasTraffic {
		acc.Traffic = true
		acc.ProxyDown += x.ProxyDown
		acc.ProxyUp += x.ProxyUp
		acc.DirectDown += x.DirectDown
		acc.DirectUp += x.DirectUp
		acc.NewConns += x.NewConns
	}
	acc.WifiN += x.WifiN
	acc.Snr5Sum += x.Snr5Sum
	acc.Snr5N += x.Snr5N
	acc.Snr24Sum += x.Snr24Sum
	acc.Snr24N += x.Snr24N
	acc.Cli5Sum += x.Cli5Sum
	acc.Cli24Sum += x.Cli24Sum
	acc.WeakSum += x.WeakSum
}

func healthPtr[T any](v T) *T { return &v }

func (acc *HealthAcc) Point(ts int64) HealthPoint {
	p := HealthPoint{Ts: ts, Probes: max(acc.Samples-acc.NoWan, 0), ProbesOK: acc.Online}
	if acc.Traffic {
		p.Down, p.Up = healthPtr(acc.ProxyDown+acc.DirectDown), healthPtr(acc.ProxyUp+acc.DirectUp)
		p.Proxy, p.NewConns = healthPtr(acc.ProxyDown+acc.ProxyUp), healthPtr(acc.NewConns)
	}
	if acc.CTN > 0 {
		p.Kernel, p.KernelMax = healthPtr(int(acc.CTSum/int64(acc.CTN))), healthPtr(int(acc.CTMax))
	}
	if acc.MHN > 0 {
		p.Mihomo, p.MihomoMax = healthPtr(int(acc.MHSum/int64(acc.MHN))), healthPtr(int(acc.MHMax))
	}
	if acc.LatN > 0 {
		p.LatencyMs, p.LatencyMax = healthPtr(sysx.Round1(acc.LatSum/float64(acc.LatN))), healthPtr(sysx.Round1(float64(acc.LatMax)))
	}
	if acc.Snr5N > 0 {
		p.Snr5 = healthPtr(acc.Snr5Sum / acc.Snr5N)
	}
	if acc.Snr24N > 0 {
		p.Snr24 = healthPtr(acc.Snr24Sum / acc.Snr24N)
	}
	if acc.WifiN > 0 {
		n := float64(acc.WifiN)
		p.Clients5, p.Clients24, p.Weak = healthPtr(sysx.Round1(float64(acc.Cli5Sum)/n)), healthPtr(sysx.Round1(float64(acc.Cli24Sum)/n)), healthPtr(sysx.Round1(float64(acc.WeakSum)/n))
	}
	return p
}

func HealthWindow(window string) (step int64, count int, ok bool) {
	switch window {
	case "1h":
		return 60, 60, true
	case "1d":
		return 3600, 24, true
	case "1w":
		return 6 * 3600, 28, true
	case "1m":
		return 24 * 3600, 30, true
	}
	return 0, 0, false
}

// Series aligns every source on the same buckets. A bucket without a record
// keeps its fields absent: the chart leaves it empty instead of drawing zero.
func (h *HealthHistory) Series(now time.Time, window string, tc *traffic.Collector, radio []RadioSample) []HealthPoint {
	step, count, ok := HealthWindow(window)
	if !ok {
		return nil
	}
	// Day buckets follow the local calendar day, the others the clock.
	_, offset := now.Zone()
	last := (now.Unix()+int64(offset))/step*step - int64(offset)
	first := last - int64(count-1)*step
	accs := make([]HealthAcc, count)
	at := func(ts int64) *HealthAcc {
		if ts < first || ts >= last+step {
			return nil
		}
		return &accs[(ts-first)/step]
	}
	h.Mu.Lock()
	h.pullLocked()
	if step == 60 {
		for _, m := range h.Minutes {
			if acc := at(m.Ts); acc != nil {
				acc.Add(m.asHour())
			}
		}
	} else {
		for _, x := range h.Hours {
			if acc := at(x.Ts); acc != nil {
				acc.Add(x)
			}
		}
	}
	h.Mu.Unlock()
	if step == 60 && tc != nil {
		tc.Mu.RLock()
		for i := range accs {
			ts := first + int64(i)*60
			b := tc.Sealed[ts]
			if b == nil && tc.Current != nil && tc.Current.MinuteUnix == ts {
				b = tc.Current
			}
			if b != nil {
				accs[i].Add(HealthHour{HasTraffic: true, ProxyDown: b.ProxyDown, ProxyUp: b.ProxyUp, DirectDown: b.DirectDown, DirectUp: b.DirectUp, NewConns: b.Conns})
			}
		}
		tc.Mu.RUnlock()
	}
	if step <= 3600 {
		// The 5-minute radio ring is finer than the hour roll-up: use it directly.
		for i := range accs {
			accs[i].WifiN, accs[i].Snr5Sum, accs[i].Snr5N, accs[i].Snr24Sum, accs[i].Snr24N = 0, 0, 0, 0, 0
			accs[i].Cli5Sum, accs[i].Cli24Sum, accs[i].WeakSum = 0, 0, 0
		}
		for _, p := range radio {
			// A 5-minute sample belongs to the bucket that contains its start.
			if acc := at(p.Ts / step * step); acc != nil {
				x := HealthHour{WifiN: 1, Cli5Sum: p.Clients5g, Cli24Sum: p.Clients24g, WeakSum: p.WeakClients}
				if p.AvgSnr5g > 0 {
					x.Snr5Sum, x.Snr5N = p.AvgSnr5g, 1
				}
				if p.AvgSnr24g > 0 {
					x.Snr24Sum, x.Snr24N = p.AvgSnr24g, 1
				}
				acc.Add(x)
			}
		}
	}
	out := make([]HealthPoint, count)
	for i := range accs {
		out[i] = accs[i].Point(first + int64(i)*step)
	}
	return out
}

type MonthTraffic struct {
	Since    int64  `json:"since"` // first hour covered, unix seconds
	Complete bool   `json:"complete"`
	Missing  int    `json:"missingHours,omitempty"` // finished hours after Since without a record
	Down     uint64 `json:"down"`
	Up       uint64 `json:"up"`
	Proxy    uint64 `json:"proxy"`
}

// Month sums the recorded hours of the current calendar month. The total is
// complete only when every finished hour since the first of the month has a
// record and the archive those records came from reports no lost hour.
func (h *HealthHistory) Month(now time.Time, tc *traffic.Collector) *MonthTraffic {
	y, mo, _ := now.Date()
	start := time.Date(y, mo, 1, 0, 0, 0, 0, now.Location()).Unix()
	cur := now.Unix() / 3600 * 3600
	h.Mu.Lock()
	h.pullLocked()
	var out MonthTraffic
	covered := 0
	for _, x := range h.Hours {
		if x.Ts < start || x.Ts > cur || !x.HasTraffic {
			continue
		}
		if out.Since == 0 {
			out.Since = x.Ts
		}
		if x.Ts < cur {
			covered++
		}
		out.Down += x.ProxyDown + x.DirectDown
		out.Up += x.ProxyUp + x.DirectUp
		out.Proxy += x.ProxyDown + x.ProxyUp
	}
	h.Mu.Unlock()
	if out.Since == 0 {
		return nil
	}
	firstHour := (start + 3599) / 3600 * 3600
	if from := max(out.Since, firstHour); cur > from {
		out.Missing = max(int((cur-from)/3600)-covered, 0)
	}
	out.Complete = out.Since <= firstHour && out.Missing == 0 && (tc == nil || !tc.HasArchiveGap(start, now.Unix()))
	if out.Complete && tc != nil {
		// The loader records corrupt day files separately from the lost-hour log.
		for day := range tc.BadDays {
			if d, err := time.ParseInLocation("2006-01-02", day, cstZone); err == nil && d.Unix() <= now.Unix() && d.Unix()+86400 > start {
				out.Complete = false
				break
			}
		}
	}
	return &out
}
