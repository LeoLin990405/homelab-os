package autopilot

import (
	"context"
	"time"
)

func (e *Engine) probeSingleWarmWithBudget(ctx context.Context, hostID, protoID string, port int, allowFallback bool, now time.Time, cycleID uint64) bool {
	deps, prober := e.runtimeDeps()
	if deps.TryAcquireBandwidth != nil && !deps.TryAcquireBandwidth() {
		return false
	}
	if deps.ReleaseBandwidth != nil {
		defer deps.ReleaseBandwidth()
	}

	e.mu.Lock()
	if !e.reserveBudgetLocked(hostID, warmProbeTotalBytes) {
		e.mu.Unlock()
		return false
	}
	e.mu.Unlock()

	wr := prober.ProbeWarm(ctx, port, false)
	e.mu.Lock()
	e.reconcileBudgetAndPersistLocked(hostID, warmProbeTotalBytes, wr.Bytes)
	e.mu.Unlock()

	if !wr.Valid && allowFallback && wr.Err != "cold_reconnect" && wr.Err != "missing_ttfb" {
		e.mu.Lock()
		canFB := e.reserveBudgetLocked(hostID, warmProbeTotalBytes)
		e.mu.Unlock()
		if canFB {
			wr2 := prober.ProbeWarm(ctx, port, true)
			e.mu.Lock()
			e.reconcileBudgetAndPersistLocked(hostID, warmProbeTotalBytes, wr2.Bytes)
			e.mu.Unlock()
			if wr2.Valid {
				wr = wr2
			}
		}
	}
	e.applyWarmResult(hostID, protoID, wr, now, cycleID)
	return wr.Valid
}

// runWarmBandwidthPass fixes P1-A (due-only ticks probe ONLY due protocols and clear NextWarmAt on consumption!)
// and P1-D (honors backoff for degraded standby hosts and handles due recovery checks on inactive protocols).
func (e *Engine) runWarmBandwidthPass(ctx context.Context, now time.Time, fullPeriodic bool, cycleID uint64) {
	vultrFails := 0
	didFullPeriodic := false
	nowUnix := now.Unix()

	e.mu.Lock()
	carrying := e.activeCarryingHostIDsLocked()
	e.mu.Unlock()

	for _, hs := range e.hosts {
		if ctx.Err() != nil {
			return
		}
		e.mu.Lock()
		hst := e.hostStates[hs.ID]
		if hst.UnknownLeaf {
			e.mu.Unlock()
			continue
		}
		activePID := hst.ActiveProtocol
		backoffUntil := hst.BackoffUntil
		e.mu.Unlock()

		for _, ps := range hs.Protocols {
			if ctx.Err() != nil {
				return
			}
			isActive := ps.ID == activePID
			probed := e.probeProtocolWarmIfEligible(ctx, hs, hst, ps, isActive, carrying[hs.ID], backoffUntil, now, nowUnix, fullPeriodic, cycleID, &vultrFails)
			if probed && fullPeriodic && isActive {
				didFullPeriodic = true
			}
			if probed && isActive {
				e.probeBackupIfActiveDegraded(ctx, hs, hst, activePID, now, cycleID)
			}
		}
	}

	if fullPeriodic && didFullPeriodic {
		e.mu.Lock()
		e.lastWarmAt = now.Unix()
		e.savePersistedBestEffortLocked()
		e.mu.Unlock()
	}
}

