package traffic

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ==================== 90-DAY TIERED HOURLY ROLLUP ARCHIVE ====================

type HourlyDomainStat struct {
	Host    string `json:"h"`
	Down    uint64 `json:"d"`
	Up      uint64 `json:"u"`
	Conns   uint32 `json:"c"`
	Egress  string `json:"e,omitempty"`
	Rule    string `json:"r,omitempty"`
	IsProxy bool   `json:"p,omitempty"`
}

type HourlyProxyStat struct {
	Down  uint64 `json:"d"`
	Up    uint64 `json:"u"`
	Conns uint32 `json:"c"`
}

type HourlyClientRollup struct {
	ProxyStats       map[string]HourlyProxyStat `json:"ps,omitempty"`
	TCPConns         uint32                     `json:"tc,omitempty"`
	UDPConns         uint32                     `json:"uc,omitempty"`
	DomainsTruncated bool                       `json:"dt,omitempty"`
	LegacyProxies    map[string]uint64          `json:"topProxies,omitempty"`
	ProxyDown        uint64                     `json:"pd"`
	ProxyUp          uint64                     `json:"pu"`
	DirectDown       uint64                     `json:"dd"`
	DirectUp         uint64                     `json:"du"`
	Conns            uint32                     `json:"c"`
	ActiveMinutes    uint8                      `json:"am"`
	TopDomains       []HourlyDomainStat         `json:"td,omitempty"`
	TopProxies       map[string]uint64          `json:"tp,omitempty"`
}

type HourlyTrafficRollup struct {
	DomainsTruncated bool                          `json:"dt,omitempty"`
	HourUnix         int64                         `json:"hu"`
	ProxyDown        uint64                        `json:"pd"`
	ProxyUp          uint64                        `json:"pu"`
	DirectDown       uint64                        `json:"dd"`
	DirectUp         uint64                        `json:"du"`
	Conns            uint32                        `json:"c"`
	UDPConns         uint32                        `json:"uc"`
	TCPConns         uint32                        `json:"tc"`
	Clients          map[string]HourlyClientRollup `json:"cl,omitempty"`
	TopDomains       []HourlyDomainStat            `json:"td,omitempty"`
	Countries        CountryStats                  `json:"geo,omitempty"`
}

func (tc *Collector) HourlyDir() string {
	return filepath.Join(filepath.Dir(tc.SegDir), "traffic-hourly")
}

// Keep only days that can still receive a minute-segment gap fill in RAM.
// Older files are immutable and streamed one day at a time on long queries.
func HotDay(now time.Time) time.Time {
	y, m, d := now.In(cstZone).Date()
	return time.Date(y, m, d-2, 0, 0, 0, 0, cstZone)
}

type HourSeq = iter.Seq2[*HourlyTrafficRollup, error]

type CancellableReader struct {
	Ctx context.Context
	R   io.Reader
}

func ReadCtx(ctx context.Context, r io.Reader, p []byte) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return r.Read(p)
}

func (r CancellableReader) Read(p []byte) (int, error) { return ReadCtx(r.Ctx, r.R, p) }

func (tc *Collector) ArchivedHours(ctx context.Context, hot []*HourlyTrafficRollup, start, end, hotSince int64) iter.Seq2[*HourlyTrafficRollup, error] {
	tc.syncIn()
	return func(yield func(*HourlyTrafficRollup, error) bool) {
		if tc.HasArchiveGap(start, end) {
			yield(nil, fmt.Errorf("incomplete traffic archive"))
			return
		}
		for key := range tc.BadDays {
			if date, err := time.ParseInLocation("2006-01-02", key, cstZone); err == nil &&
				date.Unix() < end && date.Unix()+86400 > start {
				yield(nil, fmt.Errorf("invalid archive %s", key))
				return
			}
		}
		sort.Slice(hot, func(i, j int) bool { return hot[i].HourUnix > hot[j].HourUnix })
		seen := make(map[int64]bool, len(hot))
		for _, hr := range hot {
			seen[hr.HourUnix] = true
			if ctx.Err() != nil || !yield(hr, nil) {
				return
			}
		}
		start = max(start, time.Now().Add(-AuditRetentionDays*24*time.Hour).Truncate(time.Hour).Unix())
		if tc.sqliteOnly {
			tc.streamSQLiteHours(ctx, start, end, hotSince, seen, yield)
			return
		}
		if hotSince == 0 {
			return
		}
		tc.streamDiskHours(ctx, start, end, seen, yield)
	}
}

