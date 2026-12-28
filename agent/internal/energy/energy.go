package energy

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
)

const (
	DefaultTariff  = 0.68
	DefaultCur     = "¥"
	LiveCacheTTL   = 15 * time.Second
	SampleInterval = 60 * time.Second
	HistoryMaxLen  = 500
	HistoryWindow  = 7 * 24 * time.Hour
)

type Summary struct {
	TotalPowerW    float64 `json:"totalPowerW"`
	AvgVoltageV    float64 `json:"avgVoltageV"`
	TotalCurrentA  float64 `json:"totalCurrentA"`
	TotalEnergyKwh float64 `json:"totalEnergyKwh"`
	TodayKwh       float64 `json:"todayKwh"`
	Last24hKwh     float64 `json:"last24hKwh"`
	EstDailyKwh    float64 `json:"estDailyKwh"`
	EstMonthlyKwh  float64 `json:"estMonthlyKwh"`
	EstDailyCost   float64 `json:"estDailyCost"`
	EstMonthlyCost float64 `json:"estMonthlyCost"`
	PeakPower24hW     float64 `json:"peakPower24hW"`
	PlugCount         int     `json:"plugCount"`
	OnlinePlugs       int     `json:"onlinePlugs"`
	RootPlugCount     int     `json:"rootPlugCount,omitempty"`
	ExcludedPlugCount int     `json:"excludedPlugCount,omitempty"`
}

type PlugItem struct {
	ID                string   `json:"id"`
	Alias             string   `json:"alias"`
	ParentID          string   `json:"parentId,omitempty"`
	ParentAlias       string   `json:"parentAlias,omitempty"`
	ExcludedFromTotal bool     `json:"excludedFromTotal,omitempty"`
	IEEEAddr          string   `json:"ieeeAddr,omitempty"`
	Model        string   `json:"model,omitempty"`
	Vendor       string   `json:"vendor,omitempty"`
	State        string   `json:"state"`
	PowerW       float64  `json:"powerW"`
	VoltageV     float64  `json:"voltageV"`
	CurrentA     float64  `json:"currentA"`
	EnergyKwh    float64  `json:"energyKwh"`
	TodayKwh     float64  `json:"todayKwh"`
	EstDailyKwh  float64  `json:"estDailyKwh"`
	EstDailyCost float64  `json:"estDailyCost"`
	TempC        *float64 `json:"tempC,omitempty"`
	LQI          *int     `json:"lqi,omitempty"`
	OutageCount  *int     `json:"outageCount,omitempty"`
	SharePct     float64  `json:"sharePct"`
}

type HistoryPoint struct {
	At             int64   `json:"at"`
	TotalPowerW    float64 `json:"totalPowerW"`
	TotalEnergyKwh float64 `json:"totalEnergyKwh"`
}

type FleetResponse struct {
	Configured      bool           `json:"configured"`
	Online          bool           `json:"online"`
	BridgeState     string         `json:"bridgeState"`
	UpdatedAt       int64          `json:"updatedAt"`
	TariffRmbPerKwh float64        `json:"tariffRmbPerKwh"`
	Currency        string         `json:"currency"`
	Error           string         `json:"error"`
	Summary         Summary        `json:"summary"`
	Plugs           []PlugItem     `json:"plugs"`
	History         []HistoryPoint `json:"history"`
}

type PersistedSample struct {
	At             int64              `json:"at"`
	TotalPowerW    float64            `json:"totalPowerW"`
	TotalEnergyKwh float64            `json:"totalEnergyKwh"`
	PlugEnergy     map[string]float64 `json:"plugEnergy,omitempty"`
}

type Store struct {
	mu             sync.Mutex
	loadedDir      string
	samples        []PersistedSample
	cacheURL       string
	cacheExpiresAt time.Time
	cachedResp     *FleetResponse
	samplerMu      sync.Mutex
	samplerStarted bool
}

func NewStore() *Store { return &Store{} }

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }

func EffectiveConfig(site *config.SiteConfig) (wsURL string, tariff float64, currency string, aliases map[string]string) {
	tariff = DefaultTariff
	currency = DefaultCur
	aliases = make(map[string]string)
	if site == nil || site.Energy == nil {
		return "", tariff, currency, aliases
	}
	wsURL = strings.TrimSpace(site.Energy.Z2MWsURL)
	if site.Energy.TariffRmbPerKwh > 0 {
		tariff = site.Energy.TariffRmbPerKwh
	}
	if cur := strings.TrimSpace(site.Energy.Currency); cur != "" {
		currency = cur
	}
	for k, v := range site.Energy.PlugAliases {
		if nk, nv := strings.TrimSpace(k), strings.TrimSpace(v); nk != "" && nv != "" {
			aliases[nk] = nv
		}
	}
	return wsURL, tariff, currency, aliases
}

