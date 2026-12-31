// Quint v1 formal bug witness for Homelab OS Policy & ZBF state machines
// Models ACTUAL v1 production transitions in agent/internal/policy/:
//   1. ApplyDevicePlan + ApplyPlanFor (device_kernel.go / device_rescue.go):
//      Two independent subsystems (Uplink nft + Download tc). On partial failure
//      (one succeeds, other fails) or write-then-readback failure, v1 returns (prev, err)
//      and ApplyPlanFor discards the partial update without dirty flags -> ghost enforcement!
//   2. Download HTB queue delete (device_kernel.go):
//      v1 calls ForgetDeviceQueue() BEFORE verifying `tc qdisc show` confirmed deletion.
//      If verification fails, the ownership stamp is gone while 6a10: remains -> self-orphaned!
//   3. ReconcileZBF + RunReconciler (zbf_apply.go):
//      v1 sets *lastKey = iotKey even when applyFn returns applied=false -> RunReconciler
//      never retries until MAC membership changes again -> permanent un-isolation!
//   4. ControlPlane finishWrite + multi-actor Clear1/Clear2 race (ctl_state_journal.go):
//      Writer holds gate while Clear1 and Clear2 happen back-to-back during finishWrite's
//      disk save. v1 uses a single `if` instead of a loop -> Clear2's state is never saved
//      and unsaved remains stuck forever after gate is released!
//
// Anti-Tautology: NO hardcoded conclusion flags. Every invariant is derived purely
// from actual kernel/memory/disk/stamp state variables.

module policy_zbf_v1 {
  // ---- Subsystem 1: ApplyDevicePlan (Uplink + Download partial failure) ----
  // Values: 0 = open/none, 1 = throttled/capped
  var desiredUp: int
  var desiredDown: int
  var appliedUp: int
  var appliedDown: int
  var kernelUp: int
  var kernelDown: int
  var lastApplyOK: bool

  // ---- Subsystem 2: HTB Queue ownership stamp (Download) ----
  // htbKernelId: 0 = absent, 1 = our old id, 2 = new id
  // htbStampId:  0 = absent/forgotten, 1 = old id, 2 = new id
  var htbKernelId: int
  var htbStampId: int
  var htbDeleteUnconfirmed: bool

  // ---- Subsystem 3: ZBF Reconciler (ReconcileZBF + RunReconciler) ----
  // zbfIoTKey: 0 = no IoT devices, 1 = iot-set-A, 2 = iot-set-B
  var zbfIoTKey: int
  var zbfLastKey: int
  var zbfKernelKey: int

  // ---- Subsystem 4: Multi-Actor ControlPlane finishWrite + Clear1 / Clear2 ----
  // writerState: "idle" | "holding_gate" | "saving_deferred"
  var writerState: str
  var writerObservedEpoch: int
  var writerSnapshotEpoch: int
  var clearEpoch: int
  var diskEpoch: int
  var unsaved: bool

  action init = all {
    desiredUp' = 0,
    desiredDown' = 0,
    appliedUp' = 0,
    appliedDown' = 0,
    kernelUp' = 0,
    kernelDown' = 0,
    lastApplyOK' = true,

    htbKernelId' = 1,
    htbStampId' = 1,
    htbDeleteUnconfirmed' = false,

    zbfIoTKey' = 1,
    zbfLastKey' = 0,
    zbfKernelKey' = 0,

    writerState' = "idle",
    writerObservedEpoch' = 0,
    writerSnapshotEpoch' = 0,
    clearEpoch' = 0,
    diskEpoch' = 0,
    unsaved' = false,
  }

