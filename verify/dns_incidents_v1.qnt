// Non-tautological v1 bug witness for Homelab OS Incidents + Bridge state machines.
// Faithfully models the CURRENT production bugs in:
//   - agent/internal/incidents/incidents.go (stale clearStreaks auto-resolve, terminal resurrection -> dup active)
//   - agent/internal/bridge/sync.go (corrupt JSON in SyncPolicy6JSON wipes SQLite policies)
//   - agent/internal/bridge/migrate.go (MigrateLegacyNow marks legacy_v2_done=true despite DB write failure)
// ZERO hardcoded conclusion flags; MUST FAIL under `quint run`!

module dns_incidents_v1 {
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
    dbPolicyCount' = 3,
    migDbWriteFailed' = false,
    migDoneFlag' = false,
  }

  // v1 SyncFromInsights clear scan: increments clearStreak even when NOT verifying,
  // and does NOT clear clearStreak on auto-resolve.
  action syncClearScanV1 = all {
    isActive(incStatus),
    val nextStreak = clearStreak + 1
    val nextVerifyingClears = if (incStatus == "verifying") verifyingClearScans + 1 else 0
    val autoResolves = incStatus == "verifying" and nextStreak >= 2
    all {
      clearStreak' = nextStreak,
      verifyingClearScans' = nextVerifyingClears,
      incStatus' = if (autoResolves) "resolved" else incStatus,
      resolvedByAutoVerify' = if (autoResolves) true else resolvedByAutoVerify,
      clearsAtAutoResolve' = if (autoResolves) nextVerifyingClears else clearsAtAutoResolve,
      activeCountForFP' = if (autoResolves) activeCountForFP - 1 else activeCountForFP,
      closedCountForFP' = if (autoResolves) closedCountForFP + 1 else closedCountForFP,
      clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
      cooldownUntil' = cooldownUntil, lastClaimedAt' = lastClaimedAt,
      stormAtLastClaim' = stormAtLastClaim, cooldownAtLastClaim' = cooldownAtLastClaim,
      dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
    }
  }

  action syncLiveScanV1 = all {
    isActive(incStatus),
    clearStreak' = 0,
    verifyingClearScans' = 0,
    incStatus' = incStatus,
    resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
    activeCountForFP' = activeCountForFP, closedCountForFP' = closedCountForFP,
    clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
    cooldownUntil' = cooldownUntil, lastClaimedAt' = lastClaimedAt,
    stormAtLastClaim' = stormAtLastClaim, cooldownAtLastClaim' = cooldownAtLastClaim,
    dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
  }

  // v1 Update(status="verifying") / Resolve(stillActive=true): retains stale clearStreak & reopens closed!
  action moveToVerifyingV1 = all {
    val wasClosed = not(isActive(incStatus))
    all {
      incStatus' = "verifying",
      clearStreak' = clearStreak, // BUG: stale clearStreak retained
      verifyingClearScans' = 0,
      activeCountForFP' = if (wasClosed) activeCountForFP + 1 else activeCountForFP,
      closedCountForFP' = if (wasClosed and closedCountForFP > 0) closedCountForFP - 1 else closedCountForFP,
      resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
      clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
      cooldownUntil' = cooldownUntil, lastClaimedAt' = lastClaimedAt,
      stormAtLastClaim' = stormAtLastClaim, cooldownAtLastClaim' = cooldownAtLastClaim,
      dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
    }
  }

  // New incident reported after previous one closed -> activeCountForFP becomes 1, closedCountForFP stays >= 1
  action openNewIncidentAfterCloseV1 = all {
    not(isActive(incStatus)),
    activeCountForFP == 0,
    incStatus' = "open",
    activeCountForFP' = 1,
    closedCountForFP' = closedCountForFP,
    clearStreak' = clearStreak, // BUG: stale clearStreak from previous incident
    verifyingClearScans' = 0,
    resolvedByAutoVerify' = false, clearsAtAutoResolve' = 0,
    clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
    cooldownUntil' = cooldownUntil, lastClaimedAt' = lastClaimedAt,
    stormAtLastClaim' = stormAtLastClaim, cooldownAtLastClaim' = cooldownAtLastClaim,
    dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
  }

  // v1 Resurrect older closed incident with same FP while a newer one is already active
  action resurrectOlderClosedV1 = all {
    activeCountForFP >= 1,
    closedCountForFP >= 1,
    activeCountForFP' = activeCountForFP + 1,
    closedCountForFP' = closedCountForFP - 1,
    incStatus' = incStatus, clearStreak' = clearStreak, verifyingClearScans' = verifyingClearScans,
    resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
    clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
    cooldownUntil' = cooldownUntil, lastClaimedAt' = lastClaimedAt,
    stormAtLastClaim' = stormAtLastClaim, cooldownAtLastClaim' = cooldownAtLastClaim,
    dbPolicyCount' = dbPolicyCount, migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
  }

  // v1 Bridge SyncPolicy6JSON(rawValid): unconditionally calls ReplaceDevicePolicies(parsed)
  // -> if rawValid is false, parsed is empty (0), wiping DB!
  action syncPolicyV1(rawValid: bool): bool = all {
    dbPolicyCount' = if (rawValid) 3 else 0,
    incStatus' = incStatus, clearStreak' = clearStreak, verifyingClearScans' = verifyingClearScans,
    resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
    activeCountForFP' = activeCountForFP, closedCountForFP' = closedCountForFP,
    clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
    cooldownUntil' = cooldownUntil, lastClaimedAt' = lastClaimedAt,
    stormAtLastClaim' = stormAtLastClaim, cooldownAtLastClaim' = cooldownAtLastClaim,
    migDbWriteFailed' = migDbWriteFailed, migDoneFlag' = migDoneFlag,
  }

  // v1 Bridge MigrateLegacyNow(writeOk): ignores DB write error and sets migDoneFlag=true anyway!
  action migrateStepV1(writeOk: bool): bool = all {
    not(migDoneFlag),
    migDbWriteFailed' = not(writeOk),
    migDoneFlag' = true,
    incStatus' = incStatus, clearStreak' = clearStreak, verifyingClearScans' = verifyingClearScans,
    resolvedByAutoVerify' = resolvedByAutoVerify, clearsAtAutoResolve' = clearsAtAutoResolve,
    activeCountForFP' = activeCountForFP, closedCountForFP' = closedCountForFP,
    clock' = clock, recentActiveCount' = recentActiveCount, stormWindowStart' = stormWindowStart,
    cooldownUntil' = cooldownUntil, lastClaimedAt' = lastClaimedAt,
    stormAtLastClaim' = stormAtLastClaim, cooldownAtLastClaim' = cooldownAtLastClaim,
    dbPolicyCount' = dbPolicyCount,
  }

  action step = any {
    syncClearScanV1,
    syncLiveScanV1,
    moveToVerifyingV1,
    openNewIncidentAfterCloseV1,
    resurrectOlderClosedV1,
    nondet rawValid = Set(true, false).oneOf()
    syncPolicyV1(rawValid),
    nondet writeOk = Set(true, false).oneOf()
    migrateStepV1(writeOk),
  }

  // Shared safety invariants (identical in v1 and v2!)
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

  val invAll = all {
    invAutoResolveRequiresTwoVerifyingClears,
    invNoDuplicateActivePerFingerprint,
    invClearStreakOnlyInVerifying,
    invCorruptPolicySyncNeverWipesDB,
    invMigrationDoneNeverHidesWriteFailure,
  }
}
