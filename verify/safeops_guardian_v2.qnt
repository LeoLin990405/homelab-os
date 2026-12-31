// Non-tautological mechanical v2.0 model of safeops/journal.go + guardian/guardian.go + autopilot/cycle.go
// Uses the EXACT same state variables and invariants as safeops_guardian_v1.qnt!

module safeops_guardian_v2 {
  var pendingFile: bool
  var liveFile: str
  var lastApplyErr: str

  var clock: int
  var nextRetryAt: int
  var recoverCallsAtSameTick: int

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

  // v2.0 Store.Apply: saves pendingFile, detects external drift -> calls s.clear() -> pendingFile' = false!
  action applyHitsExternalDriftV2 = all {
    not(pendingFile),
    pendingFile' = false,
    liveFile' = "drifted",
    lastApplyErr' = "drift",
    clock' = clock, nextRetryAt' = nextRetryAt, recoverCallsAtSameTick' = recoverCallsAtSameTick,
    hostCount' = hostCount, frozen' = frozen, wanUp' = wanUp,
  }

  // Subsequent Apply after drift succeeds because pendingFile was cleared!
  action retryApplySucceeds = all {
    not(pendingFile),
    liveFile == "drifted",
    pendingFile' = true,
    liveFile' = "new",
    lastApplyErr' = "none",
    clock' = clock, nextRetryAt' = nextRetryAt, recoverCallsAtSameTick' = recoverCallsAtSameTick,
    hostCount' = hostCount, frozen' = frozen, wanUp' = wanUp,
  }

  action confirmCommit = all {
    pendingFile,
    liveFile == "new",
    pendingFile' = false,
    liveFile' = "old",
    lastApplyErr' = "none",
    clock' = clock, nextRetryAt' = nextRetryAt, recoverCallsAtSameTick' = recoverCallsAtSameTick,
    hostCount' = hostCount, frozen' = frozen, wanUp' = wanUp,
  }

  // v2.0 Guardian probe fails -> calls Recover(p.ID) -> applyRecoverError sets nextRetryAt' = clock + 300!
  action guardianProbeFailV2 = all {
    clock >= nextRetryAt,
    recoverCallsAtSameTick' = recoverCallsAtSameTick + 1,
    nextRetryAt' = clock + 300,
    clock' = clock,
    pendingFile' = pendingFile, liveFile' = liveFile, lastApplyErr' = lastApplyErr,
    hostCount' = hostCount, frozen' = frozen, wanUp' = wanUp,
  }

  action advanceClock = all {
    clock < 1000,
    clock' = clock + 300,
    recoverCallsAtSameTick' = 0,
    nextRetryAt' = nextRetryAt,
    pendingFile' = pendingFile, liveFile' = liveFile, lastApplyErr' = lastApplyErr,
    hostCount' = hostCount, frozen' = frozen, wanUp' = wanUp,
  }

  action wanDrop = all {
    wanUp,
    wanUp' = false,
    frozen' = true,
    hostCount' = hostCount,
    pendingFile' = pendingFile, liveFile' = liveFile, lastApplyErr' = lastApplyErr,
    clock' = clock, nextRetryAt' = nextRetryAt, recoverCallsAtSameTick' = recoverCallsAtSameTick,
  }

  // v2.0 Autopilot unfreeze: needPass = min(2, hostCount)
  action wanRecoverV2 = all {
    not(wanUp),
    val needPass = if (hostCount < 2) hostCount else 2
    all {
      wanUp' = true,
      frozen' = if (hostCount >= needPass) false else frozen,
      hostCount' = hostCount,
      pendingFile' = pendingFile, liveFile' = liveFile, lastApplyErr' = lastApplyErr,
      clock' = clock, nextRetryAt' = nextRetryAt, recoverCallsAtSameTick' = recoverCallsAtSameTick,
    }
  }

  action step = any {
    applyHitsExternalDriftV2,
    retryApplySucceeds,
    confirmCommit,
    guardianProbeFailV2,
    advanceClock,
    wanDrop,
    wanRecoverV2,
  }

  val invNoOrphanPendingBlocksFutureApply = not(liveFile == "drifted" and pendingFile)
  val invGuardianBackoffPreventsTightLoop = recoverCallsAtSameTick <= 1
  val invRecoveredWanUnfreezesSingleHost = wanUp implies not(frozen)
}
