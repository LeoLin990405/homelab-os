package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"homelab-agent/internal/store"
)

func TestSQLiteOnlyNoNDJSONAndHydrate(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1. Open SQLite-only agent, seal a minute bucket and record a client event
	a := &Agent{
		life: agentLifecycle{
			ctx:    ctx,
			cancel: cancel,
			cfg:    Config{DataDir: dir},
		},
		clients: agentClientIdentity{
			ipToMac:   map[string]string{"192.0.2.119": "02:00:00:00:01:03"},
			macToIPv4: map[string]string{"02:00:00:00:01:03": "192.0.2.119"},
		},
	}
	(dbBridge{a}).initSQLiteStore(dir)
	if a.sub.db == nil {
		t.Fatal("expected sqlite store to open")
	}
	defer (dbBridge{a}).closeSQLiteStore()

	a.sub.traffic = NewTrafficCollectorWithMode(dir, true)
	a.sub.audit = NewClientAuditStoreWithMode(dir, true)
	(dbBridge{a}).wireSQLiteHooks()

	minTs := time.Now().Add(-10 * time.Minute).Truncate(time.Minute).Unix()
	bk := newActiveBucket(minTs)
	bk.ProxyDown = 5_000_000
	bk.DirectDown = 2_000_000
	bk.Conns = 12
	bk.Clients["192.0.2.119"] = &ClientBucketStat{ProxyDown: 5_000_000, DirectDown: 2_000_000, Conns: 12}
	bk.Domains["github.com"] = &DomainBucketStat{Down: 5_000_000, Conns: 8, Egress: "US1 Reality", Rule: "MATCH", IsProxy: true}
	bk.ClientDomains["192.0.2.119"] = map[string]*DomainBucketStat{
		"github.com": {Down: 5_000_000, Conns: 8, Egress: "US1 Reality", Rule: "MATCH", IsProxy: true},
	}
	bk.Countries["US"] = countryStat{Proxy: 5_000_000, Down: 5_000_000, Conns: 8}

	a.sub.traffic.mu.Lock()
	a.sub.traffic.sealed[minTs] = bk
	a.sub.traffic.dirtyHours[minTs-minTs%3600] = true
	a.sub.traffic.queueMinuteLocked(bk)
	a.sub.traffic.mu.Unlock()
	if !a.sub.traffic.flushPendingSealed() {
		t.Fatal("expected flushPendingSealed to succeed in sqliteOnly mode")
	}

	// Verify ZERO legacy NDJSON or json.gz files were created!
	for _, legacy := range []string{"traffic", "traffic-hourly", "client-events.ndjson"} {
		if _, err := os.Stat(filepath.Join(dir, legacy)); !os.IsNotExist(err) {
			t.Fatalf("expected %s not to be created in sqliteOnly mode", legacy)
		}
	}

	// Sync a client event to SQLite
	(dbBridge{a}).syncClientEventsToDB([]ClientEvent{{
		Ts:     time.Now().Unix() - 30,
		Time:   time.Now().Format("2006-01-02 15:04:05"),
		MAC:    "02:00:00:00:01:03",
		IP:     "192.0.2.119",
		Name:   "Test Mac",
		Kind:   "online",
		Detail: "设备上线",
	}})

	// Also seed a 10-day-old hourly row in SQLite to verify bounded RAM (not pinned in tc.hourly)
	// while still queryable on-demand via archivedHours + hourLoader.
	oldHourTs := time.Now().Add(-10 * 24 * time.Hour).Truncate(time.Hour).Unix()
	if err := a.sub.db.UpsertTrafficBatch(ctx,
		[]store.ClientTrafficRow{{
			Granularity: store.GranularityHour,
			Ts:          oldHourTs,
			ClientKey:   "02:00:00:00:01:03",
			ClientMAC:   "02:00:00:00:01:03",
			ClientIP:    "192.0.2.119",
			ProxyDown:   9_000_000,
			Conns:       4,
		}},
		nil,
		nil,
	); err != nil {
		t.Fatalf("seed old hourly row: %v", err)
	}

	// 2. Simulate restart: fresh TrafficCollector + ClientAuditStore hydrated ONLY from SQLite
	a2 := &Agent{
		life: agentLifecycle{
			ctx:    ctx,
			cancel: cancel,
			cfg:    Config{DataDir: dir},
		},
		sub: agentSubsystems{
			db:      a.sub.db,
			traffic: NewTrafficCollectorWithMode(dir, true),
			audit:   NewClientAuditStoreWithMode(dir, true),
		},
	}
	(dbBridge{a2}).wireSQLiteHooks()

	// Pre-populate a newer live minute bucket at a different ts and at minTs to verify non-destructive merge.
	liveBk := newActiveBucket(minTs)
	liveBk.ProxyDown = 7_777_777
	a2.sub.traffic.mu.Lock()
	a2.sub.traffic.sealed[minTs] = liveBk
	a2.sub.traffic.mu.Unlock()

	(dbBridge{a2}).hydrateFromSQLite(ctx)

	a2.sub.traffic.mu.RLock()
	if a2.sub.traffic.sealed[minTs].ProxyDown != 7_777_777 {
		t.Fatalf("hydrateFromSQLite must not overwrite existing live minute bucket, got %d", a2.sub.traffic.sealed[minTs].ProxyDown)
	}
	if _, pinned := a2.sub.traffic.hourly[oldHourTs]; pinned {
		t.Fatalf("expected 10-day-old hour %d NOT to be pinned in RAM tc.hourly (hotSince=%d)", oldHourTs, a2.sub.traffic.hotSince)
	}
	hotSince := a2.sub.traffic.hotSince
	a2.sub.traffic.mu.RUnlock()
	if hotSince == 0 {
		t.Fatal("expected hotSince to remain non-zero in sqliteOnly mode")
	}

	// Verify 10-day-old hour streams on-demand from SQLite via archivedHours
	var foundOld *HourlyTrafficRollup
	for hr, err := range a2.sub.traffic.archivedHours(ctx, nil, oldHourTs-3600, oldHourTs+7200, hotSince) {
		if err != nil {
			t.Fatalf("archivedHours error: %v", err)
		}
		if hr.HourUnix == oldHourTs {
			foundOld = hr
		}
	}
	if foundOld == nil || foundOld.ProxyDown != 9_000_000 {
		t.Fatalf("expected 10-day-old hour to stream from SQLite, got %+v", foundOld)
	}

	// Verify clean hydration on fresh collector without pre-existing minTs
	a3 := &Agent{
		life: agentLifecycle{
			ctx:    ctx,
			cancel: cancel,
			cfg:    Config{DataDir: dir},
		},
		sub: agentSubsystems{
			db:      a.sub.db,
			traffic: NewTrafficCollectorWithMode(dir, true),
			audit:   NewClientAuditStoreWithMode(dir, true),
		},
	}
	(dbBridge{a3}).wireSQLiteHooks()
	(dbBridge{a3}).hydrateFromSQLite(ctx)

	a3.sub.traffic.mu.RLock()
	hydratedBk := a3.sub.traffic.sealed[minTs]
	a3.sub.traffic.mu.RUnlock()
	if hydratedBk == nil {
		t.Fatalf("expected minute %d to be hydrated from SQLite", minTs)
	}
	if hydratedBk.ProxyDown != 5_000_000 || hydratedBk.DirectDown != 2_000_000 {
		t.Fatalf("unexpected hydrated totals: proxy=%d direct=%d", hydratedBk.ProxyDown, hydratedBk.DirectDown)
	}
	if hydratedBk.Countries["US"].Proxy != 5_000_000 {
		t.Fatalf("expected US country bytes hydrated, got %+v", hydratedBk.Countries["US"])
	}
	evs, _ := a3.sub.audit.QueryEvents("02:00:00:00:01:03", "", time.Now().Unix()-3600, 10)
	if len(evs) != 1 || evs[0].Kind != "online" {
		t.Fatalf("expected 1 hydrated client event, got %+v", evs)
	}
}
