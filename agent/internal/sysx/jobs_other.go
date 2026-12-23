//go:build !linux

package sysx

import (
	"errors"
	"os/exec"
)

func PrepareJob(cmd *exec.Cmd, class string, installed bool) (func(), error) {
	if installed {
		return nil, errors.New("linux cgroup v2 required")
	}
	return func() {}, nil
}
