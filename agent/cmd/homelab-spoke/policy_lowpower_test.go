package main

import (
	"testing"
	"time"

	"homelab-agent/internal/model"
)

func TestSpokePolicyAdaptiveLowPowerInterval(t *testing.T) {
	store := &spokePolicyStore{}

	store.updateFromHub(model.SpokePolicy{PowerMode: "full"})
	if got := store.effectiveSyncInterval(60 * time.Second); got != 60*time.Second {
		t.Fatalf("full mode sync interval = %v, want 60s", got)
	}
	if got := store.effectiveSweepTTL(3 * time.Minute); got != 3*time.Minute {
		t.Fatalf("full mode sweep TTL = %v, want 3m", got)
	}

	store.updateFromHub(model.SpokePolicy{PowerMode: "low-power", LowPowerIntervalSec: 300})
	if got := store.effectiveSyncInterval(60 * time.Second); got != 300*time.Second {
		t.Fatalf("low-power sync interval = %v, want 300s", got)
	}
	if got := store.effectiveSweepTTL(3 * time.Minute); got != 10*time.Minute {
		t.Fatalf("low-power sweep TTL = %v, want 10m", got)
	}

	// Missing or too-small interval in low-power falls back safely to 300s.
	store.updateFromHub(model.SpokePolicy{PowerMode: "low-power", LowPowerIntervalSec: 30})
	if got := store.effectiveSyncInterval(60 * time.Second); got != 300*time.Second {
		t.Fatalf("low-power fallback interval = %v, want 300s", got)
	}
}
