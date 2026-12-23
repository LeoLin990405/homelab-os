package autopilot

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// isVerifiedCandidateLocked returns true ONLY if a protocol has valid probe config,
// fresh liveness, is NOT in PendingConfirm, has fresh VALID warm sample (WarmAt), and meets eligibility!
func isVerifiedCandidateLocked(pst *ProtocolProbeState, reqKey string, now time.Time) bool {
	if pst == nil || !pst.ProbeGroupOK || !pst.HasLiveness || !pst.Reachable || pst.PendingConfirm || !pst.WarmValid {
		return false
	}
	if pst.LivenessAt == 0 || now.Sub(time.Unix(pst.LivenessAt, 0)) > livenessFreshTTL {
		return false
	}
	if pst.WarmAt == 0 || now.Sub(time.Unix(pst.WarmAt, 0)) > warmFreshTTL {
		return false
	}
	if reqKey == "core" {
		return pst.CoreEligible
	}
	return pst.BulkEligible
}

// recomputeAndActuate runs in strict sequential phases, acquiring actMu PER SINGLE WRITE STEP
// so concurrent SetMode/SetLaneLock immediately aborts any remaining steps!
// Phase 1: Host protocol switches (respecting ManualProtocolOverride & core-eligible lanes over bulk).
// Phase 2A: Independent lanes, Core first (strictly verified migration targets!).
// Phase 2B: SyncWithCore lanes, AFTER Core's actual post-write LiveNow (never follow a failed/unverified Core!).
func (e *Engine) recomputeAndActuate(ctx context.Context, now time.Time) {
	_ = ctx
	e.mu.Lock()
	if e.frozen {
		e.mu.Unlock()
		return
	}
	startGen := e.policyGen
	mode := e.mode
	hasMihomo := e.deps.MihomoReq != nil

	type protoAction struct {
		hostID           string
		groupName        string
		fromNode         string
		toNode           string
		toProtoID        string
		reason           string
		hardDownLeafNode string
	}
	var protoActions []protoAction

	// ---------- PHASE 1: Host Protocol Selection ----------
	for _, hs := range e.hosts {
		hst := e.hostStates[hs.ID]
		if hst.UnknownLeaf || hst.ActiveProtocol == "" {
			hst.RecommendedProtocol = ""
			continue
		}
		if len(hs.Protocols) < 2 {
			hst.RecommendedProtocol = hst.ActiveProtocol
			continue
		}
		prim := hs.Protocols[0]
		bak := hs.Protocols[1]
		pPrim := hst.Protocols[prim.ID]
		pBak := hst.Protocols[bak.ID]

		reqKey := e.requiredEligibilityForHostLocked(hs)
		primVerified := isVerifiedCandidateLocked(pPrim, reqKey, now)
		bakVerified := isVerifiedCandidateLocked(pBak, reqKey, now)
		primBad := pPrim.ProbeGroupOK && ((pPrim.HasLiveness && !pPrim.Reachable && !pPrim.PendingConfirm) || (pPrim.WarmValid && !primVerified))

		recProto := hst.ActiveProtocol
		recNode := hst.ActiveNode
		reason := ""
		hardDead := ""

		if !hst.ManualProtocolOverride {
			if hst.ActiveProtocol == prim.ID {
				if primBad && bakVerified {
					recProto = bak.ID
					recNode = bak.NodeName
					if pPrim.HardDownConfirmed {
						reason = fmt.Sprintf("%s 连续确认不可达，同机切至已验证的 %s", prim.Label, bak.Label)
						hardDead = prim.NodeName // strictly confirmed-dead protocol's NodeName!
					} else {
						reason = fmt.Sprintf("%s 低于 %s 及格线 (%.0fms / %.1fMbps)，同机切至 %s", prim.Label, reqKey, pPrim.WarmTTFBMs, pPrim.WarmBodyMbps, bak.Label)
					}
				}
			} else {
				var primPasses int
				if reqKey == "core" {
					primPasses = pPrim.CorePassStreak
				} else {
					primPasses = pPrim.BulkPassStreak
				}
				if primVerified && primPasses >= 2 {
					recProto = prim.ID
					recNode = prim.NodeName
					reason = fmt.Sprintf("%s 已恢复达标，优雅切回主协议", prim.Label)
				}
			}
		}
		hst.RecommendedProtocol = recProto

		if recNode != hst.ActiveNode && reason != "" {
			protoActions = append(protoActions, protoAction{
				hostID:           hs.ID,
				groupName:        hs.GroupName,
				fromNode:         hst.ActiveNode,
				toNode:           recNode,
				toProtoID:        recProto,
				reason:           reason,
				hardDownLeafNode: hardDead,
			})
		}
	}
	e.mu.Unlock()

	for _, act := range protoActions {
		if mode != ModeActive || !hasMihomo {
			e.recordDryRunEvent(act.groupName, act.fromNode, act.toNode, act.reason, now)
			continue
		}
		e.executeSingleProtocolSwitch(startGen, act.hostID, act.groupName, act.fromNode, act.toNode, act.toProtoID, act.reason, act.hardDownLeafNode)
	}

	// ---------- PHASE 2A: Core first, then the other independent lanes ----------
	coreOK := e.evaluateAndActuateSingleLane(startGen, coreLane, now)
	for _, ls := range e.lanes {
		if ls.ID != coreLane && !ls.SyncWithCore {
			e.evaluateAndActuateSingleLane(startGen, ls.ID, now)
		}
	}

	// ---------- PHASE 2B: Followers (skip if Core write/verify was ambiguous/failed!) ----------
	if coreOK {
		for _, ls := range e.lanes {
			if ls.SyncWithCore {
				e.evaluateAndActuateSingleLane(startGen, ls.ID, now)
			}
		}
	}
}

