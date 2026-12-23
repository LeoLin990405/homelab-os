package hardware

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
)

const (
	radioHistoryStepSec = 300 // 5-minute buckets
	radioHistoryMaxPts  = 288 // 24 hours
)

// RadioHistoryPoint captures one 5-minute Wi-Fi RF and client SNR snapshot.
type RadioHistoryPoint struct {
	Ts           int64  `json:"ts"`
	Label        string `json:"label"`
	Noise5g      int    `json:"noise5g"`
	Noise24g     int    `json:"noise24g"`
	CoChan5g     int    `json:"coChan5g"`
	CoChan24g    int    `json:"coChan24g"`
	Neighbors5g  int    `json:"neighbors5g"`
	Neighbors24g int    `json:"neighbors24g"`
	Clients5g    int    `json:"clients5g"`
	Clients24g   int    `json:"clients24g"`
	AvgSnr5g     int    `json:"avgSnr5g"`
	AvgSnr24g    int    `json:"avgSnr24g"`
	WeakClients  int    `json:"weakClients"`
}

// RadioClientSample holds the subset of wireless station state needed for SNR history.
type RadioClientSample struct {
	Ifname    string
	Band      string
	Online    bool
	SignalDbm int
	SNR       int
}

// RadioHistoryStore persists a 24h 5-minute ring of RF and SNR telemetry on NVMe.
type RadioHistoryStore struct {
	path        string
	mu          sync.RWMutex
	saveMu      sync.Mutex
	points      []RadioHistoryPoint
	dirty       bool
	version     uint64
	savedVer    uint64
	lastSaved   time.Time
	nextRetryAt time.Time
}

// NewRadioHistoryStore initializes a RadioHistoryStore backed by dataDir/radio-history.json.
func NewRadioHistoryStore(dataDir string) *RadioHistoryStore {
	s := &RadioHistoryStore{
		path:   filepath.Join(dataDir, "radio-history.json"),
		points: make([]RadioHistoryPoint, 0, 64),
	}
	s.load()
	return s
}

func (s *RadioHistoryStore) load() {
	raw, err := os.ReadFile(s.path)
	if err != nil || len(raw) == 0 {
		return
	}
	var pts []RadioHistoryPoint
	if json.Unmarshal(raw, &pts) != nil {
		return
	}
	nowUnix := time.Now().Unix()
	cutoff := nowUnix - 24*3600
	byTs := make(map[int64]RadioHistoryPoint, len(pts))
	for _, p := range pts {
		if p.Ts >= cutoff && p.Ts <= nowUnix+radioHistoryStepSec {
			byTs[p.Ts] = p
		}
	}
	kept := make([]RadioHistoryPoint, 0, len(byTs))
	for _, p := range byTs {
		kept = append(kept, p)
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].Ts < kept[j].Ts })
	if len(kept) > radioHistoryMaxPts {
		kept = kept[len(kept)-radioHistoryMaxPts:]
	}
	s.mu.Lock()
	s.points = kept
	s.mu.Unlock()
}

func (s *RadioHistoryStore) persistIfDue(force bool) {
	now := time.Now()
	s.mu.RLock()
	if !s.dirty {
		s.mu.RUnlock()
		return
	}
	if !force {
		if !s.nextRetryAt.IsZero() && now.Before(s.nextRetryAt) {
			s.mu.RUnlock()
			return
		}
		if !s.lastSaved.IsZero() && now.Sub(s.lastSaved) < 4*time.Minute {
			s.mu.RUnlock()
			return
		}
	}
	ver := s.version
	snap := make([]RadioHistoryPoint, len(s.points))
	copy(snap, s.points)
	s.mu.RUnlock()

	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	data, err := json.Marshal(snap)
	if err != nil {
		return
	}
	err = sysx.Replace(s.path, data, 0o600, true)
	s.mu.Lock()
	if err == nil {
		s.savedVer = ver
		s.dirty = s.version != s.savedVer
		s.lastSaved = time.Now()
		s.nextRetryAt = time.Time{}
	} else {
		s.nextRetryAt = time.Now().Add(60 * time.Second)
	}
	s.mu.Unlock()
}

// Flush persists any un-flushed in-memory radio history synchronously (e.g. on shutdown).
func (s *RadioHistoryStore) Flush() {
	s.persistIfDue(true)
}

