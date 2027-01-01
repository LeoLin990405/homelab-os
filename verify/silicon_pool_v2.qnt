// Wave 5 Verified v2 model of M4a/M5 MemoryBudgetedPool:
//   - Atomic budget reservation + LRU eviction of unpinned (refs == 0) cold workers
//   - Refcount pinning guarantees idle-TTL reaper NEVER evicts an active worker
//   - Includes witnessColdCycle reachability check (expected to FAIL when checked as witness)
module silicon_pool_v2 {
  pure val COLD_BUDGET: int = 4
  pure val OCR_MEM: int = 3
  pure val ALIGN_MEM: int = 2

  var ocrLoaded: bool
  var alignLoaded: bool
  var ocrRefs: int
  var alignRefs: int
  var c1State: str     // "idle" | "using_ocr" | "using_align"
  var c2State: str     // "idle" | "using_ocr" | "using_align"
  var completedReclaims: int

  action init = all {
    ocrLoaded' = false,
    alignLoaded' = false,
    ocrRefs' = 0,
    alignRefs' = 0,
    c1State' = "idle",
    c2State' = "idle",
    completedReclaims' = 0,
  }

  pure def memUsed(o: bool, a: bool): int =
    (if (o) OCR_MEM else 0) + (if (a) ALIGN_MEM else 0)

  action c1AcquireOcr = all {
    c1State == "idle",
    if (ocrLoaded) {
      all {
        ocrLoaded' = true,
        alignLoaded' = alignLoaded,
        ocrRefs' = ocrRefs + 1,
        alignRefs' = alignRefs,
        c1State' = "using_ocr",
        c2State' = c2State,
        completedReclaims' = completedReclaims,
      }
    } else if (memUsed(false, alignLoaded) + OCR_MEM <= COLD_BUDGET) {
      all {
        ocrLoaded' = true,
        alignLoaded' = alignLoaded,
        ocrRefs' = ocrRefs + 1,
        alignRefs' = alignRefs,
        c1State' = "using_ocr",
        c2State' = c2State,
        completedReclaims' = completedReclaims,
      }
    } else all {
      // Evict unpinned aligner atomically to make room
      alignLoaded == true,
      alignRefs == 0,
      OCR_MEM <= COLD_BUDGET,
      ocrLoaded' = true,
      alignLoaded' = false,
      ocrRefs' = 1,
      alignRefs' = 0,
      c1State' = "using_ocr",
      c2State' = c2State,
      completedReclaims' = if (completedReclaims < 2) completedReclaims + 1 else completedReclaims,
    }
  }

  action c2AcquireAlign = all {
    c2State == "idle",
    if (alignLoaded) {
      all {
        alignLoaded' = true,
        ocrLoaded' = ocrLoaded,
        alignRefs' = alignRefs + 1,
        ocrRefs' = ocrRefs,
        c2State' = "using_align",
        c1State' = c1State,
        completedReclaims' = completedReclaims,
      }
    } else if (memUsed(ocrLoaded, false) + ALIGN_MEM <= COLD_BUDGET) {
      all {
        alignLoaded' = true,
        ocrLoaded' = ocrLoaded,
        alignRefs' = alignRefs + 1,
        ocrRefs' = ocrRefs,
        c2State' = "using_align",
        c1State' = c1State,
        completedReclaims' = completedReclaims,
      }
    } else all {
      ocrLoaded == true,
      ocrRefs == 0,
      ALIGN_MEM <= COLD_BUDGET,
      alignLoaded' = true,
      ocrLoaded' = false,
      alignRefs' = 1,
      ocrRefs' = 0,
      c2State' = "using_align",
      c1State' = c1State,
      completedReclaims' = if (completedReclaims < 2) completedReclaims + 1 else completedReclaims,
    }
  }

  action c1AcquireAlign = all {
    c1State == "idle",
    alignLoaded == true,
    alignRefs' = alignRefs + 1,
    ocrRefs' = ocrRefs,
    ocrLoaded' = ocrLoaded,
    alignLoaded' = alignLoaded,
    c1State' = "using_align",
    c2State' = c2State,
    completedReclaims' = completedReclaims,
  }

  action c2AcquireOcr = all {
    c2State == "idle",
    ocrLoaded == true,
    ocrRefs' = ocrRefs + 1,
    alignRefs' = alignRefs,
    ocrLoaded' = ocrLoaded,
    alignLoaded' = alignLoaded,
    c2State' = "using_ocr",
    c1State' = c1State,
    completedReclaims' = completedReclaims,
  }

  action c1Release = all {
    c1State != "idle",
    ocrRefs' = if (c1State == "using_ocr") ocrRefs - 1 else ocrRefs,
    alignRefs' = if (c1State == "using_align") alignRefs - 1 else alignRefs,
    ocrLoaded' = ocrLoaded,
    alignLoaded' = alignLoaded,
    c1State' = "idle",
    c2State' = c2State,
    completedReclaims' = completedReclaims,
  }

  action c2Release = all {
    c2State != "idle",
    ocrRefs' = if (c2State == "using_ocr") ocrRefs - 1 else ocrRefs,
    alignRefs' = if (c2State == "using_align") alignRefs - 1 else alignRefs,
    ocrLoaded' = ocrLoaded,
    alignLoaded' = alignLoaded,
    c2State' = "idle",
    c1State' = c1State,
    completedReclaims' = completedReclaims,
  }

  action reaperEvictOcr = all {
    ocrLoaded == true,
    ocrRefs == 0,
    ocrLoaded' = false,
    alignLoaded' = alignLoaded,
    ocrRefs' = 0,
    alignRefs' = alignRefs,
    c1State' = c1State,
    c2State' = c2State,
    completedReclaims' = if (completedReclaims < 2) completedReclaims + 1 else completedReclaims,
  }

  action reaperEvictAlign = all {
    alignLoaded == true,
    alignRefs == 0,
    alignLoaded' = false,
    ocrLoaded' = ocrLoaded,
    ocrRefs' = ocrRefs,
    alignRefs' = 0,
    c1State' = c1State,
    c2State' = c2State,
    completedReclaims' = if (completedReclaims < 2) completedReclaims + 1 else completedReclaims,
  }

  action step = any {
    c1AcquireOcr,
    c2AcquireAlign,
    c1AcquireAlign,
    c2AcquireOcr,
    c1Release,
    c2Release,
    reaperEvictOcr,
    reaperEvictAlign,
  }

  val invBudget = memUsed(ocrLoaded, alignLoaded) <= COLD_BUDGET
  val invRefAccuracy = and(
    ocrRefs == (if (c1State == "using_ocr") 1 else 0) + (if (c2State == "using_ocr") 1 else 0),
    alignRefs == (if (c1State == "using_align") 1 else 0) + (if (c2State == "using_align") 1 else 0)
  )
  val invPinned = and(
    (ocrRefs > 0 implies ocrLoaded),
    (alignRefs > 0 implies alignLoaded)
  )
  val invAll = and(invBudget, invRefAccuracy, invPinned)

  // Reachability witness: MUST FAIL so we prove cold load -> serve -> release -> reclaim is reachable
  val witnessNoReclaim = completedReclaims == 0
}
