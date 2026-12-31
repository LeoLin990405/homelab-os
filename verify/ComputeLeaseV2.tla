---- MODULE ComputeLeaseV2 ----
\* Exhaustive TLA+ model of Homelab OS ComputeScheduler v2 + ActionBus v2.
\* Run with TLC WITHOUT -deadlock (verifies deadlock freedom + all safety/starvation invariants!).
\* Models >= 2 concurrent workers (W1, W2) and >= 2 concurrent spokes (S1, S2).
\* CEGIS catch #1: distinguishes finite pre-arrival predecessors (preLightCount) from
\* post-arrival backfillers (bfLightCount, rBackfill) when H2 restarts across waves.
EXTENDS Integers

VARIABLES h1Status, h2Status, h2Owner, h2Lease, w1Lease, w2Lease,
          preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill,
          jInQueue, jInflight, jClaimedBy, jDone, jOutcome, jSpokeAck, jExecCount

vars == <<h1Status, h2Status, h2Owner, h2Lease, w1Lease, w2Lease,
          preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill,
          jInQueue, jInflight, jClaimedBy, jDone, jOutcome, jSpokeAck, jExecCount>>

schedVars == <<h1Status, h2Status, h2Owner, h2Lease, w1Lease, w2Lease,
               preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill>>
busVars == <<jInQueue, jInflight, jClaimedBy, jDone, jOutcome, jSpokeAck, jExecCount>>

MAX_SLOTS == 4
MAX_MEM == 12

FreshLease(l1, l2) ==
    IF l1 /= 1 /\ l2 /= 1 THEN 1
    ELSE IF l1 /= 2 /\ l2 /= 2 THEN 2
    ELSE 3

RActive(rs) == IF rs \in {"ready", "claimed"} THEN 1 ELSE 0
H2Active(hs) == IF hs \in {"ready", "claimed", "running"} THEN 1 ELSE 0

UsedSlots(h1, h2, preL, bfL, rs) ==
    (IF h1 = "running" THEN 2 ELSE 0) + H2Active(h2) * 2 + preL + bfL + RActive(rs)

UsedMem(h1, h2, preL, bfL, rs) ==
    (IF h1 = "running" THEN 6 ELSE 0) + H2Active(h2) * 8 + (preL + bfL) * 2 + RActive(rs) * 2

BfSlots(bfL, rs, rbf) == bfL + (IF rbf /\ RActive(rs) = 1 THEN 1 ELSE 0)
BfMem(bfL, rs, rbf) == bfL * 2 + (IF rbf /\ RActive(rs) = 1 THEN 2 ELSE 0)

PredNonH2Active(h1, preL, rs, rbf) ==
    h1 = "running" \/ preL > 0 \/ (RActive(rs) = 1 /\ ~rbf)

Init ==
    /\ h1Status = "running"
    /\ h2Status = "queued"
    /\ h2Owner = "none"
    /\ h2Lease = 0
    /\ w1Lease = 0
    /\ w2Lease = 0
    /\ preLightCount = 0
    /\ bfLightCount = 0
    /\ nodeHealthy = TRUE
    /\ rStatus = "queued"
    /\ rOwner = "none"
    /\ rBackfill = FALSE
    /\ jInQueue = TRUE
    /\ jInflight = TRUE
    /\ jClaimedBy = "none"
    /\ jDone = FALSE
    /\ jOutcome = "pending"
    /\ jSpokeAck = "none"
    /\ jExecCount = 0

