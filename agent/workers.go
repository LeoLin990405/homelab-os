package main

import (
	"homelab-agent/internal/sysx"
	"time"
)

// Recover in the goroutine that owns the work. Avoid logging input values.
// Assigned as a function value so defer recoverTask(...) invokes sysx.RecoverTask
// directly as the deferred function (preserving Go's direct-defer recover()).
var recoverTask = sysx.RecoverTask

func runWorker(work func()) (failed bool) {
	failed = true
	defer sysx.RecoverTask("background")
	work()
	return false
}
func (a *Agent) startWorker(work func()) {
	a.life.workers.Add(1)
	go func() {
		defer sysx.RecoverTask("supervisor")
		defer a.life.workers.Done()
		delay := time.Second
		for runWorker(work) {
			select {
			case <-a.life.ctx.Done():
				return
			case <-time.After(delay):
			}
			if delay < time.Minute {
				delay = min(time.Minute, 2*delay)
			}
		}
	}()
}
