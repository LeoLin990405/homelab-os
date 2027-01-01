// Wave 18 Verified v2 Elastic Full-Fleet Governor (non-vacuous E1: two nodes both with sleepMethod, nodeA always-on, nodeB elastic)
module elastic_governor_v2 {
  var nodeAOnline: bool
  var nodeBOnline: bool
  var nodeBLeases: int
  var awakeTicks: int
  var idleTicks: int
  var queued: int
  var boostOn: bool
  var tempHot: bool
  var completedSleeps: int
  var sleptAlwaysOnCount: int

  action init = all {
    nodeAOnline' = true,
    nodeBOnline' = false,
    nodeBLeases' = 0,
    awakeTicks' = 0,
    idleTicks' = 0,
    queued' = 0,
    boostOn' = false,
    tempHot' = false,
    completedSleeps' = 0,
    sleptAlwaysOnCount' = 0,
  }

  action burstArrive = all {
    queued' = if (queued < 2) queued + 1 else queued,
    boostOn' = not(tempHot),
    nodeAOnline' = nodeAOnline,
    nodeBOnline' = nodeBOnline,
    nodeBLeases' = nodeBLeases,
    awakeTicks' = awakeTicks,
    idleTicks' = idleTicks,
    tempHot' = tempHot,
    completedSleeps' = completedSleeps,
    sleptAlwaysOnCount' = sleptAlwaysOnCount,
  }

  action wolWakeB = all {
    nodeBOnline == false,
    queued > 0,
    nodeBOnline' = true,
    awakeTicks' = 0,
    idleTicks' = 0,
    nodeAOnline' = nodeAOnline,
    nodeBLeases' = nodeBLeases,
    queued' = queued,
    boostOn' = boostOn,
    tempHot' = tempHot,
    completedSleeps' = completedSleeps,
    sleptAlwaysOnCount' = sleptAlwaysOnCount,
  }

  action claimLeaseB = all {
    nodeBOnline == true,
    queued > 0,
    nodeBLeases < 2,
    nodeBLeases' = nodeBLeases + 1,
    queued' = queued - 1,
    idleTicks' = 0,
    boostOn' = not(tempHot),
    nodeAOnline' = nodeAOnline,
    nodeBOnline' = nodeBOnline,
    awakeTicks' = awakeTicks,
    tempHot' = tempHot,
    completedSleeps' = completedSleeps,
    sleptAlwaysOnCount' = sleptAlwaysOnCount,
  }

  action finishLeaseB = all {
    nodeBLeases > 0,
    nodeBLeases' = nodeBLeases - 1,
    boostOn' = if (nodeBLeases - 1 == 0 and queued == 0) false else not(tempHot),
    nodeAOnline' = nodeAOnline,
    nodeBOnline' = nodeBOnline,
    awakeTicks' = awakeTicks,
    idleTicks' = idleTicks,
    queued' = queued,
    tempHot' = tempHot,
    completedSleeps' = completedSleeps,
    sleptAlwaysOnCount' = sleptAlwaysOnCount,
  }

  action tickIdle = all {
    nodeBOnline == true,
    awakeTicks' = if (awakeTicks < 3) awakeTicks + 1 else awakeTicks,
    idleTicks' = if (nodeBLeases == 0 and queued == 0) (if (idleTicks < 3) idleTicks + 1 else idleTicks) else 0,
    boostOn' = if (nodeBLeases == 0 and queued == 0) false else not(tempHot),
    nodeAOnline' = nodeAOnline,
    nodeBOnline' = nodeBOnline,
    nodeBLeases' = nodeBLeases,
    queued' = queued,
    tempHot' = tempHot,
    completedSleeps' = completedSleeps,
    sleptAlwaysOnCount' = sleptAlwaysOnCount,
  }

  // Evaluate sleep on nodeA (alwaysOn=true, sleepMethod=linux-s5): eligibility check rejects always-on
  action evaluateSleepNodeA = {
    val alwaysOn = true
    val eligible = not(alwaysOn) and queued == 0 and awakeTicks >= 2 and idleTicks >= 2
    all {
      nodeAOnline == true,
      nodeAOnline' = if (eligible) false else nodeAOnline,
      sleptAlwaysOnCount' = if (eligible and sleptAlwaysOnCount < 2) sleptAlwaysOnCount + 1 else sleptAlwaysOnCount,
      nodeBOnline' = nodeBOnline,
      nodeBLeases' = nodeBLeases,
      awakeTicks' = awakeTicks,
      idleTicks' = idleTicks,
      queued' = queued,
      boostOn' = boostOn,
      tempHot' = tempHot,
      completedSleeps' = completedSleeps,
    }
  }

  action evaluateSleepNodeB = all {
    nodeBOnline == true,
    nodeBLeases == 0,
    queued == 0,
    awakeTicks >= 2,
    idleTicks >= 2,
    nodeBOnline' = false,
    awakeTicks' = 0,
    idleTicks' = 0,
    completedSleeps' = if (completedSleeps < 2) completedSleeps + 1 else completedSleeps,
    nodeAOnline' = nodeAOnline,
    nodeBLeases' = nodeBLeases,
    queued' = queued,
    boostOn' = false,
    tempHot' = tempHot,
    sleptAlwaysOnCount' = sleptAlwaysOnCount,
  }

  action toggleTemp = all {
    tempHot' = not(tempHot),
    boostOn' = if (not(tempHot)) false else boostOn,
    nodeAOnline' = nodeAOnline,
    nodeBOnline' = nodeBOnline,
    nodeBLeases' = nodeBLeases,
    awakeTicks' = awakeTicks,
    idleTicks' = idleTicks,
    queued' = queued,
    completedSleeps' = completedSleeps,
    sleptAlwaysOnCount' = sleptAlwaysOnCount,
  }

  action step = any { burstArrive, wolWakeB, claimLeaseB, finishLeaseB, tickIdle, evaluateSleepNodeA, evaluateSleepNodeB, toggleTemp }

  val invAll = and(
    nodeAOnline,
    sleptAlwaysOnCount == 0,
    (not(nodeBOnline)) implies (nodeBLeases == 0),
    tempHot implies not(boostOn),
  )

  val witnessNoSleep = completedSleeps == 0
}
