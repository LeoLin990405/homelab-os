package traffic

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Keep the 4.0.4 date/hours JSON format. Bound one hour at a time, so a
// large valid day doesn't require a second, day-sized JSON allocation.
const (
	maxHourJSON = 16 << 20
	// At most 72 resident hours, 9 MiB of serialized history. Larger
	// persisted hours stay on disk. Failed writes have a separate allowance.
	ResidentHourBytes = 128 << 10
	maxRetryBytes     = 8 << 20
)

type HourVisitor func(*HourlyTrafficRollup, int64) error

func (tc *Collector) VisitDay(ctx context.Context, date string, visit HourVisitor) error {
	f, err := os.Open(filepath.Join(tc.HourlyDir(), date+".json.gz"))
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	return decodeArchive(CancellableReader{Ctx: ctx, R: gz}, date, visit)
}

// Merge only new hours into a replacement stream. Never rewrite a whole
// day from a partial RAM cache or discard old hours on a decoder failure.
func (tc *Collector) WriteHours(date string, updates map[int64]*HourlyTrafficRollup) error {
	var keys []int64
	for h := range updates {
		keys = append(keys, h)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return DurableReplace(filepath.Join(tc.HourlyDir(), date+".json.gz"), func(w io.Writer) error {
		gz := gzip.NewWriter(w)
		if _, err := fmt.Fprintf(gz, "{\"date\":%q,\"hours\":[", date); err != nil {
			return err
		}
		count := 0
		emit := func(hr *HourlyTrafficRollup) error {
			if hr == nil || count >= 24 || time.Unix(hr.HourUnix, 0).In(cstZone).Format("2006-01-02") != date || hr.HourUnix%3600 != 0 {
				return errors.New("invalid archive hour")
			}
			b, err := json.Marshal(hr)
			if err != nil {
				return err
			}
			if len(b) > maxHourJSON {
				return errors.New("oversized archive hour")
			}
			if count > 0 {
				if _, err = gz.Write([]byte(",")); err != nil {
					return err
				}
			}
			count++
			_, err = gz.Write(b)
			return err
		}
		through := func(end int64) error {
			for len(keys) > 0 && keys[0] <= end {
				if err := emit(updates[keys[0]]); err != nil {
					return err
				}
				keys = keys[1:]
			}
			return nil
		}
		err := tc.VisitDay(context.Background(), date, func(hr *HourlyTrafficRollup, _ int64) error {
			if err := through(hr.HourUnix); err != nil {
				return err
			}
			if updates[hr.HourUnix] == nil {
				return emit(hr)
			}
			return nil
		})
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if len(keys) > 0 {
			if err := through(keys[len(keys)-1]); err != nil {
				return err
			}
		}
		if _, err = io.WriteString(gz, "]}\n"); err != nil {
			return err
		}
		return gz.Close()
	})
}

func decodeArchive(src io.Reader, date string, visit HourVisitor) error {
	var storedDate string
	count, last := 0, int64(0)
	// The limited reader bounds decoder lookahead on a damaged element.
	limited := &io.LimitedReader{R: src, N: maxHourJSON + 4096}
	dec := json.NewDecoder(limited)
	invalid := fmt.Errorf("invalid traffic archive %s", date)
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return invalid
	}
	hoursSeen := false
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		switch key {
		case "date":
			if err := dec.Decode(&storedDate); err != nil {
				return err
			}
		case "hours":
			if hoursSeen {
				return invalid
			}
			hoursSeen = true
			token, err := dec.Token()
			if err != nil || token != json.Delim('[') {
				return invalid
			}
			for dec.More() {
				if count >= 24 {
					return invalid
				}
				limited.N = maxHourJSON + 4096
				offset := dec.InputOffset()
				var hr *HourlyTrafficRollup
				if err := dec.Decode(&hr); err != nil {
					return err
				}
				if hr == nil || dec.InputOffset()-offset > maxHourJSON+1 {
					return invalid
				}
				if hr.HourUnix <= last || hr.HourUnix%3600 != 0 || time.Unix(hr.HourUnix, 0).In(cstZone).Format("2006-01-02") != date {
					return invalid
				}
				count++
				last = hr.HourUnix
				if err := visit(hr, dec.InputOffset()-offset); err != nil {
					return err
				}
			}
			if tok, err := dec.Token(); err != nil || tok != json.Delim(']') {
				return invalid
			}
		default:
			if err := dec.Decode(new(json.RawMessage)); err != nil {
				return err
			}
		}
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') || !hoursSeen || storedDate != date {
		return invalid
	}
	if _, err := dec.Token(); err != io.EOF || limited.N == 0 {
		return invalid
	}
	return nil
}

