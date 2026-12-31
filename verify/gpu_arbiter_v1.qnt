// Quint v1.0 BUG WITNESS (expect_fail in vf.json) of gpu-arbiter.mjs:
// Models BOTH:
//   1. Two concurrent stale-lock breakers B and C performing TOCTOU (lstat -> unlink -> open)
//   2. Repeated light-job backfill starving high-priority heavy waiter H2 after H1 exits!

module gpu_arbiter_v1 {
  pure val MAX_VRAM = 32
  pure val MAX_HEAVY = 1

  // Work-conserving residual-VRAM starvation state
  var h1Running: bool
  var h2Waiting: bool
  var h2Admitted: bool
  var lightVram: int          // residual VRAM from low-priority light jobs (each 2G)

  // Two-breaker TOCTOU lock state (A holds stale lock ino=1; B & C both observe stale!)
  var nextIno: int
  var lockIno: int            // 0 = absent
  var csHolders: Set[str]
  var bSawStale: bool
  var cSawStale: bool

  action init = all {
    h1Running' = true,
    h2Waiting' = true,
    h2Admitted' = false,
    lightVram' = 0,
    nextIno' = 2,
    lockIno' = 1,
    csHolders' = Set(),
    bSawStale' = false,
    cSawStale' = false,
  }

  // v1.0/v2.0 blind backfill: admits 2G light jobs without reserving H2's 26G headroom!
  action admitLightBlind = all {
    not(h2Admitted),
    (if (h1Running) 18 else 0) + lightVram + 2 <= MAX_VRAM,
    lightVram' = lightVram + 2,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted,
    nextIno' = nextIno, lockIno' = lockIno, csHolders' = csHolders,
    bSawStale' = bSawStale, cSawStale' = cSawStale,
  }

  action exitH1 = all {
    h1Running,
    h1Running' = false,
    h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
    nextIno' = nextIno, lockIno' = lockIno, csHolders' = csHolders,
    bSawStale' = bSawStale, cSawStale' = cSawStale,
  }

  // B and C both observe A's stale lock (ino=1)
  action observeStaleB = all {
    lockIno == 1, not(bSawStale),
    bSawStale' = true,
    cSawStale' = cSawStale, nextIno' = nextIno, lockIno' = lockIno, csHolders' = csHolders,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
  }

  action observeStaleC = all {
    lockIno == 1, not(cSawStale),
    cSawStale' = true,
    bSawStale' = bSawStale, nextIno' = nextIno, lockIno' = lockIno, csHolders' = csHolders,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
  }

  // B unlinks stale lock and acquires fresh lock (ino=2)
  action breakAndAcquireB = all {
    bSawStale,
    not(csHolders.contains("B")),
    lockIno' = nextIno,
    nextIno' = nextIno + 1,
    csHolders' = csHolders.union(Set("B")),
    bSawStale' = false,
    cSawStale' = cSawStale,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
  }

  // C blindly unlinks lockPath (deleting B's fresh ino=2!) and acquires ino=3 while B is in CS!
  action blindBreakAndAcquireC = all {
    cSawStale,
    not(csHolders.contains("C")),
    lockIno' = nextIno,
    nextIno' = nextIno + 1,
    csHolders' = csHolders.union(Set("C")),
    cSawStale' = false,
    bSawStale' = bSawStale,
    h1Running' = h1Running, h2Waiting' = h2Waiting, h2Admitted' = h2Admitted, lightVram' = lightVram,
  }

  action step = any {
    admitLightBlind,
    exitH1,
    observeStaleB,
    observeStaleC,
    breakAndAcquireB,
    blindBreakAndAcquireC,
  }

  // HARD INVARIANT 1: When H1 exits, H2 (26G) MUST fit immediately (no residual-VRAM starvation!)
  val invNoResidualVramStarvation = (not(h1Running) and h2Waiting) implies (lightVram + 26 <= MAX_VRAM)
  // HARD INVARIANT 2: Concurrent breakers B & C MUST NEVER both hold CS simultaneously!
  val invTwoBreakerMutualExclusion = csHolders.size() <= 1
}
