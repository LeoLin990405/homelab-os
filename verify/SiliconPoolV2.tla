---- MODULE SiliconPoolV2 ----
EXTENDS Naturals

CONSTANTS ColdBudget, OcrMem, AlignMem

VARIABLES ocrLoaded, alignLoaded, ocrRefs, alignRefs, c1State, c2State, reclaims

vars == <<ocrLoaded, alignLoaded, ocrRefs, alignRefs, c1State, c2State, reclaims>>

MemUsed(o, a) == (IF o THEN OcrMem ELSE 0) + (IF a THEN AlignMem ELSE 0)

Init ==
  /\ ocrLoaded = FALSE
  /\ alignLoaded = FALSE
  /\ ocrRefs = 0
  /\ alignRefs = 0
  /\ c1State = "idle"
  /\ c2State = "idle"
  /\ reclaims = 0

C1AcquireOcr ==
  /\ c1State = "idle"
  /\ \/ /\ ocrLoaded = TRUE
        /\ ocrRefs' = ocrRefs + 1
        /\ UNCHANGED <<ocrLoaded, alignLoaded, alignRefs, c2State, reclaims>>
     \/ /\ ocrLoaded = FALSE
        /\ MemUsed(FALSE, alignLoaded) + OcrMem <= ColdBudget
        /\ ocrLoaded' = TRUE
        /\ ocrRefs' = 1
        /\ UNCHANGED <<alignLoaded, alignRefs, c2State, reclaims>>
     \/ /\ ocrLoaded = FALSE
        /\ alignLoaded = TRUE
        /\ alignRefs = 0
        /\ OcrMem <= ColdBudget
        /\ ocrLoaded' = TRUE
        /\ alignLoaded' = FALSE
        /\ ocrRefs' = 1
        /\ alignRefs' = 0
        /\ reclaims' = IF reclaims < 2 THEN reclaims + 1 ELSE reclaims
        /\ UNCHANGED c2State
  /\ c1State' = "using_ocr"

C2AcquireAlign ==
  /\ c2State = "idle"
  /\ \/ /\ alignLoaded = TRUE
        /\ alignRefs' = alignRefs + 1
        /\ UNCHANGED <<ocrLoaded, alignLoaded, ocrRefs, c1State, reclaims>>
     \/ /\ alignLoaded = FALSE
        /\ MemUsed(ocrLoaded, FALSE) + AlignMem <= ColdBudget
        /\ alignLoaded' = TRUE
        /\ alignRefs' = 1
        /\ UNCHANGED <<ocrLoaded, ocrRefs, c1State, reclaims>>
     \/ /\ alignLoaded = FALSE
        /\ ocrLoaded = TRUE
        /\ ocrRefs = 0
        /\ AlignMem <= ColdBudget
        /\ alignLoaded' = TRUE
        /\ ocrLoaded' = FALSE
        /\ alignRefs' = 1
        /\ ocrRefs' = 0
        /\ reclaims' = IF reclaims < 2 THEN reclaims + 1 ELSE reclaims
        /\ UNCHANGED c1State
  /\ c2State' = "using_align"

C1JoinAlign ==
  /\ c1State = "idle"
  /\ alignLoaded = TRUE
  /\ alignRefs' = alignRefs + 1
  /\ c1State' = "using_align"
  /\ UNCHANGED <<ocrLoaded, alignLoaded, ocrRefs, c2State, reclaims>>

C2JoinOcr ==
  /\ c2State = "idle"
  /\ ocrLoaded = TRUE
  /\ ocrRefs' = ocrRefs + 1
  /\ c2State' = "using_ocr"
  /\ UNCHANGED <<ocrLoaded, alignLoaded, alignRefs, c1State, reclaims>>

C1Release ==
  /\ c1State /= "idle"
  /\ ocrRefs' = IF c1State = "using_ocr" THEN ocrRefs - 1 ELSE ocrRefs
  /\ alignRefs' = IF c1State = "using_align" THEN alignRefs - 1 ELSE alignRefs
  /\ c1State' = "idle"
  /\ UNCHANGED <<ocrLoaded, alignLoaded, c2State, reclaims>>

C2Release ==
  /\ c2State /= "idle"
  /\ ocrRefs' = IF c2State = "using_ocr" THEN ocrRefs - 1 ELSE ocrRefs
  /\ alignRefs' = IF c2State = "using_align" THEN alignRefs - 1 ELSE alignRefs
  /\ c2State' = "idle"
  /\ UNCHANGED <<ocrLoaded, alignLoaded, c1State, reclaims>>

ReaperEvictOcr ==
  /\ ocrLoaded = TRUE
  /\ ocrRefs = 0
  /\ ocrLoaded' = FALSE
  /\ reclaims' = IF reclaims < 2 THEN reclaims + 1 ELSE reclaims
  /\ UNCHANGED <<alignLoaded, ocrRefs, alignRefs, c1State, c2State>>

ReaperEvictAlign ==
  /\ alignLoaded = TRUE
  /\ alignRefs = 0
  /\ alignLoaded' = FALSE
  /\ reclaims' = IF reclaims < 2 THEN reclaims + 1 ELSE reclaims
  /\ UNCHANGED <<ocrLoaded, ocrRefs, alignRefs, c1State, c2State>>

Next ==
  \/ C1AcquireOcr
  \/ C2AcquireAlign
  \/ C1JoinAlign
  \/ C2JoinOcr
  \/ C1Release
  \/ C2Release
  \/ ReaperEvictOcr
  \/ ReaperEvictAlign

Spec == Init /\ [][Next]_vars

TypeOK ==
  /\ ocrLoaded \in BOOLEAN
  /\ alignLoaded \in BOOLEAN
  /\ ocrRefs \in 0..2
  /\ alignRefs \in 0..2
  /\ c1State \in {"idle", "using_ocr", "using_align"}
  /\ c2State \in {"idle", "using_ocr", "using_align"}
  /\ reclaims \in 0..2

InvBudget == MemUsed(ocrLoaded, alignLoaded) <= ColdBudget

InvRefAccuracy ==
  /\ ocrRefs = (IF c1State = "using_ocr" THEN 1 ELSE 0) + (IF c2State = "using_ocr" THEN 1 ELSE 0)
  /\ alignRefs = (IF c1State = "using_align" THEN 1 ELSE 0) + (IF c2State = "using_align" THEN 1 ELSE 0)

InvPinned ==
  /\ (ocrRefs > 0 => ocrLoaded = TRUE)
  /\ (alignRefs > 0 => alignLoaded = TRUE)
====
