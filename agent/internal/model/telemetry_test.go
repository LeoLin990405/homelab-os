package model

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestWANAddressSummaryCurrentAndJSON(t *testing.T) {
	now := time.Now()
	s := &WANAddressSummary{
		Prefix:   "2001:db8:1:20::/60",
		Since:    now.Unix(),
		IP:       "203.0.113.1",
		Observed: now,
	}
	if s.Current("203.0.113.1", now) == nil {
		t.Fatal("expected current summary for matching IP")
	}
	if s.Current("", now) != nil || s.Current("203.0.113.2", now) != nil {
		t.Fatal("expected nil for empty or mismatched IP")
	}
	if s.Current("203.0.113.1", now.Add(66*time.Second)) != nil {
		t.Fatal("expected nil for stale summary")
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "203.0.113.1") || strings.Contains(strings.ToLower(string(raw)), "observed") {
		t.Fatalf("unexpected private fields in JSON: %s", string(raw))
	}
}

func TestSpeedSamplesValid(t *testing.T) {
	if !(SpeedSamples{{Ms: 100, Mbps: 50}, {Ms: 300, Mbps: 75}}).Valid() {
		t.Fatal("expected valid ascending samples")
	}
	if (SpeedSamples{{Ms: 300, Mbps: 50}, {Ms: 300, Mbps: 75}}).Valid() {
		t.Fatal("expected non-monotonic samples to be invalid")
	}
	if (SpeedSamples{{Ms: -1, Mbps: 50}}).Valid() {
		t.Fatal("expected negative timestamp to be invalid")
	}
}
