---- MODULE ElasticGovernorV2 ----
EXTENDS Naturals

VARIABLES
  elasticOnline,
  elasticLeases,
  awakeTicks,
  idleTicks,
  queued,
  protectedOnline,
  boostOn,
  tempHot,
  completedSleeps,
  unsafeSleepEvents

vars == <<elasticOnline, elasticLeases, awakeTicks, idleTicks, queued, protectedOnline, boostOn, tempHot, completedSleeps, unsafeSleepEvents>>

Init ==
  /\ elasticOnline = FALSE
  /\ elasticLeases = 0
  /\ awakeTicks = 0
  /\ idleTicks = 0
  /\ queued = 0
  /\ protectedOnline = TRUE
  /\ boostOn = FALSE
  /\ tempHot = FALSE
  /\ completedSleeps = 0
  /\ unsafeSleepEvents = 0

BurstArrive ==
  /\ queued' = IF queued < 2 THEN queued + 1 ELSE queued
  /\ boostOn' = ~tempHot
  /\ UNCHANGED <<elasticOnline, elasticLeases, awakeTicks, idleTicks, protectedOnline, tempHot, completedSleeps, unsafeSleepEvents>>

WolWake ==
  /\ elasticOnline = FALSE
  /\ queued > 0
  /\ elasticOnline' = TRUE
  /\ awakeTicks' = 0
  /\ idleTicks' = 0
  /\ UNCHANGED <<elasticLeases, queued, protectedOnline, boostOn, tempHot, completedSleeps, unsafeSleepEvents>>

ClaimLease ==
  /\ elasticOnline = TRUE
  /\ queued > 0
  /\ elasticLeases < 2
  /\ elasticLeases' = elasticLeases + 1
  /\ queued' = queued - 1
  /\ idleTicks' = 0
  /\ boostOn' = ~tempHot
  /\ UNCHANGED <<elasticOnline, awakeTicks, protectedOnline, tempHot, completedSleeps, unsafeSleepEvents>>

FinishLease ==
  /\ elasticLeases > 0
  /\ elasticLeases' = elasticLeases - 1
  /\ boostOn' = IF (elasticLeases - 1 = 0 /\ queued = 0) THEN FALSE ELSE ~tempHot
  /\ UNCHANGED <<elasticOnline, awakeTicks, idleTicks, queued, protectedOnline, tempHot, completedSleeps, unsafeSleepEvents>>

TickIdle ==
  /\ elasticOnline = TRUE
  /\ awakeTicks' = IF awakeTicks < 3 THEN awakeTicks + 1 ELSE awakeTicks
  /\ idleTicks' = IF (elasticLeases = 0 /\ queued = 0) THEN (IF idleTicks < 3 THEN idleTicks + 1 ELSE idleTicks) ELSE 0
  /\ boostOn' = IF (elasticLeases = 0 /\ queued = 0) THEN FALSE ELSE ~tempHot
  /\ UNCHANGED <<elasticOnline, elasticLeases, queued, protectedOnline, tempHot, completedSleeps, unsafeSleepEvents>>

AutoSleep ==
  /\ elasticOnline = TRUE
  /\ elasticLeases = 0
  /\ queued = 0
  /\ awakeTicks >= 2
  /\ idleTicks >= 2
  /\ elasticOnline' = FALSE
  /\ awakeTicks' = 0
  /\ idleTicks' = 0
  /\ boostOn' = FALSE
  /\ completedSleeps' = IF completedSleeps < 2 THEN completedSleeps + 1 ELSE completedSleeps
  /\ unsafeSleepEvents' = IF (elasticLeases > 0 \/ queued > 0 \/ awakeTicks < 2 \/ idleTicks < 2) THEN unsafeSleepEvents + 1 ELSE unsafeSleepEvents
  /\ UNCHANGED <<elasticLeases, queued, protectedOnline, tempHot>>

ToggleTemp ==
  /\ tempHot' = ~tempHot
  /\ boostOn' = IF tempHot' THEN FALSE ELSE boostOn
  /\ UNCHANGED <<elasticOnline, elasticLeases, awakeTicks, idleTicks, queued, protectedOnline, completedSleeps, unsafeSleepEvents>>

Next == BurstArrive \/ WolWake \/ ClaimLease \/ FinishLease \/ TickIdle \/ AutoSleep \/ ToggleTemp

Spec == Init /\ [][Next]_vars

TypeOK ==
  /\ elasticOnline \in BOOLEAN
  /\ elasticLeases \in 0..2
  /\ awakeTicks \in 0..3
  /\ idleTicks \in 0..3
  /\ queued \in 0..2
  /\ protectedOnline \in BOOLEAN
  /\ boostOn \in BOOLEAN
  /\ tempHot \in BOOLEAN
  /\ completedSleeps \in 0..2
  /\ unsafeSleepEvents \in 0..2

InvElasticSafety ==
  /\ protectedOnline = TRUE
  /\ unsafeSleepEvents = 0
  /\ (~elasticOnline => elasticLeases = 0)
  /\ (tempHot => ~boostOn)
====
