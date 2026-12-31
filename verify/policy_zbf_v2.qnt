// Quint v2 mechanical formal model for Homelab OS Policy & ZBF state machines
// Matches patched agent/internal/policy/ (device_kernel.go, device_rescue.go,
// zbf_apply.go, ctl_state_journal.go, ctl_state_ops.go).
//
// Anti-Tautology: NO hardcoded conclusion flags. Every invariant is computed directly
// from real mechanical state transitions (appliedUp/Down, upDirty/downDirty, kernelUp/Down,
// htbKernelId/htbStampId, zbfIoTKey/zbfLastKey/zbfKernelSynced, multi-actor gate/epoch/disk).

module policy_zbf_v2 {
  // ---- Subsystem 1: ApplyDevicePlan v2 (per-subsystem state + dirty flags) ----
  var desiredUp: int
  var desiredDown: int
  var appliedUp: int
  var appliedDown: int
  var upDirty: bool
  var downDirty: bool
  var kernelUp: int
  var kernelDown: int
  var lastApplyOK: bool

  // ---- Subsystem 2: HTB Queue ownership stamp v2 (verify delete BEFORE forget) ----
  // htbKernelId: 0 = absent, 1 = old id, 2 = new id
  // htbStampId:  0 = absent, 1 = old id, 2 = new id
  var htbKernelId: int
  var htbStampId: int

  // ---- Subsystem 3: ZBF Reconciler v2 (reset lastKey on failure when IoT present) ----
  // zbfIoTKey: 0 = none, 1 = set-A, 2 = set-B
  var zbfIoTKey: int
  var zbfLastKey: int
  var zbfKernelKey: int

  // ---- Subsystem 4: Multi-Actor ControlPlane finishWrite loop + Clear1 / Clear2 ----
  // writerState: "idle" | "holding_gate" | "saving_deferred" | "check_loop"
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
    upDirty' = false,
    downDirty' = false,
    kernelUp' = 0,
    kernelDown' = 0,
    lastApplyOK' = true,

    htbKernelId' = 1,
    htbStampId' = 1,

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

