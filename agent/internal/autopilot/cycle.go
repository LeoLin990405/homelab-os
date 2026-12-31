package autopilot

import (
	"context"
	"fmt"
	"sync"
	"time"

	"homelab-agent/internal/sysx"
)

// ==================== BACKGROUND LOOP & ORCHESTRATION ====================

func (e *Engine) Run(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(10 * time.Second):
	}

	if len(e.hosts) == 0 {
		return
	}
	// A restart is not a user request to probe while paused.
	_ = e.StartupCycle(ctx)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	var tick int
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.probeNowCh:
			e.RunCycle(ctx, true, true, false)
		case <-ticker.C:
			tick++
			now := e.now()
			e.mu.Lock()
			mode := e.mode
			needDueWarm := e.hasDueProtocolWarmLocked(now)
			warmInterval := 30 * time.Minute
			if !e.isBusyWindowLocked(now) {
				warmInterval = 60 * time.Minute
			}
			needPeriodicWarm := e.lastWarmAt == 0 || now.Sub(time.Unix(e.lastWarmAt, 0)) >= warmInterval
			e.mu.Unlock()
			if mode == ModePaused {
				continue
			}
			doLiveness := tick%2 == 0
			includeStandby := tick%12 == 0
			if !doLiveness && !needDueWarm && !needPeriodicWarm {
				continue
			}
			e.RunCycle(ctx, includeStandby, needPeriodicWarm, needDueWarm && !needPeriodicWarm)
		}
	}
}

func (e *Engine) StartupCycle(ctx context.Context) bool {
	e.mu.Lock()
	paused := e.mode == ModePaused
	e.mu.Unlock()
	if !paused && ctx.Err() == nil {
		e.RunCycle(ctx, true, true, false)
		return true
	}
	return false
}

func (e *Engine) hasDueProtocolWarmLocked(now time.Time) bool {
	ts := now.Unix()
	for _, hs := range e.hosts {
		hst := e.hostStates[hs.ID]
		if hst.UnknownLeaf {
			continue
		}
		for _, ps := range hs.Protocols {
			pst := hst.Protocols[ps.ID]
			if pst.ProbeGroupOK && pst.NextWarmAt > 0 && pst.NextWarmAt <= ts {
				return true
			}
		}
	}
	return false
}

func (e *Engine) syncFromMihomo() (map[string]GroupInfo, error) {
	deps, _ := e.runtimeDeps()
	if deps.MihomoReq == nil {
		return nil, nil
	}
	groups, err := fetchMihomoGroups(deps.MihomoReq)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	for _, hs := range e.hosts {
		hst := e.hostStates[hs.ID]
		g, ok := groups[hs.GroupName]
		if !ok || g.Now == "" {
			// P0-3: Missing host group or empty `now` -> explicit config_error, clear stale state!
			hst.ActiveNode = ""
			hst.ActiveProtocol = ""
			hst.UnknownLeaf = true
			hst.Status = "config_error"
			hst.Reachable = false
			hst.CoreEligible = false
			hst.BulkEligible = false
		} else {
			if e.mode == ModeActive && hst.LastManagedNode != "" && g.Now != hst.LastManagedNode && !hst.ManualProtocolOverride {
				hst.ManualProtocolOverride = true
				e.policyGen++
				e.appendEventLocked(DecisionEvent{
					Kind:    "override",
					Target:  hs.GroupName,
					From:    hst.LastManagedNode,
					To:      g.Now,
					Reason:  "检测到外部手动切换主机协议，已保护该主机协议",
					Applied: false,
				})
				e.savePersistedBestEffortLocked()
			}
			hst.ActiveNode = g.Now
			if hst.LastManagedNode == "" {
				hst.LastManagedNode = g.Now
			}
			matched := false
			for _, ps := range hs.Protocols {
				if ps.NodeName == g.Now {
					hst.ActiveProtocol = ps.ID
					hst.UnknownLeaf = false
					matched = true
					break
				}
			}
			if !matched {
				// P0-B: Unrecognized leaf node -> explicit config_error, forbid switching & cleanup!
				hst.ActiveProtocol = ""
				hst.UnknownLeaf = true
				hst.Status = "config_error"
				hst.Reachable = false
				hst.CoreEligible = false
				hst.BulkEligible = false
			}
		}
		for _, ps := range hs.Protocols {
			pst := hst.Protocols[ps.ID]
			if pg, ok := groups[ps.ProbeGroup]; ok && len(pg.All) == 1 && pg.All[0] == ps.NodeName {
				pst.ProbeGroupOK = true
				if pst.Status == "config_error" {
					pst.Status = "unknown"
				}
			} else {
				pst.ProbeGroupOK = false
				pst.Status = "config_error"
				pst.LivenessErr = "probe_group_invalid"
			}
		}
	}

	for _, ls := range e.lanes {
		lst := e.laneStates[ls.ID]
		if g, ok := groups[ls.GroupName]; ok && g.Now != "" {
			if e.mode == ModeActive && lst.LastManagedNow != "" && g.Now != lst.LastManagedNow && !lst.Locked && !lst.ExternalOverride {
				lst.ExternalOverride = true
				e.policyGen++
				e.appendEventLocked(DecisionEvent{
					Kind:    "override",
					Target:  ls.GroupName,
					From:    lst.LastManagedNow,
					To:      g.Now,
					Reason:  "检测到外部手动变更，已暂停该车道自动托管",
					Applied: false,
				})
				e.savePersistedBestEffortLocked()
			}
			lst.LiveNow = g.Now
			if lst.LastManagedNow == "" {
				lst.LastManagedNow = g.Now
			}
		}
	}
	return groups, nil
}

