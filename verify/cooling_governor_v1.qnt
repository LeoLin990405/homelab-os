// Quint formal model of M5 Dual-Cooling Governor (~/bin/homelab-cooler run_auto_tick)
// Checks hardware safety invariants across all combinations of:
//   - bottom Peltier cooler preset: conservative | strong | const
//   - internal SMC fan policy: auto | boost | max
//   - manualHold active / autoEnabled toggled
//   - dew-point delta (dewDeltaC) and chip peak temperature (peakTempC)

module cooling_governor_v1 {
  // Constants (thresholds from DEFAULT_POLICY)
  pure val BOOST_TEMP = 65
  pure val MAX_TEMP = 78
  pure val EMERGENCY_TEMP = 86
  pure val COOL_TEMP = 54
  pure val DEW_GUARD = 7

  var cooler: str       // "conservative" | "strong" | "const"
  var fan: str          // "auto" | "boost" | "max"
  var manualHold: bool
  var autoEnabled: bool
  var peakTemp: int     // sampled chip temp in C
  var dewDelta: int     // ambient - min(plate) in C

  action init = all {
    cooler' = "conservative",
    fan' = "auto",
    manualHold' = false,
    autoEnabled' = true,
    peakTemp' = 45,
    dewDelta' = 1,
  }

  // User clicks manual preset ("eco" sets conservative + auto + manualHold)
  action userManualEco = all {
    cooler' = "conservative",
    fan' = "auto",
    manualHold' = true,
    autoEnabled' = autoEnabled,
    peakTemp' = peakTemp,
    dewDelta' = dewDelta,
  }

  // Faithful v1.0 run_auto_tick transition
  action autoTickV1(t: int, d: int): bool = {
    val isStrong = (cooler == "strong")
    val isAggressive = (cooler == "strong")
    val nextCooler =
      if (d >= DEW_GUARD) (if (isAggressive) "conservative" else cooler)
      else if (not(autoEnabled) or manualHold) cooler
      else if (t >= MAX_TEMP) "strong"
      else if (t >= BOOST_TEMP) "strong"
      else if (t <= COOL_TEMP and isStrong) "conservative"
      else cooler

    val nextFan =
      if (d >= DEW_GUARD) (
        if (t >= MAX_TEMP) "max"
        else if (t >= BOOST_TEMP) "boost"
        else if (fan != "auto" and t <= COOL_TEMP) "auto"
        else fan
      )
      else if (not(autoEnabled) or manualHold) fan
      else if (t >= MAX_TEMP) "max"
      else if (t >= BOOST_TEMP) (if (fan == "max") "max" else "boost")
      else if (t <= COOL_TEMP and fan != "auto") "auto"
      else fan

    all {
      peakTemp' = t,
      dewDelta' = d,
      cooler' = nextCooler,
      fan' = nextFan,
      manualHold' = manualHold,
      autoEnabled' = autoEnabled,
    }
  }

  action step = any {
    userManualEco,
    {
      nondet t = oneOf(Set(45, 54, 65, 72, 78, 88))
      nondet d = oneOf(Set(1, 5, 7, 9))
      autoTickV1(t, d)
    }
  }

  // HARD SAFETY INVARIANT 1: When condensation risk triggers (dewDelta >= 7C),
  // bottom Peltier MUST drop to "const" (0% active TEC cooling), never remain in active cooling.
  val invDewSafeZeroTEC = (dewDelta >= DEW_GUARD) implies (cooler == "const")

  // HARD SAFETY INVARIANT 2: Under emergency overheat (peakTemp >= 86C),
  // internal SMC fans MUST be at "max" even if user clicked manualHold earlier.
  val invEmergencyThermalProtection = (peakTemp >= EMERGENCY_TEMP) implies (fan == "max")

  // HARD SAFETY INVARIANT 3: No screaming 7826 RPM max-fan latch when temp has cooled
  // below MAX_TEMP - 4C hysteresis band (e.g., 72C) with no emergency.
  val invNoMaxFanLatch = (peakTemp <= 72 and not(manualHold)) implies (fan != "max")
}