func (e *Engine) executeSingleProtocolSwitch(startGen uint64, hostID, groupName, fromNode, toNode, toProtoID, reason, hardDead string) {
	e.actMu.Lock()
	defer e.actMu.Unlock()

	deps, _ := e.runtimeDeps()
	if !e.verifyCanActuateLocked(startGen, "", groupName, fromNode, "", "", deps) {
		return
	}
	switchTime := e.now()
	if err := selectMihomoGroupVerified(deps.MihomoReq, groupName, toNode); err != nil {
		e.mu.Lock()
		e.appendEventLocked(DecisionEvent{
			Kind:    "protocol",
			Target:  groupName,
			From:    fromNode,
			To:      toNode,
			Reason:  "协议切换校验失败，已取消依赖操作: " + err.Error(),
			Applied: false,
		})
		e.savePersistedBestEffortLocked()
		e.mu.Unlock()
		return
	}
	closed := 0
	if hardDead != "" {
		closed = closeDeadProtocolConnections(deps.MihomoReq, groupName, hardDead, e.protectedGroups(deps.SpeedTestGroup), switchTime, func() bool {
			return e.stillActiveUnchanged(startGen)
		})
	}
	e.mu.Lock()
	if hst, ok := e.hostStates[hostID]; ok {
		hst.ActiveNode = toNode
		hst.LastManagedNode = toNode
		hst.ActiveProtocol = toProtoID
		hst.UnknownLeaf = false
	}
	e.appendEventLocked(DecisionEvent{
		Kind:        "protocol",
		Target:      groupName,
		From:        fromNode,
		To:          toNode,
		Reason:      reason,
		Applied:     true,
		ClosedConns: closed,
	})
	e.savePersistedBestEffortLocked()
	e.mu.Unlock()

	if deps.RefreshMihomoMeta != nil {
		deps.RefreshMihomoMeta(true)
	}
	if deps.PublishTelemetry != nil {
		deps.PublishTelemetry()
	}
}

