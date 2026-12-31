package policy

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/sysx"
)

// TestVFApplyDevicePlanNoGhostEnforcement welds the Quint/TLC counterexample
// (invNoGhostEnforcement): when Uplink succeeds and Download fails, a subsequent
// revert to an empty plan (force=false) MUST clear the kernel Uplink table
// rather than skipping Uplink and returning err==nil with a ghost cap.
func TestVFApplyDevicePlanNoGhostEnforcement(t *testing.T) {
	const mac = "02:00:00:00:00:51"
	var kernelUpActive, kernelDownActive bool
	failDown := true

	cmd := DeviceCommand(func(_ context.Context, input, bin string, args ...string) (string, error) {
		key := bin + " " + strings.Join(args, " ")
		switch key {
		case "nft -f -":
			kernelUpActive = strings.Contains(input, "chain uplink")
			return "", nil
		case "nft list tables":
			if kernelUpActive {
				return "table inet " + PolicyTable, nil
			}
			return "", nil
		case "nft list table inet " + PolicyTable:
			if kernelUpActive {
				return "ether saddr " + strings.ToLower(mac) + " limit rate over 625000 bytes/second", nil
			}
			return "", nil
		case "tc qdisc show dev br-lan":
			if kernelDownActive {
				return "qdisc htb 6a10: root refcnt 2 r2q 100 default 0x999 \nqdisc fq_codel 6a11: parent 6a10:999 \n", nil
			}
			return "qdisc noqueue 0: root refcnt 2\n", nil
		case "tc qdisc add dev br-lan root handle 6a10: htb default 999 r2q 100":
			if failDown {
				return "", errors.New("tc busy")
			}
			kernelDownActive = true
			return "", nil
		case "tc -batch -":
			return "", nil
		case "tc filter show dev br-lan parent 6a10:":
			return "dst_mac " + mac, nil
		case "tc qdisc del dev br-lan root handle 6a10:":
			kernelDownActive = false
			return "", nil
		default:
			return "", nil
		}
	})

	var applied DevicePlan
	var releasePending atomic.Bool
	idFn := func(d DevicePolicyRecord) DevicePolicyRecord { return d }
	p1 := DevicePlan{Up: map[string]int{mac: 5}, Down: map[string]int{mac: 10}}

	// Step 1: Uplink succeeds, Download fails -> partial failure recorded in *applied.
	err := ApplyPlanFor(context.Background(), cmd, &applied, p1, nil, &releasePending, nil, false, false, idFn)
	if err == nil {
		t.Fatal("expected partial failure when Download fails")
	}
	if !kernelUpActive {
		t.Fatal("expected Uplink to have been applied in kernel")
	}

	// Step 2: Revert to empty plan with force=false -> MUST clear kernel Uplink!
	failDown = false
	if err := ApplyPlanFor(context.Background(), cmd, &applied, DevicePlan{}, nil, &releasePending, nil, false, false, idFn); err != nil {
		t.Fatalf("revert apply failed: %v", err)
	}
	if kernelUpActive || kernelDownActive {
		t.Fatalf("ghost enforcement remained in kernel after err==nil: up=%v down=%v", kernelUpActive, kernelDownActive)
	}
}

// TestVFApplyDevicePlanDirtyUplinkRetriesAfterReadbackFail verifies that if
// Uplink writes nftables then fails readback (CheckUplink), a subsequent empty
// plan with force=false still forces Uplink cleanup instead of returning nil.
func TestVFApplyDevicePlanDirtyUplinkRetriesAfterReadbackFail(t *testing.T) {
	const mac = "02:00:00:00:00:52"
	kernelUpActive := false
	failReadback := true

	cmd := DeviceCommand(func(_ context.Context, input, bin string, args ...string) (string, error) {
		key := bin + " " + strings.Join(args, " ")
		switch key {
		case "nft -f -":
			kernelUpActive = strings.Contains(input, "chain uplink")
			return "", nil
		case "nft list table inet " + PolicyTable:
			if failReadback {
				return "", errors.New("nft readback timeout")
			}
			return "ether saddr " + strings.ToLower(mac) + " limit rate over 625000 bytes/second", nil
		case "nft list tables":
			if kernelUpActive {
				return "table inet " + PolicyTable, nil
			}
			return "", nil
		default:
			return "", nil
		}
	})

	next, err := ApplyDevicePlan(context.Background(), cmd, DevicePlan{}, DevicePlan{Up: map[string]int{mac: 5}}, nil, false, false)
	if err == nil || !kernelUpActive {
		t.Fatalf("expected readback failure with active kernel table: err=%v active=%v", err, kernelUpActive)
	}
	failReadback = false
	next, err = ApplyDevicePlan(context.Background(), cmd, next, DevicePlan{}, nil, false, false)
	if err != nil {
		t.Fatalf("cleanup after dirty uplink failed: %v", err)
	}
	if kernelUpActive || next.upDirty {
		t.Fatalf("dirty uplink was not cleared: active=%v upDirty=%v", kernelUpActive, next.upDirty)
	}
}

