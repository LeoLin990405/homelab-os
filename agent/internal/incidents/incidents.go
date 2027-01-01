package incidents

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	incidentConfirmThreshold  = 2
	incidentClearThreshold    = 2
	incidentDefaultCooldown   = 30 * time.Minute
	incidentStormWindow       = 5 * time.Minute
	incidentStormThreshold    = 4
	incidentMaxHistory        = 200
)

type Incident struct {
	ID              string `json:"id"`
	Fingerprint     string `json:"fingerprint"`
	Severity        string `json:"severity"` // critical | warn | info
	Category        string `json:"category"`
	NodeID          string `json:"nodeId,omitempty"`
	Title           string `json:"title"`
	Summary         string `json:"summary"`
	Cause           string `json:"cause,omitempty"`
	Status          string `json:"status"` // open | triaging | escalated | verifying | resolved | dismissed
	ConfirmCount    int    `json:"confirmCount"`
	LiveActive      bool   `json:"liveActive"`
	ClaimedBy       string `json:"claimedBy,omitempty"`
	EvidenceSummary string `json:"evidenceSummary,omitempty"`
	EscalatedAgent  string `json:"escalatedAgent,omitempty"`
	EscalationMode  string `json:"escalationMode,omitempty"` // plan | accept-edits | self-heal
	PlanSummary     string `json:"planSummary,omitempty"`
	SessionRef      string `json:"sessionRef,omitempty"`
	VerifyNote      string `json:"verifyNote,omitempty"`
	CooldownUntil   int64  `json:"cooldownUntil,omitempty"`
	CreatedAt       int64  `json:"createdAt"`
	UpdatedAt       int64  `json:"updatedAt"`
	LastSeenAt      int64  `json:"lastSeenAt"`
	ResolvedAt      int64  `json:"resolvedAt,omitempty"`
}

type IncidentSummary struct {
	Open        int    `json:"open"`
	Triaging    int    `json:"triaging"`
	Escalated   int    `json:"escalated"`
	Verifying   int    `json:"verifying"`
	Resolved    int    `json:"resolved"`
	Dismissed   int    `json:"dismissed"`
	ActiveTotal int    `json:"activeTotal"`
	StormPaused bool   `json:"stormPaused"`
	StormReason string `json:"stormReason,omitempty"`
}

type IncidentSnapshot struct {
	GeneratedAt int64           `json:"generatedAt"`
	Summary     IncidentSummary `json:"summary"`
	Incidents   []Incident      `json:"incidents"`
}

type IncidentReportInput struct {
	Fingerprint string `json:"fingerprint"`
	Severity    string `json:"severity"`
	Category    string `json:"category"`
	NodeID      string `json:"nodeId"`
	Title       string `json:"title"`
	Summary     string `json:"summary"`
	Cause       string `json:"cause"`
}

type IncidentClaimInput struct {
	IncidentID string `json:"incidentId"`
	AgentID    string `json:"agentId"`
}

type IncidentUpdateInput struct {
	IncidentID      string `json:"incidentId"`
	Status          string `json:"status"`
	EvidenceSummary string `json:"evidenceSummary"`
	EscalatedAgent  string `json:"escalatedAgent"`
	EscalationMode  string `json:"escalationMode"`
	PlanSummary     string `json:"planSummary"`
	SessionRef      string `json:"sessionRef"`
	CooldownMinutes int    `json:"cooldownMinutes"`
}

type IncidentResolveInput struct {
	IncidentID string `json:"incidentId"`
	VerifyNote string `json:"verifyNote"`
	Dismiss    bool   `json:"dismiss"`
	Force      bool   `json:"force"`
}

type IncidentBus struct {
	mu            sync.Mutex
	loadedDir     string
	incidents     []Incident
	candidates    map[string]int // fingerprint -> consecutive sightings before opening
	clearStreaks  map[string]int // fingerprint -> consecutive clear scans
}

var GlobalBus = &IncidentBus{}

func isIncidentActiveStatus(st string) bool {
	return st == "open" || st == "triaging" || st == "escalated" || st == "verifying"
}

