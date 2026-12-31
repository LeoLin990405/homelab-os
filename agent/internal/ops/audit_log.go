package ops

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"homelab-agent/internal/sysx"
)

var cstZone = time.FixedZone("CST", 8*3600)

const (
	AuditQueueSize  = 256
	AuditRingSize   = 500
	AuditKeepDays   = 90
	AuditDayMaxSize = 8 << 20
	AuditReadBudget = 24 << 20
	AuditPageMax    = 1000
)

type AuditEvent struct {
	ID       string            `json:"id"`
	Ts       int64             `json:"ts"`
	Category string            `json:"category"`
	Level    string            `json:"level"`
	Summary  string            `json:"summary"`
	Fields   map[string]string `json:"fields,omitempty"`
}

var (
	AuditLevels       = map[string]bool{"info": true, "notice": true, "warn": true, "critical": true}
	AuditCategoryName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,23}$`)
	auditFileName     = regexp.MustCompile(`^audit-(\d{4}-\d{2}-\d{2})\.jsonl$`)
)

type AuditLog struct {
	Dir        string // empty: memory only
	Queue      chan AuditEvent
	Started    sync.Once
	Stopped    chan struct{} // closed when the writer has drained and exited
	Dropped    atomic.Uint64
	Failed     atomic.Uint64
	seq        atomic.Uint64
	Now        func() time.Time
	IsSpinning func(string) bool

	Mu             sync.Mutex
	Ring           []AuditEvent // oldest first
	OnRingChange   func()
	BeforeRingRead func()

	// Writer goroutine only.
	file     *os.File
	fileDay  string
	dayBytes int64
	pruned   string
}

func NewAuditLog(dataDir string, isSpinning func(string) bool) *AuditLog {
	l := &AuditLog{
		Queue:      make(chan AuditEvent, AuditQueueSize),
		Now:        time.Now,
		Stopped:    make(chan struct{}),
		IsSpinning: isSpinning,
	}
	if f := DataFile(dataDir, "audit", isSpinning); f != "" {
		l.Dir = f
	}
	return l
}

func ClipText(s string, limit int) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit])
}

// StartWorker eagerly starts the audit writer under wg so Record never races with shutdown.
func (l *AuditLog) StartWorker(ctx context.Context, wg *sync.WaitGroup) {
	l.Started.Do(func() {
		if wg != nil {
			wg.Add(1)
			go func() {
				defer sysx.RecoverTask("audit")
				defer wg.Done()
				l.run(ctx)
			}()
			return
		}
		go func() {
			defer sysx.RecoverTask("audit")
			l.run(ctx)
		}()
	})
}

func (l *AuditLog) Record(ctx context.Context, wg *sync.WaitGroup, category, level, summary string, fields map[string]string) {
	if !AuditLevels[level] {
		level = "info"
	}
	category = strings.ToLower(strings.TrimSpace(category))
	if !AuditCategoryName.MatchString(category) {
		category = "operation"
	}
	ev := AuditEvent{Category: category, Level: level, Summary: ClipText(summary, 200)}
	if ev.Summary == "" {
		return
	}
	if len(fields) > 0 {
		ev.Fields = make(map[string]string, min(len(fields), 12))
		keys := make([]string, 0, len(fields))
		for k := range fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if len(ev.Fields) == 12 {
				break
			}
			if v := ClipText(fields[k], 200); v != "" && k != "" {
				ev.Fields[ClipText(k, 32)] = v
			}
		}
	}
	nowFn := l.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	ev.Ts = nowFn().UnixMilli()
	ev.ID = fmt.Sprintf("%013d-%06d", ev.Ts, l.seq.Add(1)%1000000)
	l.Started.Do(func() {
		if ctx != nil && ctx.Err() == nil && wg != nil {
			wg.Add(1)
			go func() {
				defer sysx.RecoverTask("audit")
				defer wg.Done()
				l.run(ctx)
			}()
			return
		}
		go func() {
			defer sysx.RecoverTask("audit")
			l.run(ctx)
		}()
	})
	select {
	case l.Queue <- ev:
	default:
		l.Dropped.Add(1)
	}
}

func (l *AuditLog) run(ctx context.Context) {
	defer close(l.Stopped)
	defer sysx.RecoverTask("audit")
	var done <-chan struct{}
	if ctx != nil {
		done = ctx.Done()
	}
	for {
		select {
		case ev := <-l.Queue:
			l.store(ev)
		case <-done:
			for {
				select {
				case ev := <-l.Queue:
					l.store(ev)
				default:
					l.closeFile()
					return
				}
			}
		}
	}
}

// A failed or panicking write never reaches the caller or stops the log.
func (l *AuditLog) store(ev AuditEvent) {
	defer func() {
		if recover() != nil {
			l.Failed.Add(1)
		}
	}()
	l.Mu.Lock()
	if l.BeforeRingRead != nil {
		l.BeforeRingRead()
	}
	if len(l.Ring) >= AuditRingSize {
		copy(l.Ring, l.Ring[1:])
		l.Ring = l.Ring[:AuditRingSize-1]
	}
	l.Ring = append(l.Ring, ev)
	if l.OnRingChange != nil {
		l.OnRingChange()
	}
	l.Mu.Unlock()
	if l.Dir == "" {
		return
	}
	if err := l.append(ev); err != nil {
		if l.Failed.Add(1) == 1 {
			log.Printf("audit log write failed: %v", err)
		}
		l.closeFile()
	}
}

func (l *AuditLog) closeFile() {
	if l.file != nil {
		_ = l.file.Close()
		l.file, l.fileDay = nil, ""
	}
}

func AuditDay(ms int64) string { return time.UnixMilli(ms).In(cstZone).Format("2006-01-02") }

func (l *AuditLog) append(ev AuditEvent) error {
	day := AuditDay(ev.Ts)
	if l.file == nil || l.fileDay != day {
		l.closeFile()
		if l.IsSpinning != nil && l.IsSpinning(l.Dir) {
			return fmt.Errorf("refusing to write audit log to the data disk")
		}
		if err := os.MkdirAll(l.Dir, 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(filepath.Join(l.Dir, "audit-"+day+".jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		st, err := f.Stat()
		if err != nil {
			f.Close()
			return err
		}
		l.file, l.fileDay, l.dayBytes = f, day, st.Size()
	}
	if l.pruned != day {
		l.pruned = day
		l.prune(ev.Ts)
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	if l.dayBytes+int64(len(b))+1 > AuditDayMaxSize {
		l.Dropped.Add(1)
		return nil
	}
	n, err := l.file.Write(append(b, '\n'))
	l.dayBytes += int64(n)
	return err
}

func (l *AuditLog) prune(nowMs int64) {
	entries, err := os.ReadDir(l.Dir)
	if err != nil {
		return
	}
	cutoff := AuditDay(nowMs - int64(AuditKeepDays)*86400_000)
	for _, e := range entries {
		if m := auditFileName.FindStringSubmatch(e.Name()); m != nil && m[1] < cutoff {
			_ = os.Remove(filepath.Join(l.Dir, e.Name()))
		}
	}
}

type AuditQuery struct {
	Since, Until   int64 // ms, inclusive
	Category, Text string
	Levels         map[string]bool
	Before         string // event ID, exclusive
	Limit          int
}

type AuditPage struct {
	Events   []AuditEvent   `json:"events"`
	Next     string         `json:"next,omitempty"`
	Counts   map[string]int `json:"counts,omitempty"` // by level, over the whole window, when Complete
	Complete bool           `json:"complete"`
	Dropped  uint64         `json:"dropped"`
	Failed   uint64         `json:"failed"`
	// UnreadTo is the last millisecond of the newest day the read budget did not cover.
	UnreadTo int64 `json:"-"`
}

func (q *AuditQuery) inWindow(ev *AuditEvent) bool {
	return ev.Ts >= q.Since && ev.Ts <= q.Until && (q.Category == "" || ev.Category == q.Category)
}

func (q *AuditQuery) matchesText(ev AuditEvent) bool {
	if q.Text == "" || strings.Contains(strings.ToLower(ev.Summary), q.Text) {
		return true
	}
	for k, v := range ev.Fields {
		if strings.Contains(strings.ToLower(k), q.Text) || strings.Contains(strings.ToLower(v), q.Text) {
			return true
		}
	}
	return false
}

// Query returns matching audit events newest first while bounding memory to the page size.
func (l *AuditLog) Query(q AuditQuery) AuditPage {
	if q.Limit < 1 || q.Limit > AuditPageMax {
		q.Limit = 50
	}
	q.Text = strings.ToLower(strings.TrimSpace(q.Text))
	page := AuditPage{Events: []AuditEvent{}, Counts: map[string]int{}, Complete: true, Dropped: l.Dropped.Load(), Failed: l.Failed.Load()}
	if q.Until < q.Since {
		return page
	}
	var hits []AuditEvent
	consider := func(ev AuditEvent) {
		if !q.inWindow(&ev) || !q.matchesText(ev) {
			return
		}
		page.Counts[ev.Level]++
		if len(q.Levels) > 0 && !q.Levels[ev.Level] || q.Before != "" && ev.ID >= q.Before {
			return
		}
		hits = append(hits, ev)
		if len(hits) > 4*q.Limit+64 {
			sort.Slice(hits, func(i, j int) bool { return hits[i].ID > hits[j].ID })
			hits = hits[:q.Limit+1]
		}
	}
	l.Mu.Lock()
	if l.BeforeRingRead != nil {
		l.BeforeRingRead()
	}
	ring := append([]AuditEvent(nil), l.Ring...)
	l.Mu.Unlock()
	inRing := make(map[string]bool, len(ring))
	for _, ev := range ring {
		inRing[ev.ID] = true
	}
	if l.Dir != "" {
		budget := int64(AuditReadBudget)
		for _, dayStr := range l.diskDaysInWindow(q.Since, q.Until) {
			if !l.readDay(dayStr, &budget, func(ev AuditEvent) {
				if !inRing[ev.ID] {
					consider(ev)
				}
			}) {
				page.Complete = false
				if t, err := time.ParseInLocation("2006-01-02", dayStr, cstZone); err == nil {
					page.UnreadTo = t.AddDate(0, 0, 1).UnixMilli() - 1
				}
				break
			}
		}
	}
	for _, ev := range ring {
		consider(ev)
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].ID > hits[j].ID })
	if len(hits) > q.Limit {
		hits = hits[:q.Limit]
		page.Next = hits[q.Limit-1].ID
	}
	page.Events = hits
	if !page.Complete {
		page.Counts = nil
	}
	return page
}

func (l *AuditLog) diskDaysInWindow(sinceMs, untilMs int64) []string {
	entries, err := os.ReadDir(l.Dir)
	if err != nil {
		return nil
	}
	days := make([]string, 0, len(entries))
	for _, e := range entries {
		m := auditFileName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		t, err := time.ParseInLocation("2006-01-02", m[1], cstZone)
		if err != nil {
			continue
		}
		dayStart := t.UnixMilli()
		dayEnd := t.AddDate(0, 0, 1).UnixMilli() - 1
		if dayEnd < sinceMs || dayStart > untilMs {
			continue
		}
		days = append(days, m[1])
	}
	sort.Slice(days, func(i, j int) bool { return days[i] > days[j] })
	return days
}

func (l *AuditLog) readDay(day string, budget *int64, visit func(AuditEvent)) bool {
	f, err := os.Open(filepath.Join(l.Dir, "audit-"+day+".jsonl"))
	if err != nil {
		return true
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 16<<10), 64<<10)
	for sc.Scan() {
		*budget -= int64(len(sc.Bytes())) + 1
		if *budget < 0 {
			return false
		}
		var ev AuditEvent
		if json.Unmarshal(sc.Bytes(), &ev) == nil && ev.ID != "" && AuditLevels[ev.Level] {
			visit(ev)
		}
	}
	return true
}

func RandomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}
