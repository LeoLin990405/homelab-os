---- MODULE GpuArbiterV2 ----
EXTENDS Integers, FiniteSets

VARIABLES activeHeavy, activeVram, heavyWaiterQueued, lightAdmitted,
          nextIno, lockFileIno, lockFileOwner, aHeldIno, csHolders, aPausedBeforeUnlink

MAX_VRAM == 32
MAX_HEAVY == 1

Init ==
    /\ activeHeavy = 0
    /\ activeVram = 0
    /\ heavyWaiterQueued = FALSE
    /\ lightAdmitted = FALSE
    /\ nextIno = 1
    /\ lockFileIno = 0
    /\ lockFileOwner = "none"
    /\ aHeldIno = 0
    /\ csHolders = {}
    /\ aPausedBeforeUnlink = FALSE

AcquireH1 ==
    /\ activeHeavy = 0
    /\ activeHeavy' = 1
    /\ activeVram' = 18
    /\ UNCHANGED <<heavyWaiterQueued, lightAdmitted, nextIno, lockFileIno, lockFileOwner, aHeldIno, csHolders, aPausedBeforeUnlink>>

EnqueueH2 ==
    /\ activeHeavy = 1
    /\ ~heavyWaiterQueued
    /\ heavyWaiterQueued' = TRUE
    /\ UNCHANGED <<activeHeavy, activeVram, lightAdmitted, nextIno, lockFileIno, lockFileOwner, aHeldIno, csHolders, aPausedBeforeUnlink>>

AdmitLightV2 ==
    /\ activeHeavy = 1
    /\ ~lightAdmitted
    /\ activeVram + 2 <= MAX_VRAM
    /\ heavyWaiterQueued
    /\ lightAdmitted' = TRUE
    /\ activeVram' = activeVram + 2
    /\ UNCHANGED <<activeHeavy, heavyWaiterQueued, nextIno, lockFileIno, lockFileOwner, aHeldIno, csHolders, aPausedBeforeUnlink>>

LockA ==
    /\ lockFileIno = 0
    /\ nextIno <= 5
    /\ "A" \notin csHolders
    /\ lockFileIno' = nextIno
    /\ aHeldIno' = nextIno
    /\ nextIno' = nextIno + 1
    /\ lockFileOwner' = "A"
    /\ csHolders' = csHolders \cup {"A"}
    /\ aPausedBeforeUnlink' = FALSE
    /\ UNCHANGED <<activeHeavy, activeVram, heavyWaiterQueued, lightAdmitted>>

StaleBreakB ==
    /\ lockFileOwner = "A"
    /\ "A" \in csHolders
    /\ nextIno <= 5
    /\ lockFileIno' = nextIno
    /\ nextIno' = nextIno + 1
    /\ lockFileOwner' = "B"
    /\ csHolders' = {"B"}
    /\ aPausedBeforeUnlink' = TRUE
    /\ UNCHANGED <<activeHeavy, activeVram, heavyWaiterQueued, lightAdmitted, aHeldIno>>

InodeSafeUnlinkA ==
    /\ aPausedBeforeUnlink
    /\ lockFileIno' = IF lockFileIno = aHeldIno THEN 0 ELSE lockFileIno
    /\ lockFileOwner' = IF lockFileIno = aHeldIno THEN "none" ELSE lockFileOwner
    /\ aPausedBeforeUnlink' = FALSE
    /\ UNCHANGED <<activeHeavy, activeVram, heavyWaiterQueued, lightAdmitted, nextIno, aHeldIno, csHolders>>

ReleaseA ==
    /\ lockFileOwner = "A"
    /\ "A" \in csHolders
    /\ lockFileIno' = 0
    /\ lockFileOwner' = "none"
    /\ csHolders' = csHolders \ {"A"}
    /\ UNCHANGED <<activeHeavy, activeVram, heavyWaiterQueued, lightAdmitted, nextIno, aHeldIno, aPausedBeforeUnlink>>

ReleaseB ==
    /\ lockFileOwner = "B"
    /\ "B" \in csHolders
    /\ lockFileIno' = 0
    /\ lockFileOwner' = "none"
    /\ csHolders' = csHolders \ {"B"}
    /\ UNCHANGED <<activeHeavy, activeVram, heavyWaiterQueued, lightAdmitted, nextIno, aHeldIno, aPausedBeforeUnlink>>

ReleaseC ==
    /\ lockFileOwner = "C"
    /\ "C" \in csHolders
    /\ lockFileIno' = 0
    /\ lockFileOwner' = "none"
    /\ csHolders' = csHolders \ {"C"}
    /\ UNCHANGED <<activeHeavy, activeVram, heavyWaiterQueued, lightAdmitted, nextIno, aHeldIno, aPausedBeforeUnlink>>

LockC ==
    /\ lockFileIno = 0
    /\ nextIno <= 5
    /\ "C" \notin csHolders
    /\ lockFileIno' = nextIno
    /\ nextIno' = nextIno + 1
    /\ lockFileOwner' = "C"
    /\ csHolders' = csHolders \cup {"C"}
    /\ UNCHANGED <<activeHeavy, activeVram, heavyWaiterQueued, lightAdmitted, aHeldIno, aPausedBeforeUnlink>>

Next ==
    \/ AcquireH1 \/ EnqueueH2 \/ AdmitLightV2
    \/ LockA \/ ReleaseA \/ StaleBreakB \/ InodeSafeUnlinkA \/ ReleaseB \/ LockC \/ ReleaseC

Spec == Init /\ [][Next]_<<activeHeavy, activeVram, heavyWaiterQueued, lightAdmitted, nextIno, lockFileIno, lockFileOwner, aHeldIno, csHolders, aPausedBeforeUnlink>>

InvMutualExclusion == Cardinality(csHolders) <= 1
InvVramWithinBudget == activeVram <= MAX_VRAM

====