  // ---- Subsystem 1: ApplyDevicePlan v2 ----
  // Tracks per-subsystem confirmed state AND dirty bits on error; ApplyPlanFor ALWAYS
  // commits the returned DevicePlan into *applied (even on partial failure).
  action applyDevicePlanV2(newUp: int, newDown: int, upSucceeds: bool, downSucceeds: bool, upMutatesOnFail: bool, downMutatesOnFail: bool): bool = {
    val runUp = (upDirty or newUp != appliedUp)
    val runDown = (downDirty or newDown != appliedDown)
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
      else if (runDown and not(downSucceeds) and downMutatesOnFail) newDown
      else kernelDown

    // Per-subsystem partial commit + dirty tracking:
    val nextAppliedUp = if (not(upErr)) newUp else appliedUp
    val nextUpDirty = upErr
    val nextAppliedDown = if (not(downErr)) newDown else appliedDown
    val nextDownDirty = downErr
    val allOK = (not(upErr) and not(downErr))

    all {
      desiredUp' = newUp,
      desiredDown' = newDown,
      appliedUp' = nextAppliedUp,
      appliedDown' = nextAppliedDown,
      upDirty' = nextUpDirty,
      downDirty' = nextDownDirty,
      kernelUp' = nextKernelUp,
      kernelDown' = nextKernelDown,
      lastApplyOK' = allOK,
      htbKernelId' = htbKernelId,
      htbStampId' = htbStampId,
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

  // ---- Subsystem 2: HTB Download Clear & Install v2 ----
  // v2 verifies `tc qdisc show` confirmed deletion BEFORE calling ForgetDeviceQueue!
  action downloadClearV2(kernelDelActuallyCleared: bool): bool = all {
    htbKernelId != 0,
    htbKernelId == htbStampId,
    htbKernelId' = if (kernelDelActuallyCleared) 0 else htbKernelId,
    htbStampId' = if (kernelDelActuallyCleared) 0 else htbStampId,
    desiredUp' = desiredUp,
    desiredDown' = desiredDown,
    appliedUp' = appliedUp,
    appliedDown' = appliedDown,
    upDirty' = upDirty,
    downDirty' = downDirty,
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

  // Install new HTB queue when absent: forget any stale stamp, reserve fresh id, add root
  action downloadInstallV2(newId: int, kernelAddSucceeds: bool): bool = all {
    htbKernelId == 0,
    htbStampId' = newId,
    htbKernelId' = if (kernelAddSucceeds) newId else 0,
    desiredUp' = desiredUp,
    desiredDown' = desiredDown,
    appliedUp' = appliedUp,
    appliedDown' = appliedDown,
    upDirty' = upDirty,
    downDirty' = downDirty,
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

  // ---- Subsystem 3: ReconcileZBF + RunReconciler v2 ----
  action zbfChangeIoT(nextKey: int): bool = all {
    nextKey != zbfIoTKey,
    zbfIoTKey' = nextKey,
    zbfLastKey' = zbfLastKey,
    zbfKernelKey' = zbfKernelKey,
    desiredUp' = desiredUp,
    desiredDown' = desiredDown,
    appliedUp' = appliedUp,
    appliedDown' = appliedDown,
    upDirty' = upDirty,
    downDirty' = downDirty,
    kernelUp' = kernelUp,
    kernelDown' = kernelDown,
    lastApplyOK' = lastApplyOK,
    htbKernelId' = htbKernelId,
    htbStampId' = htbStampId,
    writerState' = writerState,
    writerObservedEpoch' = writerObservedEpoch,
    writerSnapshotEpoch' = writerSnapshotEpoch,
    clearEpoch' = clearEpoch,
    diskEpoch' = diskEpoch,
    unsaved' = unsaved,
  }

  // v2: only advance lastKey to iotKey when applied==true (or iotKey==0).
  // On failure with iotKey > 0, reset lastKey to 0 so RunReconciler retries!
  action reconcileZBFV2(applyOK: bool): bool = all {
    zbfIoTKey != zbfLastKey,
    zbfLastKey' = if (applyOK or zbfIoTKey == 0) zbfIoTKey else 0,
    zbfKernelKey' = if (zbfIoTKey == 0) 0 else if (applyOK) zbfIoTKey else 0,
    zbfIoTKey' = zbfIoTKey,
    desiredUp' = desiredUp,
    desiredDown' = desiredDown,
    appliedUp' = appliedUp,
    appliedDown' = appliedDown,
    upDirty' = upDirty,
    downDirty' = downDirty,
    kernelUp' = kernelUp,
    kernelDown' = kernelDown,
    lastApplyOK' = lastApplyOK,
    htbKernelId' = htbKernelId,
    htbStampId' = htbStampId,
    writerState' = writerState,
    writerObservedEpoch' = writerObservedEpoch,
    writerSnapshotEpoch' = writerSnapshotEpoch,
    clearEpoch' = clearEpoch,
    diskEpoch' = diskEpoch,
    unsaved' = unsaved,
  }

  // ---- Subsystem 4: Multi-Actor ControlPlane finishWrite loop + Clear1 / Clear2 ----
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
    upDirty' = upDirty,
    downDirty' = downDirty,
    kernelUp' = kernelUp,
    kernelDown' = kernelDown,
    lastApplyOK' = lastApplyOK,
    htbKernelId' = htbKernelId,
    htbStampId' = htbStampId,
    zbfIoTKey' = zbfIoTKey,
    zbfLastKey' = zbfLastKey,
    zbfKernelKey' = zbfKernelKey,
  }

  action rescueClear = all {
    clearEpoch < 3,
    clearEpoch' = clearEpoch + 1,
    // Under c.Mu: if gate is free (writerState == "idle"), Clear acquires gate & saves
    // immediately; otherwise gate holder (holding_gate / saving_deferred / check_loop)
    // owns the deferred save!
    diskEpoch' = if (writerState == "idle") clearEpoch + 1 else diskEpoch,
    unsaved' = if (writerState == "idle") false else true,
    writerState' = writerState,
    writerObservedEpoch' = writerObservedEpoch,
    writerSnapshotEpoch' = writerSnapshotEpoch,
    desiredUp' = desiredUp,
    desiredDown' = desiredDown,
    appliedUp' = appliedUp,
    appliedDown' = appliedDown,
    upDirty' = upDirty,
    downDirty' = downDirty,
    kernelUp' = kernelUp,
    kernelDown' = kernelDown,
    lastApplyOK' = lastApplyOK,
    htbKernelId' = htbKernelId,
    htbStampId' = htbStampId,
    zbfIoTKey' = zbfIoTKey,
    zbfLastKey' = zbfLastKey,
    zbfKernelKey' = zbfKernelKey,
  }

  // Enter finishWrite loop check under c.Mu
  action writerFinishLoopCheck = all {
    (writerState == "holding_gate" or writerState == "check_loop"),
    if (clearEpoch != writerObservedEpoch) all {
      writerState' = "saving_deferred",
      writerObservedEpoch' = clearEpoch,
      writerSnapshotEpoch' = clearEpoch,
    } else all {
      writerState' = "idle", // Release gate atomically under c.Mu!
      writerObservedEpoch' = writerObservedEpoch,
      writerSnapshotEpoch' = writerSnapshotEpoch,
    },
    clearEpoch' = clearEpoch,
    diskEpoch' = diskEpoch,
    unsaved' = unsaved,
    desiredUp' = desiredUp,
    desiredDown' = desiredDown,
    appliedUp' = appliedUp,
    appliedDown' = appliedDown,
    upDirty' = upDirty,
    downDirty' = downDirty,
    kernelUp' = kernelUp,
    kernelDown' = kernelDown,
    lastApplyOK' = lastApplyOK,
    htbKernelId' = htbKernelId,
    htbStampId' = htbStampId,
    zbfIoTKey' = zbfIoTKey,
    zbfLastKey' = zbfLastKey,
    zbfKernelKey' = zbfKernelKey,
  }

  // Complete one deferred save (disk write + noteSaved), then return to check_loop
  // BEFORE releasing gate!
  action writerCompleteDeferredSave = all {
    writerState == "saving_deferred",
    diskEpoch' = writerSnapshotEpoch,
    unsaved' = if (writerSnapshotEpoch == clearEpoch) false else unsaved,
    writerState' = "check_loop",
    writerObservedEpoch' = writerObservedEpoch,
    writerSnapshotEpoch' = writerSnapshotEpoch,
    clearEpoch' = clearEpoch,
    desiredUp' = desiredUp,
    desiredDown' = desiredDown,
    appliedUp' = appliedUp,
    appliedDown' = appliedDown,
    upDirty' = upDirty,
    downDirty' = downDirty,
    kernelUp' = kernelUp,
    kernelDown' = kernelDown,
    lastApplyOK' = lastApplyOK,
    htbKernelId' = htbKernelId,
    htbStampId' = htbStampId,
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
      nondet dmut = oneOf(Set(true, false))
      applyDevicePlanV2(nu, nd, uok, dok, umut, dmut)
    },
    {
      nondet cleared = oneOf(Set(true, false))
      downloadClearV2(cleared)
    },
    {
      nondet nid = oneOf(Set(1, 2))
      nondet addok = oneOf(Set(true, false))
      downloadInstallV2(nid, addok)
    },
    {
      nondet k = oneOf(Set(0, 1, 2))
      zbfChangeIoT(k)
    },
    {
      nondet ok = oneOf(Set(true, false))
      reconcileZBFV2(ok)
    },
    writerAcquireGate,
    rescueClear,
    writerFinishLoopCheck,
    writerCompleteDeferredSave,
  }

  val invNoGhostEnforcement =
    lastApplyOK implies (kernelUp == appliedUp and kernelDown == appliedDown)

  val invNoOrphanedHTBQueue =
    (htbKernelId != 0) implies (htbStampId == htbKernelId)

  val invZbfRetryOnFailure =
    (zbfKernelKey != zbfIoTKey) implies (zbfLastKey != zbfIoTKey)

  val invNoDroppedRescueClear =
    (writerState == "idle") implies (diskEpoch == clearEpoch and not(unsaved))

  val invAll = all {
    invNoGhostEnforcement,
    invNoOrphanedHTBQueue,
    invZbfRetryOnFailure,
    invNoDroppedRescueClear,
  }
}
