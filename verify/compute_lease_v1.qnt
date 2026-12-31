// Quint v1.0 BUG WITNESS of Homelab OS ComputeScheduler + ActionBus.
// MUST FAIL on real production bugs in:
//   - agent/compute_scheduler.go (promoteQueueLocked blind backfill -> residual RAM/slot starvation)
//   - agent/compute_scheduler_ops.go (Claim() skips node health re-check for "ready" tasks)
//   - agent/internal/controlplane/actionbus.go (Complete(id, "") completes unclaimed queued job leaving it in queue;
//     Dispatch select race between timer.C and doneCh causes timeout/ok split-brain)
//
// Models >= 2 concurrent workers (W1, W2) and >= 2 concurrent spokes (S1, S2).
// ZERO tautological conclusion booleans: every invariant checks mechanical system state.

module compute_lease_v1 {
  pure val MAX_SLOTS = 4
  pure val MAX_MEM = 10

  // --- Sub-protocol A: ComputeScheduler (node "flash": 4 slots, 10 GB) ---
  // H1 (prio 50, 2 slots, 6 GB) running initially; H2 (prio 90, 2 slots, 8 GB) queued;
  // L (prio 10, 1 slot, 3 GB) backfills repeatedly; R (prio 50, 1 slot, 2 GB) tests stale-ready claim.
  var h1Status: str       // "running" | "done" | "expired"
  var h2Status: str       // "queued" | "ready" | "claimed" | "done"
  var h2Owner: str        // "none" | "W1" | "W2"
  var h2Lease: int        // 0 = none, >= 2 = active lease
  var lightCount: int     // number of active low-priority backfill tasks (1 slot, 3 GB each)
  var nodeHealthy: bool   // true = online/idle, false = hot/offline (effective max slots = 0)
  var rStatus: str        // "queued" | "ready" | "claimed" | "done"
  var rOwner: str         // "none" | "W1" | "W2"

  // --- Sub-protocol B: ActionBus (two concurrent spokes S1, S2 + Dispatch caller) ---
  var jInQueue: bool
  var jInflight: bool
  var jClaimedBy: str     // "none" | "S1" | "S2"
  var jDone: bool
  var jOutcome: str       // "pending" | "ok" | "timeout"
  var jSpokeAck: str      // "none" | "ok" | "err"
  var jExecCount: int

  pure def usedSlots(h1: str, h2: str, lc: int, rs: str): int =
    (if (h1 == "running") 2 else 0)
    + (if (h2 == "ready" or h2 == "claimed") 2 else 0)
    + lc
    + (if (rs == "ready" or rs == "claimed") 1 else 0)

  pure def usedMem(h1: str, h2: str, lc: int, rs: str): int =
    (if (h1 == "running") 6 else 0)
    + (if (h2 == "ready" or h2 == "claimed") 8 else 0)
    + lc * 3
    + (if (rs == "ready" or rs == "claimed") 2 else 0)

  action init = all {
    h1Status' = "running",
    h2Status' = "queued",
    h2Owner' = "none",
    h2Lease' = 0,
    lightCount' = 0,
    nodeHealthy' = true,
    rStatus' = "queued",
    rOwner' = "none",
    jInQueue' = true,
    jInflight' = true,
    jClaimedBy' = "none",
    jDone' = false,
    jOutcome' = "pending",
    jSpokeAck' = "none",
    jExecCount' = 0,
  }

