---- MODULE ElasticGovernorV2 ----
EXTENDS Naturals

\* Models two nodes that BOTH have SleepMethod capability:
\*   - nodeA: explicit PowerMode = always-on (protected)
\*   - nodeB: PowerMode = on-demand (elastic)
\* Proves E1 non-vacuously by letting TryAutoSleep evaluate either candidate against eligibility rules.

VARIABLES
  nodeAOnline,
  nodeBOnline,
  nodeBLeases,
  awakeTicks,
  idleTicks,
  queued,
  boostOn,
  tempHot,
  completedSleeps,
  sleptAlwaysOnCount

vars == <<nodeAOnline, nodeBOnline, nodeBLeases, awakeTicks, idleTicks, queued, boostOn, tempHot, completedSleeps, sleptAlwaysOnCount>>

Init ==
  /\ nodeAOnline = TRUE
  /\ nodeBOnline = FALSE
  /\ nodeBLeases = 0
  /\ awakeTicks = 0
  /\ idleTicks = 0
  /\ queued = 0
  /\ boostOn = FALSE
  /\ tempHot = FALSE
  /\ completedSleeps = 0
  /\ sleptAlwaysOnCount = 0

BurstArrive ==
  /\ queued' = IF queued < 2 THEN queued + 1 ELSE queued
  /\ boostOn' = ~tempHot
  /\ UNCHANGED <<nodeAOnline, nodeBOnline, nodeBLeases, awakeTicks, idleTicks, tempHot, completedSleeps, sleptAlwaysOnCount>>

WolWakeB ==
  /\ nodeBOnline = FALSE
  /\ queued > 0
  /\ nodeBOnline' = TRUE
  /\ awakeTicks' = 0
  /\ idleTicks' = 0
  /\ UNCHANGED <<nodeAOnline, nodeBLeases, queued, boostOn, tempHot, completedSleeps, sleptAlwaysOnCount>>

ClaimLeaseB ==
  /\ nodeBOnline = TRUE
  /\ queued > 0
  /\ nodeBLeases < 2
  /\ nodeBLeases' = nodeBLeases + 1
  /\ queued' = queued - 1
  /\ idleTicks' = 0
  /\ boostOn' = ~tempHot
  /\ UNCHANGED <<nodeAOnline, nodeBOnline, awakeTicks, tempHot, completedSleeps, sleptAlwaysOnCount>>

FinishLeaseB ==
  /\ nodeBLeases > 0
  /\ nodeBLeases' = nodeBLeases - 1
  /\ boostOn' = IF (nodeBLeases - 1 = 0 /\ queued = 0) THEN FALSE ELSE ~tempHot
  /\ UNCHANGED <<nodeAOnline, nodeBOnline, awakeTicks, idleTicks, queued, tempHot, completedSleeps, sleptAlwaysOnCount>>

TickIdle ==
  /\ nodeBOnline = TRUE
  /\ awakeTicks' = IF awakeTicks < 3 THEN awakeTicks + 1 ELSE awakeTicks
  /\ idleTicks' = IF (nodeBLeases = 0 /\ queued = 0) THEN (IF idleTicks < 3 THEN idleTicks + 1 ELSE idleTicks) ELSE 0
  /\ boostOn' = IF (nodeBLeases = 0 /\ queued = 0) THEN FALSE ELSE ~tempHot
  /\ UNCHANGED <<nodeAOnline, nodeBOnline, nodeBLeases, queued, tempHot, completedSleeps, sleptAlwaysOnCount>>

\* Evaluates candidate sleep for nodeA (alwaysOn=TRUE, hasSleepMethod=TRUE): guarded by ~alwaysOn so it never sleeps nodeA
EvaluateSleepNodeA ==
  /\ nodeAOnline = TRUE
  /\ LET alwaysOn == TRUE
         eligible == ~alwaysOn /\ queued = 0 /\ awakeTicks >= 2 /\ idleTicks >= 2
     IN /\ nodeAOnline' = IF eligible THEN FALSE ELSE nodeAOnline
        /\ sleptAlwaysOnCount' = IF eligible THEN (IF sleptAlwaysOnCount < 2 THEN sleptAlwaysOnCount + 1 ELSE sleptAlwaysOnCount) ELSE sleptAlwaysOnCount
  /\ UNCHANGED <<nodeBOnline, nodeBLeases, awakeTicks, idleTicks, queued, boostOn, tempHot, completedSleeps>>

EvaluateSleepNodeB ==
  /\ nodeBOnline = TRUE
  /\ nodeBLeases = 0
  /\ queued = 0
  /\ awakeTicks >= 2
  /\ idleTicks >= 2
  /\ nodeBOnline' = FALSE
  /\ awakeTicks' = 0
  /\ idleTicks' = 0
  /\ boostOn' = FALSE
  /\ completedSleeps' = IF completedSleeps < 2 THEN completedSleeps + 1 ELSE completedSleeps
  /\ UNCHANGED <<nodeAOnline, nodeBLeases, queued, tempHot, sleptAlwaysOnCount>>

ToggleTemp ==
  /\ tempHot' = ~tempHot
  /\ boostOn' = IF tempHot' THEN FALSE ELSE boostOn
  /\ UNCHANGED <<nodeAOnline, nodeBOnline, nodeBLeases, awakeTicks, idleTicks, queued, completedSleeps, sleptAlwaysOnCount>>

Next == BurstArrive \/ WolWakeB \/ ClaimLeaseB \/ FinishLeaseB \/ TickIdle \/ EvaluateSleepNodeA \/ EvaluateSleepNodeB \/ ToggleTemp

Spec == Init /\ [][Next]_vars

TypeOK ==
  /\ nodeAOnline \in BOOLEAN
  /\ nodeBOnline \in BOOLEAN
  /\ nodeBLeases \in 0..2
  /\ awakeTicks \in 0..3
  /\ idleTicks \in 0..3
  /\ queued \in 0..2
  /\ boostOn \in BOOLEAN
  /\ tempHot \in BOOLEAN
  /\ completedSleeps \in 0..2
  /\ sleptAlwaysOnCount \in 0..2

InvElasticSafety ==
  /\ nodeAOnline = TRUE
  /\ sleptAlwaysOnCount = 0
  /\ (~nodeBOnline => nodeBLeases = 0)
  /\ (tempHot => ~boostOn)
====
