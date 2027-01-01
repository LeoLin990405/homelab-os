// Wave 13 Buggy v1 Elastic Governor: allows sleeping busy/freshly-woken elastic node or boosting while hot
module elastic_governor_v1 {
  var elasticOnline: bool
  var elasticLeases: int
  var awakeTicks: int
  var idleTicks: int
  var queued: int
  var protectedOnline: bool
  var boostOn: bool
  var tempHot: bool
  var sleptBusyOrEarly: bool

  action init = all {
    elasticOnline' = false,
    elasticLeases' = 0,
    awakeTicks' = 0,
    idleTicks' = 0,
    queued' = 0,
    protectedOnline' = true,
    boostOn' = false,
    tempHot' = false,
    sleptBusyOrEarly' = false,
  }

  action burstArrive = all {
    queued' = if (queued < 2) queued + 1 else queued,
    elasticOnline' = elasticOnline,
    elasticLeases' = elasticLeases,
    awakeTicks' = awakeTicks,
    idleTicks' = idleTicks,
    protectedOnline' = protectedOnline,
    boostOn' = true, // BUG: turns on boost even if tempHot!
    tempHot' = tempHot,
    sleptBusyOrEarly' = sleptBusyOrEarly,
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
    sleptBusyOrEarly' = sleptBusyOrEarly,
  }

  action claimLease = all {
    elasticOnline == true,
    queued > 0,
    elasticLeases < 2,
    elasticLeases' = elasticLeases + 1,
    queued' = queued - 1,
    idleTicks' = 0,
    elasticOnline' = elasticOnline,
    awakeTicks' = awakeTicks,
    protectedOnline' = protectedOnline,
    boostOn' = boostOn,
    tempHot' = tempHot,
    sleptBusyOrEarly' = sleptBusyOrEarly,
  }

  action buggyAutoSleep = all {
    elasticOnline == true,
    // BUG: forgets to check elasticLeases == 0 and awakeTicks >= 2 && idleTicks >= 2
    elasticOnline' = false,
    sleptBusyOrEarly' = or(elasticLeases > 0, awakeTicks < 2, idleTicks < 2),
    elasticLeases' = 0,
    awakeTicks' = 0,
    idleTicks' = 0,
    queued' = queued,
    protectedOnline' = protectedOnline,
    boostOn' = boostOn,
    tempHot' = tempHot,
  }

  action toggleTemp = all {
    tempHot' = not(tempHot),
    elasticOnline' = elasticOnline,
    elasticLeases' = elasticLeases,
    awakeTicks' = awakeTicks,
    idleTicks' = idleTicks,
    queued' = queued,
    protectedOnline' = protectedOnline,
    boostOn' = boostOn,
    sleptBusyOrEarly' = sleptBusyOrEarly,
  }

  action step = any { burstArrive, wolWake, claimLease, buggyAutoSleep, toggleTemp }

  val invAll = and(
    protectedOnline,
    not(sleptBusyOrEarly),
    tempHot implies not(boostOn),
  )
}
