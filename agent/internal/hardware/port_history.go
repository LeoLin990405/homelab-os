package hardware

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"homelab-agent/internal/sysx"
)

const (
	// PortHistoryStepSec is the 5-minute bucket width for port history.
	PortHistoryStepSec = 300
	portHistoryMaxPts  = 288 // 24 hours
)

// PortHistoryPoint captures one 5-minute Ethernet port traffic and CRC bucket.
type PortHistoryPoint struct {
	Ts         int64   `json:"ts"`
	Label      string  `json:"label"`
	RxBytes    uint64  `json:"rxBytes"`
	TxBytes    uint64  `json:"txBytes"`
	PeakRxMbps float64 `json:"peakRxMbps"`
	PeakTxMbps float64 `json:"peakTxMbps"`
	CRCErrors  uint64  `json:"crcErrors"`
	CRCDelta   uint64  `json:"crcDelta"`
}

// PortSampleInput holds one live port observation folded into PortHistoryStore.
type PortSampleInput struct {
	ID         string
	LinkUp     bool
	SpeedMbps  int
	RxDelta    uint64
	TxDelta    uint64
	RxValid    bool
	TxValid    bool
	RxMbps     float64
	TxMbps     float64
	RatesValid bool
	CRCErrors  uint64
	CRCValid   bool
}

// PortHistorySeries aggregates a port's 24-hour bucket series.
type PortHistorySeries struct {
	ID           string             `json:"id"`
	TotalRxBytes uint64             `json:"totalRxBytes"`
	TotalTxBytes uint64             `json:"totalTxBytes"`
	PeakRxMbps   float64            `json:"peakRxMbps"`
	PeakTxMbps   float64            `json:"peakTxMbps"`
	LatestCRC    uint64             `json:"latestCrc"`
	CRCDelta24h  uint64             `json:"crcDelta24h"`
	Points       []PortHistoryPoint `json:"points"`
}

// PortHistoryResponse is the JSON envelope served for 24h port history.
type PortHistoryResponse struct {
	OK        bool                `json:"ok"`
	StepSec   int                 `json:"stepSec"`
	UpdatedAt int64               `json:"updatedAt"`
	Ports     []PortHistorySeries `json:"ports"`
}

// PortHistoryStore persists 24 hours of 5-minute port statistics.
type PortHistoryStore struct {
	path        string
	mu          sync.RWMutex
	saveMu      sync.Mutex
	corrupt     bool
	byPort      map[string][]PortHistoryPoint
	prevCRC     map[string]uint64
	dirty       bool
	version     uint64
	savedVer    uint64
	lastSaved   time.Time
	nextRetryAt time.Time
}

// NewPortHistoryStore initializes a PortHistoryStore backed by dataDir/port-history.json.
func NewPortHistoryStore(dataDir string) *PortHistoryStore {
	s := &PortHistoryStore{
		path:    filepath.Join(dataDir, "port-history.json"),
		byPort:  make(map[string][]PortHistoryPoint, 6),
		prevCRC: make(map[string]uint64, 6),
	}
	s.load()
	return s
}

// Corrupt reports whether the backing file failed to load and writes are locked out.
func (s *PortHistoryStore) Corrupt() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.corrupt
}

func (s *PortHistoryStore) load() {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("port-history.json read failed (%s): %v; locking writes", s.path, err)
			s.mu.Lock()
			s.corrupt = true
			s.mu.Unlock()
		}
		return
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return
	}
	var loaded map[string][]PortHistoryPoint
	if err := json.Unmarshal(raw, &loaded); err != nil {
		sysx.BackupCorruptFile(s.path, fmt.Sprintf("json unmarshal: %v", err))
		s.mu.Lock()
		s.corrupt = true
		s.mu.Unlock()
		return
	}
	nowUnix := time.Now().Unix()
	cutoff := nowUnix - 24*3600
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, pts := range loaded {
		byTs := make(map[int64]PortHistoryPoint, len(pts))
		for _, p := range pts {
			if p.Ts >= cutoff && p.Ts <= nowUnix+PortHistoryStepSec {
				byTs[p.Ts] = p
			}
		}
		kept := make([]PortHistoryPoint, 0, len(byTs))
		for _, p := range byTs {
			kept = append(kept, p)
		}
		sort.Slice(kept, func(i, j int) bool { return kept[i].Ts < kept[j].Ts })
		if len(kept) > portHistoryMaxPts {
			kept = kept[len(kept)-portHistoryMaxPts:]
		}
		if len(kept) > 0 {
			s.byPort[id] = kept
			s.prevCRC[id] = kept[len(kept)-1].CRCErrors
		}
	}
}