func EffectivePlugParents(site *config.SiteConfig) map[string]string {
	parents := make(map[string]string)
	if site == nil || site.Energy == nil {
		return parents
	}
	for child, parent := range site.Energy.PlugParents {
		c, p := strings.TrimSpace(child), strings.TrimSpace(parent)
		if c != "" && p != "" && c != p {
			parents[c] = p
		}
	}
	return parents
}

func (s *Store) Reset() {
	s.mu.Lock()
	s.loadedDir = ""
	s.samples = nil
	s.cacheURL = ""
	s.cacheExpiresAt = time.Time{}
	s.cachedResp = nil
	s.mu.Unlock()
	s.samplerMu.Lock()
	s.samplerStarted = false
	s.samplerMu.Unlock()
}

func (s *Store) InvalidateCache() {
	s.mu.Lock()
	s.cacheExpiresAt = time.Time{}
	s.cachedResp = nil
	s.mu.Unlock()
}

func (s *Store) MarkSamplerStarted() bool {
	s.samplerMu.Lock()
	defer s.samplerMu.Unlock()
	if s.samplerStarted {
		return false
	}
	s.samplerStarted = true
	return true
}

func (s *Store) ensureLoadedLocked(dataDir string) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" || s.loadedDir == dir {
		return
	}
	s.loadedDir = dir
	s.samples = nil
	raw, err := os.ReadFile(filepath.Join(dir, "energy-history.json"))
	if err != nil || len(raw) == 0 {
		return
	}
	var loaded []PersistedSample
	if err := json.Unmarshal(raw, &loaded); err != nil {
		log.Printf("energy: failed to parse energy-history.json: %v", err)
		return
	}
	s.samples = PruneAndCapSamples(loaded, time.Now())
}

func PruneAndCapSamples(in []PersistedSample, now time.Time) []PersistedSample {
	cutoff := now.Add(-HistoryWindow).UnixMilli()
	kept := make([]PersistedSample, 0, len(in))
	for _, pt := range in {
		if pt.At >= cutoff {
			kept = append(kept, pt)
		}
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].At < kept[j].At })
	if len(kept) <= HistoryMaxLen {
		return kept
	}
	recentKeep := HistoryMaxLen / 2
	oldSlice := kept[:len(kept)-recentKeep]
	newSlice := kept[len(kept)-recentKeep:]
	oldBudget := HistoryMaxLen - recentKeep
	out := make([]PersistedSample, 0, HistoryMaxLen)
	step := float64(len(oldSlice)) / float64(oldBudget)
	for i := 0; i < oldBudget; i++ {
		idx := int(float64(i) * step)
		if idx >= len(oldSlice) {
			idx = len(oldSlice) - 1
		}
		out = append(out, oldSlice[idx])
	}
	return append(out, newSlice...)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) recordSample(dataDir string, now time.Time, totalPowerW, totalEnergyKwh float64, plugEnergy map[string]float64) []PersistedSample {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(dataDir)
	nowMs := now.UnixMilli()
	sample := PersistedSample{
		At:             nowMs,
		TotalPowerW:    round2(totalPowerW),
		TotalEnergyKwh: round2(totalEnergyKwh),
		PlugEnergy:     plugEnergy,
	}
	if n := len(s.samples); n > 0 && nowMs-s.samples[n-1].At < int64(SampleInterval/time.Millisecond) {
		s.samples[n-1] = sample
	} else {
		s.samples = append(s.samples, sample)
	}
	s.samples = PruneAndCapSamples(s.samples, now)
	if dir := strings.TrimSpace(dataDir); dir != "" {
		if raw, err := json.Marshal(s.samples); err == nil {
			if wErr := writeFileAtomic(filepath.Join(dir, "energy-history.json"), raw, 0o600); wErr != nil {
				log.Printf("energy: persist history failed: %v", wErr)
			}
		}
	}
	return append([]PersistedSample(nil), s.samples...)
}

func (s *Store) snapshotHistory(dataDir string) []HistoryPoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(dataDir)
	return toPublicHistory(s.samples)
}

func toPublicHistory(samples []PersistedSample) []HistoryPoint {
	out := make([]HistoryPoint, 0, len(samples))
	for _, pt := range samples {
		out = append(out, HistoryPoint{At: pt.At, TotalPowerW: pt.TotalPowerW, TotalEnergyKwh: pt.TotalEnergyKwh})
	}
	return out
}