func (e *Engine) refreshHostHealthByGroupLocked(now time.Time) map[string]*HostState {
	hostByGroup := make(map[string]*HostState, len(e.hosts))
	for _, hs := range e.hosts {
		hst := e.hostStates[hs.ID]
		if hst.UnknownLeaf || hst.ActiveProtocol == "" {
			hst.Status = "config_error"
			hst.Reachable = false
			hst.CoreEligible = false
			hst.BulkEligible = false
		} else {
			actP := hst.Protocols[hst.ActiveProtocol]
			hst.Reachable = actP.HasLiveness && actP.Reachable
			hst.CoreEligible = isVerifiedCandidateLocked(actP, "core", now)
			hst.BulkEligible = isVerifiedCandidateLocked(actP, "bulk", now)
			hst.Status = actP.Status
		}
		hostByGroup[hs.GroupName] = hst
	}
	return hostByGroup
}

func isVerifiedHostInMap(hostByGroup map[string]*HostState, groupName, eligKey string, now time.Time) bool {
	hst, ok := hostByGroup[groupName]
	if !ok {
		return true // unmanaged fallback group
	}
	if hst.UnknownLeaf || hst.ActiveProtocol == "" {
		return false
	}
	return isVerifiedCandidateLocked(hst.Protocols[hst.ActiveProtocol], eligKey, now)
}

func canHoldHostInMap(hostByGroup map[string]*HostState, groupName, eligKey string, now time.Time) bool {
	hst, ok := hostByGroup[groupName]
	if !ok {
		return true
	}
	if hst.UnknownLeaf || hst.ActiveProtocol == "" {
		return true // Unknown leaf: hold & alert, never blindly migrate or clean up!
	}
	actP := hst.Protocols[hst.ActiveProtocol]
	if !actP.ProbeGroupOK || !actP.HasLiveness || actP.PendingConfirm {
		return true
	}
	if !actP.Reachable {
		return false
	}
	if !actP.WarmValid {
		return true
	}
	return isVerifiedCandidateLocked(actP, eligKey, now)
}

const coreLane = "core"

// isPublicFallback reports whether name is a lane candidate that is not a managed host.
func (e *Engine) isPublicFallback(name string) bool {
	for _, hs := range e.hosts {
		if hs.GroupName == name {
			return false
		}
	}
	for _, ls := range e.lanes {
		if slices.Contains(ls.PriorityHosts, name) {
			return true
		}
	}
	return false
}

func (e *Engine) laneEligibility(laneID string) string {
	for _, ls := range e.lanes {
		if ls.ID == laneID {
			return ls.EligibilityKey
		}
	}
	return ""
}

func selectPinnedLaneTarget(ls LaneSpec, cur string, hostByGroup map[string]*HostState, now time.Time) (string, string) {
	// P0-A: a pinned lane never blindly migrates into an unverified host!
	if cur == ls.PinnedHost {
		if hst := hostByGroup[ls.PinnedHost]; hst != nil && (hst.Status == "down" || hst.Status == "config_error") {
			return ls.PinnedHost, "固定主机异常，按策略保持锁定不漂移至机场"
		} else if hst != nil && hst.Status == "unknown" {
			return ls.PinnedHost, "固定绑定主机，等待首次采样完成"
		}
		return ls.PinnedHost, "固定绑定主机，出口保持不变"
	}
	if isVerifiedHostInMap(hostByGroup, ls.PinnedHost, ls.EligibilityKey, now) {
		return ls.PinnedHost, "切回已验证的固定主机"
	}
	return cur, "固定主机暂未通过验证，保持当前安全状态"
}

