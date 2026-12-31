// Quint v1.0 model of safeops/journal.go + guardian/guardian.go + autopilot/cycle.go
// Falsifies 3 real production flaws:
//   1. invNoOrphanedPendingOnApplyError: Store.Apply failing on drift/replace MUST NOT leave pending.json behind
//   2. invGuardianRespectsBackoffOnProbeFail: guardian.step() MUST set retry backoff when probe-triggered Recover fails
//   3. invSingleHostCanUnfreeze: autopilot frozen by transient WAN outage MUST be able to unfreeze when only 1 host exists

module safeops_guardian_v1 {
  // SafeOps journal state
  var pendingExists: bool
  var liveConfigState: str // "old" | "new" | "external_drift"
  var journalBricked: bool

  // Guardian loop state
  var probeFailedRecoverErr: bool
  var backoffSet: bool

  // Autopilot single-host freeze state
  var hostCount: int
  var frozen: bool
  var passedHosts: int
  var permanentlyStuckFrozen: bool

  action init = all {
    pendingExists' = false,
    liveConfigState' = "old",
    journalBricked' = false,
    probeFailedRecoverErr' = false,
    backoffSet' = true,
    hostCount' = 1,
    frozen' = false,
    passedHosts' = 0,
    permanentlyStuckFrozen' = false,
  }

  // v1.0 Store.Apply writes pending.json, then detects external drift before Replace, returns ErrDrift WITHOUT clear()!
  action applyDriftRaceV1 = all {
    not(pendingExists),
    pendingExists' = true,
    liveConfigState' = "external_drift",
    // Next Apply returns ErrBusy, next Recover returns ErrDrift -> bricked!
    journalBricked' = true,
    probeFailedRecoverErr' = probeFailedRecoverErr,
    backoffSet' = backoffSet,
    hostCount' = hostCount, frozen' = frozen, passedHosts' = passedHosts,
    permanentlyStuckFrozen' = permanentlyStuckFrozen,
  }

  // v1.0 guardian.step() runs Recover(p.ID) on probe failure, gets ErrDrift/ErrManual, logs only (no nextRetry backoff!)
  action guardianProbeFailRecoverErrV1 = all {
    probeFailedRecoverErr' = true,
    backoffSet' = false,
    pendingExists' = pendingExists, liveConfigState' = liveConfigState, journalBricked' = journalBricked,
    hostCount' = hostCount, frozen' = frozen, passedHosts' = passedHosts,
    permanentlyStuckFrozen' = permanentlyStuckFrozen,
  }

  // v1.0 autopilot WAN glitch freezes 1-host setup; WAN recovers with passedHosts=1, but unfreeze requires >=2!
  action wanGlitchThenRecover1HostV1 = all {
    hostCount == 1,
    frozen' = true,
    passedHosts' = 1,
    permanentlyStuckFrozen' = (1 < 2),
    pendingExists' = pendingExists, liveConfigState' = liveConfigState, journalBricked' = journalBricked,
    probeFailedRecoverErr' = probeFailedRecoverErr, backoffSet' = backoffSet, hostCount' = hostCount,
  }

  action step = any {
    applyDriftRaceV1,
    guardianProbeFailRecoverErrV1,
    wanGlitchThenRecover1HostV1,
  }

  val invNoOrphanedPendingOnApplyError = not(journalBricked)
  val invGuardianRespectsBackoffOnProbeFail = not(probeFailedRecoverErr) or backoffSet
  val invSingleHostCanUnfreeze = not(permanentlyStuckFrozen)
}
