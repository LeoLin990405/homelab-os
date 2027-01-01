package bridge

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/store"
	"homelab-agent/internal/traffic"
)

// UpsertAliasesAndModels mirrors an alias/model snapshot into SQLite.
func UpsertAliasesAndModels(ctx context.Context, db *store.Store, aliases, models map[string]string) {
	if db == nil {
		return
	}
	for mac, alias := range aliases {
		_ = db.UpsertDevice(ctx, store.DeviceRecord{MAC: mac, Kind: "lan", Alias: alias, Model: models[strings.ToUpper(mac)]})
	}
	for mac, model := range models {
		_ = db.UpsertDevice(ctx, store.DeviceRecord{MAC: mac, Kind: "lan", Model: model})
	}
}

// MigrateLegacy performs an idempotent, resumable zero-loss import of all
// legacy JSON / NDJSON / gzipped-hourly artifacts into homelab-config.db & homelab-metrics.db.
func MigrateLegacy(ctx context.Context, h Host) {
	if h.DB == nil || h.DataDir == "" {
		return
	}
	// Wait briefly so initial observeClients() populates ipToMac first.
	select {
	case <-ctx.Done():
		return
	case <-time.After(1500 * time.Millisecond):
	}
	MigrateLegacyNow(ctx, h)
}

// MigrateLegacyNow runs legacy migration immediately without the startup delay.
func MigrateLegacyNow(ctx context.Context, h Host) {
	if h.DB == nil || h.DataDir == "" {
		return
	}
	var doneFlag bool
	if ok, _ := h.DB.GetKV(ctx, "migration:legacy_v2_done", &doneFlag); ok && doneFlag {
		return
	}

	start := time.Now()
	dir := h.DataDir

	var ipToMac, macToIPv4 map[string]string
	if h.MigrateAliases != nil {
		ipToMac, macToIPv4 = h.MigrateAliases(ctx)
	} else if h.SnapshotIPMaps != nil {
		ipToMac, macToIPv4 = h.SnapshotIPMaps()
	}
	if ipToMac == nil {
		ipToMac = map[string]string{}
	}
	if macToIPv4 == nil {
		macToIPv4 = map[string]string{}
	}

	if h.SyncInitialPolicies != nil {
		h.SyncInitialPolicies(ctx)
	}
	if h.SyncInitialSpeeds != nil {
		h.SyncInitialSpeeds(ctx)
	}

	var migErr error
	recordErr := func(stage string, err error) {
		if err != nil {
			log.Printf("sqlite legacy migration stage %s failed: %v", stage, err)
			if migErr == nil {
				migErr = err
			}
		}
	}
	recordErr("client-events", migrateClientEventsFile(ctx, h.DB, filepath.Join(dir, "client-events.ndjson"), ipToMac))
	recordErr("auxiliary-metrics", migrateAuxiliaryMetrics(ctx, h.DB, dir))
	recordErr("traffic-minutes", migrateTrafficMinuteSegments(ctx, h.DB, filepath.Join(dir, "traffic"), ipToMac, macToIPv4))
	recordErr("traffic-hourly", migrateTrafficHourlyArchives(ctx, h.DB, filepath.Join(dir, "traffic-hourly"), ipToMac, macToIPv4))

	if ctx.Err() == nil && migErr == nil {
		if err := h.DB.SetKV(ctx, "migration:legacy_v2_done", true, 0); err != nil {
			log.Printf("sqlite legacy migration set done flag failed: %v", err)
			return
		}
		Hydrate(ctx, h)
		if sp, err := h.DB.QueryRecentClientSparklines(ctx, 30, time.Now()); err == nil && h.SetSparklines != nil {
			h.SetSparklines(sp)
		}
		log.Printf("sqlite legacy migration completed in %s", time.Since(start).Round(time.Millisecond))
	}
}

