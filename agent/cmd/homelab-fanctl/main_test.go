package main

import (
	"context"
	"testing"
	"time"
)

func TestControllerTTLWatchdogAndAutoGuard(t *testing.T) {
	calls := []string{}
	tempAvg := 50.0
	c := newController("fake", "")
	c.execCommand = func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "set" {
			calls = append(calls, args[1])
		}
		return []byte(`{"ok":true,"fanCount":2,"cpuAvg":` + formatF(tempAvg) + `,"cpuMax":` + formatF(tempAvg+6) + `,"fans":[{"id":0,"rpm":4800,"minRpm":2317,"maxRpm":7826,"mode":"forced"}]}`), nil
	}

	// 1. Reject invalid mode
	if resp := c.SetMode(context.Background(), "off", 30, "user"); resp.OK {
		t.Fatalf("expected invalid mode 'off' rejected")
	}

	// 2. Boost clamps TTL and expires cleanly back to auto
	resp := c.SetMode(context.Background(), "boost", 999, "user")
	if !resp.OK || resp.State.Policy != "boost" {
		t.Fatalf("unexpected boost response: %+v", resp)
	}
	if resp.Remaining < 115*60 || resp.Remaining > 120*60+5 {
		t.Fatalf("expected TTL clamped to 120m, got %ds", resp.Remaining)
	}
	c.mu.Lock()
	c.state.ExpiresAt = time.Now().Add(-time.Second).UnixMilli()
	c.mu.Unlock()
	c.Tick(context.Background())
	if c.state.Policy != "auto" || c.state.Source != "ttl_expired" {
		t.Fatalf("expected watchdog expiry to restore auto, got %+v", c.state)
	}

	// 3. Auto-guard triggers after 2 sustained hot samples (>=85C)
	c.SetAutoGuard(true)
	tempAvg = 88.0
	c.Tick(context.Background())
	if c.state.Policy != "auto" {
		t.Fatalf("expected 1 hot sample not to trigger yet")
	}
	c.Tick(context.Background())
	if c.state.Policy != "boost" || c.state.Source != "auto_guard" {
		t.Fatalf("expected 2 hot samples to trigger auto_guard boost, got %+v", c.state)
	}
}

func formatF(v float64) string {
	return string([]byte{byte('0' + int(v)/10), byte('0' + int(v)%10)}) + ".0"
}
