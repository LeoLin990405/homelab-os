// Wave 13 Verified v2 Elastic Full-Fleet Governor:
// Models demand-driven WoL wake, lease execution, min-awake + idle-grace hysteresis,
// safe auto-sleep (never busy, never early, never protected 24x7), and thermal-safe turbo boost.
module elastic_governor_v2 {
  var elasticOnline: bool
  var elasticLeases: int
  var awakeTicks: int
  var idleTicks: int
  var queued: int
  var protectedOnline: bool
  var boostOn: bool
  var tempHot: bool
  var completedSleeps: int
  var unsafeSleepEvents: int

  action init = all {
    elasticOnline' = false,
    elasticLeases' = 0,
    awakeTicks' = 0,
    idleTicks' = 0,
    queued' = 0,
    protectedOnline' = true,
    boostOn' = false,
    tempHot' = false,
    completedSleeps' = 0,
    unsafeSleepEvents' = 0,
  }

  action burstArrive = all {
    queued' = if (queued < 2) queued + 1 else queued,
    boostOn' = not(tempHot),
    elasticOnline' = elasticOnline,
    elasticLeases' = elasticLeases,
    awakeTicks' = awakeTicks,
    idleTicks' = idleTicks,
    protectedOnline' = protectedOnline,
    tempHot' = tempHot,
    completedSleeps' = completedSleeps,
    unsafeSleepEvents' = unsafeSleepEvents,
  }

  action wolWake = all {
    elasticOnline == false,
    queued > 0,
    elasticOnline' = true,
    awakeTicks' = 0,
    idleTicks' = 0,
    elasticLeases' = elasticLeases,
    queued' = queued,
    protectedOnline' = protectedOnline,
    boostOn' = boostOn,
    tempHot' = tempHot,
    completedSleeps' = completedSleeps,
    unsafeSleepEvents' = unsafeSleepEvents,
  }

  action claimLease = all {
    elasticOnline == true,
    queued > 0,
    elasticLeases < 2,
    elasticLeases' = elasticLeases + 1,
    queued' = queued - 1,
    idleTicks' = 0,
    boostOn' = not(tempHot),
    elasticOnline' = elasticOnline,
    awakeTicks' = awakeTicks,
    protectedOnline' = protectedOnline,
    tempHot' = tempHot,
    completedSleeps' = completedSleeps,
    unsafeSleepEvents' = unsafeSleepEvents,
  }

  action finishLease = all {
    elasticLeases > 0,
    elasticLeases' = elasticLeases - 1,
    boostOn' = if (elasticLeases - 1 == 0 and queued == 0) false else not(tempHot),
    elasticOnline' = elasticOnline,
    awakeTicks' = awakeTicks,
    idleTicks' = idleTicks,
    queued' = queued,
    protectedOnline' = protectedOnline,
    tempHot' = tempHot,
    completedSleeps' = completedSleeps,
    unsafeSleepEvents' = unsafeSleepEvents,
  }

  action tickIdle = all {
    elasticOnline == true,
    awakeTicks' = if (awakeTicks < 3) awakeTicks + 1 else awakeTicks,
    idleTicks' = if (elasticLeases == 0 and queued == 0) (if (idleTicks < 3) idleTicks + 1 else idleTicks) else 0,
    boostOn' = if (elasticLeases == 0 and queued == 0) false else not(tempHot),
    elasticOnline' = elasticOnline,
    elasticLeases' = elasticLeases,
    queued' = queued,
    protectedOnline' = protectedOnline,
    tempHot' = tempHot,
    completedSleeps' = completedSleeps,
    unsafeSleepEvents' = unsafeSleepEvents,
  }

  action autoSleep = all {
    elasticOnline == true,
    elasticLeases == 0,
    queued == 0,
    awakeTicks >= 2,
    idleTicks >= 2,
    elasticOnline' = false,
    awakeTicks' = 0,
    idleTicks' = 0,
    completedSleeps' = if (completedSleeps < 2) completedSleeps + 1 else completedSleeps,
    unsafeSleepEvents' = if (or(elasticLeases > 0, queued > 0, awakeTicks < 2, idleTicks < 2)) unsafeSleepEvents + 1 else unsafeSleepEvents,
    elasticLeases' = elasticLeases,
    queued' = queued,
    protectedOnline' = protectedOnline,
    boostOn' = false,
    tempHot' = tempHot,
  }

  action toggleTemp = all {
    tempHot' = not(tempHot),
    // Instant thermal throttle when tempHot transitions to true
    boostOn' = if (not(tempHot)) false else boostOn,
    elasticOnline' = elasticOnline,
    elasticLeases' = elasticLeases,
    awakeTicks' = awakeTicks,
    idleTicks' = idleTicks,
    queued' = queued,
    protectedOnline' = protectedOnline,
    completedSleeps' = completedSleeps,
    unsafeSleepEvents' = unsafeSleepEvents,
  }

  action step = any { burstArrive, wolWake, claimLease, finishLease, tickIdle, autoSleep, toggleTemp }

  val invAll = and(
    protectedOnline,
    unsafeSleepEvents == 0,
    (not(elasticOnline)) implies (elasticLeases == 0),
    tempHot implies not(boostOn),
  )
}
