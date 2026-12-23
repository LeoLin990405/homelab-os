//go:build !linux

package sysx

import (
	"errors"
	"os/exec"
)

// ErrJobBusy: a job of the same class is running.
var ErrJobBusy = errors.New("job busy")

func PrepareToolJob(cmd *exec.Cmd, class string, installed bool) (func(), error) {
	if installed {
		return nil, errors.New("linux cgroup v2 required")
	}
	return func() {}, nil
}
