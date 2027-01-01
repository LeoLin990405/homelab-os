---- MODULE WorkQueueV2 ----
EXTENDS Naturals

VARIABLES status, curFence, w1Fence, w2Fence, lastCommitFence, staleAttempts, attempt, videoBoost, bgRunning, bgPauseRequested, bgAdmittedUnderVideo

vars == <<status, curFence, w1Fence, w2Fence, lastCommitFence, staleAttempts, attempt, videoBoost, bgRunning, bgPauseRequested, bgAdmittedUnderVideo>>

Init ==
  /\ status = 0
  /\ curFence = 0
  /\ w1Fence = 0
  /\ w2Fence = 0
  /\ lastCommitFence = 0
  /\ staleAttempts = 0
  /\ attempt = 0
  /\ videoBoost = FALSE
  /\ bgRunning = FALSE
  /\ bgPauseRequested = FALSE
  /\ bgAdmittedUnderVideo = FALSE

ClaimW1 ==
  /\ status = 0
  /\ attempt < 3
  /\ curFence < 4
  /\ status' = 1
  /\ curFence' = curFence + 1
  /\ w1Fence' = curFence + 1
  /\ attempt' = attempt + 1
  /\ UNCHANGED <<w2Fence, lastCommitFence, staleAttempts, videoBoost, bgRunning, bgPauseRequested, bgAdmittedUnderVideo>>

ClaimW2 ==
  /\ status = 0
  /\ attempt < 3
  /\ curFence < 4
  /\ status' = 1
  /\ curFence' = curFence + 1
  /\ w2Fence' = curFence + 1
  /\ attempt' = attempt + 1
  /\ UNCHANGED <<w1Fence, lastCommitFence, staleAttempts, videoBoost, bgRunning, bgPauseRequested, bgAdmittedUnderVideo>>

ExpireLease ==
  /\ status = 1
  /\ status' = IF attempt < 3 THEN 0 ELSE 3
  /\ UNCHANGED <<curFence, w1Fence, w2Fence, lastCommitFence, staleAttempts, attempt, videoBoost, bgRunning, bgPauseRequested, bgAdmittedUnderVideo>>

AttemptComplete(wf) ==
  /\ status = 1
  /\ wf > 0
  /\ IF wf = curFence
     THEN /\ status' = 2
          /\ lastCommitFence' = wf
          /\ staleAttempts' = staleAttempts
     ELSE /\ status' = status
          /\ lastCommitFence' = lastCommitFence
          /\ staleAttempts' = IF staleAttempts < 2 THEN staleAttempts + 1 ELSE staleAttempts
  /\ UNCHANGED <<curFence, w1Fence, w2Fence, attempt, videoBoost, bgRunning, bgPauseRequested, bgAdmittedUnderVideo>>

ReplayDLQ ==
  /\ status = 3
  /\ status' = 0
  /\ attempt' = 0
  /\ UNCHANGED <<curFence, w1Fence, w2Fence, lastCommitFence, staleAttempts, videoBoost, bgRunning, bgPauseRequested, bgAdmittedUnderVideo>>

StartBg ==
  /\ ~videoBoost
  /\ ~bgRunning
  /\ bgRunning' = TRUE
  /\ bgPauseRequested' = FALSE
  /\ bgAdmittedUnderVideo' = videoBoost
  /\ UNCHANGED <<status, curFence, w1Fence, w2Fence, lastCommitFence, staleAttempts, attempt, videoBoost>>

ToggleVideo ==
  /\ videoBoost' = ~videoBoost
  /\ bgPauseRequested' = IF (videoBoost' /\ bgRunning) THEN TRUE ELSE FALSE
  /\ UNCHANGED <<status, curFence, w1Fence, w2Fence, lastCommitFence, staleAttempts, attempt, bgRunning, bgAdmittedUnderVideo>>

YieldBgAtCheckpoint ==
  /\ bgRunning
  /\ bgPauseRequested
  /\ bgRunning' = FALSE
  /\ bgPauseRequested' = FALSE
  /\ UNCHANGED <<status, curFence, w1Fence, w2Fence, lastCommitFence, staleAttempts, attempt, videoBoost, bgAdmittedUnderVideo>>

Next ==
  \/ ClaimW1
  \/ ClaimW2
  \/ ExpireLease
  \/ AttemptComplete(w1Fence)
  \/ AttemptComplete(w2Fence)
  \/ ReplayDLQ
  \/ StartBg
  \/ ToggleVideo
  \/ YieldBgAtCheckpoint

Spec == Init /\ [][Next]_vars

TypeOK ==
  /\ status \in 0..3
  /\ curFence \in 0..4
  /\ w1Fence \in 0..4
  /\ w2Fence \in 0..4
  /\ lastCommitFence \in 0..4
  /\ staleAttempts \in 0..2
  /\ attempt \in 0..3
  /\ videoBoost \in BOOLEAN
  /\ bgRunning \in BOOLEAN
  /\ bgPauseRequested \in BOOLEAN
  /\ bgAdmittedUnderVideo \in BOOLEAN

InvWorkQueueSafety ==
  /\ (status = 2 => lastCommitFence = curFence)
  /\ attempt <= 3
  /\ ~bgAdmittedUnderVideo
  /\ ((videoBoost /\ bgRunning) => bgPauseRequested)
====
