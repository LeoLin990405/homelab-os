package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"homelab-agent/internal/sysx"
	"homelab-agent/internal/traffic"
)

// One sample a minute from values other collectors already hold: kernel
// conntrack, Mihomo connections and the WAN probe. No new probe or scan.
// Minutes stay in RAM (tmpfs copy on the router); hours go to NVMe once an hour.
const (
	HealthMinuteCap = 24 * 60
	HealthHourCap   = 31 * 24
	HealthSampleGap = time.Minute
	// Connection polls run every 2s, WAN probes every 15s. Both expire
	// before the next minute, so one probe cannot count twice.
	connectionMaxAge = traffic.ActiveAppsMaxAge
	wanProbeMaxAge   = 30 * time.Second
)

type HealthMinute struct {
	Ts     int64   `json:"t"`  // unix seconds, minute start
	CT     int32   `json:"ct"` // -1: no current conntrack snapshot
	RawMH  bool    `json:"raw,omitempty"`
	MH     int32   `json:"mh"` // -1: Mihomo offline or not polled
	Lat    float32 `json:"l"`  // valid when Online, including a rounded zero
	Online bool    `json:"o"`
	NoWan  bool    `json:"nw,omitempty"` // no current WAN probe: neither online nor offline
}

type HealthHour struct {
	Pings   PingSamples `json:"pings,omitempty"`
	Ts      int64       `json:"t"` // unix seconds, hour start
	Samples int         `json:"n,omitempty"`
	NoWan   int         `json:"nw,omitempty"` // samples without a current WAN probe
	CTN     int         `json:"cn,omitempty"` // samples with a current conntrack snapshot
	CTSum   int64       `json:"cs,omitempty"`
	CTMax   int32       `json:"cm,omitempty"`
	MHN     int         `json:"mn,omitempty"`
	MHSum   int64       `json:"ms,omitempty"`
	MHMax   int32       `json:"mm,omitempty"`
	Online  int         `json:"on,omitempty"`
	LatN    int         `json:"ln,omitempty"`
	LatSum  float64     `json:"ls,omitempty"`
	LatMax  float32     `json:"lm,omitempty"`
	// Traffic comes from the minute buckets or, for older hours, the archive.
	HasTraffic bool   `json:"ht,omitempty"`
	ProxyDown  uint64 `json:"pd,omitempty"`
	ProxyUp    uint64 `json:"pu,omitempty"`
	DirectDown uint64 `json:"dd,omitempty"`
	DirectUp   uint64 `json:"du,omitempty"`
	NewConns   uint32 `json:"c,omitempty"`
	// Wi-Fi, averaged over the 5-minute radio samples of the hour.
	WifiN    int `json:"wn,omitempty"`
	Snr5Sum  int `json:"s5,omitempty"`
	Snr5N    int `json:"n5,omitempty"`
	Snr24Sum int `json:"s2,omitempty"`
	Snr24N   int `json:"n2,omitempty"`
	Cli5Sum  int `json:"c5,omitempty"`
	Cli24Sum int `json:"c2,omitempty"`
	WeakSum  int `json:"wk,omitempty"`
}

type HealthHistory struct {
	Probes             ProbeTrace
	assignmentCoverage []ObservationSpan
	Mu                 sync.Mutex
	Minutes            []HealthMinute
	Hours              []HealthHour
	minutePath         string
	HourPath           string
	Backfilled         bool
	backfillTried      time.Time
	onPush             func()
	onPull             func()
}

type HealthHourFile struct {
	AssignmentCoverage []ObservationSpan `json:"assignmentCoverage,omitempty"`
	Probes             []WANObservation  `json:"probeTrace,omitempty"`
	RawMH              bool              `json:"raw,omitempty"`
	Backfilled         bool              `json:"backfilled"`
	Hours              []HealthHour      `json:"hours"`
}