func migrateClientEventsFile(ctx context.Context, db *store.Store, path string, ipToMac map[string]string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	batch := make([]store.EventRow, 0, 200)
	cutoff := time.Now().Add(-90 * 24 * time.Hour).Unix()

	for sc.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev traffic.ClientEvent
		if json.Unmarshal([]byte(line), &ev) != nil || ev.Ts < cutoff {
			continue
		}
		if ev.MAC != "" && ev.IP != "" {
			if _, ok := ipToMac[ev.IP]; !ok {
				ipToMac[ev.IP] = strings.ToUpper(ev.MAC)
			}
		}
		entity := strings.ToUpper(strings.TrimSpace(ev.MAC))
		if entity == "" {
			entity = strings.TrimSpace(ev.IP)
		}
		batch = append(batch, store.EventRow{
			DedupKey:    fmt.Sprintf("client|%s|%d|%s|%s", entity, ev.Ts, ev.Kind, ev.Detail),
			Ts:          ev.Ts,
			TsMs:        ev.Ts * 1000,
			Category:    "client",
			Kind:        ev.Kind,
			EntityID:    entity,
			Summary:     ev.Detail,
			PayloadJSON: line,
		})
		if len(batch) >= 200 {
			if err := db.InsertEventsBatch(ctx, batch); err != nil {
				return err
			}
			batch = batch[:0]
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if len(batch) > 0 {
		if err := db.InsertEventsBatch(ctx, batch); err != nil {
			return err
		}
	}
	return nil
}

func migrateAuxiliaryMetrics(ctx context.Context, db *store.Store, dir string) error {
	var firstErr error
	capture := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "port-history.json")); err == nil && len(raw) > 0 {
		var loaded map[string][]struct {
			Ts         int64   `json:"ts"`
			RxBytes    uint64  `json:"rxBytes"`
			TxBytes    uint64  `json:"txBytes"`
			PeakRxMbps float64 `json:"peakRxMbps"`
			PeakTxMbps float64 `json:"peakTxMbps"`
			CRCErrors  uint64  `json:"crcErrors"`
			CRCDelta   uint64  `json:"crcDelta"`
		}
		if json.Unmarshal(raw, &loaded) == nil {
			var rows []store.PortMetricRow
			for pid, pts := range loaded {
				for _, p := range pts {
					rows = append(rows, store.PortMetricRow{
						PortID:     pid,
						Ts:         p.Ts,
						RxBytes:    p.RxBytes,
						TxBytes:    p.TxBytes,
						PeakRxMbps: p.PeakRxMbps,
						PeakTxMbps: p.PeakTxMbps,
						CRCErrors:  p.CRCErrors,
						CRCDelta:   p.CRCDelta,
					})
				}
			}
			capture(db.UpsertPortMetricsBatch(ctx, rows))
		}
	}

	if raw, err := os.ReadFile(filepath.Join(dir, "radio-history.json")); err == nil && len(raw) > 0 {
		var pts []json.RawMessage
		if json.Unmarshal(raw, &pts) == nil {
			rows := make([]store.RadioMetricRow, 0, len(pts))
			for _, p := range pts {
				var hdr struct {
					Ts int64 `json:"ts"`
				}
				if json.Unmarshal(p, &hdr) == nil {
					rows = append(rows, store.RadioMetricRow{Ts: hdr.Ts, PayloadJSON: string(p)})
				}
			}
			capture(db.UpsertRadioMetricsBatch(ctx, rows))
		}
	}

	if raw, err := os.ReadFile(filepath.Join(dir, "docker-history.json")); err == nil && len(raw) > 0 {
		var saved struct {
			Series map[string][]struct {
				T   int64   `json:"t"`
				CPU float64 `json:"cpu"`
				Mem float64 `json:"mem"`
				Rx  *int64  `json:"rx,omitempty"`
				Tx  *int64  `json:"tx,omitempty"`
			} `json:"series"`
		}
		if json.Unmarshal(raw, &saved) == nil {
			var rows []store.DockerMetricRow
			for name, pts := range saved.Series {
				for _, p := range pts {
					rows = append(rows, store.DockerMetricRow{
						ContainerName: name,
						TsMs:          p.T,
						CPUPct:        p.CPU,
						MemMB:         p.Mem,
						RxBytes:       p.Rx,
						TxBytes:       p.Tx,
					})
				}
			}
			capture(db.UpsertDockerMetricsBatch(ctx, rows))
		}
	}

	if raw, err := os.ReadFile(filepath.Join(dir, "health-hours.json")); err == nil && len(raw) > 0 {
		var file struct {
			Hours []json.RawMessage `json:"hours"`
		}
		if json.Unmarshal(raw, &file) == nil {
			rows := make([]store.HealthRow, 0, len(file.Hours))
			for _, rawH := range file.Hours {
				var h struct {
					Ts      int64   `json:"t"`
					Samples int     `json:"n"`
					Online  int     `json:"on"`
					LatN    int     `json:"ln"`
					LatSum  float64 `json:"ls"`
				}
				if json.Unmarshal(rawH, &h) == nil {
					rows = append(rows, store.HealthRow{
						Granularity:   store.GranularityHour,
						Ts:            h.Ts,
						OnlineSamples: h.Online,
						TotalSamples:  h.Samples,
						LatSum:        h.LatSum,
						LatCount:      h.LatN,
						PayloadJSON:   string(rawH),
					})
				}
			}
			capture(db.UpsertWANHealthBatch(ctx, rows))
		}
	}
	return firstErr
}

