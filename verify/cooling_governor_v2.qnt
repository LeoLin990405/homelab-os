// Quint formal model of M5 Dual-Cooling Governor v2.0 (matches patched ~/bin/homelab-cooler)
// Proves all 3 hardware safety invariants hold across every reachable state:
//   1. invDewSafeZeroTEC: dewDelta >= 7C => cooler == "const" (0% active TEC)
//   2. invEmergencyThermalProtection: peakTemp >= 86C => fan == "max" (preempts manualHold & disabled)
//   3. invNoMaxFanLatch: peakTemp <= 74C => fan != "max" (including emergency cleanup when disabled/manualHold!)

module cooling_governor_v2 {
  pure val BOOST_TEMP = 65
  pure val MAX_TEMP = 78
  pure val MAX_RELEASE_TEMP = 74
  pure val EMERGENCY_TEMP = 86
  pure val COOL_TEMP = 54
  pure val DEW_GUARD = 7

  var cooler: str       // "conservative" | "strong" | "const"
  var fan: str          // "auto" | "boost" | "max"
  var manualHold: bool
  var autoEnabled: bool
  var emergencyActive: bool
  var peakTemp: int
  var dewDelta: int

  action init = all {
    cooler' = "conservative",
    fan' = "auto",
    manualHold' = false,
    autoEnabled' = true,
    emergencyActive' = false,
    peakTemp' = 45,
    dewDelta' = 1,
  }

  action userManualEco = all {
    cooler' = "conservative",
    fan' = "auto",
    manualHold' = true,
    autoEnabled' = autoEnabled,
    emergencyActive' = false,
    peakTemp' = 45,
    dewDelta' = 1,
  }

  action toggleAuto = all {
    cooler' = cooler,
    fan' = fan,
    manualHold' = manualHold,
    autoEnabled' = not(autoEnabled),
    emergencyActive' = emergencyActive,
    peakTemp' = peakTemp,
    dewDelta' = dewDelta,
  }

  action autoTickV2(t: int, d: int): bool = {
    val isStrong = (cooler == "strong")
    val nextEmergency =
      if (t >= EMERGENCY_TEMP or (d >= DEW_GUARD and t >= MAX_TEMP) or (autoEnabled and not(manualHold) and t >= MAX_TEMP)) true
      else if (t <= MAX_RELEASE_TEMP) false
      else emergencyActive

    val nextCooler =
      if (d >= DEW_GUARD) "const"
      else if (t >= EMERGENCY_TEMP) "strong"
      else if (not(autoEnabled) or manualHold) cooler
      else if (t >= BOOST_TEMP) "strong"
      else if (t <= COOL_TEMP and isStrong) "conservative"
      else cooler

    val nextFan =
      if (d >= DEW_GUARD) (
        if (t >= MAX_TEMP) "max"
        else if (t >= BOOST_TEMP) (if (fan == "max" and t <= MAX_RELEASE_TEMP) "boost" else if (fan == "max") "max" else "boost")
        else if (t <= COOL_TEMP) "auto"
        else if (fan == "max" and t <= MAX_RELEASE_TEMP) "boost"
        else fan
      )
      else if (t >= EMERGENCY_TEMP) "max"
      else if (not(autoEnabled) or manualHold) (
        if (emergencyActive and t <= MAX_RELEASE_TEMP and fan == "max") (
          if (t <= COOL_TEMP) "auto" else "boost"
        ) else fan
      )
      else if (t >= MAX_TEMP) "max"
      else if (t >= BOOST_TEMP) (if (fan == "max" and t <= MAX_RELEASE_TEMP) "boost" else if (fan == "max") "max" else "boost")
      else if (t <= COOL_TEMP and fan != "auto") "auto"
      else if (fan == "max" and t <= MAX_RELEASE_TEMP) "boost"
      else fan

    all {
      peakTemp' = t,
      dewDelta' = d,
      cooler' = nextCooler,
      fan' = nextFan,
      manualHold' = manualHold,
      autoEnabled' = autoEnabled,
      emergencyActive' = nextEmergency,
    }
  }

  action step = any {
    userManualEco,
    toggleAuto,
    {
      nondet t = oneOf(Set(45, 54, 65, 72, 76, 78, 88))
      nondet d = oneOf(Set(1, 5, 7, 9))
      autoTickV2(t, d)
    }
  }

  val invDewSafeZeroTEC = (dewDelta >= DEW_GUARD) implies (cooler == "const")
  val invEmergencyThermalProtection = (peakTemp >= EMERGENCY_TEMP) implies (fan == "max")
  val invNoMaxFanLatch = (peakTemp <= MAX_RELEASE_TEMP) implies (fan != "max")
}