  // ---- Actions for Subsystem 1: ApplyDevicePlan v1 ----
  // User changes desired policy (0 or 1 for up/down) and triggers ApplyDevicePlan(force=false)
  action applyDevicePlanV1(newUp: int, newDown: int, upSucceeds: bool, downSucceeds: bool, upMutatesOnFail: bool): bool = {
    val runUp = (newUp != appliedUp)
    val runDown = (newDown != appliedDown)
    val checkUpFails = (not(runUp) and newUp > 0 and kernelUp != newUp)
    val checkDownFails = (not(runDown) and newDown > 0 and kernelDown != newDown)

    val upErr = if (runUp) not(upSucceeds) else checkUpFails
    val downErr = if (runDown) not(downSucceeds) else checkDownFails

    val nextKernelUp =
      if (runUp and upSucceeds) newUp
      else if (runUp and not(upSucceeds) and upMutatesOnFail) newUp
      else kernelUp
    val nextKernelDown =
      if (runDown and downSucceeds) newDown
      else kernelDown

    val allOK = (not(upErr) and not(downErr))
    // v1 BUG: ApplyDevicePlan returns (prev, err) on any error, and ApplyPlanFor
    // only writes *applied = next when err == nil.
    val nextAppliedUp = if (allOK) newUp else appliedUp
    val nextAppliedDown = if (allOK) newDown else appliedDown

    all {
      desiredUp' = newUp,
      desiredDown' = newDown,
      appliedUp' = nextAppliedUp,
      appliedDown' = nextAppliedDown,
      kernelUp' = nextKernelUp,
      kernelDown' = nextKernelDown,
      lastApplyOK' = allOK,
      htbKernelId' = htbKernelId,
      htbStampId' = htbStampId,
      htbDeleteUnconfirmed' = htbDeleteUnconfirmed,
      zbfIoTKey' = zbfIoTKey,
      zbfLastKey' = zbfLastKey,
      zbfKernelKey' = zbfKernelKey,
      writerState' = writerState,
      writerObservedEpoch' = writerObservedEpoch,
      writerSnapshotEpoch' = writerSnapshotEpoch,
      clearEpoch' = clearEpoch,
      diskEpoch' = diskEpoch,
      unsaved' = unsaved,
    }
  }

  // ---- Actions for Subsystem 2: HTB Download Clear v1 ----
  // v1 BUG: Calls ForgetDeviceQueue (htbStampId' = 0) BEFORE checking if tc qdisc del
  // actually removed htbKernelId! If kernel still has 6a10:, stamp is gone -> orphaned!
  action downloadClearV1(kernelDelActuallyCleared: bool): bool = all {
    htbKernelId != 0,
    htbKernelId == htbStampId, // owned
    htbStampId' = 0, // v1 forgets stamp BEFORE readback verification!
    htbKernelId' = if (kernelDelActuallyCleared) 0 else htbKernelId,
    htbDeleteUnconfirmed' = not(kernelDelActuallyCleared),
    desiredUp' = desiredUp,
    desiredDown' = desiredDown,
    appliedUp' = appliedUp,
    appliedDown' = appliedDown,
    kernelUp' = kernelUp,
    kernelDown' = kernelDown,
    lastApplyOK' = lastApplyOK,
    zbfIoTKey' = zbfIoTKey,
    zbfLastKey' = zbfLastKey,
    zbfKernelKey' = zbfKernelKey,
    writerState' = writerState,
    writerObservedEpoch' = writerObservedEpoch,
    writerSnapshotEpoch' = writerSnapshotEpoch,
    clearEpoch' = clearEpoch,
    diskEpoch' = diskEpoch,
    unsaved' = unsaved,
  }

