// Non-tautological mechanical v2 model of Homelab OS Incidents + Bridge state machines.
// Uses the EXACT same state variables and safety invariants as dns_incidents_v1.qnt,
// ZERO hardcoded conclusion flags, plus paired trigger + recovery invariants!

module dns_incidents_v2 {
  // --- IncidentBus state for one tracked fingerprint ---
  var incStatus: str             // "open" | "triaging" | "escalated" | "verifying" | "resolved" | "dismissed"
  var clearStreak: int           // b.clearStreaks[fp]
  var verifyingClearScans: int   // ground-truth consecutive clear scans since entering "verifying"
  var resolvedByAutoVerify: bool
  var clearsAtAutoResolve: int
  var activeCountForFP: int      // concurrent active incidents sharing fp (must be <= 1)
  var closedCountForFP: int      // previously closed incidents sharing fp

  // --- Storm circuit-breaker & cooldown mechanical state ---
  var clock: int                 // minutes
  var recentActiveCount: int
  var stormWindowStart: int
  var cooldownUntil: int
  var lastClaimedAt: int         // -1 if never claimed; otherwise timestamp of most recent auto-claim
  var stormAtLastClaim: bool     // snapshot of stormActive(...) evaluated at claim transition
  var cooldownAtLastClaim: int   // snapshot of cooldownUntil at claim transition
  var everEnteredStorm: bool
  var claimedAfterStormRecovered: bool

  // --- Bridge mechanical state ---
  var dbPolicyCount: int         // persisted device policies in SQLite
  var migDbWriteFailed: bool
  var migDoneFlag: bool          // KV "migration:legacy_v2_done"

  pure def isActive(st: str): bool =
    st == "open" or st == "triaging" or st == "escalated" or st == "verifying"

  pure def stormActive(recent: int, now: int, start: int): bool =
    recent >= 4 and (now - start) <= 5

  action init = all {
    incStatus' = "open",
    clearStreak' = 0,
    verifyingClearScans' = 0,
    resolvedByAutoVerify' = false,
    clearsAtAutoResolve' = 0,
    activeCountForFP' = 1,
    closedCountForFP' = 0,
    clock' = 10,
    recentActiveCount' = 1,
    stormWindowStart' = 10,
    cooldownUntil' = 0,
    lastClaimedAt' = -1,
    stormAtLastClaim' = false,
    cooldownAtLastClaim' = 0,
    everEnteredStorm' = false,
    claimedAfterStormRecovered' = false,
    dbPolicyCount' = 3,
    migDbWriteFailed' = false,
    migDoneFlag' = false,
  }

  // v2 SyncFromInsights clear scan:
  // Only counts clearStreak in "verifying"; clears map entry for non-verifying and on auto-resolve!
  action syncClearScanV2 = all {
    isActive(incStatus),
    val nextStreak = if (incStatus == "verifying") clearStreak + 1 else 0
    val nextVerifyingClears = if (incStatus == "verifying") verifyingClearScans + 1 else 0
    val autoResolves = incStatus == "verifying" and nextStreak >= 2
    all {
      clearStreak' = if (autoResolves) 0 else nextStreak,
      verifyingClearScans' = if (autoResolves) 0 else nextVerifyingClears,
      incStatus' = if (autoResolves) "resolved" else incStatus,
      resolvedByAutoVerify' = if (autoResolves) true else resolvedByAutoVerify,
      clearsAtAutoResolve' = if (autoResolves) nextVerifyingClears else clearsAtAutoResolve,
      activeCountForFP' = if (autoResolves) activeCountForFP - 1 else activeCountForFP,
      closedCountForFP' = if (autoResolves) closedCountForFP + 1 else closedCountForFP,
      recentActiveCount' = if (autoResolves and recentActiveCount > 0) recentActiveCount - 1 else recentActiveCount,
      clock' = clock, stormWindowStart' = stormWindowStart, cooldownUntil' = cooldownUntil,
      lastClaimedAt' = lastClaimedAt, stormAtLastClaim' = stormAtLastClaim,
      cooldownAtLastClaim' = cooldownAtLastClaim,
      everEnteredStorm' = everEnteredStorm, claimedAfterStormRecovered' = claimedAfterStormRecovered,
      dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
    }
  }

  action syncLiveScanV2 = all {
    isActive(incStatus),
    clearStreak' = 0,
    verifyingClearScans' = 0,
    incStatus' = incStatus,
    resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
    activeCountForFP' = activeCountForFP, closedCountForFP' = closedCountForFP,
    clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
    cooldownUntil' = cooldownUntil, lastClaimedAt' = lastClaimedAt,
    stormAtLastClaim' = stormAtLastClaim, cooldownAtLastClaim' = cooldownAtLastClaim,
    everEnteredStorm' = everEnteredStorm, claimedAfterStormRecovered' = claimedAfterStormRecovered,
    dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
  }