func (e *Engine) activeCarryingHostIDsLocked() map[string]bool {
	out := make(map[string]bool)
	for _, lst := range e.laneStates {
		for _, hs := range e.hosts {
			if lst.LiveNow == hs.GroupName {
				out[hs.ID] = true
			}
		}
	}
	return out
}

func (e *Engine) requiredEligibilityForHostLocked(hs HostSpec) string {
	bulkUses := false
	for _, ls := range e.lanes {
		if e.laneStates[ls.ID].LiveNow != hs.GroupName {
			continue
		}
		if ls.EligibilityKey == "core" {
			return "core"
		}
		bulkUses = true
	}
	if bulkUses {
		return "bulk"
	}
	if hs.Tier == "core" {
		return "core"
	}
	return "bulk"
}

func (e *Engine) RunCycle(ctx context.Context, includeStandby, doPeriodicWarm, doDueWarmOnly bool) {
	if !e.probing.CompareAndSwap(false, true) {
		return
	}
	defer e.probing.Store(false)

	if _, err := e.syncFromMihomo(); err != nil {
		e.mu.Lock()
		e.frozen = true
		e.freezeReason = "Mihomo 控制接口暂不可达"
		e.mu.Unlock()
		return
	}

	deps, _ := e.runtimeDeps()
	if deps.IsWANDown != nil && deps.IsWANDown() {
		e.mu.Lock()
		if !e.frozen {
			e.frozen = true
			e.freezeReason = "本地宽带 WAN 异常，已冻结自动切换"
			e.appendEventLocked(DecisionEvent{Kind: "freeze", Target: "WAN", Reason: e.freezeReason})
			e.savePersistedBestEffortLocked()
		}
		e.mu.Unlock()
		return
	}

	now := e.now()
	e.mu.Lock()
	e.cycleSeq++
	cycleID := e.cycleSeq
	e.rolloverMonthLocked(now)
	carrying := e.activeCarryingHostIDsLocked()
	currentlyFrozen := e.frozen
	e.mu.Unlock()

	if currentlyFrozen {
		includeStandby = true
	}

	// Only run liveness when not a due-warm-only 15s sub-tick (or if frozen).
	if !doDueWarmOnly || currentlyFrozen {
		if !e.runLivenessPass(ctx, carrying, includeStandby, currentlyFrozen, now, cycleID) {
			return
		}
	}

	// Warm-640KB pass: either full periodic OR strictly targeted due-only protocols (P1-A!).
	if doPeriodicWarm || doDueWarmOnly {
		e.runWarmBandwidthPass(ctx, e.now(), doPeriodicWarm, cycleID)
	}

	e.recomputeAndActuate(ctx, e.now())
}

