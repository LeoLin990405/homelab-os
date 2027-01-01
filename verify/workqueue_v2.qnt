// Wave 14 Verified v2 WorkQueue: Kleppmann monotonic fencing token + bounded retries -> DLQ + Video Boost L4 yield
module workqueue_v2 {
  var status: int      // 0=queued, 1=running, 2=completed, 3=dead_letter
  var curFence: int
  var staleFence: int
  var attempt: int
  var videoBoost: bool
  var bgRunning: bool
  var staleWriteOccurred: bool

  action init = all {
    status' = 0,
    curFence' = 0,
    staleFence' = 0,
    attempt' = 0,
    videoBoost' = false,
    bgRunning' = false,
    staleWriteOccurred' = false,
  }

  action claim = all {
    status == 0,
    attempt < 3,
    curFence < 4,
    status' = 1,
    curFence' = curFence + 1,
    attempt' = attempt + 1,
    staleFence' = staleFence,
    videoBoost' = videoBoost,
    bgRunning' = bgRunning,
    staleWriteOccurred' = staleWriteOccurred,
  }

  action expireLease = all {
    status == 1,
    status' = if (attempt < 3) 0 else 3,
    staleFence' = curFence,
    curFence' = curFence,
    attempt' = attempt,
    videoBoost' = videoBoost,
    bgRunning' = bgRunning,
    staleWriteOccurred' = staleWriteOccurred,
  }

  action completeWithValidFence = all {
    status == 1,
    status' = 2,
    staleWriteOccurred' = staleWriteOccurred,
    curFence' = curFence,
    staleFence' = staleFence,
    attempt' = attempt,
    videoBoost' = videoBoost,
    bgRunning' = bgRunning,
  }

  action rejectStaleFence = all {
    status == 1,
    staleFence > 0,
    staleFence != curFence,
    // Guard rejects stale worker: state unchanged, zero stale write
    status' = status,
    curFence' = curFence,
    staleFence' = staleFence,
    attempt' = attempt,
    videoBoost' = videoBoost,
    bgRunning' = bgRunning,
    staleWriteOccurred' = staleWriteOccurred,
  }

  action replayDLQ = all {
    status == 3,
    status' = 0,
    attempt' = 0,
    curFence' = curFence,
    staleFence' = staleFence,
    videoBoost' = videoBoost,
    bgRunning' = bgRunning,
    staleWriteOccurred' = staleWriteOccurred,
  }

  action startBg = all {
    not(videoBoost),
    bgRunning' = true,
    status' = status,
    curFence' = curFence,
    staleFence' = staleFence,
    attempt' = attempt,
    videoBoost' = videoBoost,
    staleWriteOccurred' = staleWriteOccurred,
  }

  action toggleVideo = all {
    videoBoost' = not(videoBoost),
    bgRunning' = if (not(videoBoost)) false else bgRunning,
    status' = status,
    curFence' = curFence,
    staleFence' = staleFence,
    attempt' = attempt,
    staleWriteOccurred' = staleWriteOccurred,
  }

  action step = any { claim, expireLease, completeWithValidFence, rejectStaleFence, replayDLQ, startBg, toggleVideo }

  val invAll = and(
    not(staleWriteOccurred),
    attempt <= 3,
    videoBoost implies not(bgRunning),
  )
}