func (e *Engine) probeProtocolWarmIfEligible(
	ctx context.Context,
	hs HostSpec, hst *HostState, ps ProtocolSpec,
	isActive, isCarrying bool, backoffUntil int64,
	now time.Time, nowUnix int64, fullPeriodic bool, cycleID uint64, vultrFails *int,
) bool {
	e.mu.Lock()
	pst := hst.Protocols[ps.ID]
	due := pst.NextWarmAt > 0 && pst.NextWarmAt <= nowUnix
	pgOK := pst.ProbeGroupOK
	hasLive := pst.HasLiveness
	reach := pst.Reachable
	if !pgOK || (!fullPeriodic && !due) {
		e.mu.Unlock()
		return false
	}
	if fullPeriodic && !due {
		// P1-D: Honor BackoffUntil for ALL non-due periodic checks on non-carrying degraded hosts
		// (including Reality recovery checks while host sits on backup AnyTLS!).
		if !isCarrying && backoffUntil > nowUnix {
			e.mu.Unlock()
			return false
		}
		if !isActive {
			if ps.ID != hs.Protocols[0].ID {
				e.mu.Unlock()
				return false
			}
		} else {
			if e.isPassiveExemptLocked(pst, now) {
				pst.PassiveExempt = true
				e.mu.Unlock()
				return false
			}
			pst.PassiveExempt = false
		}
	}
	// P1-A: Consume NextWarmAt immediately before probing so it can NEVER loop every 15s!
	if due {
		pst.NextWarmAt = 0
	}
	e.mu.Unlock()

	deps, prober := e.runtimeDeps()

	// Ensure liveness before warm check (especially for inactive primary recovery).
	if !hasLive || !reach || !isActive {
		lr := prober.ProbeLiveness(ctx, ps.Port, livenessPrimaryURL)
		e.applyLivenessOutcome(hs.ID, ps.ID, lr, now, cycleID, false)
		if !lr.OK {
			return false
		}
	}

	useFB := *vultrFails >= 2
	if deps.TryAcquireBandwidth != nil && !deps.TryAcquireBandwidth() {
		// P1-A: Re-schedule consumed due task if bandwidth slot was busy with manual speedtest!
		if due {
			e.mu.Lock()
			pst.NextWarmAt = now.Add(reverifyDelay).Unix()
			e.mu.Unlock()
		}
		return false
	}
	e.mu.Lock()
	reserved := e.reserveBudgetLocked(hs.ID, warmProbeTotalBytes)
	e.mu.Unlock()
	if !reserved {
		if deps.ReleaseBandwidth != nil {
			deps.ReleaseBandwidth()
		}
		return false
	}

	wr := prober.ProbeWarm(ctx, ps.Port, useFB)
	e.mu.Lock()
	e.reconcileBudgetAndPersistLocked(hs.ID, warmProbeTotalBytes, wr.Bytes)
	e.mu.Unlock()

	if !wr.Valid && !useFB && wr.Err != "cold_reconnect" && wr.Err != "missing_ttfb" {
		*vultrFails++
		e.mu.Lock()
		fbRes := e.reserveBudgetLocked(hs.ID, warmProbeTotalBytes)
		e.mu.Unlock()
		if fbRes {
			wr2 := prober.ProbeWarm(ctx, ps.Port, true)
			e.mu.Lock()
			e.reconcileBudgetAndPersistLocked(hs.ID, warmProbeTotalBytes, wr2.Bytes)
			e.mu.Unlock()
			if wr2.Valid {
				wr = wr2
			}
		}
	}
	if deps.ReleaseBandwidth != nil {
		deps.ReleaseBandwidth()
	}

	e.applyWarmResult(hs.ID, ps.ID, wr, now, cycleID)
	return true
}

func (e *Engine) probeBackupIfActiveDegraded(ctx context.Context, hs HostSpec, hst *HostState, activePID string, now time.Time, cycleID uint64) {
	// If active protocol just confirmed its 2nd consecutive degradation, immediately probe backup protocol
	// so we distinguish single-protocol throttle vs whole-host throttle (e.g. US1 4M)!
	e.mu.Lock()
	pst := hst.Protocols[activePID]
	activeDegraded := pst != nil && (pst.CoreFailStreak >= 2 || pst.BulkFailStreak >= 2)
	e.mu.Unlock()
	if !activeDegraded {
		return
	}
	_, prober := e.runtimeDeps()
	for _, bps := range hs.Protocols {
		if bps.ID == activePID {
			continue
		}
		e.mu.Lock()
		bState := hst.Protocols[bps.ID]
		needCheck := bState.ProbeGroupOK && (!bState.WarmValid || now.Unix()-bState.WarmAt > 300)
		e.mu.Unlock()
		if needCheck {
			lr := prober.ProbeLiveness(ctx, bps.Port, livenessPrimaryURL)
			e.applyLivenessOutcome(hs.ID, bps.ID, lr, now, cycleID, false)
			if lr.OK {
				e.probeSingleWarmWithBudget(ctx, hs.ID, bps.ID, bps.Port, true, now, cycleID)
			}
		}
	}
}