  // v1 BUG 1 (compute_scheduler.go:promoteQueueLocked): blind backfill ignores high-priority waiter H2's 8 GB need!
  action admitLightBlindV1 = all {
    nodeHealthy,
    usedSlots(h1Status, h2Status, lightCount, rStatus) + 1 <= MAX_SLOTS,
    usedMem(h1Status, h2Status, lightCount, rStatus) + 3 <= MAX_MEM,
    lightCount' = lightCount + 1,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action exitH1 = all {
    h1Status == "running",
    h1Status' = "done",
    h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    lightCount' = lightCount, nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  // Promote R to "ready" while node is healthy
  action promoteR = all {
    nodeHealthy,
    rStatus == "queued",
    usedSlots(h1Status, h2Status, lightCount, rStatus) + 1 <= MAX_SLOTS,
    usedMem(h1Status, h2Status, lightCount, rStatus) + 2 <= MAX_MEM,
    rStatus' = "ready",
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    lightCount' = lightCount, nodeHealthy' = nodeHealthy, rOwner' = rOwner,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  // Node flips hot/offline while R is reserved ("ready")
  action nodeGoesHot = all {
    nodeHealthy,
    rStatus == "ready",
    nodeHealthy' = false,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    lightCount' = lightCount, rStatus' = rStatus, rOwner' = rOwner,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  // v1 BUG 2 (compute_scheduler_ops.go:Claim): blindly accepts "ready" task without re-checking node health!
  action claimRBlindV1(w: str): bool = all {
    rStatus == "ready",
    rStatus' = "claimed",
    rOwner' = w,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    lightCount' = lightCount, nodeHealthy' = nodeHealthy,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  // v1 BUG 3 (actionbus.go:Complete): empty spokeID matches unclaimed job (claimedBy == "") and leaves it in queue!
  action busCompleteUnclaimedV1 = all {
    jInflight,
    jClaimedBy == "none",
    jDone' = true,
    jInflight' = false,
    jOutcome' = "ok",
    jSpokeAck' = "ok",
    jInQueue' = jInQueue,   // BUG: remains true in b.queue!
    jClaimedBy' = jClaimedBy,
    jExecCount' = jExecCount,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    lightCount' = lightCount, nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner,
  }

  // Spoke polls and claims job from queue (even if already completed in v1!)
  action busPollClaim(s: str): bool = all {
    jInQueue,
    jInQueue' = false,
    jClaimedBy' = s,
    jExecCount' = jExecCount + 1,
    jInflight' = jInflight, jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    lightCount' = lightCount, nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner,
  }

  // Spoke completes claimed job
  action busCompleteClaimed(s: str): bool = all {
    jInflight,
    jClaimedBy == s,
    jDone' = true,
    jInflight' = false,
    jSpokeAck' = "ok",
    jInQueue' = jInQueue, jClaimedBy' = jClaimedBy, jOutcome' = jOutcome, jExecCount' = jExecCount,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    lightCount' = lightCount, nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner,
  }

  // v1 BUG 4 (actionbus.go:Dispatch select): timer.C can fire after Complete closed doneCh -> split-brain!
  action busDispatchTimeoutRaceV1 = all {
    jOutcome == "pending",
    jOutcome' = "timeout",
    jInflight' = false,
    jInQueue' = false,
    jClaimedBy' = jClaimedBy, jDone' = jDone, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    lightCount' = lightCount, nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner,
  }

  action step = any {
    admitLightBlindV1,
    exitH1,
    promoteR,
    nodeGoesHot,
    claimRBlindV1("W1"),
    claimRBlindV1("W2"),
    busCompleteUnclaimedV1,
    busPollClaim("S1"),
    busPollClaim("S2"),
    busCompleteClaimed("S1"),
    busCompleteClaimed("S2"),
    busDispatchTimeoutRaceV1,
  }

  // HARD INVARIANT 1: No residual-RAM starvation when H1 exits while H2 (8 GB) waits
  val invNoResidualMemStarvation =
    (h1Status != "running" and h2Status == "queued") implies (lightCount * 3 + 8 <= MAX_MEM)

  // HARD INVARIANT 2: Never claim a ready task onto an unhealthy (hot/offline) node
  val invNoClaimOnUnhealthyNode =
    not(nodeHealthy) implies (rStatus != "claimed")

  // HARD INVARIANT 3: Completed ActionBus job must never remain in queue
  val invBusNoPostCompleteQueue =
    jDone implies not(jInQueue)

  // HARD INVARIANT 4: ActionBus Dispatch and Spoke must agree on outcome (no timeout after spoke ok!)
  val invBusOutcomeAgreement =
    not(jOutcome == "timeout" and jSpokeAck == "ok")

  val invAll = all {
    invNoResidualMemStarvation,
    invNoClaimOnUnhealthyNode,
    invBusNoPostCompleteQueue,
    invBusOutcomeAgreement,
  }
}