func (e *Engine) selectSyncWithCoreTargetLocked(ls LaneSpec, mode, cur string, hostByGroup map[string]*HostState, now time.Time) (string, string) {
	// P0-A + P1-E: a follower takes Core's ACTUAL LiveNow ONLY if it is one of its own hosts
	// AND (already the follower's current host OR explicitly verified healthy for Core)!
	core := e.laneStates[coreLane]
	coreActual := core.LiveNow
	if mode != ModeActive && core.Recommended != "" {
		// In dry_run, show simulated follow ONLY if the Core target is verified self-hosted!
		if !e.isPublicFallback(core.Recommended) && isVerifiedHostInMap(hostByGroup, core.Recommended, "core", now) {
			coreActual = core.Recommended
		}
	}
	isSelfHosted := false
	for _, cand := range ls.PriorityHosts {
		if cand == coreActual {
			isSelfHosted = true
			break
		}
	}
	if isSelfHosted && (coreActual == cur || isVerifiedHostInMap(hostByGroup, coreActual, "core", now)) {
		return coreActual, fmt.Sprintf("跟随核心自建主机 %s", coreActual)
	}
	if canHoldHostInMap(hostByGroup, cur, "core", now) && cur != "" && !e.isPublicFallback(cur) {
		return cur, fmt.Sprintf("核心目标暂未就绪，保持已验证自建主机 %s", cur)
	}
	for _, cand := range ls.PriorityHosts {
		if isVerifiedHostInMap(hostByGroup, cand, "core", now) {
			return cand, fmt.Sprintf("切至已验证自建主机 %s (永不漂移至机场)", cand)
		}
	}
	return cur, "自建主机均未通过验证，按安全策略拒绝切往机场"
}

func selectPriorityLaneTarget(ls LaneSpec, lst *LaneState, cur string, hostByGroup map[string]*HostState, now time.Time) (rec, reason, hardDead string) {
	rec = cur
	reason = "当前节点健康达标"
	curIdx := -1
	for i, cand := range ls.PriorityHosts {
		if cand == cur {
			curIdx = i
			break
		}
	}
	best, bestIdx := "", -1
	for i, cand := range ls.PriorityHosts {
		ok := (cand == cur && canHoldHostInMap(hostByGroup, cand, ls.EligibilityKey, now)) || isVerifiedHostInMap(hostByGroup, cand, ls.EligibilityKey, now)
		if ok {
			best = cand
			bestIdx = i
			break
		}
	}
	if best == "" {
		return rec, "所有候选节点暂未就绪，保持当前选择", ""
	}
	if cur == "" || curIdx == -1 {
		if isVerifiedHostInMap(hostByGroup, best, ls.EligibilityKey, now) {
			return best, fmt.Sprintf("初始化选择已验证节点 %s", best), ""
		}
		return rec, reason, ""
	}
	if !canHoldHostInMap(hostByGroup, cur, ls.EligibilityKey, now) {
		rec = best
		if hst := hostByGroup[cur]; hst != nil && !hst.UnknownLeaf && hst.ActiveProtocol != "" {
			actP := hst.Protocols[hst.ActiveProtocol]
			if actP.HardDownConfirmed {
				reason = fmt.Sprintf("%s 连续探测不可达，切至 %s", cur, best)
				hardDead = actP.NodeName // P0-B: strictly confirmed-dead protocol's own NodeName!
			} else if !actP.Reachable {
				reason = fmt.Sprintf("%s 探测失败，切至 %s", cur, best)
			} else {
				reason = fmt.Sprintf("%s 低于及格线 (TTFB %.0fms / %.1fMbps)，切至 %s", cur, actP.WarmTTFBMs, actP.WarmBodyMbps, best)
			}
		}
		return rec, reason, hardDead
	}
	if bestIdx < curIdx && isVerifiedHostInMap(hostByGroup, best, ls.EligibilityKey, now) {
		bestHost := hostByGroup[best]
		inCooldown := lst.CooldownUntil > now.Unix()
		var passes int
		if bestHost != nil && !bestHost.UnknownLeaf && bestHost.ActiveProtocol != "" {
			bp := bestHost.Protocols[bestHost.ActiveProtocol]
			if ls.EligibilityKey == "core" {
				passes = bp.CorePassStreak
			} else {
				passes = bp.BulkPassStreak
			}
		}
		if !inCooldown && (bestHost == nil || passes >= 3) {
			return best, fmt.Sprintf("高优先级节点 %s 连续达标且冷却结束，优雅回切", best), ""
		}
		if inCooldown {
			return cur, fmt.Sprintf("%s 已恢复，等待防抖冷却结束再回切", best), ""
		}
		return cur, fmt.Sprintf("%s 恢复确认中 (%d/3)，暂稳在 %s", best, passes, cur), ""
	}
	if hst := hostByGroup[cur]; hst != nil && !hst.UnknownLeaf && hst.ActiveProtocol != "" {
		actP := hst.Protocols[hst.ActiveProtocol]
		if actP.WarmValid {
			return cur, fmt.Sprintf("达标稳定 (TTFB %.0fms / %.1fMbps)", actP.WarmTTFBMs, actP.WarmBodyMbps), ""
		}
		return cur, "等待热连接样本验证", ""
	}
	return cur, reason, ""
}

