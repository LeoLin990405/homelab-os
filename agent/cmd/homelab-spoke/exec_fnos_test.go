package main

import (
	"testing"

	"homelab-agent/internal/model"
)

func TestApplySSHNASPowerLineStandbyZeroesIO(t *testing.T) {
	rVal := 12.5
	wVal := 4.2
	snap := model.SpokeNASSnapshot{
		Profile: "xiaobao",
		Disks: []model.SpokeNASDisk{
			{Name: "sda", ReadMBs: &rVal, WriteMBs: &wVal},
			{Name: "sdb"},
		},
	}

	applySSHNASPowerLine(&snap, "sda standby")
	applySSHNASPowerLine(&snap, "sdb active/idle")
	applySSHNASPowerLine(&snap, "malformed")

	if snap.Disks[0].PowerState != "standby" {
		t.Fatalf("sda powerState = %q, want standby", snap.Disks[0].PowerState)
	}
	if snap.Disks[0].ReadMBs == nil || *snap.Disks[0].ReadMBs != 0 || snap.Disks[0].WriteMBs == nil || *snap.Disks[0].WriteMBs != 0 {
		t.Fatalf("sda standby must zero ReadMBs/WriteMBs, got %v/%v", snap.Disks[0].ReadMBs, snap.Disks[0].WriteMBs)
	}
	if snap.Disks[1].PowerState != "active/idle" {
		t.Fatalf("sdb powerState = %q, want active/idle", snap.Disks[1].PowerState)
	}
}