func (tc *Collector) streamSQLiteHours(ctx context.Context, start, end, hotSince int64, seen map[int64]bool, yield func(*HourlyTrafficRollup, error) bool) {
	tc.Mu.RLock()
	hourLoader := tc.HourLoader
	hasEvictedHot := len(tc.EvictedHot) > 0
	tc.Mu.RUnlock()
	if hourLoader == nil || start >= end {
		return
	}
	queryEnd := end
	if hotSince > 0 && !hasEvictedHot && hotSince < queryEnd {
		queryEnd = hotSince
	}
	if start >= queryEnd {
		return
	}
	// Stream older hourly rollups from SQLite in bounded 7-day chunks (newest-first)
	// so 90-day queries never allocate 90 days of hourly structs at once.
	const chunkSec = int64(7 * 24 * 3600)
	for chunkEnd := queryEnd; chunkEnd > start; chunkEnd -= chunkSec {
		if ctx.Err() != nil {
			return
		}
		chunkStart := max(start, chunkEnd-chunkSec)
		rollups, err := hourLoader(ctx, chunkStart, chunkEnd)
		if err != nil {
			yield(nil, err)
			return
		}
		sort.Slice(rollups, func(i, j int) bool { return rollups[i].HourUnix > rollups[j].HourUnix })
		for _, hr := range rollups {
			if ctx.Err() != nil {
				return
			}
			if hr.HourUnix >= start && hr.HourUnix < end && !seen[hr.HourUnix] {
				seen[hr.HourUnix] = true
				if !yield(hr, nil) {
					return
				}
			}
		}
	}
}

func (tc *Collector) streamDiskHours(ctx context.Context, start, end int64, seen map[int64]bool, yield func(*HourlyTrafficRollup, error) bool) {
	// The hot cache intentionally excludes oversized hours. Visit one disk
	// hour at a time, skipping any included in the immutable hot snapshot.
	day := HotDay(time.Now()).AddDate(0, 0, 2)
	for ; day.Unix()+86400 > start; day = day.AddDate(0, 0, -1) {
		if day.Unix() >= end {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		stopped := false
		err := tc.VisitDay(ctx, day.Format("2006-01-02"), func(hr *HourlyTrafficRollup, _ int64) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if hr.HourUnix >= start && hr.HourUnix < end && !seen[hr.HourUnix] && !yield(hr, nil) {
				stopped = true
				return context.Canceled
			}
			return nil
		})
		if stopped || ctx.Err() != nil {
			return
		}
		if err != nil && !os.IsNotExist(err) {
			yield(nil, err)
			return
		}
	}
}

func (tc *Collector) loadHourlyArchiveLocked() map[int64]bool {
	stored := map[int64]bool{}
	if tc.Hourly == nil {
		tc.Hourly = make(map[int64]*HourlyTrafficRollup, 720)
	}
	tc.HotSince = HotDay(time.Now()).Unix()
	dir := tc.HourlyDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return stored
	}
	cutoffDate := time.Now().Add(-time.Duration(AuditRetentionDays) * 24 * time.Hour).In(cstZone).Format("2006-01-02")
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json.gz") {
			continue
		}
		stem := strings.TrimSuffix(e.Name(), ".json.gz")
		if len(stem) == 10 && stem < cutoffDate {
			_ = os.Remove(filepath.Join(dir, e.Name()))
			continue
		}
		if stem < time.Unix(tc.HotSince, 0).In(cstZone).Format("2006-01-02") {
			continue
		}
		if stem > time.Now().In(cstZone).Format("2006-01-02") {
			continue
		}
		err := tc.VisitDay(context.Background(), stem, func(hr *HourlyTrafficRollup, size int64) error {
			stored[hr.HourUnix] = true
			if size <= ResidentHourBytes {
				tc.Hourly[hr.HourUnix] = hr
			}
			return nil
		})
		if err != nil {
			log.Printf("read archive %s: %v", stem, err)
			tc.BadDays[stem] = true
			tc.ArchiveErr = err.Error()
		}
	}
	return stored
}

