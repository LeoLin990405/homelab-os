---- MODULE WorkQueueV2 ----
EXTENDS Naturals

VARIABLES status, curFence, staleFence, attempt, videoBoost, bgRunning, staleWriteOccurred

vars == <<status, curFence, staleFence, attempt, videoBoost, bgRunning, staleWriteOccurred>>

Init ==
  /\ status = 0
  /\ curFence = 0
  /\ staleFence = 0
  /\ attempt = 0
  /\ videoBoost = FALSE
  /\ bgRunning = FALSE
  /\ staleWriteOccurred = FALSE

Claim ==
  /\ status = 0
  /\ attempt < 3
  /\ curFence < 4
  /\ status' = 1
  /\ curFence' = curFence + 1
  /\ attempt' = attempt + 1
  /\ UNCHANGED <<staleFence, videoBoost, bgRunning, staleWriteOccurred>>

ExpireLease ==
  /\ status = 1
  /\ status' = IF attempt < 3 THEN 0 ELSE 3
  /\ staleFence' = curFence
  /\ UNCHANGED <<curFence, attempt, videoBoost, bgRunning, staleWriteOccurred>>

CompleteValid ==
  /\ status = 1
  /\ status' = 2
  /\ UNCHANGED <<curFence, staleFence, attempt, videoBoost, bgRunning, staleWriteOccurred>>

RejectStale ==
  /\ status = 1
  /\ staleFence > 0
  /\ staleFence # curFence
  /\ UNCHANGED vars

ReplayDLQ ==
  /\ status = 3
  /\ status' = 0
  /\ attempt' = 0
  /\ UNCHANGED <<curFence, staleFence, videoBoost, bgRunning, staleWriteOccurred>>

StartBg ==
  /\ ~videoBoost
  /\ bgRunning' = TRUE
  /\ UNCHANGED <<status, curFence, staleFence, attempt, videoBoost, staleWriteOccurred>>

ToggleVideo ==
  /\ videoBoost' = ~videoBoost
  /\ bgRunning' = IF videoBoost' THEN FALSE ELSE bgRunning
  /\ UNCHANGED <<status, curFence, staleFence, attempt, staleWriteOccurred>>

Next == Claim \/ ExpireLease \/ CompleteValid \/ RejectStale \/ ReplayDLQ \/ StartBg \/ ToggleVideo

Spec == Init /\ [][Next]_vars

TypeOK ==
  /\ status \in 0..3
  /\ curFence \in 0..4
  /\ staleFence \in 0..4
  /\ attempt \in 0..3
  /\ videoBoost \in BOOLEAN
  /\ bgRunning \in BOOLEAN
  /\ staleWriteOccurred \in BOOLEAN

InvWorkQueueSafety ==
  /\ ~staleWriteOccurred
  /\ attempt <= 3
  /\ (videoBoost => ~bgRunning)
====
