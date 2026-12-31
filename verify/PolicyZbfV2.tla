---- MODULE PolicyZbfV2 ----
EXTENDS Integers

\* Exhaustive TLC model of Homelab OS Policy & ZBF v2 protocols:
\*   1. ApplyDevicePlan + ApplyPlanFor (two-subsystem partial-failure dirty tracking)
\*   2. Download HTB queue delete-verify-before-forget ownership stamp protocol
\*   3. ReconcileZBF + RunReconciler failure-retry key invariant
\*   4. Multi-actor ControlPlane finishWrite loop under concurrent Clear1 / Clear2
\*
\* Deadlock-free by construction (TLC runs WITHOUT -deadlock).
\* Anti-Tautology: no conclusion flags; all invariants check mechanical state agreement.

CONSTANTS MaxClearEpoch

VARIABLES
    \* Subsystem 1: ApplyDevicePlan (Uplink nft + Download tc)
    appliedUp, appliedDown, upDirty, downDirty, kernelUp, kernelDown, lastApplyOK,
    \* Subsystem 2: HTB queue ownership stamp
    htbKernelId, htbStampId,
    \* Subsystem 3: ZBF reconciler
    zbfIoTKey, zbfLastKey, zbfKernelKey,
    \* Subsystem 4: Multi-actor ControlPlane finishWrite + Clear1 / Clear2
    writerState, writerObservedEpoch, writerSnapshotEpoch, clearEpoch, diskEpoch, unsaved

vars == <<
    appliedUp, appliedDown, upDirty, downDirty, kernelUp, kernelDown, lastApplyOK,
    htbKernelId, htbStampId,
    zbfIoTKey, zbfLastKey, zbfKernelKey,
    writerState, writerObservedEpoch, writerSnapshotEpoch, clearEpoch, diskEpoch, unsaved
>>

Init ==
    /\ appliedUp = 0
    /\ appliedDown = 0
    /\ upDirty = FALSE
    /\ downDirty = FALSE
    /\ kernelUp = 0
    /\ kernelDown = 0
    /\ lastApplyOK = TRUE
    /\ htbKernelId = 1
    /\ htbStampId = 1
    /\ zbfIoTKey = 1
    /\ zbfLastKey = 0
    /\ zbfKernelKey = 0
    /\ writerState = "idle"
    /\ writerObservedEpoch = 0
    /\ writerSnapshotEpoch = 0
    /\ clearEpoch = 0
    /\ diskEpoch = 0
    /\ unsaved = FALSE

ApplyDevicePlan(newUp, newDown, upOK, downOK, upMutFail, downMutFail) ==
    LET runUp == upDirty \/ (newUp /= appliedUp)
        runDown == downDirty \/ (newDown /= appliedDown)
        checkUpFail == (~runUp) /\ (newUp > 0) /\ (kernelUp /= newUp)
        checkDownFail == (~runDown) /\ (newDown > 0) /\ (kernelDown /= newDown)
        upErr == IF runUp THEN ~upOK ELSE checkUpFail
        downErr == IF runDown THEN ~downOK ELSE checkDownFail
    IN
    /\ kernelUp' =
        IF runUp /\ upOK THEN newUp
        ELSE IF runUp /\ (~upOK) /\ upMutFail THEN newUp
        ELSE kernelUp
    /\ kernelDown' =
        IF runDown /\ downOK THEN newDown
        ELSE IF runDown /\ (~downOK) /\ downMutFail THEN newDown
        ELSE kernelDown
    /\ appliedUp' = IF ~upErr THEN newUp ELSE appliedUp
    /\ upDirty' = upErr
    /\ appliedDown' = IF ~downErr THEN newDown ELSE appliedDown
    /\ downDirty' = downErr
    /\ lastApplyOK' = ((~upErr) /\ (~downErr))
    /\ UNCHANGED <<htbKernelId, htbStampId, zbfIoTKey, zbfLastKey, zbfKernelKey,
                   writerState, writerObservedEpoch, writerSnapshotEpoch, clearEpoch, diskEpoch, unsaved>>

DownloadClear(cleared) ==
    /\ htbKernelId /= 0
    /\ htbKernelId = htbStampId
    /\ htbKernelId' = IF cleared THEN 0 ELSE htbKernelId
    /\ htbStampId' = IF cleared THEN 0 ELSE htbStampId
    /\ UNCHANGED <<appliedUp, appliedDown, upDirty, downDirty, kernelUp, kernelDown, lastApplyOK,
                   zbfIoTKey, zbfLastKey, zbfKernelKey,
                   writerState, writerObservedEpoch, writerSnapshotEpoch, clearEpoch, diskEpoch, unsaved>>

DownloadInstall(nid, addOK) ==
    /\ htbKernelId = 0
    /\ htbStampId' = nid
    /\ htbKernelId' = IF addOK THEN nid ELSE 0
    /\ UNCHANGED <<appliedUp, appliedDown, upDirty, downDirty, kernelUp, kernelDown, lastApplyOK,
                   zbfIoTKey, zbfLastKey, zbfKernelKey,
                   writerState, writerObservedEpoch, writerSnapshotEpoch, clearEpoch, diskEpoch, unsaved>>

