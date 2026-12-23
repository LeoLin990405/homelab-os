package main

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"homelab-agent/internal/insights"
)

// Thin compatibility wrappers forwarding Home Assistant floorplan presence to internal/insights.
type (
	FloorplanPresenceSensor   = insights.FloorplanPresenceSensor
	FloorplanPresenceResponse = insights.FloorplanPresenceResponse
)

type haPresenceCache struct {
	mu      sync.Mutex
	cached  FloorplanPresenceResponse
	fetched time.Time
}

func readFloorplanPresence(ctx context.Context, a *Agent) FloorplanPresenceResponse {
	a.sub.presence.mu.Lock()
	if !a.sub.presence.fetched.IsZero() && time.Since(a.sub.presence.fetched) < 2*time.Second {
		cp := a.sub.presence.cached
		a.sub.presence.mu.Unlock()
		return cp
	}
	a.sub.presence.mu.Unlock()

	storageDir := a.sub.bluetooth.haDir
	if storageDir == "" {
		return FloorplanPresenceResponse{OK: false, Source: "ha-recorder", UpdatedAt: time.Now().Unix(), Sensors: []FloorplanPresenceSensor{}}
	}
	dbPath := filepath.Join(filepath.Dir(storageDir), "home-assistant_v2.db")
	res := insights.QueryHARecorderPresence(ctx, dbPath, storageDir, a.siteConfig())

	a.sub.presence.mu.Lock()
	a.sub.presence.cached = res
	a.sub.presence.fetched = time.Now()
	a.sub.presence.mu.Unlock()
	return res
}