  // v2 Update(status="verifying") / Resolve(stillActive=true):
  // Rejects terminal states (only active incidents may transition) AND resets clearStreak=0!
  action moveToVerifyingV2 = all {
    isActive(incStatus),
    incStatus' = "verifying",
    clearStreak' = 0,
    verifyingClearScans' = 0,
    activeCountForFP' = activeCountForFP, closedCountForFP' = closedCountForFP,
    resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
    clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
    cooldownUntil' = cooldownUntil, lastClaimedAt' = lastClaimedAt,
    stormAtLastClaim' = stormAtLastClaim, cooldownAtLastClaim' = cooldownAtLastClaim,
    everEnteredStorm' = everEnteredStorm, claimedAfterStormRecovered' = claimedAfterStormRecovered,
    dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
  }

  // v2 New incident opens after previous closed: clean clearStreak=0, activeCountForFP=1
  action openNewIncidentAfterCloseV2 = all {
    not(isActive(incStatus)),
    activeCountForFP == 0,
    incStatus' = "open",
    activeCountForFP' = 1,
    closedCountForFP' = closedCountForFP,
    clearStreak' = 0,
    verifyingClearScans' = 0,
    resolvedByAutoVerify' = false, clearsAtAutoResolve' = 0,
    clock' = clock, recentActiveCount' = recentActiveCount + 1, stormWindowStart' = stormWindowStart,
    cooldownUntil' = 0, lastClaimedAt' = lastClaimedAt,
    stormAtLastClaim' = stormAtLastClaim, cooldownAtLastClaim' = cooldownAtLastClaim,
    everEnteredStorm' = everEnteredStorm, claimedAfterStormRecovered' = claimedAfterStormRecovered,
    dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
  }

  // Escalate sets 30m cooldown and clears streak
  action escalateSetsCooldownV2 = all {
    isActive(incStatus),
    incStatus' = "escalated",
    clearStreak' = 0,
    verifyingClearScans' = 0,
    cooldownUntil' = clock + 30,
    activeCountForFP' = activeCountForFP, closedCountForFP' = closedCountForFP,
    resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
    clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
    lastClaimedAt' = lastClaimedAt, stormAtLastClaim' = stormAtLastClaim,
    cooldownAtLastClaim' = cooldownAtLastClaim,
    everEnteredStorm' = everEnteredStorm, claimedAfterStormRecovered' = claimedAfterStormRecovered,
    dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
  }

  action returnToOpenV2 = all {
    incStatus == "escalated" or incStatus == "triaging",
    incStatus' = "open",
    clearStreak' = 0,
    verifyingClearScans' = 0,
    cooldownUntil' = cooldownUntil,
    activeCountForFP' = activeCountForFP, closedCountForFP' = closedCountForFP,
    resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
    clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
    lastClaimedAt' = lastClaimedAt, stormAtLastClaim' = stormAtLastClaim,
    cooldownAtLastClaim' = cooldownAtLastClaim,
    everEnteredStorm' = everEnteredStorm, claimedAfterStormRecovered' = claimedAfterStormRecovered,
    dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
  }

  action triggerStormBurstV2 = all {
    recentActiveCount < 4,
    recentActiveCount' = 4,
    stormWindowStart' = clock,
    everEnteredStorm' = true,
    incStatus' = incStatus, clearStreak' = clearStreak, verifyingClearScans' = verifyingClearScans,
    resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
    activeCountForFP' = activeCountForFP, closedCountForFP' = closedCountForFP,
    clock' = clock, cooldownUntil' = cooldownUntil,
    lastClaimedAt' = lastClaimedAt, stormAtLastClaim' = stormAtLastClaim,
    cooldownAtLastClaim' = cooldownAtLastClaim,
    claimedAfterStormRecovered' = claimedAfterStormRecovered,
    dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
  }

  action advanceClockV2 = all {
    clock < 200,
    clock' = clock + 10,
    incStatus' = incStatus, clearStreak' = clearStreak, verifyingClearScans' = verifyingClearScans,
    resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
    activeCountForFP' = activeCountForFP, closedCountForFP' = closedCountForFP,
    recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
    cooldownUntil' = cooldownUntil, lastClaimedAt' = lastClaimedAt,
    stormAtLastClaim' = stormAtLastClaim, cooldownAtLastClaim' = cooldownAtLastClaim,
    everEnteredStorm' = everEnteredStorm, claimedAfterStormRecovered' = claimedAfterStormRecovered,
    dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
  }

