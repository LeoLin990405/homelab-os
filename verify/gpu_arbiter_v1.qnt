// Quint v1.0 model of Conductor sa-gpu-lease (gpu-arbiter.mjs)
// Falsifies 2 real production flaws:
//   1. invWorkConservingLightJob: a light embed job (2 GB, heavy=false) must NOT be starved by
//      a heavy waiter (26 GB, heavy=true) that cannot run anyway while activeHeavy == 1!
//   2. invNoStaleLockDoubleHold: breaking a stale lock must NOT let the slow original holder
//      unlink the new holder's active lock and break mutual exclusion!

module gpu_arbiter_v1 {
  pure val MAX_VRAM = 32
  pure val MAX_HEAVY = 1

  // State for scheduling work-conservation check
  var activeHeavy: int        // 0 or 1
  var activeVram: int         // 0..32
  var heavyWaiterQueued: bool // priority=80, heavy=true, vram=26 waiting
  var lightAdmitted: bool     // priority=50, heavy=false, vram=2 admitted while heavy holds 18GB
  var lightBlockedByUnrunnableHeavy: bool

  // State for withDirLock stale-break mutual exclusion check
  // lockOwner: "none" | "A" | "B" | "C"
  // csHolders: set of processes currently inside critical section
  var lockFileOwner: str
  var csHolders: Set[str]
  var aPausedBeforeUnlink: bool

  action init = all {
    activeHeavy' = 0,
    activeVram' = 0,
    heavyWaiterQueued' = false,
    lightAdmitted' = false,
    lightBlockedByUnrunnableHeavy' = false,
    lockFileOwner' = "none",
    csHolders' = Set(),
    aPausedBeforeUnlink' = false,
  }

  // Heavy job H1 (18 GB) acquires the single heavy slot
  action acquireH1 = all {
    activeHeavy == 0,
    activeHeavy' = 1,
    activeVram' = 18,
    heavyWaiterQueued' = heavyWaiterQueued,
    lightAdmitted' = lightAdmitted,
    lightBlockedByUnrunnableHeavy' = lightBlockedByUnrunnableHeavy,
    lockFileOwner' = lockFileOwner,
    csHolders' = csHolders,
    aPausedBeforeUnlink' = aPausedBeforeUnlink,
  }

  // Heavy job H2 (26 GB, priority 80) enters queue while H1 holds slot
  action enqueueH2 = all {
    activeHeavy == 1,
    not(heavyWaiterQueued),
    heavyWaiterQueued' = true,
    activeHeavy' = activeHeavy,
    activeVram' = activeVram,
    lightAdmitted' = lightAdmitted,
    lightBlockedByUnrunnableHeavy' = lightBlockedByUnrunnableHeavy,
    lockFileOwner' = lockFileOwner,
    csHolders' = csHolders,
    aPausedBeforeUnlink' = aPausedBeforeUnlink,
  }

  // Light job L (2 GB, heavy=false, priority 50) attempts admission under v1.0 rule:
  // v1.0 checks `hasHigherWaiter = liveWaiters.some(w => w.priority > 50)` blindly!
  action attemptLightV1 = all {
    activeHeavy == 1,
    activeVram + 2 <= MAX_VRAM,
    heavyWaiterQueued,
    // v1.0 blocks L because H2 has priority 80 > 50 even though H2 cannot run!
    lightBlockedByUnrunnableHeavy' = true,
    lightAdmitted' = false,
    activeHeavy' = activeHeavy,
    activeVram' = activeVram,
    heavyWaiterQueued' = heavyWaiterQueued,
    lockFileOwner' = lockFileOwner,
    csHolders' = csHolders,
    aPausedBeforeUnlink' = aPausedBeforeUnlink,
  }

  // Lock race in v1.0 withDirLock:
  // 1) A acquires lock
  action lockA = all {
    lockFileOwner == "none",
    lockFileOwner' = "A",
    csHolders' = csHolders.union(Set("A")),
    aPausedBeforeUnlink' = false,
    activeHeavy' = activeHeavy, activeVram' = activeVram,
    heavyWaiterQueued' = heavyWaiterQueued, lightAdmitted' = lightAdmitted,
    lightBlockedByUnrunnableHeavy' = lightBlockedByUnrunnableHeavy,
  }

  // 2) A stalls >5s (finishes CS, about to run finally unlink); B breaks stale lock & enters CS
  action staleBreakB = all {
    lockFileOwner == "A",
    csHolders.contains("A"),
    lockFileOwner' = "B",
    csHolders' = Set("B"),
    aPausedBeforeUnlink' = true,
    activeHeavy' = activeHeavy, activeVram' = activeVram,
    heavyWaiterQueued' = heavyWaiterQueued, lightAdmitted' = lightAdmitted,
    lightBlockedByUnrunnableHeavy' = lightBlockedByUnrunnableHeavy,
  }

  // 3) A wakes up and runs v1.0 `finally { fs.unlinkSync(lockPath) }` WITHOUT inode check -> deletes B's lock!
  action blindUnlinkA = all {
    aPausedBeforeUnlink,
    lockFileOwner' = "none",
    aPausedBeforeUnlink' = false,
    csHolders' = csHolders,
    activeHeavy' = activeHeavy, activeVram' = activeVram,
    heavyWaiterQueued' = heavyWaiterQueued, lightAdmitted' = lightAdmitted,
    lightBlockedByUnrunnableHeavy' = lightBlockedByUnrunnableHeavy,
  }

  // 4) C sees no lock file and enters CS while B is still inside!
  action lockC = all {
    lockFileOwner == "none",
    not(csHolders.contains("C")),
    lockFileOwner' = "C",
    csHolders' = csHolders.union(Set("C")),
    aPausedBeforeUnlink' = aPausedBeforeUnlink,
    activeHeavy' = activeHeavy, activeVram' = activeVram,
    heavyWaiterQueued' = heavyWaiterQueued, lightAdmitted' = lightAdmitted,
    lightBlockedByUnrunnableHeavy' = lightBlockedByUnrunnableHeavy,
  }

  action step = any {
    acquireH1,
    enqueueH2,
    attemptLightV1,
    lockA,
    staleBreakB,
    blindUnlinkA,
    lockC,
  }

  val invWorkConservingLightJob = not(lightBlockedByUnrunnableHeavy)
  val invMutualExclusion = csHolders.size() <= 1
}