func (e *Engine) runLivenessPass(ctx context.Context, carrying map[string]bool, includeStandby, currentlyFrozen bool, now time.Time, cycleID uint64) bool {
	type liveJob struct {
		hostSpec  HostSpec
		protoSpec ProtocolSpec
	}
	var jobs []liveJob
	for _, hs := range e.hosts {
		e.mu.Lock()
		hst := e.hostStates[hs.ID]
		unknownLeaf := hst.UnknownLeaf
		activePID := hst.ActiveProtocol
		backoffUntil := hst.BackoffUntil
		var pgOK bool
		if !unknownLeaf && activePID != "" {
			pgOK = hst.Protocols[activePID].ProbeGroupOK
		}
		e.mu.Unlock()

		if unknownLeaf || !pgOK {
			continue
		}
		isCarrying := carrying[hs.ID]
		if (!isCarrying && !includeStandby && !currentlyFrozen) || (!isCarrying && backoffUntil > now.Unix() && !currentlyFrozen) {
			continue
		}
		for _, ps := range hs.Protocols {
			if ps.ID == activePID {
				jobs = append(jobs, liveJob{hostSpec: hs, protoSpec: ps})
				break
			}
		}
	}

	_, prober := e.runtimeDeps()
	type liveOutcome struct {
		job liveJob
		res LivenessResult
	}
	outcomes := make([]liveOutcome, len(jobs))
	var wg sync.WaitGroup
	for i, jb := range jobs {
		wg.Add(1)
		go func(idx int, j liveJob) {
			defer sysx.RecoverTask("autopilot")
			defer wg.Done()
			r := prober.ProbeLiveness(ctx, j.protoSpec.Port, livenessPrimaryURL)
			if !r.OK {
				r2 := prober.ProbeLiveness(ctx, j.protoSpec.Port, livenessFallbackURL)
				if r2.OK {
					r = r2
				}
			}
			outcomes[idx] = liveOutcome{job: j, res: r}
		}(i, jb)
	}
	wg.Wait()

	passedHosts, failedHosts := 0, 0
	for _, o := range outcomes {
		if o.res.OK {
			passedHosts++
		} else {
			failedHosts++
		}
	}

	if len(outcomes) >= 3 && failedHosts >= 3 {
		e.mu.Lock()
		if !e.frozen {
			e.frozen = true
			e.freezeReason = fmt.Sprintf("检测到 %d 台独立主机同时探测失败，疑似本地网络或目标异常，已冻结切换", failedHosts)
			e.appendEventLocked(DecisionEvent{Kind: "freeze", Target: "Global", Reason: e.freezeReason})
			e.savePersistedBestEffortLocked()
		}
		e.mu.Unlock()
		return false
	}

	e.mu.Lock()
	if e.frozen {
		needPass := 2
		if len(outcomes) > 0 && len(outcomes) < needPass {
			needPass = len(outcomes)
		}
		if len(outcomes) > 0 && passedHosts >= needPass {
			e.frozen = false
			e.freezeReason = ""
			e.appendEventLocked(DecisionEvent{Kind: "freeze", Target: "Global", Reason: "独立主机恢复连通，已解除自动切换冻结"})
			e.savePersistedBestEffortLocked()
		} else {
			e.mu.Unlock()
			return false
		}
	}
	e.lastLivenessAt = now.Unix()
	e.mu.Unlock()

	var triageHosts []HostSpec
	for _, o := range outcomes {
		e.applyLivenessOutcome(o.job.hostSpec.ID, o.job.protoSpec.ID, o.res, now, cycleID, false)
		if !o.res.OK {
			triageHosts = append(triageHosts, o.job.hostSpec)
		}
	}

	// Cross-time 2nd confirmation + parallel backup protocol triage!
	if len(triageHosts) > 0 {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(2 * time.Second):
		}
		var twg sync.WaitGroup
		for _, hs := range triageHosts {
			twg.Add(1)
			go func(h HostSpec) {
				defer sysx.RecoverTask("autopilot")
				defer twg.Done()
				e.confirmAndTriageHost(ctx, h, cycleID)
			}(hs)
		}
		twg.Wait()
	}
	return true
}