func buildHourlyRollup(hourUnix int64, buckets []*TrafficMinuteBucket) *HourlyTrafficRollup {
	hr := &HourlyTrafficRollup{
		HourUnix: hourUnix,
		Clients:  make(map[string]HourlyClientRollup, 16),
	}
	globalDomains := make(map[string]*HourlyDomainStat, 64)

	type clientAcc struct {
		pd, pu, dd, du  uint64
		conns, tcp, udp uint32
		truncated       bool
		activeMins      uint8
		domains         map[string]*HourlyDomainStat
		proxies         map[string]HourlyProxyStat
	}
	cMap := make(map[string]*clientAcc, 16)

	var view minuteView
	for _, bk := range buckets {
		bk = view.read(bk, nil, "", true)
		hr.DomainsTruncated = hr.DomainsTruncated || bk.DomainsTruncated
		hr.ProxyDown += bk.ProxyDown
		hr.ProxyUp += bk.ProxyUp
		hr.DirectDown += bk.DirectDown
		hr.DirectUp += bk.DirectUp
		hr.Conns += bk.Conns
		hr.UDPConns += bk.UDPConns
		hr.TCPConns += bk.TCPConns
		hr.Countries.merge(bk.Countries)

		for host, ds := range bk.Domains {
			gd, ok := globalDomains[host]
			if !ok {
				gd = &HourlyDomainStat{Host: host, Egress: ds.Egress, Rule: ds.Rule, IsProxy: ds.IsProxy}
				globalDomains[host] = gd
			}
			gd.Down += ds.Down
			gd.Up += ds.Up
			gd.Conns += ds.Conns
		}

		for ck, cs := range bk.Clients {
			ca, ok := cMap[ck]
			if !ok {
				ca = &clientAcc{
					domains: make(map[string]*HourlyDomainStat, 16),
					proxies: make(map[string]HourlyProxyStat, 4),
				}
				cMap[ck] = ca
			}
			ca.pd += cs.ProxyDown
			ca.pu += cs.ProxyUp
			ca.dd += cs.DirectDown
			ca.du += cs.DirectUp
			ca.conns += cs.Conns
			ca.tcp += cs.TCPConns
			ca.udp += cs.UDPConns
			ca.truncated = ca.truncated || cs.DomainsTruncated
			if cs.ProxyDown+cs.ProxyUp+cs.DirectDown+cs.DirectUp > 0 {
				ca.activeMins++
			}
		}
		for ck, dm := range bk.ClientDomains {
			ca, ok := cMap[ck]
			if !ok {
				ca = &clientAcc{
					domains: make(map[string]*HourlyDomainStat, 16),
					proxies: make(map[string]HourlyProxyStat, 4),
				}
				cMap[ck] = ca
			}
			for host, ds := range dm {
				cd, ok := ca.domains[host]
				if !ok {
					cd = &HourlyDomainStat{Host: host, Egress: ds.Egress, Rule: ds.Rule, IsProxy: ds.IsProxy}
					ca.domains[host] = cd
				}
				cd.Down += ds.Down
				cd.Up += ds.Up
				cd.Conns += ds.Conns
			}
		}
		for ck, pm := range bk.ClientProxies {
			ca, ok := cMap[ck]
			if !ok {
				continue
			}
			for egress, ps := range pm {
				v := ca.proxies[egress]
				v.Down += ps.Down
				v.Up += ps.Up
				v.Conns += ps.Conns
				ca.proxies[egress] = v
			}
		}
	}

	topN := func(m map[string]*HourlyDomainStat, limit int) []HourlyDomainStat {
		list := make([]HourlyDomainStat, 0, len(m))
		for _, v := range m {
			list = append(list, *v)
		}
		sort.Slice(list, func(i, j int) bool {
			return (list[i].Down + list[i].Up) > (list[j].Down + list[j].Up)
		})
		if len(list) > limit {
			out := make([]HourlyDomainStat, limit)
			copy(out, list[:limit])
			return out
		}
		return list
	}

	hr.DomainsTruncated = hr.DomainsTruncated || len(globalDomains) > 30
	hr.TopDomains = topN(globalDomains, 30)
	for ck, ca := range cMap {
		hr.Clients[ck] = HourlyClientRollup{
			ProxyDown:     ca.pd,
			ProxyUp:       ca.pu,
			DirectDown:    ca.dd,
			DirectUp:      ca.du,
			Conns:         ca.conns,
			ActiveMinutes: ca.activeMins,
			TopDomains:    topN(ca.domains, 24),
			ProxyStats:    ca.proxies, TCPConns: ca.tcp, UDPConns: ca.udp, DomainsTruncated: ca.truncated || len(ca.domains) > 24,
		}
	}
	return hr
}

// Take immutable minute pointers under the collector lock. Only the writer
// is serialized while aggregating and syncing a daily archive.
func (tc *Collector) FlushDirtyHours() bool {
	return tc.FlushDirtyHoursAt(time.Now())
}

