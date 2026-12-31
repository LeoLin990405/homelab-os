// Quint v2.0 MECHANICAL model of Homelab OS ComputeScheduler + ActionBus.
// Models >= 2 concurrent workers (W1, W2) and >= 2 concurrent spokes (S1, S2):
//   1. ComputeScheduler work-conserving backfill with residual slot/RAM reservation for high-prio H2
//      (distinguishing finite pre-arrival predecessors from post-arrival backfillers — CEGIS catch #1!)
//   2. Stale-ready reservation re-validation when node flips hot/offline (no claim on unhealthy node)
//   3. Concurrent workers W1 & W2 racing on H2 Claim / Heartbeat / Lease Expiry / Stale Reject / Complete
//   4. ActionBus claimed-only Complete (no unclaimed hijacking) + atomic Cancel/Done outcome agreement
//
// ZERO tautological flags: every action updates real protocol state; invariants inspect real state.

module compute_lease_v2 {
  pure val MAX_SLOTS = 4
  pure val MAX_MEM = 12

  // --- Sub-protocol A: ComputeScheduler (node "flash": 4 slots, 12 GB) ---
  var h1Status: str       // "running" | "done"
  var h2Status: str       // "queued" | "ready" | "claimed" | "running" | "expired" | "done"
  var h2Owner: str        // "none" | "W1" | "W2"
  var h2Lease: int        // 0 = none, 1..3 = active unique lease token
  var w1Lease: int        // lease token W1 currently believes it holds (may be stale!)
  var w2Lease: int        // lease token W2 currently believes it holds (may be stale!)
  var preLightCount: int  // light tasks admitted BEFORE H2 entered queue (finite predecessors)
  var bfLightCount: int   // light tasks admitted WHILE H2 is queued (guarded backfillers)
  var nodeHealthy: bool   // true = online/idle, false = hot/offline
  var rStatus: str        // "queued" | "ready" | "claimed"
  var rOwner: str         // "none" | "W1" | "W2"
  var rBackfill: bool     // true iff R was promoted while current H2 was queued

  // --- Sub-protocol B: ActionBus (two concurrent spokes S1, S2 + Dispatch caller) ---
  var jInQueue: bool
  var jInflight: bool
  var jClaimedBy: str     // "none" | "S1" | "S2"
  var jDone: bool
  var jOutcome: str       // "pending" | "ok" | "timeout"
  var jSpokeAck: str      // "none" | "ok" | "err"
  var jExecCount: int

  pure def freshLease(l1: int, l2: int): int =
    if (l1 != 1 and l2 != 1) 1
    else if (l1 != 2 and l2 != 2) 2
    else 3

  pure def rActive(rs: str): int =
    if (rs == "ready" or rs == "claimed") 1 else 0

  pure def h2Active(hs: str): int =
    if (hs == "ready" or hs == "claimed" or hs == "running") 1 else 0

  pure def usedSlots(h1: str, h2: str, preL: int, bfL: int, rs: str): int =
    (if (h1 == "running") 2 else 0) + h2Active(h2) * 2 + preL + bfL + rActive(rs)

  pure def usedMem(h1: str, h2: str, preL: int, bfL: int, rs: str): int =
    (if (h1 == "running") 6 else 0) + h2Active(h2) * 8 + (preL + bfL) * 2 + rActive(rs) * 2

  pure def bfSlots(bfL: int, rs: str, rbf: bool): int =
    bfL + (if (rbf and rActive(rs) == 1) 1 else 0)

  pure def bfMem(bfL: int, rs: str, rbf: bool): int =
    bfL * 2 + (if (rbf and rActive(rs) == 1) 2 else 0)

  pure def predNonH2Active(h1: str, preL: int, rs: str, rbf: bool): bool =
    h1 == "running" or preL > 0 or (rActive(rs) == 1 and not(rbf))