// Is5GClient reports whether an AP client interface/band belongs to the 5 GHz radio.
func Is5GClient(ifname, band string) bool {
	ifn := strings.ToLower(strings.TrimSpace(ifname))
	if ifn == "wl0" || ifn == "wl16" || strings.HasPrefix(ifn, "wl0.") {
		return true
	}
	if ifn == "wl1" || ifn == "wl17" || strings.HasPrefix(ifn, "wl1.") {
		return false
	}
	return strings.EqualFold(band, "5g")
}

// Record updates or appends the current 5-minute RF bucket from live radio and AP client readings.
func (s *RadioHistoryStore) Record(now time.Time, radios []model.RadioTelemetry, clients []RadioClientSample) {
	if len(radios) == 0 {
		return
	}
	bucketTs := (now.Unix() / radioHistoryStepSec) * radioHistoryStepSec
	pt := RadioHistoryPoint{
		Ts:    bucketTs,
		Label: time.Unix(bucketTs, 0).In(cstZone).Format("15:04"),
	}
	for _, r := range radios {
		if r.Band == "5 GHz" {
			if r.NoiseFloorDbm < 0 {
				pt.Noise5g = r.NoiseFloorDbm
			}
			pt.CoChan5g = r.CoChannelExternal
			pt.Neighbors5g = r.StrongNeighbors
			pt.Clients5g += r.ClientsCount
		} else if r.Band == "2.4 GHz" {
			if pt.Noise24g == 0 && r.NoiseFloorDbm < 0 {
				pt.Noise24g = r.NoiseFloorDbm
				pt.CoChan24g = r.CoChannelExternal
				pt.Neighbors24g = r.StrongNeighbors
			}
			pt.Clients24g += r.ClientsCount
		}
	}
	var sum5, cnt5, sum24, cnt24 int
	for _, c := range clients {
		if !c.Online {
			continue
		}
		if c.SignalDbm >= 0 && c.SNR <= 0 {
			continue // unmeasured wireless client
		}
		is5 := Is5GClient(c.Ifname, c.Band)
		snr := c.SNR
		if snr <= 0 && c.SignalDbm < 0 {
			noise := pt.Noise24g
			if is5 {
				noise = pt.Noise5g
			}
			if noise >= 0 {
				if is5 {
					noise = -96
				} else {
					noise = -91
				}
			}
			snr = c.SignalDbm - noise
			if snr < 0 {
				snr = 0
			}
		}
		if snr < 25 {
			pt.WeakClients++
		}
		if is5 {
			sum5 += snr
			cnt5++
		} else {
			sum24 += snr
			cnt24++
		}
	}
	if cnt5 > 0 {
		pt.AvgSnr5g = sum5 / cnt5
	}
	if cnt24 > 0 {
		pt.AvgSnr24g = sum24 / cnt24
	}

	s.mu.Lock()
	cutoff := bucketTs - int64(radioHistoryMaxPts)*radioHistoryStepSec
	updated := false
	for i := len(s.points) - 1; i >= 0; i-- {
		if s.points[i].Ts == bucketTs {
			s.points[i] = pt
			updated = true
			break
		}
		if s.points[i].Ts < bucketTs {
			break
		}
	}
	if !updated {
		s.points = append(s.points, pt)
		if len(s.points) > 1 && s.points[len(s.points)-2].Ts > bucketTs {
			sort.Slice(s.points, func(i, j int) bool { return s.points[i].Ts < s.points[j].Ts })
		}
	}
	trim := 0
	for trim < len(s.points) && s.points[trim].Ts < cutoff {
		trim++
	}
	if trim > 0 {
		s.points = append([]RadioHistoryPoint(nil), s.points[trim:]...)
	}
	if len(s.points) > radioHistoryMaxPts {
		s.points = append([]RadioHistoryPoint(nil), s.points[len(s.points)-radioHistoryMaxPts:]...)
	}
	s.version++
	s.dirty = true
	s.mu.Unlock()

	s.persistIfDue(false)
}

// Snapshot returns the last 24 hours of radio history points.
func (s *RadioHistoryStore) Snapshot() []RadioHistoryPoint {
	cutoff := time.Now().Add(-24 * time.Hour).Unix()
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]RadioHistoryPoint, 0, len(s.points))
	for _, p := range s.points {
		if p.Ts >= cutoff {
			out = append(out, p)
		}
	}
	return out
}