func migrateTrafficMinuteSegments(ctx context.Context, db *store.Store, segDir string, ipToMac, macToIPv4 map[string]string) error {
	entries, err := os.ReadDir(segDir)
	if err != nil {
		return nil
	}
	cutoff48h := time.Now().Add(-48 * time.Hour).Unix()
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".ndjson") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	for _, name := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		f, err := os.Open(filepath.Join(segDir, name))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 128*1024), 4*1024*1024)
		var (
			cBatch []store.ClientTrafficRow
			fBatch []store.TrafficFlowRow
			gBatch []store.CountryTrafficRow
		)
		for sc.Scan() {
			if ctx.Err() != nil {
				_ = f.Close()
				return ctx.Err()
			}
			var bk traffic.TrafficMinuteBucket
			if json.Unmarshal(sc.Bytes(), &bk) != nil || bk.MinuteUnix < cutoff48h {
				continue
			}
			cs, fs, gs := ConvertMinuteBucketForStore(&bk, ipToMac, macToIPv4)
			cBatch = append(cBatch, cs...)
			fBatch = append(fBatch, fs...)
			gBatch = append(gBatch, gs...)
			if len(cBatch) >= 200 || len(fBatch) >= 800 {
				if err := db.UpsertTrafficBatch(ctx, cBatch, fBatch, gBatch); err != nil {
					_ = f.Close()
					return err
				}
				cBatch, fBatch, gBatch = cBatch[:0], fBatch[:0], gBatch[:0]
			}
		}
		scanErr := sc.Err()
		_ = f.Close()
		if scanErr != nil {
			return scanErr
		}
		if len(cBatch) > 0 || len(fBatch) > 0 || len(gBatch) > 0 {
			if err := db.UpsertTrafficBatch(ctx, cBatch, fBatch, gBatch); err != nil {
				return err
			}
		}
	}
	return nil
}

func migrateTrafficHourlyArchives(ctx context.Context, db *store.Store, hourlyDir string, ipToMac, macToIPv4 map[string]string) error {
	entries, err := os.ReadDir(hourlyDir)
	if err != nil {
		return nil
	}
	var lastDay string
	_, _ = db.GetKV(ctx, "migration:last_hourly_day_v2", &lastDay)

	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json.gz") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)
	cutoff90d := time.Now().Add(-90 * 24 * time.Hour).Unix()

	for _, name := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		day := strings.TrimSuffix(name, ".json.gz")
		if lastDay != "" && day <= lastDay {
			continue
		}
		f, err := os.Open(filepath.Join(hourlyDir, name))
		if err != nil {
			continue
		}
		gz, err := gzip.NewReader(f)
		if err != nil {
			_ = f.Close()
			continue
		}
		var dayFile struct {
			Date  string                        `json:"date"`
			Hours []traffic.HourlyTrafficRollup `json:"hours"`
		}
		decErr := json.NewDecoder(gz).Decode(&dayFile)
		_ = gz.Close()
		_ = f.Close()
		if decErr != nil || len(dayFile.Hours) == 0 {
			continue
		}

		var (
			cBatch []store.ClientTrafficRow
			fBatch []store.TrafficFlowRow
		)
		for _, hr := range dayFile.Hours {
			if hr.HourUnix < cutoff90d {
				continue
			}
			for rawKey, cr := range hr.Clients {
				if rawKey == "" {
					continue
				}
				mac, ip := ResolveClientKeyAndIP(rawKey, ipToMac, macToIPv4)
				cBatch = append(cBatch, store.ClientTrafficRow{
					Granularity: store.GranularityHour,
					Ts:          hr.HourUnix,
					ClientMAC:   mac,
					ClientIP:    ip,
					ProxyDown:   cr.ProxyDown,
					ProxyUp:     cr.ProxyUp,
					DirectDown:  cr.DirectDown,
					DirectUp:    cr.DirectUp,
					Conns:       cr.Conns,
					TCPConns:    cr.TCPConns,
					UDPConns:    cr.UDPConns,
				})
				for _, dom := range cr.TopDomains {
					if dom.Host == "" {
						continue
					}
					fBatch = append(fBatch, store.TrafficFlowRow{
						Granularity: store.GranularityHour,
						Ts:          hr.HourUnix,
						ClientMAC:   mac,
						ClientIP:    ip,
						Domain:      dom.Host,
						Proxy:       dom.Egress,
						IsProxy:     dom.IsProxy,
						DownBytes:   dom.Down,
						UpBytes:     dom.Up,
						Conns:       dom.Conns,
					})
				}
			}
		}
		if len(cBatch) > 0 || len(fBatch) > 0 {
			if err := db.UpsertTrafficBatch(ctx, cBatch, fBatch, nil); err != nil {
				return err
			}
		}
		if err := db.SetKV(ctx, "migration:last_hourly_day_v2", day, 0); err != nil {
			return err
		}
	}
	return nil
}
