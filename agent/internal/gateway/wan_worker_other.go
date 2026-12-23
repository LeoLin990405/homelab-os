//go:build !linux

package gateway

import "os/exec"

func ProtectWANWorker(*exec.Cmd) {}