func incidentFingerprint(item SmartInsightItem) string {
	node := strings.ToLower(strings.TrimSpace(item.NodeID))
	cat := strings.ToLower(strings.TrimSpace(item.Category))
	id := strings.ToLower(strings.TrimSpace(item.ID))
	if node == "" {
		node = "fleet"
	}
	if cat == "" {
		cat = "general"
	}
	if id == "" {
		id = strings.ToLower(strings.TrimSpace(item.Title))
	}
	return fmt.Sprintf("%s:%s:%s", node, cat, id)
}

func (b *IncidentBus) ensureLoadedLocked(dataDir string) {
	if b.candidates == nil {
		b.candidates = make(map[string]int)
	}
	if b.clearStreaks == nil {
		b.clearStreaks = make(map[string]int)
	}
	dir := strings.TrimSpace(dataDir)
	if dir == "" || b.loadedDir == dir {
		return
	}
	b.loadedDir = dir
	b.incidents = nil
	raw, err := os.ReadFile(filepath.Join(dir, "incidents.json"))
	if err != nil || len(raw) == 0 {
		return
	}
	var loaded []Incident
	if err := json.Unmarshal(raw, &loaded); err != nil {
		log.Printf("incidents: failed to parse incidents.json: %v", err)
		return
	}
	if len(loaded) > incidentMaxHistory {
		loaded = loaded[len(loaded)-incidentMaxHistory:]
	}
	b.incidents = loaded
}

func (b *IncidentBus) pruneLocked() {
	if len(b.incidents) > incidentMaxHistory {
		active := make([]Incident, 0, len(b.incidents))
		closed := make([]Incident, 0, len(b.incidents))
		for _, inc := range b.incidents {
			if isIncidentActiveStatus(inc.Status) {
				active = append(active, inc)
			} else {
				closed = append(closed, inc)
			}
		}
		keepClosed := max(0, incidentMaxHistory-len(active))
		if len(closed) > keepClosed {
			closed = closed[len(closed)-keepClosed:]
		}
		b.incidents = append(closed, active...)
	}
	if len(b.clearStreaks) > 0 {
		verifyingFPs := make(map[string]bool)
		for _, inc := range b.incidents {
			if inc.Status == "verifying" {
				verifyingFPs[inc.Fingerprint] = true
			}
		}
		for fp := range b.clearStreaks {
			if !verifyingFPs[fp] {
				delete(b.clearStreaks, fp)
			}
		}
	}
}

func (b *IncidentBus) persistLocked(dataDir string) error {
	b.pruneLocked()
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return nil
	}
	raw, err := json.Marshal(b.incidents)
	if err != nil {
		log.Printf("incidents: marshal failed: %v", err)
		return err
	}
	if err := atomicWriteFile(filepath.Join(dir, "incidents.json"), raw, 0o600); err != nil {
		log.Printf("incidents: persist failed: %v", err)
		return err
	}
	return nil
}

