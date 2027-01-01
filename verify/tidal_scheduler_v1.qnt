// Wave 7 [WITN] Buggy v1 Tidal Scheduler: ignores user return & thermal spike once a job has started!
module tidal_scheduler_v1 {
  var acPower: bool
  var userActive: bool
  var tempHigh: bool
  var running: bool

  action init = all {
    acPower' = true,
    userActive' = false,
    tempHigh' = false,
    running' = false,
  }

  action startBatch = all {
    running == false,
    userActive == false,
    running' = true,
    acPower' = acPower,
    userActive' = userActive,
    tempHigh' = tempHigh,
  }

  // Buggy v1: user returns or temp spikes, but running stays true!
  action userReturns = all {
    userActive' = true,
    acPower' = acPower,
    tempHigh' = tempHigh,
    running' = running,
  }

  action tempSpikes = all {
    tempHigh' = true,
    acPower' = acPower,
    userActive' = userActive,
    running' = running,
  }

  action step = any { startBatch, userReturns, tempSpikes }

  val invAll = running implies and(acPower, not(userActive), not(tempHigh))
}
