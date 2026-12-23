package gateway

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"homelab-agent/internal/model"
)

type WANTimelineEvent struct {
	Kind     string `json:"kind"`
	Source   string `json:"source"`
	Start    int64  `json:"start"`
	End      int64  `json:"end,omitempty"`
	EndState string `json:"endState,omitempty"`
}

var wanLabels = map[string]string{
	"redial":      "PPPoE 重拨",
	"ipv4":        "公网 IPv4 变化",
	"prefix":      "IPv6 前缀变化",
	"failure":     "WAN 连续探测失败",
	"recovered":   "WAN 探测恢复",
	"interrupted": "WAN 故障期间探测中断",
	"gap":         "WAN 探测缺测",
}

// AuditWAN converts a WANTimelineEvent into a structured audit callback invocation.
func AuditWAN(e WANTimelineEvent, recordAudit func(kind, level, summary string, fields map[string]string)) {
	if recordAudit == nil {
		return
	}
	level := "notice"
	if e.Kind == "failure" {
		level = "warn"
	}
	fields := map[string]string{"kind": e.Kind, "source": e.Source, "start": strconv.FormatInt(e.Start, 10)}
	if e.End != 0 {
		fields["end"] = strconv.FormatInt(e.End, 10)
	}
	recordAudit("wan", level, wanLabels[e.Kind], fields)
}

var sharedWANSubnet = netip.MustParsePrefix("100.64.0.0/10")

func assignmentEvents(e WANAssignment) []WANTimelineEvent {
	var out []WANTimelineEvent
	if e.Redial {
		out = append(out, WANTimelineEvent{Kind: "redial", Source: "ppp-link", Start: e.At})
	}
	if addr, err := netip.ParseAddr(e.IP); e.NewIP && err == nil && addr.IsGlobalUnicast() && !addr.IsPrivate() && !sharedWANSubnet.Contains(addr) {
		out = append(out, WANTimelineEvent{Kind: "ipv4", Source: "netifd", Start: e.At})
	}
	if e.NewPrefix {
		out = append(out, WANTimelineEvent{Kind: "prefix", Source: "netifd", Start: e.At})
	}
	return out
}

type WANObservation struct {
	At int64 `json:"t"`
	OK bool  `json:"ok,omitempty"`
}

const probeGapSec = 25 // one nominal 15 s interval plus scheduling tolerance

type probeSequence struct {
	last, start int64
	failures    int
}

func (s *probeSequence) advance(p WANObservation, emit func(WANTimelineEvent)) {
	if s.last != 0 && p.At-s.last > probeGapSec {
		if s.failures >= 2 {
			emit(WANTimelineEvent{"interrupted", "icmp", s.start, s.last + 15, "missing"})
		}
		emit(WANTimelineEvent{"gap", "icmp", s.last + 15, p.At, ""})
		s.failures = 0
	}
	if p.OK {
		if s.failures >= 2 {
			emit(WANTimelineEvent{"recovered", "icmp", s.start, p.At, "recovered"})
		}
		s.failures = 0
	} else {
		if s.failures == 0 {
			s.start = p.At
		}
		s.failures++
		if s.failures == 2 {
			emit(WANTimelineEvent{Kind: "failure", Source: "icmp", Start: s.start})
		}
	}
	s.last = p.At
}

type ProbeTrace struct {
	mu      sync.Mutex
	samples []WANObservation
	seq     probeSequence
}

func (t *ProbeTrace) Record(p WANObservation, emit func(WANTimelineEvent)) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if p.At <= t.seq.last {
		return
	}
	// Sliding slice, amortized compaction. Keep a minute of lookback at the boundary.
	for len(t.samples) > 0 && (t.samples[0].At < p.At-86460 || len(t.samples) >= 6000) {
		t.samples = t.samples[1:]
	}
	t.samples = append(t.samples, p)
	t.seq.advance(p, emit)
}

func (t *ProbeTrace) Snapshot() []WANObservation {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]WANObservation(nil), t.samples...)
}

func (t *ProbeTrace) Restore(saved []WANObservation, now int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	// History loads before the live probe worker starts.
	if len(saved) > 6000 {
		saved = saved[len(saved)-6000:]
	}
	for _, p := range saved {
		if p.At < now-86460 || p.At > now || p.At <= t.seq.last {
			continue
		}
		t.samples = append(t.samples, p)
		t.seq.advance(p, func(WANTimelineEvent) {})
	}
}