func (b *IncidentBus) SyncFromInsights(dataDir string, items []SmartInsightItem, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLoadedLocked(dataDir)

	nowSec := now.Unix()
	liveByFP := make(map[string]SmartInsightItem, len(items))
	for _, it := range items {
		sev := strings.ToLower(strings.TrimSpace(it.Severity))
		if sev != "critical" && sev != "warn" {
			continue
		}
		fp := incidentFingerprint(it)
		liveByFP[fp] = it
	}

	changed := false

	// Reset candidate streaks for disappeared transient blips
	for fp := range b.candidates {
		if _, ok := liveByFP[fp]; !ok {
			delete(b.candidates, fp)
		}
	}

	// Update existing active incidents
	activeByFP := make(map[string]int)
	for i := range b.incidents {
		inc := &b.incidents[i]
		if !isIncidentActiveStatus(inc.Status) {
			continue
		}
		activeByFP[inc.Fingerprint] = i
		if liveItem, ok := liveByFP[inc.Fingerprint]; ok {
			delete(b.clearStreaks, inc.Fingerprint)
			inc.LiveActive = true
			inc.LastSeenAt = nowSec
			inc.ConfirmCount++
			normSev := strings.ToLower(strings.TrimSpace(liveItem.Severity))
			normSummary := strings.TrimSpace(liveItem.Summary)
			normCause := strings.TrimSpace(liveItem.Cause)
			if inc.Summary != normSummary || inc.Severity != normSev || inc.Cause != normCause {
				inc.Summary = normSummary
				inc.Severity = normSev
				inc.Cause = normCause
				inc.UpdatedAt = nowSec
				changed = true
			}
		} else {
			inc.LiveActive = false
			if inc.Status == "verifying" {
				b.clearStreaks[inc.Fingerprint]++
				if b.clearStreaks[inc.Fingerprint] >= incidentClearThreshold {
					inc.Status = "resolved"
					inc.ResolvedAt = nowSec
					inc.UpdatedAt = nowSec
					if inc.VerifyNote == "" {
						inc.VerifyNote = "auto-verified: live probe cleared for 2 consecutive scans"
					}
					delete(b.clearStreaks, inc.Fingerprint)
					changed = true
				}
			} else {
				delete(b.clearStreaks, inc.Fingerprint)
			}
		}
	}

	// Promote confirmed live alerts (2 consecutive scans) into open incidents
	for fp, it := range liveByFP {
		if _, exists := activeByFP[fp]; exists {
			continue
		}
		b.candidates[fp]++
		if b.candidates[fp] < incidentConfirmThreshold {
			continue
		}
		delete(b.candidates, fp)
		b.incidents = append(b.incidents, Incident{
			ID:           newSchedulerID("inc"),
			Fingerprint:  fp,
			Severity:     strings.ToLower(strings.TrimSpace(it.Severity)),
			Category:     strings.TrimSpace(it.Category),
			NodeID:       strings.TrimSpace(it.NodeID),
			Title:        strings.TrimSpace(it.Title),
			Summary:      strings.TrimSpace(it.Summary),
			Cause:        strings.TrimSpace(it.Cause),
			Status:       "open",
			ConfirmCount: incidentConfirmThreshold,
			LiveActive:   true,
			CreatedAt:    nowSec,
			UpdatedAt:    nowSec,
			LastSeenAt:   nowSec,
		})
		changed = true
	}

	if changed {
		b.persistLocked(dataDir)
	}
}

func (b *IncidentBus) Report(dataDir string, in IncidentReportInput, now time.Time) (Incident, bool, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return Incident{}, false, errors.New("title is required")
	}
	sev := strings.ToLower(strings.TrimSpace(in.Severity))
	if sev == "" {
		sev = "warn"
	}
	if sev != "critical" && sev != "warn" && sev != "info" {
		return Incident{}, false, errors.New("severity must be critical, warn, or info")
	}
	fp := strings.ToLower(strings.TrimSpace(in.Fingerprint))
	if fp == "" {
		fp = incidentFingerprint(SmartInsightItem{
			NodeID:   in.NodeID,
			Category: in.Category,
			Title:    title,
		})
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLoadedLocked(dataDir)

	nowSec := now.Unix()
	for i := range b.incidents {
		inc := &b.incidents[i]
		if inc.Fingerprint == fp && isIncidentActiveStatus(inc.Status) {
			prevInc := *inc
			delete(b.clearStreaks, fp)
			inc.LastSeenAt = nowSec
			inc.UpdatedAt = nowSec
			inc.ConfirmCount++
			inc.LiveActive = true
			if s := strings.TrimSpace(in.Summary); s != "" {
				inc.Summary = s
			}
			if c := strings.TrimSpace(in.Cause); c != "" {
				inc.Cause = c
			}
			if err := b.persistLocked(dataDir); err != nil {
				*inc = prevInc
				return Incident{}, false, err
			}
			return *inc, false, nil
		}
	}

	delete(b.clearStreaks, fp)

	inc := Incident{
		ID:           newSchedulerID("inc"),
		Fingerprint:  fp,
		Severity:     sev,
		Category:     strings.TrimSpace(in.Category),
		NodeID:       strings.TrimSpace(in.NodeID),
		Title:        title,
		Summary:      strings.TrimSpace(in.Summary),
		Cause:        strings.TrimSpace(in.Cause),
		Status:       "open",
		ConfirmCount: incidentConfirmThreshold,
		LiveActive:   true,
		CreatedAt:    nowSec,
		UpdatedAt:    nowSec,
		LastSeenAt:   nowSec,
	}
	prevSnapshot := append([]Incident(nil), b.incidents...)
	b.incidents = append(b.incidents, inc)
	if err := b.persistLocked(dataDir); err != nil {
		b.incidents = prevSnapshot
		return Incident{}, false, err
	}
	return inc, true, nil
}