func (tc *Collector) FlushDirtyHoursAt(now time.Time) bool {
	tc.syncIn()
	tc.archiveMu.Lock()
	defer tc.archiveMu.Unlock()
	now = now.Truncate(time.Hour)
	byHour := tc.collectDirtyHoursLocked(now)
	if len(byHour) == 0 {
		return tc.PersistGaps(now)
	}
	computed, sizes, days := tc.computeDirtyRollups(byHour, now)

	cutoff := now.Add(-AuditRetentionDays * 24 * time.Hour).Unix()
	tc.Mu.Lock()
	for h, hr := range computed {
		tc.Hourly[h] = hr
	}
	for h := range tc.Hourly {
		if h < cutoff {
			delete(tc.Hourly, h)
		}
	}
	tc.Version++
	tc.notifyLocked()
	tc.Mu.Unlock()

	if tc.sqliteOnly {
		tc.enforceSQLiteHotCache(computed, sizes, now)
		return true
	}
	lastErr := tc.writeDirtyDays(days, computed, sizes)
	tc.pruneHourlyRetryBudget(now, lastErr)
	tc.pruneOldHourlyArchives(now)
	return tc.PersistGaps(now) && lastErr == ""
}

func (tc *Collector) collectDirtyHoursLocked(now time.Time) map[int64][]*TrafficMinuteBucket {
	byHour := map[int64][]*TrafficMinuteBucket{}
	tc.Mu.Lock()
	for h := range tc.DirtyHours {
		if h >= now.Unix() {
			continue
		}
		for m := h; m < h+3600; m += 60 {
			if bk := tc.Sealed[m]; bk != nil {
				byHour[h] = append(byHour[h], bk)
			}
		}
		// Retry an already computed hour even after its minute records expire.
		if tc.Hourly[h] != nil && len(byHour[h]) == 0 {
			byHour[h] = nil
		}
		delete(tc.DirtyHours, h)
	}
	tc.Mu.Unlock()
	return byHour
}

func (tc *Collector) computeDirtyRollups(byHour map[int64][]*TrafficMinuteBucket, now time.Time) (map[int64]*HourlyTrafficRollup, map[int64]int, map[int64][]int64) {
	days := map[int64][]int64{}
	computed := make(map[int64]*HourlyTrafficRollup, len(byHour))
	sizes := map[int64]int{}
	for h, bks := range byHour {
		// Reuse the complete rollup on retry. The minute retention window
		// may already have dropped the first part of this hour.
		tc.Mu.RLock()
		prior := tc.Hourly[h]
		tc.Mu.RUnlock()
		if prior != nil && (len(bks) == 0 || h < now.Add(-23*time.Hour).Unix()) {
			computed[h] = prior
		} else {
			computed[h] = buildHourlyRollup(h, bks)
		}
		for _, bk := range bks {
			if bk.frozen != nil {
				continue
			}
			compact := FreezeMinute(bk)
			tc.Mu.Lock()
			if tc.Sealed[bk.MinuteUnix] == bk {
				tc.Sealed[bk.MinuteUnix] = compact
			}
			tc.Mu.Unlock()
		}
		b, err := json.Marshal(computed[h])
		if err != nil {
			sizes[h] = maxHourJSON + 1
		} else {
			sizes[h] = len(b)
		}
		t := time.Unix(h, 0).In(cstZone)
		start := h - int64(t.Hour())*3600
		days[start] = append(days[start], h)
	}
	return computed, sizes, days
}

func (tc *Collector) enforceSQLiteHotCache(computed map[int64]*HourlyTrafficRollup, sizes map[int64]int, now time.Time) {
	// Still enforce bounded RAM in sqliteOnly mode: keep only hot (~3 day) hours
	// under ResidentHourBytes in memory; older or oversized hours stream from SQLite.
	tc.Mu.Lock()
	defer tc.Mu.Unlock()
	tc.HotSince = HotDay(now).Unix()
	for h := range computed {
		if sizes[h] > ResidentHourBytes {
			delete(tc.Hourly, h)
			if h >= tc.HotSince {
				if tc.EvictedHot == nil {
					tc.EvictedHot = make(map[int64]bool)
				}
				tc.EvictedHot[h] = true
			}
		} else {
			delete(tc.EvictedHot, h)
		}
	}
	for h := range tc.Hourly {
		if h < tc.HotSince {
			delete(tc.Hourly, h)
		}
	}
	for h := range tc.EvictedHot {
		if h < tc.HotSince {
			delete(tc.EvictedHot, h)
		}
	}
	tc.notifyLocked()
}