func NewHealthHistory(dataDir string, router bool, onSpinningDisk func(string) bool) *HealthHistory {
	if dataDir == "" || (onSpinningDisk != nil && onSpinningDisk(dataDir)) {
		return &HealthHistory{}
	}
	h := &HealthHistory{
		HourPath:   filepath.Join(dataDir, "health-hours.json"),
		minutePath: filepath.Join(dataDir, "health-minutes.json"),
	}
	if router {
		h.minutePath = "/tmp/homelab-health-minutes.json"
	}
	now := time.Now().Unix()
	if b, err := ReadFixedFile(h.HourPath, 12<<20); err == nil {
		var file HealthHourFile
		if json.Unmarshal(b, &file) == nil {
			// Older files mixed direct flows into Mihomo and could mark a
			// cancelled backfill complete. Keep their other history.
			h.Probes.Restore(file.Probes, now)
			h.assignmentCoverage = file.AssignmentCoverage
			h.Backfilled = file.RawMH && file.Backfilled
			for _, x := range file.Hours {
				if !file.RawMH {
					x.MHN, x.MHSum, x.MHMax = 0, 0, 0
				}
				// Files written before conntrack validity was tracked counted every sample.
				if x.CTN == 0 && x.CTSum > 0 {
					x.CTN = x.Samples
				}
				if x.Ts > now-HealthHourCap*3600 && x.Ts <= now && (len(h.Hours) == 0 || x.Ts > h.Hours[len(h.Hours)-1].Ts) {
					h.Hours = append(h.Hours, x)
				}
			}
		}
	}
	if b, err := os.ReadFile(h.minutePath); err == nil && len(b) < 1<<20 {
		var minutes []HealthMinute
		if json.Unmarshal(b, &minutes) == nil {
			for _, x := range minutes {
				if !x.RawMH {
					x.MH = -1
					if x.CT == 0 {
						x.CT = -1
					}
				}
				if x.Ts > now-HealthMinuteCap*60 && x.Ts <= now && (len(h.Minutes) == 0 || x.Ts > h.Minutes[len(h.Minutes)-1].Ts) {
					h.Minutes = append(h.Minutes, x)
				}
			}
		}
	}
	return h
}

// Attach connects optional root bridge state synchronization callbacks invoked under h.Mu.
func (h *HealthHistory) Attach(onPush, onPull func()) {
	h.Mu.Lock()
	h.onPush = onPush
	h.onPull = onPull
	h.Mu.Unlock()
}

func (h *HealthHistory) pullLocked() {
	if h.onPull != nil {
		h.onPull()
	}
}

func (h *HealthHistory) pushLocked() {
	if h.onPush != nil {
		h.onPush()
	}
}

func (h *HealthHistory) HourLocked(ts int64) *HealthHour {
	for i := len(h.Hours) - 1; i >= 0 && h.Hours[i].Ts >= ts; i-- {
		if h.Hours[i].Ts == ts {
			return &h.Hours[i]
		}
	}
	h.Hours = append(h.Hours, HealthHour{Ts: ts})
	for i := len(h.Hours) - 1; i > 0 && h.Hours[i].Ts < h.Hours[i-1].Ts; i-- {
		h.Hours[i], h.Hours[i-1] = h.Hours[i-1], h.Hours[i]
	}
	if over := len(h.Hours) - HealthHourCap; over > 0 {
		h.Hours = append(h.Hours[:0], h.Hours[over:]...)
	}
	if ts < h.Hours[0].Ts {
		return &HealthHour{Ts: ts} // older than the ring: accept and drop
	}
	return h.HourLocked(ts)
}

// HealthSample is one minute of inputs. A source whose timestamp is missing or stale is recorded as missing, never as zero.
type HealthSample struct {
	At           time.Time
	CT           int
	CTAt         time.Time
	Mihomo       int
	MihomoOnline bool
	MihomoAt     time.Time
	LatencyMs    float64
	WanOnline    bool
	WanAt        time.Time
}

func (s HealthSample) fresh(at time.Time, maxAge time.Duration) bool {
	age := s.At.Sub(at)
	return !at.IsZero() && age >= 0 && age <= maxAge
}

// RecordWithWAN stores one sample with the WAN probe optionally missing.
func (h *HealthHistory) RecordWithWAN(now time.Time, ct, mihomo int, mihomoOnline bool, latencyMs float64, wanOnline, wanProbed bool) (rolled bool) {
	in := HealthSample{At: now, CT: ct, CTAt: now, Mihomo: mihomo, MihomoOnline: mihomoOnline, MihomoAt: now}
	if wanProbed {
		in.WanAt = now
	}
	if wanOnline {
		in.WanOnline, in.LatencyMs = true, latencyMs
	}
	return h.RecordSample(in)
}

func (h *HealthHistory) RecordSample(in HealthSample) (rolled bool) {
	m := HealthMinute{Ts: in.At.Unix() / 60 * 60, CT: -1, MH: -1, RawMH: true, NoWan: !in.fresh(in.WanAt, wanProbeMaxAge)}
	if in.fresh(in.CTAt, connectionMaxAge) {
		m.CT = int32(in.CT)
	}
	if in.MihomoOnline && in.fresh(in.MihomoAt, connectionMaxAge) {
		m.MH = int32(in.Mihomo)
	}
	if !m.NoWan && in.WanOnline {
		m.Lat, m.Online = float32(in.LatencyMs), true
	}
	h.Mu.Lock()
	defer func() {
		h.pushLocked()
		h.Mu.Unlock()
	}()
	h.pullLocked()
	if n := len(h.Minutes); n > 0 && h.Minutes[n-1].Ts >= m.Ts {
		return false
	}
	rolled = len(h.Minutes) == 0 || h.Minutes[len(h.Minutes)-1].Ts/3600 != m.Ts/3600
	h.Minutes = append(h.Minutes, m)
	if over := len(h.Minutes) - HealthMinuteCap; over > 0 {
		h.Minutes = append(h.Minutes[:0], h.Minutes[over:]...)
	}
	hourTs := m.Ts / 3600 * 3600

	h.HourLocked(hourTs).Add(m.asHour())
	return rolled
}

