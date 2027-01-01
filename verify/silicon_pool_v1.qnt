// Wave 5 [WITN] Buggy v1 model of M4a Small-Model Hub cold workers (OCR + Aligner):
// Reproduces two real concurrency/budget bugs:
//   1. Uncoordinated dual cold loads exceed the 4 GB cold budget (OOM!)
//   2. Idle-TTL reaper evicts a worker while a client is mid-request (use-after-evict!)
module silicon_pool_v1 {
  pure val COLD_BUDGET: int = 4
  pure val OCR_MEM: int = 3
  pure val ALIGN_MEM: int = 2

  var ocrLoaded: bool
  var alignLoaded: bool
  var c1State: str     // "idle" | "using_ocr" | "using_align"
  var c2State: str     // "idle" | "using_ocr" | "using_align"

  action init = all {
    ocrLoaded' = false,
    alignLoaded' = false,
    c1State' = "idle",
    c2State' = "idle",
  }

  // Buggy v1: each client checks only if its own model <= COLD_BUDGET, ignoring the other loaded worker
  action c1StartOcr = all {
    c1State == "idle",
    OCR_MEM <= COLD_BUDGET,
    ocrLoaded' = true,
    alignLoaded' = alignLoaded,
    c1State' = "using_ocr",
    c2State' = c2State,
  }

  action c2StartAlign = all {
    c2State == "idle",
    ALIGN_MEM <= COLD_BUDGET,
    alignLoaded' = true,
    ocrLoaded' = ocrLoaded,
    c1State' = c1State,
    c2State' = "using_align",
  }

  // Buggy v1: idle reaper does not check active refcounts before evicting!
  action reaperEvictOcr = all {
    ocrLoaded == true,
    ocrLoaded' = false,
    alignLoaded' = alignLoaded,
    c1State' = c1State,
    c2State' = c2State,
  }

  action c1Finish = all {
    c1State != "idle",
    c1State' = "idle",
    c2State' = c2State,
    ocrLoaded' = ocrLoaded,
    alignLoaded' = alignLoaded,
  }

  action c2Finish = all {
    c2State != "idle",
    c2State' = "idle",
    c1State' = c1State,
    ocrLoaded' = ocrLoaded,
    alignLoaded' = alignLoaded,
  }

  action step = any {
    c1StartOcr,
    c2StartAlign,
    reaperEvictOcr,
    c1Finish,
    c2Finish,
  }

  val usedColdMem: int =
    (if (ocrLoaded) OCR_MEM else 0) + (if (alignLoaded) ALIGN_MEM else 0)

  val invBudget = usedColdMem <= COLD_BUDGET
  val invPinned = and(
    (c1State == "using_ocr" implies ocrLoaded),
    (c2State == "using_align" implies alignLoaded)
  )
  val invAll = and(invBudget, invPinned)
}