// Record only known gaps, never infer an outage from an idle hour. This
// sidecar is written on changes and retried after an unwritable volume recovers.
func (tc *Collector) GapFile() string {
	return filepath.Join(filepath.Dir(tc.SegDir), "traffic-archive-gaps.json")
}

func (tc *Collector) readGapHours() ([]int64, error) {
	f, err := os.Open(tc.GapFile())
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// Only merge a complete file. Never overwrite a truncated or oversized
	// sidecar with the subset of gaps observed since this process started.
	const limit = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	var hours []int64
	if len(raw) > limit || json.Unmarshal(raw, &hours) != nil || hours == nil || len(hours) > AuditRetentionDays*24+1 {
		return nil, errors.New("invalid archive gaps")
	}
	for _, h := range hours {
		if h <= 0 || h%3600 != 0 {
			return nil, errors.New("invalid archive gap hour")
		}
	}
	return hours, nil
}

// Called at startup or by the serialized archive writer. Keep in-memory
// additions across read failures, including ones from separate outages.
func (tc *Collector) loadGaps() {
	hours, err := tc.readGapHours()
	tc.Mu.Lock()
	defer tc.Mu.Unlock()
	if os.IsNotExist(err) && !tc.GapReadErr {
		return // A fresh installation has no sidecar.
	}
	if err != nil {
		tc.GapReadErr = true
		tc.notifyLocked()
		return
	}
	for _, h := range hours {
		tc.LostHours[h] = true
	}
	if tc.GapReadErr {
		tc.GapReadErr = false
		tc.Version++
	}
	tc.notifyLocked()
}

// Caller holds archiveMu. Disk I/O must not hold the collector lock.
func (tc *Collector) PersistGaps(now time.Time) bool {
	tc.syncIn()
	// Retry even if there are no new dirty hours. FlushLoop backs off while
	// the file is unreadable, and the retention pass below still bounds RAM.
	tc.Mu.RLock()
	retryRead := tc.GapReadErr
	tc.Mu.RUnlock()
	if retryRead {
		tc.loadGaps()
	}
	tc.Mu.Lock()
	for h := range tc.LostHours {
		if h < now.Add(-AuditRetentionDays*24*time.Hour).Unix() {
			delete(tc.LostHours, h)
			tc.GapsDirty = true
		}
	}
	if !tc.GapsDirty || tc.GapReadErr {
		ok := !tc.GapReadErr
		tc.notifyLocked()
		tc.Mu.Unlock()
		return ok
	}
	hours := make([]int64, 0, len(tc.LostHours))
	for h := range tc.LostHours {
		hours = append(hours, h)
	}
	tc.notifyLocked()
	tc.Mu.Unlock()
	sort.Slice(hours, func(i, j int) bool { return hours[i] < hours[j] })
	if err := DurableReplace(tc.GapFile(), func(w io.Writer) error { return json.NewEncoder(w).Encode(hours) }); err != nil {
		return false
	}
	tc.Mu.Lock()
	tc.GapsDirty = false
	tc.notifyLocked()
	tc.Mu.Unlock()
	return true
}

func (tc *Collector) HasArchiveGap(start, end int64) bool {
	tc.syncIn()
	tc.Mu.RLock()
	defer tc.Mu.RUnlock()
	if tc.GapReadErr {
		return true
	}
	for h := range tc.LostHours {
		if h+3600 > start && h < end {
			return true
		}
	}
	return false
}
