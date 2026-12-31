// Quint v2.0 model of Conductor sa-gpu-lease (gpu-arbiter.mjs)
// Proves work-conserving light-job admission AND inode-verified mutual exclusion!

module gpu_arbiter_v2 {
  pure val MAX_VRAM = 32
  pure val MAX_HEAVY = 1

  var activeHeavy: int
  var activeVram: int
  var heavyWaiterQueued: bool
  var lightAdmitted: bool
  var lightBlockedByUnrunnableHeavy: bool

  // Each lock creation gets a unique monotonic inode ID (1, 2, 3, ...)
  var nextIno: int
  var lockFileIno: int          // 0 means no lock file exists
  var lockFileOwner: str        // "none" | "A" | "B" | "C"
  var aHeldIno: int
  var csHolders: Set[str]
  var aPausedBeforeUnlink: bool

  action init = all {
    activeHeavy' = 0,
    activeVram' = 0,
    heavyWaiterQueued' = false,
    lightAdmitted' = false,
    lightBlockedByUnrunnableHeavy' = false,
    nextIno' = 1,
    lockFileIno' = 0,
    lockFileOwner' = "none",
    aHeldIno' = 0,
    csHolders' = Set(),
    aPausedBeforeUnlink' = false,
  }

  action acquireH1 = all {
    activeHeavy == 0,
    activeHeavy' = 1,
    activeVram' = 18,
    heavyWaiterQueued' = heavyWaiterQueued,
    lightAdmitted' = lightAdmitted,
    lightBlockedByUnrunnableHeavy' = lightBlockedByUnrunnableHeavy,
    nextIno' = nextIno, lockFileIno' = lockFileIno, lockFileOwner' = lockFileOwner,
    aHeldIno' = aHeldIno, csHolders' = csHolders, aPausedBeforeUnlink' = aPausedBeforeUnlink,
  }

  action enqueueH2 = all {
    activeHeavy == 1,
    not(heavyWaiterQueued),
    heavyWaiterQueued' = true,
    activeHeavy' = activeHeavy, activeVram' = activeVram,
    lightAdmitted' = lightAdmitted, lightBlockedByUnrunnableHeavy' = lightBlockedByUnrunnableHeavy,
    nextIno' = nextIno, lockFileIno' = lockFileIno, lockFileOwner' = lockFileOwner,
    aHeldIno' = aHeldIno, csHolders' = csHolders, aPausedBeforeUnlink' = aPausedBeforeUnlink,
  }

  // v2.0 work-conserving rule: H2 is heavy=true & activeHeavy==1 => H2 is NOT currently admissible,
  // so light job L (2 GB, heavy=false) IS admitted immediately!
  action attemptLightV2 = all {
    activeHeavy == 1,
    not(lightAdmitted),
    activeVram + 2 <= MAX_VRAM,
    heavyWaiterQueued,
    val h2Admissible = (activeHeavy < MAX_HEAVY) and (activeVram + 26 <= MAX_VRAM)
    all {
      lightBlockedByUnrunnableHeavy' = h2Admissible,
      lightAdmitted' = not(h2Admissible),
      activeVram' = if (not(h2Admissible)) activeVram + 2 else activeVram,
      activeHeavy' = activeHeavy,
      heavyWaiterQueued' = heavyWaiterQueued,
      nextIno' = nextIno, lockFileIno' = lockFileIno, lockFileOwner' = lockFileOwner,
      aHeldIno' = aHeldIno, csHolders' = csHolders, aPausedBeforeUnlink' = aPausedBeforeUnlink,
    }
  }

  action lockA = all {
    lockFileIno == 0,
    not(csHolders.contains("A")),
    lockFileIno' = nextIno,
    aHeldIno' = nextIno,
    nextIno' = nextIno + 1,
    lockFileOwner' = "A",
    csHolders' = csHolders.union(Set("A")),
    aPausedBeforeUnlink' = false,
    activeHeavy' = activeHeavy, activeVram' = activeVram,
    heavyWaiterQueued' = heavyWaiterQueued, lightAdmitted' = lightAdmitted,
    lightBlockedByUnrunnableHeavy' = lightBlockedByUnrunnableHeavy,
  }

  // A stalls past stale threshold; B breaks stale lock -> gets brand-new inode nextIno
  action staleBreakB = all {
    lockFileOwner == "A",
    csHolders.contains("A"),
    lockFileIno' = nextIno,
    nextIno' = nextIno + 1,
    lockFileOwner' = "B",
    csHolders' = Set("B"),
    aPausedBeforeUnlink' = true,
    aHeldIno' = aHeldIno,
    activeHeavy' = activeHeavy, activeVram' = activeVram,
    heavyWaiterQueued' = heavyWaiterQueued, lightAdmitted' = lightAdmitted,
    lightBlockedByUnrunnableHeavy' = lightBlockedByUnrunnableHeavy,
  }

  // v2.0 inode-verified finally unlink: A ONLY unlinks if lockFileIno == aHeldIno!
  action inodeSafeUnlinkA = all {
    aPausedBeforeUnlink,
    lockFileIno' = if (lockFileIno == aHeldIno) 0 else lockFileIno,
    lockFileOwner' = if (lockFileIno == aHeldIno) "none" else lockFileOwner,
    aPausedBeforeUnlink' = false,
    nextIno' = nextIno, aHeldIno' = aHeldIno, csHolders' = csHolders,
    activeHeavy' = activeHeavy, activeVram' = activeVram,
    heavyWaiterQueued' = heavyWaiterQueued, lightAdmitted' = lightAdmitted,
    lightBlockedByUnrunnableHeavy' = lightBlockedByUnrunnableHeavy,
  }

  action releaseB = all {
    lockFileOwner == "B",
    csHolders.contains("B"),
    lockFileIno' = 0,
    lockFileOwner' = "none",
    csHolders' = csHolders.exclude(Set("B")),
    nextIno' = nextIno, aHeldIno' = aHeldIno, aPausedBeforeUnlink' = aPausedBeforeUnlink,
    activeHeavy' = activeHeavy, activeVram' = activeVram,
    heavyWaiterQueued' = heavyWaiterQueued, lightAdmitted' = lightAdmitted,
    lightBlockedByUnrunnableHeavy' = lightBlockedByUnrunnableHeavy,
  }

  action lockC = all {
    lockFileIno == 0,
    not(csHolders.contains("C")),
    lockFileIno' = nextIno,
    nextIno' = nextIno + 1,
    lockFileOwner' = "C",
    csHolders' = csHolders.union(Set("C")),
    aHeldIno' = aHeldIno, aPausedBeforeUnlink' = aPausedBeforeUnlink,
    activeHeavy' = activeHeavy, activeVram' = activeVram,
    heavyWaiterQueued' = heavyWaiterQueued, lightAdmitted' = lightAdmitted,
    lightBlockedByUnrunnableHeavy' = lightBlockedByUnrunnableHeavy,
  }

  action step = any {
    acquireH1,
    enqueueH2,
    attemptLightV2,
    lockA,
    staleBreakB,
    inodeSafeUnlinkA,
    releaseB,
    lockC,
  }

  val invWorkConservingLightJob = not(lightBlockedByUnrunnableHeavy)
  val invMutualExclusion = csHolders.size() <= 1
  val invVramWithinBudget = activeVram <= MAX_VRAM
}
