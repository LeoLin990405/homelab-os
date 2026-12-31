package traffic

import (
	"math"
	"testing"
	"time"
)

func TestTrafficVF_AppendRateInt64OverflowAndNaN(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	// Z3 v1 counterexample: tx = 1844674407370955162, prevTx = 0, dt = 0.2
	// In v1: float64(tx-prevTx)/dt + 0.5 >= 2^63 -> int64(...) overflowed to math.MinInt64 (< 0)!
	res := appendRate(nil, now, 0.2, 1844674407370955162, math.MaxUint64, 0, 0)
	if len(res) != 1 {
		t.Fatalf("expected 1 rate sample, got %d", len(res))
	}
	if res[0].Up < 0 || res[0].Up != math.MaxInt64 {
		t.Fatalf("expected Up clamped to MaxInt64, got %d", res[0].Up)
	}
	if res[0].Down < 0 || res[0].Down != math.MaxInt64 {
		t.Fatalf("expected Down clamped to MaxInt64, got %d", res[0].Down)
	}

	// IEEE-754 dt=NaN / ±Inf must be rejected (in v1, NaN < 0.2 and NaN > 6 were both false!).
	for _, badDt := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1.0, 0.0, 0.19, 6.01} {
		if got := appendRate(nil, now, badDt, 200, 200, 100, 100); got != nil {
			t.Fatalf("appendRate(dt=%v) should return nil, got %+v", badDt, got)
		}
	}

	// Counter reset (tx < prevTx or rx < prevRx) must return nil.
	if got := appendRate(nil, now, 2.0, 50, 200, 100, 100); got != nil {
		t.Fatalf("tx rollback should return nil, got %+v", got)
	}
	if got := appendRate(nil, now, 2.0, 200, 50, 100, 100); got != nil {
		t.Fatalf("rx rollback should return nil, got %+v", got)
	}
}

func TestTrafficVF_ReconcileProportionalShareNoUint64Underflow(t *testing.T) {
	// Z3 + IEEE-754 v1 counterexample:
	// excess = (1<<53) + 3 = 9007199254740995 rounds UP in float64 to 9007199254740996.0.
	// With proxyDown = 1, directDown = 0 (ratio = 1.0), v1 computed pShare = excess + 1
	// and excess - pShare underflowed uint64 to math.MaxUint64 (18.4 Exabytes)!
	const excessWitness uint64 = (1 << 53) + 3
	bk := NewActiveBucket(1700000000)
	tick := newTrafficTickState()
	tick.proxyDown = 1
	tick.proxyUp = 1
	reconcileMihomoTotalsLocked(bk, excessWitness+1, excessWitness+1, tick)

	if bk.ProxyDown != excessWitness || bk.DirectDown != 0 {
		t.Fatalf("down reconciliation underflowed or drifted: proxyDown=%d directDown=%d want (%d, 0)",
			bk.ProxyDown, bk.DirectDown, excessWitness)
	}
	if bk.ProxyUp != excessWitness || bk.DirectUp != 0 {
		t.Fatalf("up reconciliation underflowed or drifted: proxyUp=%d directUp=%d want (%d, 0)",
			bk.ProxyUp, bk.DirectUp, excessWitness)
	}
	// Direct test of proportionalShare across boundary cases.
	for _, tc := range []struct {
		total, num, den uint64
	}{
		{excessWitness, 1, 1},
		{math.MaxUint64, math.MaxUint64 - 1, math.MaxUint64},
		{excessWitness, excessWitness, excessWitness + 1},
		{1000, 0, 100},
		{1000, 50, 0},
	} {
		sh := proportionalShare(tc.total, tc.num, tc.den)
		if sh > tc.total {
			t.Fatalf("proportionalShare(%d,%d,%d)=%d > total", tc.total, tc.num, tc.den, sh)
		}
	}
}

func TestTrafficVF_BackwardClockStepTriggersGapAndRoundOverflowSafety(t *testing.T) {
	// Z3 v1 counterexample: rawDt = -1s (NTP backward clock step) left gapDetected = false.
	tc := NewCollectorWithMode(t.TempDir(), true)
	t0 := time.Date(2026, 1, 1, 12, 0, 10, 0, time.UTC)

	var observedGap bool
	var observedMbps float64
	deps := PollDeps{
		ObservePassiveTraffic: func(userProxyMbps float64, _ map[string]float64, gap bool) {
			observedMbps = userProxyMbps
			observedGap = gap
		},
	}
	makeSnap := func(down uint64) ConnectionSnapshot {
		c := LiveConnection{ID: "c1", Download: down, Chains: []string{"proxy-1"}}
		c.Metadata.Host = "example.com"
		c.Metadata.SourceIP = "192.0.2.10"
		c.Metadata.Network = "tcp"
		return ConnectionSnapshot{DownloadTotal: down, Connections: []LiveConnection{c}}
	}

	// Baseline tick at t0
	tc.RecordConnections(deps, t0, makeSnap(1000), true)
	// Normal tick at t0 + 2s
	tc.RecordConnections(deps, t0.Add(2*time.Second), makeSnap(251000), true)
	if observedGap || observedMbps <= 0 {
		t.Fatalf("normal 2s tick expected gap=false mbps>0, got gap=%v mbps=%v", observedGap, observedMbps)
	}
	// Backward NTP clock step: t0 + 1s (rawDt = -1s < 0)
	tc.RecordConnections(deps, t0.Add(1*time.Second), makeSnap(501000), true)
	if !observedGap || observedMbps != 0 {
		t.Fatalf("backward clock step (rawDt=-1s) must trigger gap=true & mbps=0, got gap=%v mbps=%v", observedGap, observedMbps)
	}

	// round3 / round4 Z3 witness: large values (32-bit & 64-bit int overflow boundaries) & NaN/Inf
	for _, v := range []float64{214748.36475, 1e15, 1e18} {
		if r3, r4 := round3(v), round4(v); r3 < 0 || r4 < 0 || math.IsNaN(r3) || math.IsNaN(r4) {
			t.Fatalf("round3/round4(%g) overflowed: r3=%v r4=%v", v, r3, r4)
		}
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if round3(bad) != 0 || round4(bad) != 0 {
			t.Fatalf("round3/round4(%v) expected 0", bad)
		}
	}
}