func computeDeltas(samples []PersistedSample, now time.Time, curPowerW, curEnergyKwh float64) (todayKwh, last24hKwh, peak24hW float64, plugBase map[string]float64) {
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()
	cutoff24h := now.Add(-24 * time.Hour).UnixMilli()
	peak24hW = curPowerW
	plugBase = make(map[string]float64)
	foundToday, found24h := false, false
	for _, pt := range samples {
		if pt.At >= cutoff24h {
			if !found24h {
				found24h = true
				if curEnergyKwh >= pt.TotalEnergyKwh {
					last24hKwh = round2(curEnergyKwh - pt.TotalEnergyKwh)
				}
			}
			if pt.TotalPowerW > peak24hW {
				peak24hW = pt.TotalPowerW
			}
		}
		if pt.At >= todayStart {
			if !foundToday {
				foundToday = true
				if curEnergyKwh >= pt.TotalEnergyKwh {
					todayKwh = round2(curEnergyKwh - pt.TotalEnergyKwh)
				}
			}
			for id, val := range pt.PlugEnergy {
				if _, seen := plugBase[id]; !seen {
					plugBase[id] = val
				}
			}
		}
	}
	return todayKwh, last24hKwh, round2(peak24hW), plugBase
}

func hasAncestorCycle(id string, parents map[string]string) bool {
	seen := map[string]bool{id: true}
	cur := id
	for {
		p, ok := parents[cur]
		if !ok || p == "" {
			return false
		}
		if seen[p] {
			return true
		}
		seen[p] = true
		cur = p
	}
}

func (s *Store) assemble(dataDir string, now time.Time, tariff float64, currency string, aliases, parents map[string]string, burst BurstResult) FleetResponse {
	plugs := make([]PlugItem, 0, len(burst.PlugTopics))
	plugEnergy := make(map[string]float64, len(burst.PlugTopics))
	var totalPowerW, totalCurrentA, totalEnergyKwh, voltSum float64
	voltCnt, onlinePlugs, rootPlugs, excludedPlugs := 0, 0, 0, 0

	for id, fields := range burst.PlugTopics {
		meta := burst.Devices[id]
		state := "UNKNOWN"
		if st, ok := fields["state"].(string); ok && strings.TrimSpace(st) != "" {
			state = strings.ToUpper(strings.TrimSpace(st))
		}
		powerW, _ := JSONFloat(fields, "power")
		voltageV, _ := JSONFloat(fields, "voltage")
		currentA, _ := JSONFloat(fields, "current")
		energyKwh, _ := JSONFloat(fields, "energy")
		var tempPtr *float64
		if t, ok := JSONFloat(fields, "device_temperature", "temperature"); ok {
			v := round1(t)
			tempPtr = &v
		}
		var lqiPtr *int
		if l, ok := JSONFloat(fields, "linkquality"); ok {
			v := int(math.Round(l))
			lqiPtr = &v
		}
		var outagePtr *int
		if o, ok := JSONFloat(fields, "power_outage_count"); ok {
			v := int(math.Round(o))
			outagePtr = &v
		}
		alias := aliases[id]
		if alias == "" {
			alias = id
		}
		estDailyKwh := round2(powerW * 24.0 / 1000.0)
		estDailyCost := round2(estDailyKwh * tariff)
		if state == "ON" || powerW > 0 || lqiPtr != nil {
			onlinePlugs++
		}
		parentID := strings.TrimSpace(parents[id])
		parentAlias := ""
		excluded := false
		if parentID != "" && parentID != id && !hasAncestorCycle(id, parents) {
			if _, parentPresent := burst.PlugTopics[parentID]; parentPresent {
				excluded = true
				parentAlias = aliases[parentID]
				if parentAlias == "" {
					parentAlias = parentID
				}
			}
		}
		if excluded {
			excludedPlugs++
		} else {
			rootPlugs++
			totalPowerW += powerW
			totalCurrentA += currentA
			totalEnergyKwh += energyKwh
		}
		if voltageV >= 50 && voltageV <= 300 {
			voltSum += voltageV
			voltCnt++
		}
		plugEnergy[id] = round2(energyKwh)
		plugs = append(plugs, PlugItem{
			ID: id, Alias: alias, ParentID: parentID, ParentAlias: parentAlias, ExcludedFromTotal: excluded,
			IEEEAddr: meta.IEEEAddr, Model: meta.Model, Vendor: meta.Vendor,
			State: state, PowerW: round2(powerW), VoltageV: round1(voltageV), CurrentA: round2(currentA),
			EnergyKwh: round2(energyKwh), EstDailyKwh: estDailyKwh, EstDailyCost: estDailyCost,
			TempC: tempPtr, LQI: lqiPtr, OutageCount: outagePtr,
		})
	}
	sort.Slice(plugs, func(i, j int) bool {
		if plugs[i].PowerW != plugs[j].PowerW {
			return plugs[i].PowerW > plugs[j].PowerW
		}
		return plugs[i].ID < plugs[j].ID
	})
	samples := s.recordSample(dataDir, now, totalPowerW, totalEnergyKwh, plugEnergy)
	todayKwh, last24hKwh, peak24hW, plugBase := computeDeltas(samples, now, totalPowerW, totalEnergyKwh)

	for i := range plugs {
		if totalPowerW > 0 {
			plugs[i].SharePct = round1((plugs[i].PowerW / totalPowerW) * 100.0)
		}
		if base, ok := plugBase[plugs[i].ID]; ok && plugs[i].EnergyKwh >= base {
			plugs[i].TodayKwh = round2(plugs[i].EnergyKwh - base)
		}
	}
	avgVolt := 0.0
	if voltCnt > 0 {
		avgVolt = round1(voltSum / float64(voltCnt))
	}
	estDailyKwh := round2(totalPowerW * 24.0 / 1000.0)
	estMonthlyKwh := round2(estDailyKwh * 30.0)
	return FleetResponse{
		Configured:      true,
		Online:          burst.BridgeState == "online" || len(plugs) > 0,
		BridgeState:     burst.BridgeState,
		UpdatedAt:       now.UnixMilli(),
		TariffRmbPerKwh: tariff,
		Currency:        currency,
		Summary: Summary{
			TotalPowerW:    round2(totalPowerW),
			AvgVoltageV:    avgVolt,
			TotalCurrentA:  round2(totalCurrentA),
			TotalEnergyKwh: round2(totalEnergyKwh),
			TodayKwh:       todayKwh,
			Last24hKwh:     last24hKwh,
			EstDailyKwh:    estDailyKwh,
			EstMonthlyKwh:  estMonthlyKwh,
			EstDailyCost:   round2(estDailyKwh * tariff),
			EstMonthlyCost: round2(estMonthlyKwh * tariff),
			PeakPower24hW:     peak24hW,
			PlugCount:         len(plugs),
			OnlinePlugs:       onlinePlugs,
			RootPlugCount:     rootPlugs,
			ExcludedPlugCount: excludedPlugs,
		},
		Plugs:   plugs,
		History: toPublicHistory(samples),
	}
}