func (tc *Collector) writeDirtyDays(days map[int64][]int64, computed map[int64]*HourlyTrafficRollup, sizes map[int64]int) string {
	var lastErr string
	for start, dirty := range days {
		dateKey := time.Unix(start, 0).In(cstZone).Format("2006-01-02")
		updates := make(map[int64]*HourlyTrafficRollup, len(dirty))
		for _, h := range dirty {
			updates[h] = computed[h]
		}
		var err error
		if tc.BadDays[dateKey] {
			err = fmt.Errorf("refusing to overwrite damaged archive %s", dateKey)
		} else {
			err = tc.WriteHours(dateKey, updates)
		}
		if err != nil {
			lastErr = err.Error()
			log.Printf("hourly archive %s failed, retrying: %v", dateKey, err)
		}
		tc.Mu.Lock()
		for _, h := range dirty {
			if err != nil {
				tc.DirtyHours[h] = true
				tc.retryBytes[h] = sizes[h]
			} else {
				delete(tc.retryBytes, h)
				if sizes[h] > ResidentHourBytes {
					delete(tc.Hourly, h)
				}
				// A delayed write can come from partial minute segments loaded
				// before the gap file recovered. It cannot prove completeness.
			}
		}
		tc.Mu.Unlock()
	}
	return lastErr
}

func (tc *Collector) pruneHourlyRetryBudget(now time.Time, lastErr string) {
	tc.Mu.Lock()
	defer tc.Mu.Unlock()
	// A single damaged or unwritable day must not pin all subsequent
	// hourly data in RAM. Old archives remain on disk and are never replaced
	// using a partial in-memory day.
	tc.HotSince = HotDay(now).Unix()
	// Retain the newest failed writes first. On exhaustion record every
	// unrecoverable hour explicitly, including failures on different days.
	retries := make([]int64, 0, len(tc.retryBytes))
	for h := range tc.retryBytes {
		retries = append(retries, h)
	}
	sort.Slice(retries, func(i, j int) bool { return retries[i] > retries[j] })
	left := maxRetryBytes
	for _, h := range retries {
		if h >= tc.HotSince && tc.retryBytes[h] <= left {
			left -= tc.retryBytes[h]
			continue
		}
		delete(tc.retryBytes, h)
		delete(tc.Hourly, h)
		delete(tc.DirtyHours, h)
		tc.LostHours[h] = true
		tc.GapsDirty = true
		tc.Version++
		log.Printf("traffic hour %d exceeded the archive retry budget", h)
	}
	for h := range tc.Hourly {
		if h < tc.HotSince {
			delete(tc.Hourly, h)
		}
	}
	if lastErr != "" || len(tc.BadDays) == 0 {
		tc.ArchiveErr = lastErr
	}
	tc.notifyLocked()
}

func (tc *Collector) pruneOldHourlyArchives(now time.Time) {
	// Prune old daily .json.gz files > 90 days
	dir := tc.HourlyDir()
	cutoffDate := now.Add(-time.Duration(AuditRetentionDays) * 24 * time.Hour).In(cstZone).Format("2006-01-02")
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".json.gz") {
				stem := strings.TrimSuffix(e.Name(), ".json.gz")
				if len(stem) == 10 && stem < cutoffDate {
					_ = os.Remove(filepath.Join(dir, e.Name()))
				}
			}
		}
	}
}

func (tc *Collector) StorageStats(eventBytes int64) map[string]any {
	tc.syncIn()
	var minBytes, hourBytes int64
	var hourlyDays int
	var oldestDate string

	if entries, err := os.ReadDir(tc.SegDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				if fi, err := e.Info(); err == nil {
					minBytes += fi.Size()
				}
			}
		}
	}
	if entries, err := os.ReadDir(tc.HourlyDir()); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".json.gz") {
				hourlyDays++
				stem := strings.TrimSuffix(e.Name(), ".json.gz")
				if oldestDate == "" || stem < oldestDate {
					oldestDate = stem
				}
				if fi, err := e.Info(); err == nil {
					hourBytes += fi.Size()
				}
			}
		}
	}
	tc.Mu.RLock()
	archiveErr := tc.ArchiveErr
	if tc.GapReadErr || len(tc.LostHours) > 0 {
		archiveErr = "历史归档存在缺口"
	}
	if tc.SegmentErr != "" {
		archiveErr = tc.SegmentErr
	}
	tc.Mu.RUnlock()
	return map[string]any{
		"archiveError":  archiveErr,
		"minuteBytes":   minBytes,
		"hourlyBytes":   hourBytes,
		"eventBytes":    eventBytes,
		"totalBytes":    minBytes + hourBytes + eventBytes,
		"hourlyDays":    hourlyDays,
		"oldestDate":    oldestDate,
		"retentionDays": AuditRetentionDays,
	}
}
