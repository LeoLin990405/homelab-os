---- MODULE TidalSchedulerV2 ----
EXTENDS Naturals

VARIABLES acPower, userActive, tempHigh, running, completedJobs

vars == <<acPower, userActive, tempHigh, running, completedJobs>>

Init ==
  /\ acPower = TRUE
  /\ userActive = FALSE
  /\ tempHigh = FALSE
  /\ running = FALSE
  /\ completedJobs = 0

StartBatch ==
  /\ running = FALSE
  /\ acPower = TRUE
  /\ userActive = FALSE
  /\ tempHigh = FALSE
  /\ running' = TRUE
  /\ UNCHANGED <<acPower, userActive, tempHigh, completedJobs>>

FinishBatch ==
  /\ running = TRUE
  /\ running' = FALSE
  /\ completedJobs' = IF completedJobs < 2 THEN completedJobs + 1 ELSE completedJobs
  /\ UNCHANGED <<acPower, userActive, tempHigh>>

UserToggles ==
  /\ userActive' = ~userActive
  /\ running' = IF userActive' THEN FALSE ELSE running
  /\ UNCHANGED <<acPower, tempHigh, completedJobs>>

AcToggles ==
  /\ acPower' = ~acPower
  /\ running' = IF acPower' THEN running ELSE FALSE
  /\ UNCHANGED <<userActive, tempHigh, completedJobs>>

TempToggles ==
  /\ tempHigh' = ~tempHigh
  /\ running' = IF tempHigh' THEN FALSE ELSE running
  /\ UNCHANGED <<acPower, userActive, completedJobs>>

Next == StartBatch \/ FinishBatch \/ UserToggles \/ AcToggles \/ TempToggles

Spec == Init /\ [][Next]_vars

TypeOK ==
  /\ acPower \in BOOLEAN
  /\ userActive \in BOOLEAN
  /\ tempHigh \in BOOLEAN
  /\ running \in BOOLEAN
  /\ completedJobs \in 0..2

InvTidalSafety == running => (acPower /\ ~userActive /\ ~tempHigh)
====