// asHour is the minute as a one-sample roll-up. Missing sources add nothing
// to their own counters, so they stay out of every average.
func (m HealthMinute) asHour() HealthHour {
	x := HealthHour{Samples: 1}
	if m.CT >= 0 {
		x.CTN, x.CTSum, x.CTMax = 1, int64(m.CT), m.CT
	}
	if m.MH >= 0 {
		x.MHN, x.MHSum, x.MHMax = 1, int64(m.MH), m.MH
	}
	if m.NoWan {
		x.NoWan = 1
	}
	if m.Online {
		x.Online = 1
		x.LatN, x.LatSum, x.LatMax = 1, float64(m.Lat), m.Lat
	}
	return x
}

// Add merges the sampled counters of x. Traffic and Wi-Fi are set elsewhere.
func (hr *HealthHour) Add(x HealthHour) {
	hr.Samples += x.Samples
	hr.NoWan += x.NoWan
	hr.CTN += x.CTN
	hr.CTSum += x.CTSum
	hr.CTMax = max(hr.CTMax, x.CTMax)
	hr.MHN += x.MHN
	hr.MHSum += x.MHSum
	hr.MHMax = max(hr.MHMax, x.MHMax)
	hr.Online += x.Online
	hr.LatN += x.LatN
	hr.LatSum += x.LatSum
	hr.LatMax = max(hr.LatMax, x.LatMax)
}

func (h *HealthHistory) SetTraffic(ts int64, pd, pu, dd, du uint64, conns uint32, overwrite bool) {
	h.Mu.Lock()
	defer func() {
		h.pushLocked()
		h.Mu.Unlock()
	}()
	h.pullLocked()
	if ts <= time.Now().Unix()-HealthHourCap*3600 {
		return
	}
	hr := h.HourLocked(ts)
	if hr.HasTraffic && !overwrite {
		return
	}
	hr.HasTraffic, hr.ProxyDown, hr.ProxyUp, hr.DirectDown, hr.DirectUp, hr.NewConns = true, pd, pu, dd, du, conns
}

func (h *HealthHistory) SetWifi(ts int64, pts []RadioSample) {
	h.Mu.Lock()
	defer func() {
		h.pushLocked()
		h.Mu.Unlock()
	}()
	h.pullLocked()
	hr := h.HourLocked(ts)
	hr.WifiN, hr.Snr5Sum, hr.Snr5N, hr.Snr24Sum, hr.Snr24N, hr.Cli5Sum, hr.Cli24Sum, hr.WeakSum = 0, 0, 0, 0, 0, 0, 0, 0
	for _, p := range pts {
		if p.Ts < ts || p.Ts >= ts+3600 {
			continue
		}
		hr.WifiN++
		hr.Cli5Sum += p.Clients5g
		hr.Cli24Sum += p.Clients24g
		hr.WeakSum += p.WeakClients
		if p.AvgSnr5g > 0 {
			hr.Snr5Sum += p.AvgSnr5g
			hr.Snr5N++
		}
		if p.AvgSnr24g > 0 {
			hr.Snr24Sum += p.AvgSnr24g
			hr.Snr24N++
		}
	}
}

func (h *HealthHistory) Persist(hours bool) {
	if h.HourPath == "" {
		return
	}
	h.Mu.Lock()
	h.pullLocked()
	minutes, _ := json.Marshal(h.Minutes)
	var hourJSON []byte
	if hours {
		hourJSON, _ = json.Marshal(HealthHourFile{AssignmentCoverage: h.assignmentCoverage, Probes: h.Probes.Snapshot(), RawMH: true, Backfilled: h.Backfilled, Hours: h.Hours})
	}
	h.Mu.Unlock()
	_ = sysx.Replace(h.minutePath, minutes, 0o600, false)
	if hours {
		_ = sysx.Replace(h.HourPath, hourJSON, 0o600, false)
	}
}