func (b *IncidentBus) Claim(dataDir string, in IncidentClaimInput, now time.Time) (Incident, bool, string, error) {
	agentID := strings.TrimSpace(in.AgentID)
	if agentID == "" {
		agentID = "super-agent"
	}
	wantID := strings.TrimSpace(in.IncidentID)

	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLoadedLocked(dataDir)
	nowSec := now.Unix()

	stormPaused, stormReason := b.detectStormLocked(now)
	if stormPaused && wantID == "" {
		return Incident{}, false, stormReason, nil
	}

	for i := range b.incidents {
		inc := &b.incidents[i]
		if wantID != "" && inc.ID != wantID {
			continue
		}
		if inc.Status != "open" {
			if wantID != "" {
				return *inc, false, fmt.Sprintf("incident is in status %q", inc.Status), nil
			}
			continue
		}
		if inc.CooldownUntil > nowSec && wantID == "" {
			continue
		}
		inc.Status = "triaging"
		inc.ClaimedBy = agentID
		inc.UpdatedAt = nowSec
		b.persistLocked(dataDir)
		return *inc, true, "", nil
	}

	if wantID != "" {
		return Incident{}, false, "", fmt.Errorf("incident %q not found", wantID)
	}
	return Incident{}, false, "no open claimable incidents", nil
}