func (s *PortHistoryStore) persistIfDue(force bool) {
	now := time.Now()
	s.mu.RLock()
	if s.corrupt || !s.dirty {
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
	snap := make(map[string][]PortHistoryPoint, len(s.byPort))
	for id, pts := range s.byPort {
		cp := make([]PortHistoryPoint, len(pts))
		copy(cp, pts)
		snap[id] = cp
	}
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

// Flush persists all pending port history samples synchronously (e.g. on shutdown).
func (s *PortHistoryStore) Flush() {
	s.persistIfDue(true)
}

// Record folds a batch of port samples into the current 5-minute buckets.
func (s *PortHistoryStore) Record(now time.Time, samples []PortSampleInput) {
	if len(samples) == 0 {
		return
	}
	bucketTs := (now.Unix() / PortHistoryStepSec) * PortHistoryStepSec
	label := time.Unix(bucketTs, 0).In(cstZone).Format("15:04")
	cutoff := bucketTs - int64(portHistoryMaxPts)*PortHistoryStepSec

	s.mu.Lock()
	for _, sm := range samples {
		var crcDelta uint64
		if sm.CRCValid {
			if prev, ok := s.prevCRC[sm.ID]; ok && sm.CRCErrors >= prev {
				crcDelta = sm.CRCErrors - prev
			}
			s.prevCRC[sm.ID] = sm.CRCErrors
		} else {
			// Missing CRC reading: drop baseline so next valid sample re-baselines cleanly.
			delete(s.prevCRC, sm.ID)
		}

		pts := s.byPort[sm.ID]
		idx := -1
		for i := len(pts) - 1; i >= 0; i-- {
			if pts[i].Ts == bucketTs {
				idx = i
				break
			}
			if pts[i].Ts < bucketTs {
				break
			}
		}

		if idx >= 0 {
			cur := &pts[idx]
			if sm.LinkUp {
				if sm.RxValid {
					cur.RxBytes += sm.RxDelta
				}
				if sm.TxValid {
					cur.TxBytes += sm.TxDelta
				}
				if sm.RatesValid {
					if sm.RxMbps > cur.PeakRxMbps {
						cur.PeakRxMbps = sysx.Round2(sm.RxMbps)
					}
					if sm.TxMbps > cur.PeakTxMbps {
						cur.PeakTxMbps = sysx.Round2(sm.TxMbps)
					}
				}
			}
			if sm.CRCValid {
				cur.CRCErrors = sm.CRCErrors
				cur.CRCDelta += crcDelta
			}
		} else {
			pt := PortHistoryPoint{
				Ts:    bucketTs,
				Label: label,
			}
			if sm.LinkUp {
				if sm.RxValid {
					pt.RxBytes = sm.RxDelta
				}
				if sm.TxValid {
					pt.TxBytes = sm.TxDelta
				}
				if sm.RatesValid {
					pt.PeakRxMbps = sysx.Round2(sm.RxMbps)
					pt.PeakTxMbps = sysx.Round2(sm.TxMbps)
				}
			}
			if sm.CRCValid {
				pt.CRCErrors = sm.CRCErrors
				pt.CRCDelta = crcDelta
			} else if len(pts) > 0 {
				pt.CRCErrors = pts[len(pts)-1].CRCErrors
			}
			pts = append(pts, pt)
			if len(pts) > 1 && pts[len(pts)-2].Ts > bucketTs {
				sort.Slice(pts, func(i, j int) bool { return pts[i].Ts < pts[j].Ts })
			}
		}

		trim := 0
		for trim < len(pts) && pts[trim].Ts < cutoff {
			trim++
		}
		if trim > 0 {
			pts = append([]PortHistoryPoint(nil), pts[trim:]...)
		}
		if len(pts) > portHistoryMaxPts {
			pts = append([]PortHistoryPoint(nil), pts[len(pts)-portHistoryMaxPts:]...)
		}
		s.byPort[sm.ID] = pts
	}
	s.version++
	s.dirty = true
	s.mu.Unlock()

	s.persistIfDue(false)
}

// Snapshot returns a 24-hour copy of all port history series.
func (s *PortHistoryStore) Snapshot() PortHistoryResponse {
	cutoff := time.Now().Add(-24 * time.Hour).Unix()
	s.mu.RLock()
	defer s.mu.RUnlock()

	ids := make([]string, 0, len(s.byPort))
	for id := range s.byPort {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	ports := make([]PortHistorySeries, 0, len(ids))
	var latestSampleTs int64
	for _, id := range ids {
		src := s.byPort[id]
		pts := make([]PortHistoryPoint, 0, len(src))
		var totRx, totTx, crcDelta uint64
		var peakRx, peakTx float64
		var latestCRC uint64
		for _, p := range src {
			if p.Ts < cutoff {
				continue
			}
			pts = append(pts, p)
			totRx += p.RxBytes
			totTx += p.TxBytes
			crcDelta += p.CRCDelta
			if p.PeakRxMbps > peakRx {
				peakRx = p.PeakRxMbps
			}
			if p.PeakTxMbps > peakTx {
				peakTx = p.PeakTxMbps
			}
			latestCRC = p.CRCErrors
			if p.Ts > latestSampleTs {
				latestSampleTs = p.Ts
			}
		}
		ports = append(ports, PortHistorySeries{
			ID:           id,
			TotalRxBytes: totRx,
			TotalTxBytes: totTx,
			PeakRxMbps:   sysx.Round2(peakRx),
			PeakTxMbps:   sysx.Round2(peakTx),
			LatestCRC:    latestCRC,
			CRCDelta24h:  crcDelta,
			Points:       pts,
		})
	}
	return PortHistoryResponse{
		OK:        true,
		StepSec:   PortHistoryStepSec,
		UpdatedAt: latestSampleTs,
		Ports:     ports,
	}
}