// applyLivenessOutcome implements P1-C (1st fail enters PendingConfirm without wiping eligibility!)
// and P1-D (backoff advances at most ONCE per cycleID!).
func (e *Engine) applyLivenessOutcome(hostID, protoID string, r LivenessResult, now time.Time, cycleID uint64, isConfirm bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	hst, ok := e.hostStates[hostID]
	if !ok {
		return
	}
	pst, ok := hst.Protocols[protoID]
	if !ok {
		return
	}
	pst.HasLiveness = true
	pst.LivenessAt = now.Unix()
	pst.LivenessMs = r.LatencyMs
	pst.LivenessErr = r.Err
	if r.OK {
		pst.Reachable = true
		pst.PendingConfirm = false
		pst.LivenessFails = 0
		pst.HardDownConfirmed = false
		if pst.WarmValid {
			if pst.CoreEligible || pst.BulkEligible {
				pst.Status = "healthy"
			} else {
				pst.Status = "degraded"
			}
		} else {
			pst.Status = "unknown"
		}
		return
	}

	pst.LivenessFails++
	if !isConfirm && pst.LivenessFails == 1 {
		// P1-C: 1st transient fail enters PendingConfirm; preserve prior eligibility until 2nd cross-time check!
		pst.PendingConfirm = true
		return
	}

	// Confirmed failure across 2 independent checks!
	pst.PendingConfirm = false
	pst.Reachable = false
	pst.HardDownConfirmed = true
	pst.CoreEligible = false
	pst.BulkEligible = false
	pst.CorePassStreak = 0
	pst.BulkPassStreak = 0
	pst.NextWarmAt = 0
	pst.Status = "down"

	// P1-D: Advance exponential backoff at most ONCE per cycle!
	if hst.BackoffCycleID != cycleID {
		hst.BackoffCycleID = cycleID
		idx := hst.BackoffStep
		if idx >= len(backoffSteps) {
			idx = len(backoffSteps) - 1
		}
		hst.BackoffUntil = now.Add(backoffSteps[idx]).Unix()
		if hst.BackoffStep < len(backoffSteps)-1 {
			hst.BackoffStep++
		}
	}
}

func (e *Engine) confirmAndTriageHost(ctx context.Context, hs HostSpec, cycleID uint64) {
	e.mu.Lock()
	hst := e.hostStates[hs.ID]
	if hst.UnknownLeaf {
		e.mu.Unlock()
		return
	}
	activePID := hst.ActiveProtocol
	e.mu.Unlock()

	var activeSpec, backupSpec *ProtocolSpec
	for i := range hs.Protocols {
		if hs.Protocols[i].ID == activePID {
			activeSpec = &hs.Protocols[i]
		} else {
			backupSpec = &hs.Protocols[i]
		}
	}

	_, prober := e.runtimeDeps()
	var wg sync.WaitGroup
	var activeConfirm, backupLive LivenessResult
	hasBackup := false

	if activeSpec != nil {
		wg.Add(1)
		go func() {
			defer sysx.RecoverTask("autopilot")
			defer wg.Done()
			activeConfirm = prober.ProbeLiveness(ctx, activeSpec.Port, livenessFallbackURL)
		}()
	}
	if backupSpec != nil {
		e.mu.Lock()
		bOK := hst.Protocols[backupSpec.ID].ProbeGroupOK
		e.mu.Unlock()
		if bOK {
			hasBackup = true
			wg.Add(1)
			go func() {
				defer sysx.RecoverTask("autopilot")
				defer wg.Done()
				r := prober.ProbeLiveness(ctx, backupSpec.Port, livenessPrimaryURL)
				if !r.OK {
					r = prober.ProbeLiveness(ctx, backupSpec.Port, livenessFallbackURL)
				}
				backupLive = r
			}()
		}
	}
	wg.Wait()

	now := e.now()
	if activeSpec != nil {
		e.applyLivenessOutcome(hs.ID, activeSpec.ID, activeConfirm, now, cycleID, true)
	}
	if hasBackup {
		e.applyLivenessOutcome(hs.ID, backupSpec.ID, backupLive, now, cycleID, true)
		if !activeConfirm.OK && backupLive.OK {
			e.probeSingleWarmWithBudget(ctx, hs.ID, backupSpec.ID, backupSpec.Port, false, now, cycleID)
		}
	}
}
