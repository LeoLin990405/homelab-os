package main

import (
	"testing"
	"time"
)

func TestPortHistoryStoreRecordFlushAndEdgeCases(t *testing.T) {
	dir := t.TempDir()
	store := NewPortHistoryStore(dir)
	t0 := time.Now().Truncate(5 * time.Minute)

	store.Record(t0, []portSampleInput{
		{ID: "eth0", LinkUp: true, RxDelta: 1024 * 1024, TxDelta: 256 * 1024, RxValid: true, TxValid: true, RxMbps: 42.5, TxMbps: 8.1, RatesValid: true, CRCErrors: 10, CRCValid: true},
	})
	// Second sample: RatesValid=false (e.g. dt > 6s) still preserves byte deltas; CRC advances by 2
	store.Record(t0.Add(10*time.Second), []portSampleInput{
		{ID: "eth0", LinkUp: true, RxDelta: 2048 * 1024, TxDelta: 512 * 1024, RxValid: true, TxValid: true, RxMbps: 999, TxMbps: 999, RatesValid: false, CRCErrors: 12, CRCValid: true},
	})
	// Missing CRC read followed by resumed CRC=13 must NOT report +13 spike
	store.Record(t0.Add(12*time.Second), []portSampleInput{
		{ID: "eth0", LinkUp: true, CRCValid: false},
	})
	store.Record(t0.Add(14*time.Second), []portSampleInput{
		{ID: "eth0", LinkUp: true, CRCErrors: 13, CRCValid: true},
	})
	// Link-down sample must NOT accumulate traffic bytes
	store.Record(t0.Add(16*time.Second), []portSampleInput{
		{ID: "eth0", LinkUp: false, RxDelta: 5000, RxValid: true, CRCErrors: 13, CRCValid: true},
	})

	snap := store.Snapshot()
	if !snap.OK || len(snap.Ports) != 1 {
		t.Fatalf("unexpected snap: %+v", snap)
	}
	p := snap.Ports[0]
	if p.TotalRxBytes != 3*1024*1024 || p.TotalTxBytes != 768*1024 || p.PeakRxMbps != 42.5 || p.CRCDelta24h != 2 || p.LatestCRC != 13 {
		t.Fatalf("unexpected port summary: %+v", p)
	}

	store.Flush()
	reloaded := NewPortHistoryStore(dir)
	rs := reloaded.Snapshot()
	if len(rs.Ports) != 1 || rs.Ports[0].TotalRxBytes != 3*1024*1024 || rs.Ports[0].CRCDelta24h != 2 {
		t.Fatalf("persisted reload mismatch: %+v", rs.Ports)
	}
}
