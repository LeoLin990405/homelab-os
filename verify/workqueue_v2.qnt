// Wave 18 Verified v2 WorkQueue: Two-worker Kleppmann fencing (non-vacuous) + bounded retries -> DLQ + Video Boost soft-pause yield
module workqueue_v2 {
  var status: int          // 0=queued, 1=running, 2=completed, 3=dead_letter
  var curFence: int
  var w1Fence: int
  var w2Fence: int
  var lastCommitFence: int
  var staleAttempts: int
  var attempt: int
  var videoBoost: bool
  var bgRunning: bool
  var bgPauseRequested: bool
  var bgAdmittedUnderVideo: bool

  action init = all {
    status' = 0,
    curFence' = 0,
    w1Fence' = 0,
    w2Fence' = 0,
    lastCommitFence' = 0,
    staleAttempts' = 0,
    attempt' = 0,
    videoBoost' = false,
    bgRunning' = false,
    bgPauseRequested' = false,
    bgAdmittedUnderVideo' = false,
  }

  action claimW1 = all {
    status == 0,
    attempt < 3,
    curFence < 4,
    status' = 1,
    curFence' = curFence + 1,
    w1Fence' = curFence + 1,
    attempt' = attempt + 1,
    w2Fence' = w2Fence,
    lastCommitFence' = lastCommitFence,
    staleAttempts' = staleAttempts,
    videoBoost' = videoBoost,
    bgRunning' = bgRunning,
    bgPauseRequested' = bgPauseRequested,
    bgAdmittedUnderVideo' = bgAdmittedUnderVideo,
  }

  action claimW2 = all {
    status == 0,
    attempt < 3,
    curFence < 4,
    status' = 1,
    curFence' = curFence + 1,
    w2Fence' = curFence + 1,
    attempt' = attempt + 1,
    w1Fence' = w1Fence,
    lastCommitFence' = lastCommitFence,
    staleAttempts' = staleAttempts,
    videoBoost' = videoBoost,
    bgRunning' = bgRunning,
    bgPauseRequested' = bgPauseRequested,
    bgAdmittedUnderVideo' = bgAdmittedUnderVideo,
  }

  action expireLease = all {
    status == 1,
    status' = if (attempt < 3) 0 else 3,
    curFence' = curFence,
    w1Fence' = w1Fence,
    w2Fence' = w2Fence,
    lastCommitFence' = lastCommitFence,
    staleAttempts' = staleAttempts,
    attempt' = attempt,
    videoBoost' = videoBoost,
    bgRunning' = bgRunning,
    bgPauseRequested' = bgPauseRequested,
    bgAdmittedUnderVideo' = bgAdmittedUnderVideo,
  }

  action attemptComplete(wf: int): bool = all {
    status == 1,
    wf > 0,
    status' = if (wf == curFence) 2 else status,
    lastCommitFence' = if (wf == curFence) wf else lastCommitFence,
    staleAttempts' = if (wf != curFence and staleAttempts < 2) staleAttempts + 1 else staleAttempts,
    curFence' = curFence,
    w1Fence' = w1Fence,
    w2Fence' = w2Fence,
    attempt' = attempt,
    videoBoost' = videoBoost,
    bgRunning' = bgRunning,
    bgPauseRequested' = bgPauseRequested,
    bgAdmittedUnderVideo' = bgAdmittedUnderVideo,
  }

  action replayDLQ = all {
    status == 3,
    status' = 0,
    attempt' = 0,
    curFence' = curFence,
    w1Fence' = w1Fence,
    w2Fence' = w2Fence,
    lastCommitFence' = lastCommitFence,
    staleAttempts' = staleAttempts,
    videoBoost' = videoBoost,
    bgRunning' = bgRunning,
    bgPauseRequested' = bgPauseRequested,
    bgAdmittedUnderVideo' = bgAdmittedUnderVideo,
  }

  action startBg = all {
    not(videoBoost),
    not(bgRunning),
    bgRunning' = true,
    bgPauseRequested' = false,
    bgAdmittedUnderVideo' = videoBoost,
    status' = status,
    curFence' = curFence,
    w1Fence' = w1Fence,
    w2Fence' = w2Fence,
    lastCommitFence' = lastCommitFence,
    staleAttempts' = staleAttempts,
    attempt' = attempt,
    videoBoost' = videoBoost,
  }

  action toggleVideo = all {
    videoBoost' = not(videoBoost),
    bgPauseRequested' = if (not(videoBoost) and bgRunning) true else false,
    status' = status,
    curFence' = curFence,
    w1Fence' = w1Fence,
    w2Fence' = w2Fence,
    lastCommitFence' = lastCommitFence,
    staleAttempts' = staleAttempts,
    attempt' = attempt,
    bgRunning' = bgRunning,
    bgAdmittedUnderVideo' = bgAdmittedUnderVideo,
  }

  action yieldBg = all {
    bgRunning,
    bgPauseRequested,
    bgRunning' = false,
    bgPauseRequested' = false,
    status' = status,
    curFence' = curFence,
    w1Fence' = w1Fence,
    w2Fence' = w2Fence,
    lastCommitFence' = lastCommitFence,
    staleAttempts' = staleAttempts,
    attempt' = attempt,
    videoBoost' = videoBoost,
    bgAdmittedUnderVideo' = bgAdmittedUnderVideo,
  }

  action step = any {
    claimW1,
    claimW2,
    expireLease,
    attemptComplete(w1Fence),
    attemptComplete(w2Fence),
    replayDLQ,
    startBg,
    toggleVideo,
    yieldBg,
  }

  val invAll = and(
    (status == 2) implies (lastCommitFence == curFence),
    attempt <= 3,
    not(bgAdmittedUnderVideo),
    (videoBoost and bgRunning) implies bgPauseRequested,
  )

  // Reachability witness: proves stale worker attempts actually occur and get rejected
  val witnessNoStaleAttempt = staleAttempts == 0
}
