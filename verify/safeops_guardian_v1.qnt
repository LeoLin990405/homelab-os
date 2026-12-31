// Non-tautological mechanical v1.0 BUG WITNESS (expect_fail in vf.json) of safeops + guardian + autopilot.
// Models actual pendingFile / liveFile / retryClock / frozen state transitions!

module safeops_guardian_v1 {
  // Real SafeOps filesystem state
  var pendingFile: bool
  var liveFile: str           // "old" | "new" | "drifted"
  var lastApplyErr: str       // "none" | "drift" | "busy"

  // Real Guardian retry timer state
  var clock: int              // monotonic seconds
  var nextRetryAt: int        // guardian backoff deadline
  var recoverCallsAtSameTick: int

  // Real Autopilot freeze state
  var hostCount: int
  var frozen: bool
  var wanUp: bool

  action init = all {
    pendingFile' = false,
    liveFile' = "old",
    lastApplyErr' = "none",
    clock' = 10,
    nextRetryAt' = 0,
    recoverCallsAtSameTick' = 0,
    hostCount' = 1,
    frozen' = false,
    wanUp' = true,
  }

  // v1.0 Store.Apply: saves pendingFile=true, sees external drift, returns ErrDrift WITHOUT clearing pendingFile!
  action applyHitsExternalDriftV1 = all {
    not(pendingFile),
    pendingFile' = true,
    liveFile' = "drifted",
    lastApplyErr' = "drift",
    clock' = clock, nextRetryAt' = nextRetryAt, recoverCallsAtSameTick' = recoverCallsAtSameTick,
    hostCount' = hostCount, frozen' = frozen, wanUp' = wanUp,
  }

  // Subsequent Apply checks HasPending() -> gets ErrBusy even though liveFile was NEVER replaced!
  action retryApplyAfterError = all {
    pendingFile,
    liveFile == "drifted",
    lastApplyErr' = "busy",
    pendingFile' = pendingFile, liveFile' = liveFile,
    clock' = clock, nextRetryAt' = nextRetryAt, recoverCallsAtSameTick' = recoverCallsAtSameTick,
    hostCount' = hostCount, frozen' = frozen, wanUp' = wanUp,
  }

  // v1.0 Guardian probe fails -> calls Recover(p.ID) which hits ErrDrift, does NOT advance nextRetryAt!
  action guardianProbeFailV1 = all {
    clock >= nextRetryAt,
    recoverCallsAtSameTick' = recoverCallsAtSameTick + 1,
    nextRetryAt' = nextRetryAt, // BUG: no backoff!
    clock' = clock,
    pendingFile' = pendingFile, liveFile' = liveFile, lastApplyErr' = lastApplyErr,
    hostCount' = hostCount, frozen' = frozen, wanUp' = wanUp,
  }

  // v1.0 Autopilot WAN drops then recovers on 1-host setup; requires passedHosts >= 2 to unfreeze!
  action wanDrop = all {
    wanUp,
    wanUp' = false,
    frozen' = true,
    hostCount' = hostCount,
    pendingFile' = pendingFile, liveFile' = liveFile, lastApplyErr' = lastApplyErr,
    clock' = clock, nextRetryAt' = nextRetryAt, recoverCallsAtSameTick' = recoverCallsAtSameTick,
  }

  action wanRecoverV1 = all {
    not(wanUp),
    wanUp' = true,
    // v1.0 unfreeze rule: passedHosts (= hostCount = 1) >= 2 -> false, stays frozen!
    frozen' = if (hostCount >= 2) false else frozen,
    hostCount' = hostCount,
    pendingFile' = pendingFile, liveFile' = liveFile, lastApplyErr' = lastApplyErr,
    clock' = clock, nextRetryAt' = nextRetryAt, recoverCallsAtSameTick' = recoverCallsAtSameTick,
  }

  action step = any {
    applyHitsExternalDriftV1,
    retryApplyAfterError,
    guardianProbeFailV1,
    wanDrop,
    wanRecoverV1,
  }

  // Mechanical invariants (computed from actual state, never hardcoded booleans!)
  val invNoOrphanPendingBlocksFutureApply = not(liveFile == "drifted" and pendingFile)
  val invGuardianBackoffPreventsTightLoop = recoverCallsAtSameTick <= 1
  val invRecoveredWanUnfreezesSingleHost = wanUp implies not(frozen)
}