\* --- ComputeScheduler v2 actions ---
AdmitLightNoWaiter ==
    /\ nodeHealthy
    /\ h2Status /= "queued"
    /\ UsedSlots(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 1 <= MAX_SLOTS
    /\ UsedMem(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 2 <= MAX_MEM
    /\ preLightCount' = preLightCount + 1
    /\ UNCHANGED <<h1Status, h2Status, h2Owner, h2Lease, w1Lease, w2Lease, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

AdmitLightBackfill ==
    /\ nodeHealthy
    /\ h2Status = "queued"
    /\ UsedSlots(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 1 <= MAX_SLOTS
    /\ UsedMem(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 2 <= MAX_MEM
    /\ BfSlots(bfLightCount, rStatus, rBackfill) + 1 + 2 <= MAX_SLOTS
    /\ BfMem(bfLightCount, rStatus, rBackfill) + 2 + 8 <= MAX_MEM
    /\ bfLightCount' = bfLightCount + 1
    /\ UNCHANGED <<h1Status, h2Status, h2Owner, h2Lease, w1Lease, w2Lease, preLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

ExitPreLight ==
    /\ preLightCount > 0
    /\ preLightCount' = preLightCount - 1
    /\ UNCHANGED <<h1Status, h2Status, h2Owner, h2Lease, w1Lease, w2Lease, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

ExitBfLight ==
    /\ bfLightCount > 0
    /\ bfLightCount' = bfLightCount - 1
    /\ UNCHANGED <<h1Status, h2Status, h2Owner, h2Lease, w1Lease, w2Lease, preLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

ExitH1 ==
    /\ h1Status = "running"
    /\ h1Status' = "done"
    /\ UNCHANGED <<h2Status, h2Owner, h2Lease, w1Lease, w2Lease, preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

PromoteH2 ==
    /\ nodeHealthy
    /\ h2Status = "queued"
    /\ UsedSlots(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 2 <= MAX_SLOTS
    /\ UsedMem(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 8 <= MAX_MEM
    /\ h2Status' = "ready"
    /\ UNCHANGED <<h1Status, h2Owner, h2Lease, w1Lease, w2Lease, preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

ClaimH2ByW1 ==
    /\ nodeHealthy
    /\ h2Status = "ready"
    /\ LET l == FreshLease(w1Lease, w2Lease) IN
       /\ h2Status' = "claimed"
       /\ h2Owner' = "W1"
       /\ h2Lease' = l
       /\ w1Lease' = l
    /\ UNCHANGED <<h1Status, w2Lease, preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

ClaimH2ByW2 ==
    /\ nodeHealthy
    /\ h2Status = "ready"
    /\ LET l == FreshLease(w1Lease, w2Lease) IN
       /\ h2Status' = "claimed"
       /\ h2Owner' = "W2"
       /\ h2Lease' = l
       /\ w2Lease' = l
    /\ UNCHANGED <<h1Status, w1Lease, preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

HeartbeatH2ByW1 ==
    /\ h2Status \in {"claimed", "running"}
    /\ h2Owner = "W1"
    /\ w1Lease = h2Lease
    /\ h2Status' = "running"
    /\ UNCHANGED <<h1Status, h2Owner, h2Lease, w1Lease, w2Lease, preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

HeartbeatH2ByW2 ==
    /\ h2Status \in {"claimed", "running"}
    /\ h2Owner = "W2"
    /\ w2Lease = h2Lease
    /\ h2Status' = "running"
    /\ UNCHANGED <<h1Status, h2Owner, h2Lease, w1Lease, w2Lease, preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

ExpireH2 ==
    /\ h2Status \in {"claimed", "running"}
    /\ h2Status' = "expired"
    /\ h2Owner' = "none"
    /\ h2Lease' = 0
    /\ UNCHANGED <<h1Status, w1Lease, w2Lease, preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

StaleAttemptW1 ==
    /\ w1Lease > 0
    /\ (w1Lease /= h2Lease \/ h2Status \notin {"claimed", "running"})
    /\ w1Lease' = 0
    /\ UNCHANGED <<h1Status, h2Status, h2Owner, h2Lease, w2Lease, preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

StaleAttemptW2 ==
    /\ w2Lease > 0
    /\ (w2Lease /= h2Lease \/ h2Status \notin {"claimed", "running"})
    /\ w2Lease' = 0
    /\ UNCHANGED <<h1Status, h2Status, h2Owner, h2Lease, w1Lease, preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

CompleteH2ByW1 ==
    /\ h2Status \in {"claimed", "running"}
    /\ h2Owner = "W1"
    /\ w1Lease = h2Lease
    /\ h2Status' = "done"
    /\ h2Owner' = "none"
    /\ h2Lease' = 0
    /\ w1Lease' = 0
    /\ UNCHANGED <<h1Status, w2Lease, preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

CompleteH2ByW2 ==
    /\ h2Status \in {"claimed", "running"}
    /\ h2Owner = "W2"
    /\ w2Lease = h2Lease
    /\ h2Status' = "done"
    /\ h2Owner' = "none"
    /\ h2Lease' = 0
    /\ w2Lease' = 0
    /\ UNCHANGED <<h1Status, w1Lease, preLightCount, bfLightCount, nodeHealthy, rStatus, rOwner, rBackfill, busVars>>

RestartH2 ==
    /\ h2Status \in {"done", "expired"}
    /\ h2Status' = "queued"
    /\ preLightCount' = preLightCount + bfLightCount
    /\ bfLightCount' = 0
    /\ rBackfill' = FALSE
    /\ UNCHANGED <<h1Status, h2Owner, h2Lease, w1Lease, w2Lease, nodeHealthy, rStatus, rOwner, busVars>>

PromoteR ==
    /\ nodeHealthy
    /\ rStatus = "queued"
    /\ UsedSlots(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 1 <= MAX_SLOTS
    /\ UsedMem(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 2 <= MAX_MEM
    /\ (h2Status /= "queued" \/ (BfSlots(bfLightCount, rStatus, rBackfill) + 1 + 2 <= MAX_SLOTS /\
                                  BfMem(bfLightCount, rStatus, rBackfill) + 2 + 8 <= MAX_MEM))
    /\ rStatus' = "ready"
    /\ rBackfill' = (h2Status = "queued")
    /\ UNCHANGED <<h1Status, h2Status, h2Owner, h2Lease, w1Lease, w2Lease, preLightCount, bfLightCount, nodeHealthy, rOwner, busVars>>

NodeGoesHot ==
    /\ nodeHealthy
    /\ rStatus = "ready"
    /\ nodeHealthy' = FALSE
    /\ UNCHANGED <<h1Status, h2Status, h2Owner, h2Lease, w1Lease, w2Lease, preLightCount, bfLightCount, rStatus, rOwner, rBackfill, busVars>>

RequeueUnhealthyR ==
    /\ ~nodeHealthy
    /\ rStatus = "ready"
    /\ rStatus' = "queued"
    /\ rOwner' = "none"
    /\ rBackfill' = FALSE
    /\ UNCHANGED <<h1Status, h2Status, h2Owner, h2Lease, w1Lease, w2Lease, preLightCount, bfLightCount, nodeHealthy, busVars>>

NodeRecovers ==
    /\ ~nodeHealthy
    /\ rStatus /= "ready"
    /\ nodeHealthy' = TRUE
    /\ UNCHANGED <<h1Status, h2Status, h2Owner, h2Lease, w1Lease, w2Lease, preLightCount, bfLightCount, rStatus, rOwner, rBackfill, busVars>>

ClaimRChecked(w) ==
    /\ nodeHealthy
    /\ rStatus = "ready"
    /\ rStatus' = "claimed"
    /\ rOwner' = w
    /\ UNCHANGED <<h1Status, h2Status, h2Owner, h2Lease, w1Lease, w2Lease, preLightCount, bfLightCount, nodeHealthy, rBackfill, busVars>>

FinishR ==
    /\ rStatus = "claimed"
    /\ rStatus' = "queued"
    /\ rOwner' = "none"
    /\ rBackfill' = FALSE
    /\ UNCHANGED <<h1Status, h2Status, h2Owner, h2Lease, w1Lease, w2Lease, preLightCount, bfLightCount, nodeHealthy, busVars>>

\* --- ActionBus v2 actions ---
BusPollClaim(s) ==
    /\ jInQueue /\ jInflight /\ jClaimedBy = "none"
    /\ jInQueue' = FALSE
    /\ jClaimedBy' = s
    /\ jExecCount' = jExecCount + 1
    /\ UNCHANGED <<jInflight, jDone, jOutcome, jSpokeAck, schedVars>>

BusCompleteClaimed(s) ==
    /\ jInflight /\ jClaimedBy = s
    /\ jDone' = TRUE
    /\ jInflight' = FALSE
    /\ jSpokeAck' = "ok"
    /\ UNCHANGED <<jInQueue, jClaimedBy, jOutcome, jExecCount, schedVars>>

BusCompleteLate(s) ==
    /\ ~jInflight /\ jClaimedBy = s /\ jSpokeAck = "none"
    /\ jSpokeAck' = "err"
    /\ UNCHANGED <<jInQueue, jInflight, jClaimedBy, jDone, jOutcome, jExecCount, schedVars>>

BusDispatchObserveDone ==
    /\ jOutcome = "pending" /\ jDone
    /\ jOutcome' = "ok"
    /\ UNCHANGED <<jInQueue, jInflight, jClaimedBy, jDone, jSpokeAck, jExecCount, schedVars>>

BusDispatchTimeoutAtomic ==
    /\ jOutcome = "pending"
    /\ IF jInflight THEN
         /\ jInflight' = FALSE
         /\ jInQueue' = FALSE
         /\ jOutcome' = "timeout"
       ELSE
         /\ UNCHANGED <<jInflight, jInQueue>>
         /\ jOutcome' = IF jDone THEN "ok" ELSE "timeout"
    /\ UNCHANGED <<jClaimedBy, jDone, jSpokeAck, jExecCount, schedVars>>

BusResetJob ==
    /\ jOutcome /= "pending" /\ ~jInQueue /\ ~jInflight
    /\ jInQueue' = TRUE
    /\ jInflight' = TRUE
    /\ jClaimedBy' = "none"
    /\ jDone' = FALSE
    /\ jOutcome' = "pending"
    /\ jSpokeAck' = "none"
    /\ jExecCount' = 0
    /\ UNCHANGED schedVars

Next ==
    \/ AdmitLightNoWaiter \/ AdmitLightBackfill \/ ExitPreLight \/ ExitBfLight \/ ExitH1 \/ PromoteH2
    \/ ClaimH2ByW1 \/ ClaimH2ByW2 \/ HeartbeatH2ByW1 \/ HeartbeatH2ByW2
    \/ ExpireH2 \/ StaleAttemptW1 \/ StaleAttemptW2
    \/ CompleteH2ByW1 \/ CompleteH2ByW2 \/ RestartH2
    \/ PromoteR \/ NodeGoesHot \/ RequeueUnhealthyR \/ NodeRecovers
    \/ ClaimRChecked("W1") \/ ClaimRChecked("W2") \/ FinishR
    \/ BusPollClaim("S1") \/ BusPollClaim("S2")
    \/ BusCompleteClaimed("S1") \/ BusCompleteClaimed("S2")
    \/ BusCompleteLate("S1") \/ BusCompleteLate("S2")
    \/ BusDispatchObserveDone \/ BusDispatchTimeoutAtomic \/ BusResetJob

Spec == Init /\ [][Next]_vars

\* --- Invariants ---
InvSlotAndMemBudget ==
    /\ UsedSlots(h1Status, h2Status, preLightCount, bfLightCount, rStatus) <= MAX_SLOTS
    /\ UsedMem(h1Status, h2Status, preLightCount, bfLightCount, rStatus) <= MAX_MEM

InvNoResidualMemStarvation ==
    (~PredNonH2Active(h1Status, preLightCount, rStatus, rBackfill) /\ h2Status = "queued") =>
        (UsedMem(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 8 <= MAX_MEM /\
         UsedSlots(h1Status, h2Status, preLightCount, bfLightCount, rStatus) + 2 <= MAX_SLOTS)

InvNoClaimOnUnhealthyNode ==
    (~nodeHealthy) => (rStatus /= "claimed")

InvLeaseMutualExclusion ==
    (h2Status \in {"claimed", "running"}) =>
        /\ h2Lease > 0
        /\ \/ (h2Owner = "W1" /\ w1Lease = h2Lease /\ w2Lease /= h2Lease)
           \/ (h2Owner = "W2" /\ w2Lease = h2Lease /\ w1Lease /= h2Lease)

InvBusNoPostCompleteQueue == jDone => ~jInQueue
InvBusAtMostOnceExec == jExecCount <= 1
InvBusOutcomeAgreement ==
    /\ ~(jOutcome = "timeout" /\ jSpokeAck = "ok")
    /\ ~(jOutcome = "ok" /\ jSpokeAck = "err")

====
