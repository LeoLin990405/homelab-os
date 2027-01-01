// Wave 7 Verified v2 Tidal Scheduler: instant preemption on user return, battery unplug, or thermal spike
module tidal_scheduler_v2 {
  var acPower: bool
  var userActive: bool
  var tempHigh: bool
  var running: bool
  var completedJobs: int

  action init = all {
    acPower' = true,
    userActive' = false,
    tempHigh' = false,
    running' = false,
    completedJobs' = 0,
  }

  action startBatch = all {
    running == false,
    acPower == true,
    userActive == false,
    tempHigh == false,
    running' = true,
    acPower' = acPower,
    userActive' = userActive,
    tempHigh' = tempHigh,
    completedJobs' = completedJobs,
  }

  action finishBatch = all {
    running == true,
    running' = false,
    completedJobs' = if (completedJobs < 2) completedJobs + 1 else completedJobs,
    acPower' = acPower,
    userActive' = userActive,
    tempHigh' = tempHigh,
  }

  action userToggles = all {
    userActive' = not(userActive),
    // Instant preemption when user becomes active
    running' = if (not(userActive)) false else running,
    acPower' = acPower,
    tempHigh' = tempHigh,
    completedJobs' = completedJobs,
  }

  action acToggles = all {
    acPower' = not(acPower),
    running' = if (not(acPower)) running else false,
    userActive' = userActive,
    tempHigh' = tempHigh,
    completedJobs' = completedJobs,
  }

  action tempToggles = all {
    tempHigh' = not(tempHigh),
    running' = if (not(tempHigh)) false else running,
    acPower' = acPower,
    userActive' = userActive,
    completedJobs' = completedJobs,
  }

  action step = any { startBatch, finishBatch, userToggles, acToggles, tempToggles }

  val invAll = running implies and(acPower, not(userActive), not(tempHigh))
  val witnessNoWork = completedJobs == 0
}