func (e *Engine) evaluateAndActuateSingleLane(startGen uint64, laneID string, now time.Time) bool {
	e.mu.Lock()
	if e.frozen || e.policyGen != startGen {
		e.mu.Unlock()
		return false
	}
	mode := e.mode
	hasMihomo := e.deps.MihomoReq != nil

	var ls LaneSpec
	foundSpec := false
	for _, spec := range e.lanes {
		if spec.ID == laneID {
			ls = spec
			foundSpec = true
			break
		}
	}
	if !foundSpec {
		e.mu.Unlock()
		return false
	}

	hostByGroup := e.refreshHostHealthByGroupLocked(now)
	lst := e.laneStates[ls.ID]
	cur := lst.LiveNow
	var rec, reason, hardDead string

	if ls.PinnedHost != "" {
		rec, reason = selectPinnedLaneTarget(ls, cur, hostByGroup, now)
	} else if ls.SyncWithCore {
		rec, reason = e.selectSyncWithCoreTargetLocked(ls, mode, cur, hostByGroup, now)
	} else {
		rec, reason, hardDead = selectPriorityLaneTarget(ls, lst, cur, hostByGroup, now)
	}

	expectedTargetLeaf := ""
	if rec != "" {
		if targetHost, ok := hostByGroup[rec]; ok && !targetHost.UnknownLeaf && targetHost.ActiveProtocol != "" {
			expectedTargetLeaf = targetHost.Protocols[targetHost.ActiveProtocol].NodeName
		}
	}

	lst.Recommended = rec
	lst.Reason = reason
	lst.WouldSwitch = rec != "" && cur != "" && rec != cur

	shouldAct := lst.WouldSwitch && !lst.Locked && !lst.ExternalOverride
	groupName := ls.GroupName
	e.mu.Unlock()

	if !shouldAct {
		return true
	}
	if mode != ModeActive || !hasMihomo {
		e.recordDryRunEvent(groupName, cur, rec, reason, now)
		return true
	}
	return e.actuateLaneSwitch(startGen, laneID, groupName, cur, rec, expectedTargetLeaf, reason, hardDead, now)
}

func (e *Engine) actuateLaneSwitch(startGen uint64, laneID, groupName, cur, rec, expectedTargetLeaf, reason, hardDead string, now time.Time) bool {
	e.actMu.Lock()
	defer e.actMu.Unlock()

	deps, _ := e.runtimeDeps()
	if !e.verifyCanActuateLocked(startGen, laneID, groupName, cur, rec, expectedTargetLeaf, deps) {
		return false
	}
	switchTime := e.now()
	if err := selectMihomoGroupVerified(deps.MihomoReq, groupName, rec); err != nil {
		e.mu.Lock()
		e.appendEventLocked(DecisionEvent{
			Kind:    "switch",
			Target:  groupName,
			From:    cur,
			To:      rec,
			Reason:  "切换校验失败: " + err.Error(),
			Applied: false,
		})
		e.savePersistedBestEffortLocked()
		e.mu.Unlock()
		return false
	}

	closed := 0
	if hardDead != "" {
		closed = closeDeadProtocolConnections(deps.MihomoReq, groupName, hardDead, e.protectedGroups(deps.SpeedTestGroup), switchTime, func() bool {
			return e.stillActiveUnchanged(startGen)
		})
	}

	e.mu.Lock()
	if lst2, ok := e.laneStates[laneID]; ok {
		lst2.LiveNow = rec
		lst2.LastManagedNow = rec
		lst2.WouldSwitch = false
		lst2.LastSwitchAt = now.Unix()
		cooldown := promoteCooldown
		if e.laneEligibility(laneID) == "bulk" {
			cooldown = bulkPromoteCooldown
		}
		lst2.CooldownUntil = now.Add(cooldown).Unix()
	}
	e.appendEventLocked(DecisionEvent{
		Kind:        "switch",
		Target:      groupName,
		From:        cur,
		To:          rec,
		Reason:      reason,
		Applied:     true,
		ClosedConns: closed,
	})
	e.savePersistedBestEffortLocked()
	e.mu.Unlock()

	if deps.RefreshMihomoMeta != nil {
		deps.RefreshMihomoMeta(true)
	}
	if deps.PublishTelemetry != nil {
		deps.PublishTelemetry()
	}
	return true
}