func (b *IncidentBus) Update(dataDir string, in IncidentUpdateInput, now time.Time) (Incident, error) {
	id := strings.TrimSpace(in.IncidentID)
	if id == "" {
		return Incident{}, errors.New("incidentId is required")
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLoadedLocked(dataDir)
	nowSec := now.Unix()

	for i := range b.incidents {
		inc := &b.incidents[i]
		if inc.ID != id {
			continue
		}
		if !isIncidentActiveStatus(inc.Status) {
			return Incident{}, fmt.Errorf("incident %q is already %s and cannot be reopened", id, inc.Status)
		}
		if st := strings.ToLower(strings.TrimSpace(in.Status)); st != "" {
			switch st {
			case "open", "triaging", "escalated", "verifying":
				inc.Status = st
				delete(b.clearStreaks, inc.Fingerprint)
			default:
				return Incident{}, fmt.Errorf("invalid status %q (use homelab_incident_resolve to resolve/dismiss)", st)
			}
		}
		if s := strings.TrimSpace(in.EvidenceSummary); s != "" {
			inc.EvidenceSummary = s
		}
		if s := strings.TrimSpace(in.EscalatedAgent); s != "" {
			inc.EscalatedAgent = s
		}
		if s := strings.TrimSpace(in.EscalationMode); s != "" {
			inc.EscalationMode = s
		}
		if s := strings.TrimSpace(in.PlanSummary); s != "" {
			inc.PlanSummary = s
		}
		if s := strings.TrimSpace(in.SessionRef); s != "" {
			inc.SessionRef = s
		}
		if in.CooldownMinutes > 0 {
			inc.CooldownUntil = now.Add(time.Duration(in.CooldownMinutes) * time.Minute).Unix()
		} else if inc.Status == "escalated" && inc.CooldownUntil <= nowSec {
			inc.CooldownUntil = now.Add(incidentDefaultCooldown).Unix()
		}
		inc.UpdatedAt = nowSec
		b.persistLocked(dataDir)
		return *inc, nil
	}
	return Incident{}, fmt.Errorf("incident %q not found", id)
}

func (b *IncidentBus) Resolve(dataDir string, in IncidentResolveInput, liveItems []SmartInsightItem, now time.Time) (Incident, bool, string, error) {
	id := strings.TrimSpace(in.IncidentID)
	if id == "" {
		return Incident{}, false, "", errors.New("incidentId is required")
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLoadedLocked(dataDir)
	nowSec := now.Unix()

	liveFPs := make(map[string]bool, len(liveItems))
	for _, it := range liveItems {
		sev := strings.ToLower(strings.TrimSpace(it.Severity))
		if sev == "critical" || sev == "warn" {
			liveFPs[incidentFingerprint(it)] = true
		}
	}

	for i := range b.incidents {
		inc := &b.incidents[i]
		if inc.ID != id {
			continue
		}
		if !isIncidentActiveStatus(inc.Status) {
			delete(b.clearStreaks, inc.Fingerprint)
			return *inc, true, "already_" + inc.Status, nil
		}
		delete(b.clearStreaks, inc.Fingerprint)
		if in.Dismiss {
			inc.Status = "dismissed"
			inc.ResolvedAt = nowSec
			inc.UpdatedAt = nowSec
			if n := strings.TrimSpace(in.VerifyNote); n != "" {
				inc.VerifyNote = n
			} else {
				inc.VerifyNote = "dismissed by operator"
			}
			b.persistLocked(dataDir)
			return *inc, true, "dismissed", nil
		}

		stillActive := liveFPs[inc.Fingerprint]
		if stillActive && !in.Force {
			inc.Status = "verifying"
			inc.LiveActive = true
			inc.UpdatedAt = nowSec
			inc.VerifyNote = "verifier blocked resolution: live alert still active"
			b.persistLocked(dataDir)
			return *inc, false, "verifier rejected: anomaly is still present in live Homelab OS telemetry", nil
		}

		inc.Status = "resolved"
		inc.LiveActive = stillActive
		inc.ResolvedAt = nowSec
		inc.UpdatedAt = nowSec
		if n := strings.TrimSpace(in.VerifyNote); n != "" {
			inc.VerifyNote = n
		} else if stillActive {
			inc.VerifyNote = "force-resolved by operator while probe still active"
		} else {
			inc.VerifyNote = "verified: live Homelab OS probe clear"
		}
		b.persistLocked(dataDir)
		return *inc, true, "verified_resolved", nil
	}
	return Incident{}, false, "", fmt.Errorf("incident %q not found", id)
}

func (b *IncidentBus) detectStormLocked(now time.Time) (bool, string) {
	cutoff := now.Add(-incidentStormWindow).Unix()
	recentActive := 0
	for _, inc := range b.incidents {
		if isIncidentActiveStatus(inc.Status) && inc.CreatedAt >= cutoff {
			recentActive++
		}
	}
	if recentActive >= incidentStormThreshold {
		return true, fmt.Sprintf("storm circuit-breaker active: %d concurrent incidents opened within %dm", recentActive, int(incidentStormWindow.Minutes()))
	}
	return false, ""
}

func (b *IncidentBus) Snapshot(dataDir string, statusFilter string, now time.Time) IncidentSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLoadedLocked(dataDir)

	filter := strings.ToLower(strings.TrimSpace(statusFilter))
	var sum IncidentSummary
	sum.StormPaused, sum.StormReason = b.detectStormLocked(now)

	out := make([]Incident, 0, len(b.incidents))
	for _, inc := range b.incidents {
		switch inc.Status {
		case "open":
			sum.Open++
			sum.ActiveTotal++
		case "triaging":
			sum.Triaging++
			sum.ActiveTotal++
		case "escalated":
			sum.Escalated++
			sum.ActiveTotal++
		case "verifying":
			sum.Verifying++
			sum.ActiveTotal++
		case "resolved":
			sum.Resolved++
		case "dismissed":
			sum.Dismissed++
		}
		if filter == "" || filter == "all" || (filter == "active" && isIncidentActiveStatus(inc.Status)) || inc.Status == filter {
			out = append(out, inc)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		ai, aj := isIncidentActiveStatus(out[i].Status), isIncidentActiveStatus(out[j].Status)
		if ai != aj {
			return ai
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	if len(out) > 60 {
		out = out[:60]
	}
	return IncidentSnapshot{
		GeneratedAt: now.UnixMilli(),
		Summary:     sum,
		Incidents:   out,
	}
}