  // ---- Actions for Subsystem 3: ReconcileZBF + RunReconciler v1 ----
  // v1 BUG: ReconcileZBF sets lastKey = iotKey unconditionally even when applyFn fails!
  action reconcileZBFV1(applyOK: bool): bool = all {
    zbfIoTKey != zbfLastKey, // triggered by RunReconciler
    zbfLastKey' = zbfIoTKey, // v1 unconditionally advances lastKey!
    zbfKernelKey' = if (applyOK) zbfIoTKey else 0,
    zbfIoTKey' = zbfIoTKey,
    desiredUp' = desiredUp,
    desiredDown' = desiredDown,
    appliedUp' = appliedUp,
    appliedDown' = appliedDown,
    kernelUp' = kernelUp,
    kernelDown' = kernelDown,
    lastApplyOK' = lastApplyOK,
    htbKernelId' = htbKernelId,
    htbStampId' = htbStampId,
    htbDeleteUnconfirmed' = htbDeleteUnconfirmed,
    writerState' = writerState,
    writerObservedEpoch' = writerObservedEpoch,
    writerSnapshotEpoch' = writerSnapshotEpoch,
    clearEpoch' = clearEpoch,
    diskEpoch' = diskEpoch,
    unsaved' = unsaved,
  }

  // ---- Actions for Subsystem 4: Multi-Actor ControlPlane finishWrite + Clear1 / Clear2 ----
  action writerAcquireGate = all {
    writerState == "idle",
    writerState' = "holding_gate",
    writerObservedEpoch' = clearEpoch,
    writerSnapshotEpoch' = clearEpoch,
    clearEpoch' = clearEpoch,
    diskEpoch' = diskEpoch,
    unsaved' = unsaved,
    desiredUp' = desiredUp,
    desiredDown' = desiredDown,
    appliedUp' = appliedUp,
    appliedDown' = appliedDown,
    kernelUp' = kernelUp,
    kernelDown' = kernelDown,
    lastApplyOK' = lastApplyOK,
    htbKernelId' = htbKernelId,
    htbStampId' = htbStampId,
    htbDeleteUnconfirmed' = htbDeleteUnconfirmed,
    zbfIoTKey' = zbfIoTKey,
    zbfLastKey' = zbfLastKey,
    zbfKernelKey' = zbfKernelKey,
  }

  // Rescue actor (Clear1 or Clear2) clears kernel and bumps clearEpoch (bounded to 3).
  // If writer holds gate (holding_gate or saving_deferred), TryAcquire fails so Clear
  // delegates journal save to the gate holder!
  action rescueClear = all {
    clearEpoch < 3,
    clearEpoch' = clearEpoch + 1,
    diskEpoch' = if (writerState == "idle") clearEpoch + 1 else diskEpoch,
    unsaved' = if (writerState == "idle") false else true,
    writerState' = writerState,
    writerObservedEpoch' = writerObservedEpoch,
    writerSnapshotEpoch' = writerSnapshotEpoch,
    desiredUp' = desiredUp,
    desiredDown' = desiredDown,
    appliedUp' = appliedUp,
    appliedDown' = appliedDown,
    kernelUp' = kernelUp,
    kernelDown' = kernelDown,
    lastApplyOK' = lastApplyOK,
    htbKernelId' = htbKernelId,
    htbStampId' = htbStampId,
    htbDeleteUnconfirmed' = htbDeleteUnconfirmed,
    zbfIoTKey' = zbfIoTKey,
    zbfLastKey' = zbfLastKey,
    zbfKernelKey' = zbfKernelKey,
  }

  // Writer enters finishWrite: if latest != observedEpoch, snapshots latest & starts saving
  action writerBeginFinish = all {
    writerState == "holding_gate",
    if (clearEpoch != writerObservedEpoch) all {
      writerState' = "saving_deferred",
      writerSnapshotEpoch' = clearEpoch,
    } else all {
      writerState' = "idle",
      writerSnapshotEpoch' = writerSnapshotEpoch,
    },
    writerObservedEpoch' = writerObservedEpoch,
    clearEpoch' = clearEpoch,
    diskEpoch' = diskEpoch,
    unsaved' = unsaved,
    desiredUp' = desiredUp,
    desiredDown' = desiredDown,
    appliedUp' = appliedUp,
    appliedDown' = appliedDown,
    kernelUp' = kernelUp,
    kernelDown' = kernelDown,
    lastApplyOK' = lastApplyOK,
    htbKernelId' = htbKernelId,
    htbStampId' = htbStampId,
    htbDeleteUnconfirmed' = htbDeleteUnconfirmed,
    zbfIoTKey' = zbfIoTKey,
    zbfLastKey' = zbfLastKey,
    zbfKernelKey' = zbfKernelKey,
  }