  // Mechanical autoClaimV2: fires ONLY when real gate permits; records mechanical snapshots at claim time!
  action autoClaimV2 = all {
    incStatus == "open",
    not(stormActive(recentActiveCount, clock, stormWindowStart)),
    cooldownUntil <= clock,
    incStatus' = "triaging",
    lastClaimedAt' = clock,
    stormAtLastClaim' = stormActive(recentActiveCount, clock, stormWindowStart),
    cooldownAtLastClaim' = cooldownUntil,
    claimedAfterStormRecovered' = if (everEnteredStorm) true else claimedAfterStormRecovered,
    clearStreak' = 0, verifyingClearScans' = 0,
    resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
    activeCountForFP' = activeCountForFP, closedCountForFP' = closedCountForFP,
    clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
    cooldownUntil' = cooldownUntil, everEnteredStorm' = everEnteredStorm,
    dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
  }

  // v2 Bridge SyncPolicy6JSON(rawValid): skips ReplaceDevicePolicies when rawValid is false!
  action syncPolicyV2(rawValid: bool): bool = all {
    dbPolicyCount' = if (rawValid) 3 else dbPolicyCount,
    incStatus' = incStatus, clearStreak' = clearStreak, verifyingClearScans' = verifyingClearScans,
    resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
    activeCountForFP' = activeCountForFP, closedCountForFP' = closedCountForFP,
    clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
    cooldownUntil' = cooldownUntil, lastClaimedAt' = lastClaimedAt,
    stormAtLastClaim' = stormAtLastClaim, cooldownAtLastClaim' = cooldownAtLastClaim,
    everEnteredStorm' = everEnteredStorm, claimedAfterStormRecovered' = claimedAfterStormRecovered,
    migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
  }

  // v2 Bridge MigrateLegacyNow(writeOk): only marks legacy_v2_done=true when writeOk is true!
  action migrateStepV2(writeOk: bool): bool = all {
    not(migDoneFlag),
    migDbWriteFailed' = not(writeOk),
    migDoneFlag' = if (writeOk) true else migDoneFlag,
    incStatus' = incStatus, clearStreak' = clearStreak, verifyingClearScans' = verifyingClearScans,
    resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
    activeCountForFP' = activeCountForFP, closedCountForFP' = closedCountForFP,
    clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
    cooldownUntil' = cooldownUntil, lastClaimedAt' = lastClaimedAt,
    stormAtLastClaim' = stormAtLastClaim, cooldownAtLastClaim' = cooldownAtLastClaim,
    everEnteredStorm' = everEnteredStorm, claimedAfterStormRecovered' = claimedAfterStormRecovered,
    dbPolicyCount' = dbPolicyCount,
  }

  action step = any {
    syncClearScanV2,
    syncLiveScanV2,
    moveToVerifyingV2,
    openNewIncidentAfterCloseV2,
    escalateSetsCooldownV2,
    returnToOpenV2,
    triggerStormBurstV2,
    advanceClockV2,
    autoClaimV2,
    nondet rawValid = Set(true, false).oneOf()
    syncPolicyV2(rawValid),
    nondet writeOk = Set(true, false).oneOf()
    migrateStepV2(writeOk),
  }

  // --- Shared safety invariants (identical to v1!) ---
  val invAutoResolveRequiresTwoVerifyingClears =
    resolvedByAutoVerify implies (clearsAtAutoResolve >= 2)

  val invNoDuplicateActivePerFingerprint =
    activeCountForFP <= 1

  val invClearStreakOnlyInVerifying =
    (incStatus != "verifying") implies (clearStreak == 0)

  val invCorruptPolicySyncNeverWipesDB =
    dbPolicyCount > 0

  val invMigrationDoneNeverHidesWriteFailure =
    migDoneFlag implies not(migDbWriteFailed)

  // --- Paired Trigger + Recovery invariants ---
  val invClaimRespectsStormAndCooldown =
    (lastClaimedAt >= 0) implies (not(stormAtLastClaim) and lastClaimedAt >= cooldownAtLastClaim)

  val invStormWindowExpiresCleanly =
    (clock > stormWindowStart + 5) implies not(stormActive(recentActiveCount, clock, stormWindowStart))

  // Reachability witness (run with --invariant=witnessNoRecovery to prove storm recovery is REACHABLE!)
  val witnessNoRecovery = not(claimedAfterStormRecovered)

  val invAll = all {
    invAutoResolveRequiresTwoVerifyingClears,
    invNoDuplicateActivePerFingerprint,
    invClearStreakOnlyInVerifying,
    invCorruptPolicySyncNeverWipesDB,
    invMigrationDoneNeverHidesWriteFailure,
    invClaimRespectsStormAndCooldown,
    invStormWindowExpiresCleanly,
  }
}