// MinuteTraffic sums the in-memory minute buckets of [start,end).
func MinuteTraffic(tc *traffic.Collector, start, end int64) (pd, pu, dd, du uint64, conns uint32, seen bool) {
	if tc == nil {
		return
	}
	tc.Mu.RLock()
	defer tc.Mu.RUnlock()
	add := func(b *traffic.TrafficMinuteBucket) {
		if b != nil && b.MinuteUnix >= start && b.MinuteUnix < end {
			pd, pu, dd, du, conns, seen = pd+b.ProxyDown, pu+b.ProxyUp, dd+b.DirectDown, du+b.DirectUp, conns+b.Conns, true
		}
	}
	for m := start; m < end; m += 60 {
		add(tc.Sealed[m])
	}
	add(tc.Current)
	return
}

// BuildHealthSample reads WAN probe state under mu and combines it with live traffic counters.
func BuildHealthSample(now time.Time, mu *sync.Mutex, wanAt *time.Time, wanOnline *bool, wanLat *float64, ct *ConntrackSnapshot, sum *traffic.LiveMihomoConnSummary) HealthSample {
	in := HealthSample{At: now}
	mu.Lock()
	in.WanAt, in.WanOnline, in.LatencyMs = *wanAt, *wanOnline, *wanLat
	mu.Unlock()
	if ct != nil {
		in.CT, in.CTAt = ct.Total, ct.SampledAt
	}
	if sum != nil {
		in.Mihomo, in.MihomoOnline, in.MihomoAt = sum.MihomoConnections, sum.Online, sum.SampledAt
	}
	return in
}

// HealthSamplerDeps supplies runtime readers for RunHealthSampler.
type HealthSamplerDeps struct {
	Sample        func(now time.Time) HealthSample
	Traffic       *traffic.Collector
	RadioSnapshot func() []RadioSample
}

// RunHealthSampler ticks once a minute, rolling samples, traffic, and Wi-Fi into h.
func RunHealthSampler(ctx context.Context, h *HealthHistory, deps HealthSamplerDeps) {
	tick := time.NewTicker(HealthSampleGap)
	defer tick.Stop()
	for n := 0; ; n++ {
		now := time.Now()
		rolled := h.RecordSample(deps.Sample(now))
		// Close the previous hour (and refresh the running one) from data already in memory.
		cur := now.Unix() / 3600 * 3600
		for _, ts := range []int64{cur - 3600, cur} {
			if ts == cur || rolled {
				if deps.Traffic != nil {
					if pd, pu, dd, du, c, ok := MinuteTraffic(deps.Traffic, ts, ts+3600); ok {
						h.SetTraffic(ts, pd, pu, dd, du, c, true)
					}
				}
				if deps.RadioSnapshot != nil {
					h.SetWifi(ts, deps.RadioSnapshot())
				}
			}
		}
		if rolled || n%5 == 4 {
			h.Persist(rolled)
		}
		select {
		case <-ctx.Done():
			h.Persist(true)
			return
		case <-tick.C:
		}
	}
}

// Backfill reads archived hours once so traffic recorded before this
// history existed is not shown as missing. It runs inside a history slot.
// Only a pass that read every hour marks the history as backfilled.
func (h *HealthHistory) Backfill(ctx context.Context, tc *traffic.Collector) {
	h.Mu.Lock()
	h.pullLocked()
	now := time.Now()
	// A damaged archive is retried at most twice an hour, never per request.
	done := h.Backfilled || tc == nil || now.Sub(h.backfillTried) < 30*time.Minute
	if !done {
		h.backfillTried = now
	}
	h.Mu.Unlock()
	if done {
		return
	}
	start := now.Add(-HealthHourCap * time.Hour).Truncate(time.Hour).Unix()
	end := now.Truncate(time.Hour).Unix()
	tc.Mu.RLock()
	hotSince := tc.HotSince
	hot := make([]*traffic.HourlyTrafficRollup, 0, len(tc.Hourly))
	for ts, hr := range tc.Hourly {
		if ts >= start && ts < end {
			hot = append(hot, hr)
		}
	}
	tc.Mu.RUnlock()
	complete := true
	for hr, err := range tc.ArchivedHours(ctx, hot, start, end, hotSince) {
		if err != nil || ctx.Err() != nil {
			complete = false
			break
		}
		h.SetTraffic(hr.HourUnix, hr.ProxyDown, hr.ProxyUp, hr.DirectDown, hr.DirectUp, hr.Conns, false)
	}
	// The iterator also just stops when the request goes away or the time
	// runs out. Such a pass read only part of the archive.
	h.Mu.Lock()
	defer func() {
		h.pushLocked()
		h.Mu.Unlock()
	}()
	cause := ctx.Err()
	switch {
	case cause == nil && complete:
		h.Backfilled = true
	case errors.Is(cause, context.Canceled):
		// The viewer left. Nothing is wrong with the archive: the next request may try again.
		h.backfillTried = time.Time{}
	}
}