ZbfChangeIoT(nextKey) ==
    /\ nextKey /= zbfIoTKey
    /\ zbfIoTKey' = nextKey
    /\ UNCHANGED <<appliedUp, appliedDown, upDirty, downDirty, kernelUp, kernelDown, lastApplyOK,
                   htbKernelId, htbStampId, zbfLastKey, zbfKernelKey,
                   writerState, writerObservedEpoch, writerSnapshotEpoch, clearEpoch, diskEpoch, unsaved>>

ReconcileZBF(applyOK) ==
    /\ zbfIoTKey /= zbfLastKey
    /\ zbfLastKey' = IF applyOK \/ (zbfIoTKey = 0) THEN zbfIoTKey ELSE 0
    /\ zbfKernelKey' = IF zbfIoTKey = 0 THEN 0 ELSE IF applyOK THEN zbfIoTKey ELSE 0
    /\ UNCHANGED <<appliedUp, appliedDown, upDirty, downDirty, kernelUp, kernelDown, lastApplyOK,
                   htbKernelId, htbStampId, zbfIoTKey,
                   writerState, writerObservedEpoch, writerSnapshotEpoch, clearEpoch, diskEpoch, unsaved>>

WriterAcquireGate ==
    /\ writerState = "idle"
    /\ writerState' = "holding_gate"
    /\ writerObservedEpoch' = clearEpoch
    /\ writerSnapshotEpoch' = clearEpoch
    /\ UNCHANGED <<appliedUp, appliedDown, upDirty, downDirty, kernelUp, kernelDown, lastApplyOK,
                   htbKernelId, htbStampId, zbfIoTKey, zbfLastKey, zbfKernelKey,
                   clearEpoch, diskEpoch, unsaved>>

RescueClear ==
    /\ clearEpoch < MaxClearEpoch
    /\ clearEpoch' = clearEpoch + 1
    /\ diskEpoch' = IF writerState = "idle" THEN clearEpoch + 1 ELSE diskEpoch
    /\ unsaved' = IF writerState = "idle" THEN FALSE ELSE TRUE
    /\ UNCHANGED <<appliedUp, appliedDown, upDirty, downDirty, kernelUp, kernelDown, lastApplyOK,
                   htbKernelId, htbStampId, zbfIoTKey, zbfLastKey, zbfKernelKey,
                   writerState, writerObservedEpoch, writerSnapshotEpoch>>

WriterFinishLoopCheck ==
    /\ writerState \in {"holding_gate", "check_loop"}
    /\ IF clearEpoch /= writerObservedEpoch THEN
         /\ writerState' = "saving_deferred"
         /\ writerObservedEpoch' = clearEpoch
         /\ writerSnapshotEpoch' = clearEpoch
       ELSE
         /\ writerState' = "idle"
         /\ UNCHANGED <<writerObservedEpoch, writerSnapshotEpoch>>
    /\ UNCHANGED <<appliedUp, appliedDown, upDirty, downDirty, kernelUp, kernelDown, lastApplyOK,
                   htbKernelId, htbStampId, zbfIoTKey, zbfLastKey, zbfKernelKey,
                   clearEpoch, diskEpoch, unsaved>>

WriterCompleteDeferredSave ==
    /\ writerState = "saving_deferred"
    /\ diskEpoch' = writerSnapshotEpoch
    /\ unsaved' = IF writerSnapshotEpoch = clearEpoch THEN FALSE ELSE unsaved
    /\ writerState' = "check_loop"
    /\ UNCHANGED <<appliedUp, appliedDown, upDirty, downDirty, kernelUp, kernelDown, lastApplyOK,
                   htbKernelId, htbStampId, zbfIoTKey, zbfLastKey, zbfKernelKey,
                   writerObservedEpoch, writerSnapshotEpoch, clearEpoch>>

Next ==
    \/ \E nu \in {0, 1}, nd \in {0, 1}, uok \in BOOLEAN, dok \in BOOLEAN, um \in BOOLEAN, dm \in BOOLEAN :
         ApplyDevicePlan(nu, nd, uok, dok, um, dm)
    \/ \E cl \in BOOLEAN : DownloadClear(cl)
    \/ \E nid \in {1, 2}, ok \in BOOLEAN : DownloadInstall(nid, ok)
    \/ \E k \in {0, 1, 2} : ZbfChangeIoT(k)
    \/ \E ok \in BOOLEAN : ReconcileZBF(ok)
    \/ WriterAcquireGate
    \/ RescueClear
    \/ WriterFinishLoopCheck
    \/ WriterCompleteDeferredSave

Spec == Init /\ [][Next]_vars

InvNoGhostEnforcement ==
    lastApplyOK => (kernelUp = appliedUp /\ kernelDown = appliedDown)

InvNoOrphanedHTBQueue ==
    (htbKernelId /= 0) => (htbStampId = htbKernelId)

InvZbfRetryOnFailure ==
    (zbfKernelKey /= zbfIoTKey) => (zbfLastKey /= zbfIoTKey)

InvNoDroppedRescueClear ==
    (writerState = "idle") => (diskEpoch = clearEpoch /\ ~unsaved)

====