  action init = all {
    h1Status' = "running",
    h2Status' = "queued",
    h2Owner' = "none",
    h2Lease' = 0,
    w1Lease' = 0,
    w2Lease' = 0,
    preLightCount' = 0,
    bfLightCount' = 0,
    nodeHealthy' = true,
    rStatus' = "queued",
    rOwner' = "none",
    rBackfill' = false,
    jInQueue' = true,
    jInflight' = true,
    jClaimedBy' = "none",
    jDone' = false,
    jOutcome' = "pending",
    jSpokeAck' = "none",
    jExecCount' = 0,
  }

  // Light task arriving when H2 is NOT queued -> normal admission into preLightCount
  action admitLightNoWaiter = all {
    nodeHealthy,
    h2Status != "queued",
    usedSlots(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 1 <= MAX_SLOTS,
    usedMem(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 2 <= MAX_MEM,
    preLightCount' = preLightCount + 1,
    bfLightCount' = bfLightCount,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, nodeHealthy' = nodeHealthy,
    rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  // Light task arriving WHILE H2 is queued -> v2 backfill reservation guard!
  action admitLightBackfill = all {
    nodeHealthy,
    h2Status == "queued",
    usedSlots(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 1 <= MAX_SLOTS,
    usedMem(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 2 <= MAX_MEM,
    bfSlots(bfLightCount, rStatus, rBackfill) + 1 + 2 <= MAX_SLOTS,
    bfMem(bfLightCount, rStatus, rBackfill) + 2 + 8 <= MAX_MEM,
    bfLightCount' = bfLightCount + 1,
    preLightCount' = preLightCount,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, nodeHealthy' = nodeHealthy,
    rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action exitPreLight = all {
    preLightCount > 0,
    preLightCount' = preLightCount - 1,
    bfLightCount' = bfLightCount,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, nodeHealthy' = nodeHealthy,
    rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action exitBfLight = all {
    bfLightCount > 0,
    bfLightCount' = bfLightCount - 1,
    preLightCount' = preLightCount,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, nodeHealthy' = nodeHealthy,
    rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action exitH1 = all {
    h1Status == "running",
    h1Status' = "done",
    h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action promoteH2 = all {
    nodeHealthy,
    h2Status == "queued",
    usedSlots(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 2 <= MAX_SLOTS,
    usedMem(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 8 <= MAX_MEM,
    h2Status' = "ready",
    h1Status' = h1Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action claimH2ByW1 = all {
    nodeHealthy,
    h2Status == "ready",
    val l = freshLease(w1Lease, w2Lease)
    all {
      h2Status' = "claimed",
      h2Owner' = "W1",
      h2Lease' = l,
      w1Lease' = l,
      w2Lease' = w2Lease,
    },
    h1Status' = h1Status, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action claimH2ByW2 = all {
    nodeHealthy,
    h2Status == "ready",
    val l = freshLease(w1Lease, w2Lease)
    all {
      h2Status' = "claimed",
      h2Owner' = "W2",
      h2Lease' = l,
      w2Lease' = l,
      w1Lease' = w1Lease,
    },
    h1Status' = h1Status, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action heartbeatH2ByW1 = all {
    (h2Status == "claimed" or h2Status == "running"),
    h2Owner == "W1",
    w1Lease == h2Lease,
    h2Status' = "running",
    h1Status' = h1Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action heartbeatH2ByW2 = all {
    (h2Status == "claimed" or h2Status == "running"),
    h2Owner == "W2",
    w2Lease == h2Lease,
    h2Status' = "running",
    h1Status' = h1Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action expireH2 = all {
    (h2Status == "claimed" or h2Status == "running"),
    h2Status' = "expired",
    h2Owner' = "none",
    h2Lease' = 0,
    h1Status' = h1Status, w1Lease' = w1Lease, w2Lease' = w2Lease,
    preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action staleAttemptW1 = all {
    w1Lease > 0,
    (w1Lease != h2Lease or not(h2Status == "claimed" or h2Status == "running")),
    w1Lease' = 0,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action staleAttemptW2 = all {
    w2Lease > 0,
    (w2Lease != h2Lease or not(h2Status == "claimed" or h2Status == "running")),
    w2Lease' = 0,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action completeH2ByW1 = all {
    (h2Status == "claimed" or h2Status == "running"),
    h2Owner == "W1",
    w1Lease == h2Lease,
    h2Status' = "done",
    h2Owner' = "none",
    h2Lease' = 0,
    w1Lease' = 0,
    h1Status' = h1Status, w2Lease' = w2Lease,
    preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action completeH2ByW2 = all {
    (h2Status == "claimed" or h2Status == "running"),
    h2Owner == "W2",
    w2Lease == h2Lease,
    h2Status' = "done",
    h2Owner' = "none",
    h2Lease' = 0,
    w2Lease' = 0,
    h1Status' = h1Status, w1Lease' = w1Lease,
    preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  // Fresh H2 arrival: anything already running becomes a finite predecessor; post-arrival backfill resets to 0.
  action restartH2 = all {
    (h2Status == "done" or h2Status == "expired"),
    h2Status' = "queued",
    preLightCount' = preLightCount + bfLightCount,
    bfLightCount' = 0,
    rBackfill' = false,
    h1Status' = h1Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  // --- R task & node health transitions ---
  action promoteR = all {
    nodeHealthy,
    rStatus == "queued",
    usedSlots(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 1 <= MAX_SLOTS,
    usedMem(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 2 <= MAX_MEM,
    (if (h2Status == "queued")
      (bfSlots(bfLightCount, rStatus, rBackfill) + 1 + 2 <= MAX_SLOTS and
       bfMem(bfLightCount, rStatus, rBackfill) + 2 + 8 <= MAX_MEM)
     else true),
    rStatus' = "ready",
    rBackfill' = (h2Status == "queued"),
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rOwner' = rOwner,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action nodeGoesHot = all {
    nodeHealthy,
    rStatus == "ready",
    nodeHealthy' = false,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action requeueUnhealthyR = all {
    not(nodeHealthy),
    rStatus == "ready",
    rStatus' = "queued",
    rOwner' = "none",
    rBackfill' = false,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action nodeRecovers = all {
    not(nodeHealthy),
    rStatus != "ready",
    nodeHealthy' = true,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action claimRChecked(w: str): bool = all {
    nodeHealthy,
    rStatus == "ready",
    rStatus' = "claimed",
    rOwner' = w,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rBackfill' = rBackfill,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  action finishR = all {
    rStatus == "claimed",
    rStatus' = "queued",
    rOwner' = "none",
    rBackfill' = false,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy,
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
  }

  // --- Sub-protocol B: ActionBus v2 (two spokes S1, S2; atomic cancel/complete agreement) ---
  action busPollClaim(s: str): bool = all {
    jInQueue,
    jInflight,
    jClaimedBy == "none",
    jInQueue' = false,
    jClaimedBy' = s,
    jExecCount' = jExecCount + 1,
    jInflight' = jInflight, jDone' = jDone, jOutcome' = jOutcome, jSpokeAck' = jSpokeAck,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
  }

  action busCompleteClaimed(s: str): bool = all {
    jInflight,
    jClaimedBy == s,
    jDone' = true,
    jInflight' = false,
    jSpokeAck' = "ok",
    jInQueue' = jInQueue, jClaimedBy' = jClaimedBy, jOutcome' = jOutcome, jExecCount' = jExecCount,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
  }

  action busCompleteLate(s: str): bool = all {
    not(jInflight),
    jClaimedBy == s,
    jSpokeAck == "none",
    jSpokeAck' = "err",
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jOutcome' = jOutcome, jExecCount' = jExecCount,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
  }

  action busDispatchObserveDone = all {
    jOutcome == "pending",
    jDone,
    jOutcome' = "ok",
    jInQueue' = jInQueue, jInflight' = jInflight, jClaimedBy' = jClaimedBy,
    jDone' = jDone, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
  }

  action busDispatchTimeoutAtomic = all {
    jOutcome == "pending",
    if (jInflight) all {
      jInflight' = false,
      jInQueue' = false,
      jOutcome' = "timeout",
    } else all {
      jInflight' = jInflight,
      jInQueue' = jInQueue,
      jOutcome' = if (jDone) "ok" else "timeout",
    },
    jClaimedBy' = jClaimedBy, jDone' = jDone, jSpokeAck' = jSpokeAck, jExecCount' = jExecCount,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
  }

  action busResetJob = all {
    jOutcome != "pending",
    not(jInQueue),
    not(jInflight),
    jInQueue' = true,
    jInflight' = true,
    jClaimedBy' = "none",
    jDone' = false,
    jOutcome' = "pending",
    jSpokeAck' = "none",
    jExecCount' = 0,
    h1Status' = h1Status, h2Status' = h2Status, h2Owner' = h2Owner, h2Lease' = h2Lease,
    w1Lease' = w1Lease, w2Lease' = w2Lease, preLightCount' = preLightCount, bfLightCount' = bfLightCount,
    nodeHealthy' = nodeHealthy, rStatus' = rStatus, rOwner' = rOwner, rBackfill' = rBackfill,
  }

  action step = any {
    admitLightNoWaiter, admitLightBackfill, exitPreLight, exitBfLight, exitH1, promoteH2,
    claimH2ByW1, claimH2ByW2, heartbeatH2ByW1, heartbeatH2ByW2,
    expireH2, staleAttemptW1, staleAttemptW2,
    completeH2ByW1, completeH2ByW2, restartH2,
    promoteR, nodeGoesHot, requeueUnhealthyR, nodeRecovers,
    claimRChecked("W1"), claimRChecked("W2"), finishR,
    busPollClaim("S1"), busPollClaim("S2"),
    busCompleteClaimed("S1"), busCompleteClaimed("S2"),
    busCompleteLate("S1"), busCompleteLate("S2"),
    busDispatchObserveDone, busDispatchTimeoutAtomic, busResetJob,
  }

  // --- HARD INVARIANTS ---
  val invSlotAndMemBudget =
    usedSlots(h1Status, h2Status, preLightCount, bfLightCount, rStatus) <= MAX_SLOTS and
    usedMem(h1Status, h2Status, preLightCount, bfLightCount, rStatus) <= MAX_MEM

  // Once all finite pre-arrival predecessors drain, queued H2 ALWAYS fits immediately despite backfill!
  val invNoResidualMemStarvation =
    (not(predNonH2Active(h1Status, preLightCount, rStatus, rBackfill)) and h2Status == "queued") implies
      (usedMem(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 8 <= MAX_MEM and
       usedSlots(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 2 <= MAX_SLOTS)

  val invNoClaimOnUnhealthyNode =
    not(nodeHealthy) implies (rStatus != "claimed")

  val invLeaseMutualExclusion =
    (h2Status == "claimed" or h2Status == "running") implies (
      h2Lease > 0 and (
        (h2Owner == "W1" and w1Lease == h2Lease and w2Lease != h2Lease) or
        (h2Owner == "W2" and w2Lease == h2Lease and w1Lease != h2Lease)
      )
    )

  val invBusNoPostCompleteQueue = jDone implies not(jInQueue)
  val invBusAtMostOnceExec = jExecCount <= 1
  val invBusOutcomeAgreement =
    not(jOutcome == "timeout" and jSpokeAck == "ok") and
    not(jOutcome == "ok" and jSpokeAck == "err")

  val invAll = all {
    invSlotAndMemBudget,
    invNoResidualMemStarvation,
    invNoClaimOnUnhealthyNode,
    invLeaseMutualExclusion,
    invBusNoPostCompleteQueue,
    invBusAtMostOnceExec,
    invBusOutcomeAgreement,
  }
}
