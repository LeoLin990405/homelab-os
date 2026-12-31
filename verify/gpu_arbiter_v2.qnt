// Quint v2.0 model of gpu-arbiter.mjs v3.0:
// Models BOTH:
//   1. Two concurrent stale-lock breakers (B & C) serialized by atomic breakLock + inode re-check
//   2. Repeated light-job arrivals + H1 exit with residual-VRAM headroom reservation for H2!

module gpu_arbiter_v2 {
  pure val MAX_VRAM = 32

  var h1Running: bool
  var h2Waiting: bool
  var h2Admitted: bool
  var lightVram: int

  // Multi-actor TOCTOU-free lock state
  var nextIno: int
  var lockIno: int            // 0 = absent, 1 = A's stale lock, >=2 = fresh lock
  var breakLockOwner: str     // "none" | "B" | "C"
  var csHolders: Set[str]
  var bObservedIno: int
  var cObservedIno: int

  action init = all {
    h1Running' = true,
    h2Waiting' = true,
    h2Admitted' = false,
    lightVram' = 0,
    nextIno' = 2,
    lockIno' = 1,
    breakLockOwner' = "none",
    csHolders' = Set(),
    bObservedIno' = 0,
    cObservedIno' = 0,
  }

  // v3.0 starvation-free backfill: reserves H2's 26G residual headroom (lightVram + 2 + 26 <= 32)
  action admitLightReserved = all {
    not(h2Admitted),
    (if (h1Running) 18 else 0) + lightVram + 2 <= MAX_VRAM,
    (if (h2Waiting) lightVram + 2 + 26 <= MAX_VRAM else true),
    lightVram' = lightVram + 2,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted,
    nextIno' = nextIno, lockIno' = lockIno, breakLockOwner' = breakLockOwner,
    csHolders' = csHolders, bObservedIno' = bObservedIno, cObservedIno' = cObservedIno,
  }

  action exitLight = all {
    lightVram >= 2,
    lightVram' = lightVram - 2,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted,
    nextIno' = nextIno, lockIno' = lockIno, breakLockOwner' = breakLockOwner,
    csHolders' = csHolders, bObservedIno' = bObservedIno, cObservedIno' = cObservedIno,
  }

  action exitH1 = all {
    h1Running,
    h1Running' = false,
    h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
    nextIno' = nextIno, lockIno' = lockIno, breakLockOwner' = breakLockOwner,
    csHolders' = csHolders, bObservedIno' = bObservedIno, cObservedIno' = cObservedIno,
  }

  action admitH2 = all {
    not(h1Running),
    h2Waiting,
    lightVram + 26 <= MAX_VRAM,
    h2Waiting' = false,
    h2Admitted' = true,
    h1Running' = h1Running, lightVram' = lightVram,
    nextIno' = nextIno, lockIno' = lockIno, breakLockOwner' = breakLockOwner,
    csHolders' = csHolders, bObservedIno' = bObservedIno, cObservedIno' = cObservedIno,
  }

  action observeStaleB = all {
    lockIno == 1, bObservedIno == 0,
    bObservedIno' = lockIno,
    cObservedIno' = cObservedIno, nextIno' = nextIno, lockIno' = lockIno,
    breakLockOwner' = breakLockOwner, csHolders' = csHolders,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
  }

  action observeStaleC = all {
    lockIno == 1, cObservedIno == 0,
    cObservedIno' = lockIno,
    bObservedIno' = bObservedIno, nextIno' = nextIno, lockIno' = lockIno,
    breakLockOwner' = breakLockOwner, csHolders' = csHolders,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
  }

  // Two-phase atomic breaker lock: only unlinks lockIno if lockIno == observedIno!
  action tryBreakB = all {
    bObservedIno > 0,
    breakLockOwner == "none",
    lockIno' = if (lockIno == bObservedIno) 0 else lockIno,
    bObservedIno' = 0,
    breakLockOwner' = "none",
    cObservedIno' = cObservedIno, nextIno' = nextIno, csHolders' = csHolders,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
  }

  action tryBreakC = all {
    cObservedIno > 0,
    breakLockOwner == "none",
    lockIno' = if (lockIno == cObservedIno) 0 else lockIno,
    cObservedIno' = 0,
    breakLockOwner' = "none",
    bObservedIno' = bObservedIno, nextIno' = nextIno, csHolders' = csHolders,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
  }

  action acquireLockB = all {
    lockIno == 0, not(csHolders.contains("B")),
    lockIno' = nextIno,
    nextIno' = nextIno + 1,
    csHolders' = csHolders.union(Set("B")),
    breakLockOwner' = breakLockOwner, bObservedIno' = bObservedIno, cObservedIno' = cObservedIno,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
  }

  action releaseLockB = all {
    csHolders.contains("B"),
    lockIno' = 0,
    csHolders' = csHolders.exclude(Set("B")),
    nextIno' = nextIno, breakLockOwner' = breakLockOwner, bObservedIno' = bObservedIno, cObservedIno' = cObservedIno,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
  }

  action acquireLockC = all {
    lockIno == 0, not(csHolders.contains("C")),
    lockIno' = nextIno,
    nextIno' = nextIno + 1,
    csHolders' = csHolders.union(Set("C")),
    breakLockOwner' = breakLockOwner, bObservedIno' = bObservedIno, cObservedIno' = cObservedIno,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
  }

  action releaseLockC = all {
    csHolders.contains("C"),
    lockIno' = 0,
    csHolders' = csHolders.exclude(Set("C")),
    nextIno' = nextIno, breakLockOwner' = breakLockOwner, bObservedIno' = bObservedIno, cObservedIno' = cObservedIno,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
  }

  action step = any {
    admitLightReserved, exitLight, exitH1, admitH2,
    observeStaleB, observeStaleC, tryBreakB, tryBreakC,
    acquireLockB, releaseLockB, acquireLockC, releaseLockC,
  }

  val invNoResidualVramStarvation = (not(h1Running) and h2Waiting) implies (lightVram + 26 <= MAX_VRAM)
  val invTwoBreakerMutualExclusion = csHolders.size() <= 1
  val invVramWithinBudget = ((if (h1Running) 18 else 0) + (if (h2Admitted) 26 else 0) + lightVram) <= MAX_VRAM
}