func ProbeEvents(samples []WANObservation, since, now int64) []WANTimelineEvent {
	out := []WANTimelineEvent{}
	seq := probeSequence{}
	appendSpan := func(e WANTimelineEvent) {
		if e.End != 0 && e.End <= since {
			return
		}
		e.Start = max(e.Start, since)
		out = append(out, e)
	}
	for _, p := range samples {
		if p.At > now {
			break
		}
		if seq.last == 0 && p.At > since {
			appendSpan(WANTimelineEvent{"gap", "icmp", since, p.At, ""})
		}
		seq.advance(p, func(e WANTimelineEvent) {
			if e.Kind == "failure" {
				return
			}
			if e.Kind != "gap" {
				e.Kind = "failure"
			}
			appendSpan(e)
		})
	}
	stale := seq.last == 0 || now-seq.last > probeGapSec
	if seq.failures >= 2 {
		e := WANTimelineEvent{Kind: "failure", Source: "icmp", Start: seq.start, EndState: "ongoing"}
		if stale {
			e.End, e.EndState = seq.last+15, "missing"
		}
		appendSpan(e)
	}
	if stale {
		appendSpan(WANTimelineEvent{Kind: "gap", Source: "icmp", Start: max(since, seq.last+15), End: now})
	}
	return out
}

// ObservationSpan tracks availability of netifd observations independently of TCP reachability.
type ObservationSpan struct {
	Start int64 `json:"start"`
	Until int64 `json:"until"`
}

func (h *HealthHistory) NoteAssignment(at int64, available bool) {
	h.Mu.Lock()
	defer h.Mu.Unlock()
	spans := h.assignmentCoverage
	for len(spans) > 0 && spans[0].Until <= at-86400 {
		spans = spans[1:]
	}
	if n := len(spans); n > 0 && at <= spans[n-1].Until {
		if at >= spans[n-1].Start {
			if available {
				spans[n-1].Until = at + 45
			} else {
				spans[n-1].Until = at
			}
		}
	} else if available {
		spans = append(spans, ObservationSpan{at, at + 45})
	}
	h.assignmentCoverage = spans
}

func (h *HealthHistory) AssignmentGaps(since, now int64) []WANTimelineEvent {
	h.Mu.Lock()
	defer h.Mu.Unlock()
	var gaps []WANTimelineEvent
	cursor := since
	for _, s := range h.assignmentCoverage {
		if s.Until <= cursor || s.Start > now {
			continue
		}
		if s.Start > cursor {
			gaps = append(gaps, WANTimelineEvent{"gap", "netifd", cursor, s.Start, ""})
		}
		cursor = max(cursor, s.Until)
	}
	if cursor < now {
		gaps = append(gaps, WANTimelineEvent{"gap", "netifd", cursor, now, ""})
	}
	return gaps
}

type WANEventsResponse struct {
	Since            int64              `json:"since"`
	Until            int64              `json:"until"`
	AssignmentsKnown bool               `json:"assignmentsKnown"`
	Events           []WANTimelineEvent `json:"events"`
}

func CollectWANEvents(ctx context.Context, now time.Time, health *HealthHistory, journalDir string, summary *model.WANAddressSummary) WANEventsResponse {
	since := now.Add(-24 * time.Hour)
	var samples []WANObservation
	var gaps []WANTimelineEvent
	if health != nil {
		samples = health.Probes.Snapshot()
		gaps = health.AssignmentGaps(since.Unix(), now.Unix())
	}
	out := ProbeEvents(samples, since.Unix(), now.Unix())
	out = append(out, gaps...)
	// Read only the two calendar dates that intersect the requested window.
	// A day without a file is normal once a baseline exists: files are change-only.
	known := summary != nil && summary.Since > 0 && summary.Since <= since.Unix() && now.Sub(summary.Observed) <= 65*time.Second
	if journalDir != "" {
		for d := since.In(cstZone); d.Format(time.DateOnly) <= now.In(cstZone).Format(time.DateOnly) && ctx.Err() == nil; d = d.AddDate(0, 0, 1) {
			var events []WANAssignment
			err := readWANFile(filepath.Join(journalDir, d.Format(time.DateOnly)+".json"), 2<<20, &events)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				known = false
				continue
			}
			for _, e := range events {
				if e.At >= since.Unix() && e.At <= now.Unix() {
					out = append(out, assignmentEvents(e)...)
				}
			}
		}
	} else {
		known = false
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start > out[j].Start })
	return WANEventsResponse{Since: since.Unix(), Until: now.Unix(), AssignmentsKnown: known, Events: out}
}
