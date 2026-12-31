package ops

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAuditLogQueryBoundedOnExtremeRangeAndInvertedWindow(t *testing.T) {
	dir := t.TempDir()
	log := NewAuditLog(dir, nil)
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, cstZone)
	log.Now = func() time.Time { return now }

	// Seed a single day file on disk
	if err := log.append(AuditEvent{
		ID:       "0001-000001",
		Ts:       now.UnixMilli(),
		Category: "operation",
		Level:    "info",
		Summary:  "seeded event",
	}); err != nil {
		t.Fatalf("seed audit file: %v", err)
	}
	log.closeFile()

	// 1. Inverted window (Until < Since) returns immediately with 0 events.
	inv := log.Query(AuditQuery{Since: now.UnixMilli() + 1000, Until: now.UnixMilli()})
	if len(inv.Events) != 0 || !inv.Complete {
		t.Fatalf("unexpected inverted query result: %+v", inv)
	}

	// 2. Extreme range (Since = math.MinInt64 or 0 -> Until = now) MUST terminate quickly with zero wraparound!
	start := time.Now()
	p0 := log.Query(AuditQuery{Since: 0, Until: now.UnixMilli() + 1000, Limit: 10})
	pMin := log.Query(AuditQuery{Since: math.MinInt64, Until: now.UnixMilli() + 1000, Limit: 10})
	if time.Since(start) > 2*time.Second {
		t.Fatalf("extreme-range AuditLog.Query took too long: %v", time.Since(start))
	}
	if len(p0.Events) != 1 || len(pMin.Events) != 1 {
		t.Fatalf("expected 1 seeded event for wide ranges, got len(p0)=%d len(pMin)=%d", len(p0.Events), len(pMin.Events))
	}
}

func TestConntrackSnapshotSelectRowsConcurrentRaceFree(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nf_conntrack")
	content := "ipv4 2 tcp 6 120 ESTABLISHED src=192.0.2.10 dst=198.51.100.1 sport=51234 dport=443 packets=10 bytes=1000 src=198.51.100.1 dst=192.0.2.10 sport=443 dport=51234 packets=12 bytes=2000 [ASSURED]\n" +
		"ipv4 2 udp 17 30 src=192.0.2.11 dst=203.0.113.5 sport=53000 dport=53 packets=1 bytes=64 src=203.0.113.5 dst=192.0.2.11 sport=53 dport=53000 packets=1 bytes=128\n"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	var cache atomic.Pointer[ConntrackSnapshot]
	snap, err := ScanConntrack(context.Background(), &cache, p, true, nil)
	if err != nil {
		t.Fatalf("scan conntrack: %v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			proto := "tcp"
			if idx%2 == 1 {
				proto = "udp"
			}
			for j := 0; j < 20; j++ {
				rows, err := snap.SelectRows(context.Background(), "", proto, "")
				if err != nil || len(rows) != 1 {
					t.Errorf("worker %d iter %d: rows=%d err=%v", idx, j, len(rows), err)
					return
				}
			}
		}(i)
	}
	wg.Wait()
}
