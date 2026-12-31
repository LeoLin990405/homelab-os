---- MODULE GpuArbiterV2 ----
\* Exhaustive TLA+ model of gpu-arbiter.mjs v3.0 (NO -deadlock flag needed!).
\* Verifies:
\*   1. InvTwoBreakerMutualExclusion: even when B and C BOTH observe A's stale lock (ino=1)
\*      concurrently, atomic breakLock + inode re-check guarantees |csHolders| <= 1.
\*   2. InvNoResidualVramStarvation: repeated 2G light backfill while H1(18G) runs NEVER
\*      prevents waiting H2(26G) from fitting immediately when H1 exits.
\*   3. InvVramWithinBudget: total active VRAM never exceeds 32G.
EXTENDS Integers, FiniteSets

VARIABLES h1Running, h2Waiting, h2Admitted, lightVram,
          nextIno, lockIno, bObservedIno, cObservedIno, csHolders

MAX_VRAM == 32

Init ==
    /\ h1Running = TRUE
    /\ h2Waiting = TRUE
    /\ h2Admitted = FALSE
    /\ lightVram = 0
    /\ nextIno = 2
    /\ lockIno = 1
    /\ bObservedIno = 0
    /\ cObservedIno = 0
    /\ csHolders = {}

AdmitLightReserved ==
    /\ ~h2Admitted
    /\ (IF h1Running THEN 18 ELSE 0) + lightVram + 2 <= MAX_VRAM
    /\ (~h2Waiting \/ lightVram + 2 + 26 <= MAX_VRAM)
    /\ lightVram' = lightVram + 2
    /\ UNCHANGED <<h1Running, h2Waiting, h2Admitted, nextIno, lockIno, bObservedIno, cObservedIno, csHolders>>

ExitLight ==
    /\ lightVram >= 2
    /\ lightVram' = lightVram - 2
    /\ UNCHANGED <<h1Running, h2Waiting, h2Admitted, nextIno, lockIno, bObservedIno, cObservedIno, csHolders>>

ExitH1 ==
    /\ h1Running
    /\ h1Running' = FALSE
    /\ UNCHANGED <<h2Waiting, h2Admitted, lightVram, nextIno, lockIno, bObservedIno, cObservedIno, csHolders>>

AdmitH2 ==
    /\ ~h1Running /\ h2Waiting /\ lightVram + 26 <= MAX_VRAM
    /\ h2Waiting' = FALSE
    /\ h2Admitted' = TRUE
    /\ UNCHANGED <<h1Running, lightVram, nextIno, lockIno, bObservedIno, cObservedIno, csHolders>>

ExitH2AndRestart ==
    /\ h2Admitted
    /\ h2Admitted' = FALSE
    /\ h1Running' = TRUE
    /\ h2Waiting' = TRUE
    /\ UNCHANGED <<lightVram, nextIno, lockIno, bObservedIno, cObservedIno, csHolders>>

ObserveStaleB ==
    /\ lockIno = 1 /\ bObservedIno = 0
    /\ bObservedIno' = lockIno
    /\ UNCHANGED <<h1Running, h2Waiting, h2Admitted, lightVram, nextIno, lockIno, cObservedIno, csHolders>>

ObserveStaleC ==
    /\ lockIno = 1 /\ cObservedIno = 0
    /\ cObservedIno' = lockIno
    /\ UNCHANGED <<h1Running, h2Waiting, h2Admitted, lightVram, nextIno, lockIno, bObservedIno, csHolders>>

TryBreakB ==
    /\ bObservedIno > 0
    /\ lockIno' = IF lockIno = bObservedIno THEN 0 ELSE lockIno
    /\ bObservedIno' = 0
    /\ UNCHANGED <<h1Running, h2Waiting, h2Admitted, lightVram, nextIno, cObservedIno, csHolders>>

TryBreakC ==
    /\ cObservedIno > 0
    /\ lockIno' = IF lockIno = cObservedIno THEN 0 ELSE lockIno
    /\ cObservedIno' = 0
    /\ UNCHANGED <<h1Running, h2Waiting, h2Admitted, lightVram, nextIno, bObservedIno, csHolders>>

AcquireB ==
    /\ lockIno = 0 /\ "B" \notin csHolders
    /\ lockIno' = nextIno
    /\ nextIno' = IF nextIno >= 4 THEN 2 ELSE nextIno + 1
    /\ csHolders' = csHolders \cup {"B"}
    /\ UNCHANGED <<h1Running, h2Waiting, h2Admitted, lightVram, bObservedIno, cObservedIno>>

ReleaseB ==
    /\ "B" \in csHolders
    /\ lockIno' = 0
    /\ csHolders' = csHolders \ {"B"}
    /\ UNCHANGED <<h1Running, h2Waiting, h2Admitted, lightVram, nextIno, bObservedIno, cObservedIno>>

AcquireC ==
    /\ lockIno = 0 /\ "C" \notin csHolders
    /\ lockIno' = nextIno
    /\ nextIno' = IF nextIno >= 4 THEN 2 ELSE nextIno + 1
    /\ csHolders' = csHolders \cup {"C"}
    /\ UNCHANGED <<h1Running, h2Waiting, h2Admitted, lightVram, bObservedIno, cObservedIno>>

ReleaseC ==
    /\ "C" \in csHolders
    /\ lockIno' = 0
    /\ csHolders' = csHolders \ {"C"}
    /\ UNCHANGED <<h1Running, h2Waiting, h2Admitted, lightVram, nextIno, bObservedIno, cObservedIno>>

Next ==
    \/ AdmitLightReserved \/ ExitLight \/ ExitH1 \/ AdmitH2 \/ ExitH2AndRestart
    \/ ObserveStaleB \/ ObserveStaleC \/ TryBreakB \/ TryBreakC
    \/ AcquireB \/ ReleaseB \/ AcquireC \/ ReleaseC

Spec == Init /\ [][Next]_<<h1Running, h2Waiting, h2Admitted, lightVram, nextIno, lockIno, bObservedIno, cObservedIno, csHolders>>

InvTwoBreakerMutualExclusion == Cardinality(csHolders) <= 1
InvNoResidualVramStarvation == (~h1Running /\ h2Waiting) => (lightVram + 26 <= MAX_VRAM)
InvVramWithinBudget == ((IF h1Running THEN 18 ELSE 0) + (IF h2Admitted THEN 26 ELSE 0) + lightVram) <= MAX_VRAM

====