func (e *Engine) stillActiveUnchanged(startGen uint64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mode == ModeActive && !e.frozen && e.policyGen == startGen
}

// verifyCanActuateLocked re-checks mode, freeze, policyGen, lock/override, live lane `now`,
// AND target host's live leaf protocol before EVERY single write (fixes P0-B + P0-3!).
func (e *Engine) verifyCanActuateLocked(startGen uint64, laneID, groupName, expectedFrom, targetHostGroup, expectedTargetLeaf string, deps Deps) bool {
	e.mu.Lock()
	if e.mode != ModeActive || e.frozen || e.policyGen != startGen {
		e.mu.Unlock()
		return false
	}
	if laneID != "" {
		if lst, ok := e.laneStates[laneID]; !ok || lst.Locked || lst.ExternalOverride {
			e.mu.Unlock()
			return false
		}
	}
	e.mu.Unlock()

	if deps.MihomoReq == nil {
		return false
	}
	groups, err := fetchMihomoGroups(deps.MihomoReq)
	if err != nil {
		return false
	}
	g, ok := groups[groupName]
	if !ok {
		return false
	}
	if expectedFrom != "" && g.Now != expectedFrom {
		if laneID != "" {
			e.mu.Lock()
			if lst, ok := e.laneStates[laneID]; ok {
				lst.LiveNow = g.Now
				lst.ExternalOverride = true
				lst.LastManagedNow = g.Now
				e.policyGen++
				e.appendEventLocked(DecisionEvent{
					Kind:    "override",
					Target:  groupName,
					From:    expectedFrom,
					To:      g.Now,
					Reason:  "写入前检测到外部手动变更，已中止本次切换",
					Applied: false,
				})
				e.savePersistedBestEffortLocked()
			}
			e.mu.Unlock()
		}
		return false
	}
	// P0-B: Confirm target host's live leaf protocol has NOT drifted away from the verified leaf!
	if targetHostGroup != "" && expectedTargetLeaf != "" {
		tg, ok := groups[targetHostGroup]
		if !ok || tg.Now != expectedTargetLeaf {
			return false
		}
	}
	// P0-1: Re-check mode, freeze, policyGen, and lock AFTER network GET returns!
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.mode != ModeActive || e.frozen || e.policyGen != startGen {
		return false
	}
	if laneID != "" {
		if lst, ok := e.laneStates[laneID]; !ok || lst.Locked || lst.ExternalOverride {
			return false
		}
	}
	return true
}

func (e *Engine) recordDryRunEvent(groupName, from, to, reason string, now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	dup := len(e.events) > 0 &&
		e.events[0].Kind == "dry_run" &&
		e.events[0].Target == groupName &&
		e.events[0].To == to &&
		now.Unix()-e.events[0].Ts < 600
	if dup {
		return
	}
	e.appendEventLocked(DecisionEvent{
		Kind:    "dry_run",
		Target:  groupName,
		From:    from,
		To:      to,
		Reason:  "[观测模拟] " + reason,
		Applied: false,
	})
	e.savePersistedBestEffortLocked()
}