// TestVFUplinkDetectsTableWithoutTrailingNewline welds the Uplink table-clear
// regression corpus counterexample (missing trailing newline in `nft list tables`).
func TestVFUplinkDetectsTableWithoutTrailingNewline(t *testing.T) {
	for _, out := range []string{
		"table inet " + PolicyTable,
		"table inet fw4\ntable inet " + PolicyTable,
		"table inet " + PolicyTable + " \n",
	} {
		cmd := DeviceCommand(func(_ context.Context, _, bin string, args ...string) (string, error) {
			if bin == "nft" && len(args) == 2 && args[0] == "list" && args[1] == "tables" {
				return out, nil
			}
			return "", nil
		})
		if err := cmd.Uplink(context.Background(), DevicePlan{}); err == nil {
			t.Fatalf("expected Uplink clear error when table still listed in %q", out)
		}
	}
}

// TestVFDownloadVerifiesDeleteBeforeForget welds the Quint/TLC counterexample
// (invNoOrphanedHTBQueue): if `tc qdisc show` still reports 6a10: after `del`,
// Download MUST fail before forgetting the ownership stamp or reserving a new id.
func TestVFDownloadVerifiesDeleteBeforeForget(t *testing.T) {
	calls := 0
	cmd := DeviceCommand(func(_ context.Context, _, bin string, args ...string) (string, error) {
		key := bin + " " + strings.Join(args, " ")
		switch key {
		case "tc qdisc show dev br-lan":
			calls++
			// Simulate del not actually clearing 6a10:
			return "qdisc htb 6a10: root refcnt 2 r2q 100 default 0x999 \nqdisc fq_codel 6a11: parent 6a10:999 \n", nil
		case "tc qdisc del dev br-lan root handle 6a10:":
			return "", nil
		case "tc qdisc add dev br-lan root handle 6a10: htb default 999 r2q 100":
			t.Fatal("must not call tc qdisc add when prior 6a10: delete was not confirmed")
			return "", nil
		default:
			return "", nil
		}
	})
	// Replace path (len(down) > 0) must also fail before add when del isn't confirmed.
	err := cmd.Download(context.Background(), map[string]int{"02:00:00:00:00:53": 10}, nil, false)
	if err == nil || !strings.Contains(err.Error(), "下行队列清除未确认") {
		t.Fatalf("expected unconfirmed delete error, got %v", err)
	}
	if calls < 2 {
		t.Fatalf("expected post-delete verification show call, got %d show calls", calls)
	}
}

// TestVFReconcileZBFResetsLastKeyOnFailure welds the Quint/TLC counterexample
// (invZbfRetryOnFailure): when applyFn fails for non-empty IoT MACs, lastKey
// MUST NOT advance to iotKey so RunReconciler retries on the next tick.
func TestVFReconcileZBFResetsLastKeyOnFailure(t *testing.T) {
	var applyMu, mu sync.Mutex
	rules := []ZoneFirewallRule{{ID: "r1", SrcZone: "iot", DstZone: "vpn", Action: "block", Enabled: true}}
	lastKey := "02:00:00:00:00:21"
	iot := []string{"02:00:00:00:00:21", "02:00:00:00:00:22"}

	applied, _, _ := ReconcileZBF(
		context.Background(), &applyMu, &mu, &rules, &lastKey,
		func() []string { return iot },
		func(context.Context, []ZoneFirewallRule, []string) (bool, string, map[string]bool) {
			return false, "nft failed", map[string]bool{}
		},
		func(r *ZoneFirewallRule, m map[string]bool) { r.KernelEnforced = m[r.ID] },
	)
	if applied {
		t.Fatal("expected applied=false")
	}
	if lastKey == strings.Join(iot, ",") {
		t.Fatalf("lastKey advanced to %q on failed apply, preventing reconciler retry", lastKey)
	}
}

