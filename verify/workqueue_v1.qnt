// Wave 14 Buggy v1 WorkQueue: stale worker can overwrite reclaimed job; L4 runs during Video Boost
module workqueue_v1 {
  var status: int      // 0=queued, 1=running, 2=completed, 3=dead_letter
  var curFence: int
  var staleFence: int
  var videoBoost: bool
  var bgRunning: bool
  var staleWriteOccurred: bool

  action init = all {
    status' = 0,
    curFence' = 0,
    staleFence' = 0,
    videoBoost' = false,
    bgRunning' = false,
    staleWriteOccurred' = false,
  }

  action claim = all {
    status == 0,
    curFence < 3,
    status' = 1,
    curFence' = curFence + 1,
    staleFence' = staleFence,
    videoBoost' = videoBoost,
    bgRunning' = bgRunning,
    staleWriteOccurred' = staleWriteOccurred,
  }

  action expireLease = all {
    status == 1,
    status' = 0,
    staleFence' = curFence,
    curFence' = curFence,
    videoBoost' = videoBoost,
    bgRunning' = bgRunning,
    staleWriteOccurred' = staleWriteOccurred,
  }

  action buggyStaleComplete = all {
    status == 1,
    staleFence > 0,
    staleFence < curFence,
    status' = 2,
    staleWriteOccurred' = true,
    curFence' = curFence,
    staleFence' = staleFence,
    videoBoost' = videoBoost,
    bgRunning' = bgRunning,
  }

  action toggleVideo = all {
    videoBoost' = not(videoBoost),
    bgRunning' = true, // BUG: allows L4 background while videoBoost is true
    status' = status,
    curFence' = curFence,
    staleFence' = staleFence,
    staleWriteOccurred' = staleWriteOccurred,
  }

  action step = any { claim, expireLease, buggyStaleComplete, toggleVideo }

  val invAll = and(not(staleWriteOccurred), videoBoost implies not(bgRunning))
}
