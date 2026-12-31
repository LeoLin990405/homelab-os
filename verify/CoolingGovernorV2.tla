---- MODULE CoolingGovernorV2 ----
EXTENDS Integers

CONSTANTS Temps, DewDeltas
VARIABLES cooler, fan, manualHold, autoEnabled, emergencyActive, peakTemp, dewDelta

BOOST_TEMP == 65
MAX_TEMP == 78
MAX_RELEASE_TEMP == 74
EMERGENCY_TEMP == 86
COOL_TEMP == 54
DEW_GUARD == 7

Init ==
    /\ cooler = "conservative"
    /\ fan = "auto"
    /\ manualHold = FALSE
    /\ autoEnabled = TRUE
    /\ emergencyActive = FALSE
    /\ peakTemp = 45
    /\ dewDelta = 1

UserManualEco ==
    /\ cooler' = "conservative"
    /\ fan' = "auto"
    /\ manualHold' = TRUE
    /\ autoEnabled' = autoEnabled
    /\ emergencyActive' = FALSE
    /\ peakTemp' = 45
    /\ dewDelta' = 1

ToggleAuto ==
    /\ cooler' = cooler
    /\ fan' = fan
    /\ manualHold' = manualHold
    /\ autoEnabled' = ~autoEnabled
    /\ emergencyActive' = emergencyActive
    /\ peakTemp' = peakTemp
    /\ dewDelta' = dewDelta

AutoTick(t, d) ==
    /\ peakTemp' = t
    /\ dewDelta' = d
    /\ emergencyActive' =
        IF t >= EMERGENCY_TEMP \/ (d >= DEW_GUARD /\ t >= MAX_TEMP) \/ (autoEnabled /\ ~manualHold /\ t >= MAX_TEMP) THEN TRUE
        ELSE IF t <= MAX_RELEASE_TEMP THEN FALSE
        ELSE emergencyActive
    /\ cooler' =
        IF d >= DEW_GUARD THEN "const"
        ELSE IF t >= EMERGENCY_TEMP THEN "strong"
        ELSE IF (~autoEnabled \/ manualHold) THEN cooler
        ELSE IF t >= BOOST_TEMP THEN "strong"
        ELSE IF (t <= COOL_TEMP /\ cooler = "strong") THEN "conservative"
        ELSE cooler
    /\ fan' =
        IF d >= DEW_GUARD THEN
            IF t >= MAX_TEMP THEN "max"
            ELSE IF t >= BOOST_TEMP THEN
                IF (fan = "max" /\ t <= MAX_RELEASE_TEMP) THEN "boost"
                ELSE IF fan = "max" THEN "max"
                ELSE "boost"
            ELSE IF t <= COOL_TEMP THEN "auto"
            ELSE IF (fan = "max" /\ t <= MAX_RELEASE_TEMP) THEN "boost"
            ELSE fan
        ELSE IF t >= EMERGENCY_TEMP THEN "max"
        ELSE IF (~autoEnabled \/ manualHold) THEN
            IF (emergencyActive /\ t <= MAX_RELEASE_TEMP /\ fan = "max") THEN
                IF t <= COOL_TEMP THEN "auto" ELSE "boost"
            ELSE fan
        ELSE IF t >= MAX_TEMP THEN "max"
        ELSE IF t >= BOOST_TEMP THEN
            IF (fan = "max" /\ t <= MAX_RELEASE_TEMP) THEN "boost"
            ELSE IF fan = "max" THEN "max"
            ELSE "boost"
        ELSE IF (t <= COOL_TEMP /\ fan /= "auto") THEN "auto"
        ELSE IF (fan = "max" /\ t <= MAX_RELEASE_TEMP) THEN "boost"
        ELSE fan
    /\ manualHold' = manualHold
    /\ autoEnabled' = autoEnabled

Next ==
    \/ UserManualEco
    \/ ToggleAuto
    \/ \E t \in Temps, d \in DewDeltas : AutoTick(t, d)

Spec == Init /\ [][Next]_<<cooler, fan, manualHold, autoEnabled, emergencyActive, peakTemp, dewDelta>>

InvDewSafeZeroTEC == (dewDelta >= DEW_GUARD) => (cooler = "const")
InvEmergencyThermalProtection == (peakTemp >= EMERGENCY_TEMP) => (fan = "max")
InvNoMaxFanLatch == (peakTemp <= MAX_RELEASE_TEMP) => (fan /= "max")

====