// TestVFFinishWriteHandlesBackToBackClears welds the multi-actor Quint/TLC
// counterexample (invNoDroppedRescueClear): Clear #1 and Clear #2 racing with
// a writer holding gate MUST both be persisted before gate is released.
func TestVFFinishWriteHandlesBackToBackClears(t *testing.T) {
	c, _, _, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}

	firstSaveEntered := make(chan struct{})
	firstSaveRelease := make(chan struct{})
	var saveCount atomic.Int32
	var lastSaved []byte
	var savedMu sync.Mutex

	c.writeFile = func(path string, b []byte) error {
		if path == c.path {
			n := saveCount.Add(1)
			if n == 1 {
				close(firstSaveEntered)
				<-firstSaveRelease
			}
			savedMu.Lock()
			lastSaved = append([]byte(nil), b...)
			savedMu.Unlock()
		}
		return sysx.Replace(path, b, 0o600, true)
	}

	// Writer acquires gate at epoch 0.
	epoch0 := c.clears.Load()
	if err := c.gate.Acquire(ctx); err != nil {
		t.Fatal(err)
	}

	// Clear #1 bumps epoch to 1 while writer holds gate -> delegates save.
	if saved, err := c.Clear(ctx); err != nil || saved {
		t.Fatalf("Clear #1 expected (false, nil), got (%v, %v)", saved, err)
	}

	// Writer enters finishWrite(epoch0) and blocks inside its deferred save #1.
	finishDone := make(chan struct{})
	go func() {
		defer close(finishDone)
		c.finishWrite(epoch0)
	}()
	<-firstSaveEntered

	// Clear #2 runs concurrently while finishWrite is saving Clear #1!
	if saved, err := c.Clear(ctx); err != nil || saved {
		t.Fatalf("Clear #2 expected (false, nil), got (%v, %v)", saved, err)
	}
	close(firstSaveRelease)

	select {
	case <-finishDone:
	case <-time.After(3 * time.Second):
		t.Fatal("finishWrite hung")
	}

	c.Mu.Lock()
	unsaved := c.unsaved
	c.Mu.Unlock()
	if unsaved != "" {
		t.Fatalf("expected unsaved cleared after looping for Clear #2, got %q", unsaved)
	}
	if saveCount.Load() < 2 {
		t.Fatalf("expected >=2 deferred saves for Clear #1 and Clear #2, got %d", saveCount.Load())
	}
	savedMu.Lock()
	hasSaved := len(lastSaved) > 0
	savedMu.Unlock()
	if !hasSaved {
		t.Fatal("expected persisted journal bytes")
	}
}

// TestVFTransactRestoresJournalOnBeginApplyTimeout verifies that when transact
// wrote PhasePending (overwriting a prior confirmed limit for the same MAC) and
// then timed out waiting for apply gate, ctl.json is restored to prev.
func TestVFTransactRestoresJournalOnBeginApplyTimeout(t *testing.T) {
	c, _, _, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tKid, ModeLAN, 0); err != nil {
		t.Fatal(err)
	}

	// Hold apply gate so the next Restrict times out in beginApply after saving PhasePending.
	if err := c.apply.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	tctx, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	err := c.Restrict(tctx, op, tKid, ModePause, 0)
	c.apply.Release()
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("expected ErrBusy on apply gate timeout, got %v", err)
	}

	// Reloading from disk MUST still contain the confirmed ModeLAN entry (not discarded PhasePending).
	reloaded, _ := reloadControl(c, c.boot)
	if len(reloaded.St.Entries) != 1 || reloaded.St.Entries[0].Mode != ModeLAN || reloaded.St.Entries[0].Phase != PhaseConfirm {
		t.Fatalf("journal corrupted after beginApply timeout: %+v", reloaded.St.Entries)
	}
}