// applyWarmResult implements P1-A (explicitly clears NextWarmAt when no follow-up needed)
// and P1-B (never refreshes WarmAt on invalid samples!).
func (e *Engine) applyWarmResult(hostID, protoID string, wr WarmProbeResult, now time.Time, cycleID uint64) {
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
	pst.WarmAttemptAt = now.Unix()
	pst.WarmTarget = wr.Target
	if !wr.Valid {
		pst.WarmErr = wr.Err
		// P1-B: NEVER update pst.WarmAt on invalid samples!
		if wr.Err == "cold_reconnect" || wr.Err == "missing_ttfb" {
			pst.WarmArtifactCount++
			if pst.WarmArtifactCount <= 2 {
				pst.NextWarmAt = now.Add(reverifyDelay).Unix()
			} else {
				pst.NextWarmAt = 0
			}
			return
		}
		pst.WarmArtifactCount = 0
		pst.CoreFailStreak++
		pst.BulkFailStreak++
		pst.CorePassStreak = 0
		pst.BulkPassStreak = 0
		if pst.CoreFailStreak == 1 {
			pst.NextWarmAt = now.Add(reverifyDelay).Unix()
		} else {
			pst.CoreEligible = false
			pst.BulkEligible = false
			pst.Status = "degraded"
			pst.NextWarmAt = 0
			pst.FastRecoverStep = 0
		}
		return
	}

	// Valid Warm-640KB sample: refresh WarmAt!
	pst.WarmArtifactCount = 0
	prevWarmValid := pst.WarmValid
	prevCore := pst.CoreEligible
	prevBulk := pst.BulkEligible
	rawCore, rawBulk := evaluateEligibility(pst.Reachable, true, wr.TTFBMs, wr.BodyMbps, prevCore, prevBulk)

	pst.WarmValid = true
	pst.WarmAt = now.Unix()
	pst.WarmErr = ""
	pst.WarmTTFBMs = wr.TTFBMs
	pst.WarmBodyMbps = wr.BodyMbps
	pst.WarmTotalMs = wr.TotalMs

	// Default clear NextWarmAt; set below ONLY if fast re-check or fast recovery is still pending!
	var nextWarm int64

	if rawCore {
		pst.CorePassStreak++
		pst.CoreFailStreak = 0
		if prevCore || !prevWarmValid || pst.CorePassStreak >= 3 {
			pst.CoreEligible = true
			pst.FastRecoverStep = 0
		} else if pst.CorePassStreak == 1 {
			nextWarm = now.Add(2 * time.Minute).Unix()
			pst.FastRecoverStep = 1
		} else if pst.CorePassStreak == 2 {
			nextWarm = now.Add(5 * time.Minute).Unix()
			pst.FastRecoverStep = 2
		}
	} else {
		pst.CoreFailStreak++
		pst.CorePassStreak = 0
		pst.FastRecoverStep = 0
		if !prevWarmValid || pst.CoreFailStreak >= 2 {
			pst.CoreEligible = false
		} else {
			nextWarm = now.Add(reverifyDelay).Unix()
		}
	}

	if rawBulk {
		pst.BulkPassStreak++
		pst.BulkFailStreak = 0
		if prevBulk || !prevWarmValid || pst.BulkPassStreak >= 3 {
			pst.BulkEligible = true
		} else if nextWarm == 0 {
			if pst.BulkPassStreak == 1 {
				nextWarm = now.Add(2 * time.Minute).Unix()
			} else if pst.BulkPassStreak == 2 {
				nextWarm = now.Add(5 * time.Minute).Unix()
			}
		}
	} else {
		pst.BulkFailStreak++
		pst.BulkPassStreak = 0
		if !prevWarmValid || pst.BulkFailStreak >= 2 {
			pst.BulkEligible = false
		} else if nextWarm == 0 {
			nextWarm = now.Add(reverifyDelay).Unix()
		}
	}

	pst.NextWarmAt = nextWarm

	if pst.CoreEligible || pst.BulkEligible {
		pst.Status = "healthy"
		hst.BackoffStep = 0
		hst.BackoffUntil = 0
	} else {
		pst.Status = "degraded"
		if pst.CoreFailStreak >= 2 && pst.BulkFailStreak >= 2 && hst.BackoffCycleID != cycleID {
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
}