func (s *Store) Fetch(ctx context.Context, site *config.SiteConfig, dataDir string, refresh bool) FleetResponse {
	wsURL, tariff, currency, aliases := EffectiveConfig(site)
	parents := EffectivePlugParents(site)
	now := time.Now()
	if wsURL == "" {
		return FleetResponse{
			Configured: false, Online: false, BridgeState: "unconfigured",
			UpdatedAt: now.UnixMilli(), TariffRmbPerKwh: tariff, Currency: currency,
			Plugs: []PlugItem{}, History: []HistoryPoint{},
		}
	}
	if !refresh {
		s.mu.Lock()
		if s.cachedResp != nil && s.cacheURL == wsURL && now.Before(s.cacheExpiresAt) {
			cpResp := *s.cachedResp
			cpResp.Plugs = append([]PlugItem{}, s.cachedResp.Plugs...)
			cpResp.History = append([]HistoryPoint{}, s.cachedResp.History...)
			s.mu.Unlock()
			return cpResp
		}
		s.mu.Unlock()
	}
	burst, err := FetchZ2MBurst(ctx, wsURL)
	if err != nil {
		return FleetResponse{
			Configured: true, Online: false, BridgeState: "offline",
			UpdatedAt: now.UnixMilli(), TariffRmbPerKwh: tariff, Currency: currency,
			Error: err.Error(), Plugs: []PlugItem{}, History: s.snapshotHistory(dataDir),
		}
	}
	resp := s.assemble(dataDir, now, tariff, currency, aliases, parents, burst)
	s.mu.Lock()
	cpResp := resp
	cpResp.Plugs = append([]PlugItem{}, resp.Plugs...)
	cpResp.History = append([]HistoryPoint{}, resp.History...)
	s.cachedResp = &cpResp
	s.cacheURL = wsURL
	s.cacheExpiresAt = now.Add(LiveCacheTTL)
	s.mu.Unlock()
	return resp
}