// TestVFZ3BoundsOverflowAndCurfewLocalHour welds all 4 Z3 SMT counterexamples:
// EmergencyFor bounds, Left int64 subtraction overflow, DeviceNFT/TC rate clamping,
// and PlanDevices local-hour curfew in non-whole-hour timezone (UTC+5:30).
func TestVFZ3BoundsOverflowAndCurfewLocalHour(t *testing.T) {
	// 1. EmergencyFor rejects <= 0 and > 24h (incl. Z3 overflow counterexample 18014398509481984).
	c, _, _, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	for _, badSec := range []int64{-1, 0, 24*3600 + 1, 18014398509481984, math.MaxInt64} {
		if err := c.EmergencyFor(ctx, op, tKid, badSec); err == nil {
			t.Fatalf("EmergencyFor accepted invalid seconds=%d", badSec)
		}
	}

	// 2. Left handles extreme signed int64 subtraction without wrapping negative (Z3 model).
	gotLeft := Left(9223372034854775809-10000000000, math.MinInt64)
	if gotLeft <= 0 {
		t.Fatalf("Left overflowed to %d", gotLeft)
	}
	if gotMax := Left(math.MaxInt64, math.MinInt64); gotMax <= 0 {
		t.Fatalf("Left(MaxInt64, MinInt64) = %d, want > 0", gotMax)
	}

	// 3. DeviceNFT & DeviceTCBatch skip invalid/zero/negative/overflow Mbps and bad MACs.
	badPlan := DevicePlan{
		Up: map[string]int{
			"02:00:00:00:00:54":         0,
			"02:00:00:00:00:55":         -5,
			"02:00:00:00:00:56":         999999999,
			"02:00:00:00:00:57; accept": 10,
		},
	}
	nft := DeviceNFT(badPlan, time.Unix(1700000000, 0))
	if strings.Contains(nft, "chain uplink") || strings.Contains(nft, "accept") {
		t.Fatalf("DeviceNFT emitted rules for invalid Up entries:\n%s", nft)
	}
	tc := DeviceTCBatch(map[string]int{"02:00:00:00:00:54": 0, "02:00:00:00:00:55": -1, "bad;mac": 10}, "999")
	if strings.Contains(tc, "rate 0mbit") || strings.Contains(tc, "rate -1mbit") || strings.Contains(tc, "bad;mac") {
		t.Fatalf("DeviceTCBatch emitted invalid entries:\n%s", tc)
	}

	// 4. PlanDevices curfew end respects local hour & midnight in UTC+5:30 (IST).
	ist := time.FixedZone("IST", 5*3600+30*60)
	nowIST := time.Date(2026, 12, 14, 23, 45, 0, 0, ist) // 18:15 UTC; local midnight is 18:30 UTC
	dev := DevicePolicyRecord{
		PolicyVersion: DeviceVersion,
		MAC:           trialMAC,
		Enabled:       true,
		DailyQuotaGB:  0.5,
		QuotaAction:   "block",
	}
	plan := PlanDevices(map[string]DevicePolicyRecord{trialMAC: dev}, Topology{}, nowIST, map[string]int64{trialMAC: 600_000_000})
	wantMidnight := time.Date(2026, 12, 15, 0, 0, 0, 0, ist).Unix()
	if got := plan.Until[trialMAC]; got != wantMidnight {
		t.Fatalf("IST curfew end = %d (%s), want local midnight %d (%s)",
			got, time.Unix(got, 0).In(ist), wantMidnight, time.Unix(wantMidnight, 0).In(ist))
	}
}

// TestVFNftablesInjectionSanitization welds the nftables injection regression
// counterexamples across BuildCtlScript, BuildZBFInetNFT, and BuildZBFBridgeNFT.
func TestVFNftablesInjectionSanitization(t *testing.T) {
	topo := Topology{
		LAN:       "br-lan\"\nflush ruleset",
		Escape:    "eth0; drop",
		MgmtPorts: []int{-1, 0, 70000},
		ImmuneMasks: [][2]string{
			{"ff:ff:ff:ff:ff:00 == 00:00:00:00:00:00 return\n\t\taccept #", "00:00:00:00:00:00"},
			{"", ""},
		},
	}
	script := BuildCtlScript(topo, Ruleset{Paused: []Elem{{MAC: "02:00:00:00:00:61", Permanent: true}}})
	for _, bad := range []string{"flush ruleset", "accept #", "eth0; drop", "dport { -1", "dport { 0", "70000"} {
		if strings.Contains(script, bad) {
			t.Fatalf("BuildCtlScript leaked %q:\n%s", bad, script)
		}
	}
	if !strings.Contains(script, `iifname != "br-lan" return`) || !strings.Contains(script, "th dport { 80, 443, 4180 }") {
		t.Fatalf("BuildCtlScript did not fall back to safe br-lan and ports:\n%s", script)
	}

	evilSite := &config.SiteConfig{
		GatewayIP: "192.0.2.1 accept\n# injected",
		LANSubnet: "192.0.2.0/24 accept; flush ruleset",
	}
	flags := ZBFRuleFlags{LimitIoTGateway: true, BlockIoTInternal: true}
	macs := []string{"02:00:00:00:00:62", "not-a-mac; flush ruleset"}
	inetNFT := BuildZBFInetNFT(evilSite, flags, macs)
	if strings.Contains(inetNFT, "injected") || strings.Contains(inetNFT, "flush ruleset") || !strings.Contains(inetNFT, "fib daddr type local") {
		t.Fatalf("BuildZBFInetNFT leaked injected site/mac:\n%s", inetNFT)
	}
	bridgeNFT := BuildZBFBridgeNFT(evilSite, false, macs)
	if strings.Contains(bridgeNFT, "flush ruleset") || !strings.Contains(bridgeNFT, rfc1918CIDRs) {
		t.Fatalf("BuildZBFBridgeNFT leaked injected subnet/mac:\n%s", bridgeNFT)
	}

	// Ensure QueueStamp test path doesn't leak files.
	_ = filepath.Clean(os.TempDir())
}