  // v1 BUG: After save(lifted) finishes, finishWrite calls noteSaved(snapshotEpoch, nil)
  // and IMMEDIATELY releases gate WITHOUT re-checking if clearEpoch advanced again!
  action writerFinishDeferredV1 = all {
    writerState == "saving_deferred",
    diskEpoch' = writerSnapshotEpoch,
    // noteSaved only clears unsaved if snapshotEpoch == clearEpoch
    unsaved' = if (writerSnapshotEpoch == clearEpoch) false else unsaved,
    writerState' = "idle", // v1 releases gate without looping!
    writerObservedEpoch' = writerObservedEpoch,
    writerSnapshotEpoch' = writerSnapshotEpoch,
    clearEpoch' = clearEpoch,
    desiredUp' = desiredUp,
    desiredDown' = desiredDown,
    appliedUp' = appliedUp,
    appliedDown' = appliedDown,
    kernelUp' = kernelUp,
    kernelDown' = kernelDown,
    lastApplyOK' = lastApplyOK,
    htbKernelId' = htbKernelId,
    htbStampId' = htbStampId,
    htbDeleteUnconfirmed' = htbDeleteUnconfirmed,
    zbfIoTKey' = zbfIoTKey,
    zbfLastKey' = zbfLastKey,
    zbfKernelKey' = zbfKernelKey,
  }

  action step = any {
    {
      nondet nu = oneOf(Set(0, 1))
      nondet nd = oneOf(Set(0, 1))
      nondet uok = oneOf(Set(true, false))
      nondet dok = oneOf(Set(true, false))
      nondet umut = oneOf(Set(true, false))
      applyDevicePlanV1(nu, nd, uok, dok, umut)
    },
    {
      nondet cleared = oneOf(Set(true, false))
      downloadClearV1(cleared)
    },
    {
      nondet ok = oneOf(Set(true, false))
      reconcileZBFV1(ok)
    },
    writerAcquireGate,
    rescueClear,
    writerBeginFinish,
    writerFinishDeferredV1,
  }

  // HARD INVARIANT 1 (No Ghost Enforcement):
  // Whenever ApplyDevicePlan returns err == nil (lastApplyOK), the actual kernel state
  // for BOTH Uplink and Download MUST match the reported applied plan.
  val invNoGhostEnforcement =
    lastApplyOK implies (kernelUp == appliedUp and kernelDown == appliedDown)

  // HARD INVARIANT 2 (No Self-Orphaned HTB Queue):
  // If our 6a10: HTB root qdisc is still installed in the kernel, our ownership stamp
  // MUST still match its id so subsequent retries can recognize and remove it.
  val invNoOrphanedHTBQueue =
    (htbKernelId != 0) implies (htbStampId == htbKernelId)

  // HARD INVARIANT 3 (ZBF Retry Liveness):
  // Whenever kernel ZBF table does not match current IoT membership (zbfKernelKey != zbfIoTKey),
  // zbfLastKey MUST NOT match zbfIoTKey (so RunReconciler will reconcile on the next tick).
  val invZbfRetryOnFailure =
    (zbfKernelKey != zbfIoTKey) implies (zbfLastKey != zbfIoTKey)

  // HARD INVARIANT 4 (No Dropped Rescue Clear on Gate Release):
  // Once no writer holds the gate (writerState == "idle") and disk writes succeeded,
  // diskEpoch MUST equal clearEpoch and unsaved MUST be false.
  val invNoDroppedRescueClear =
    (writerState == "idle") implies (diskEpoch == clearEpoch and not(unsaved))

  val invAll = all {
    invNoGhostEnforcement,
    invNoOrphanedHTBQueue,
    invZbfRetryOnFailure,
    invNoDroppedRescueClear,
  }
}
