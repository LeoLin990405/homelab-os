package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const trialMAC = "02:00:00:00:1E:04"

func mockDeviceCommand(_ context.Context, _ string, bin string, args ...string) (string, error) {
	switch bin + " " + strings.Join(args, " ") {
	case "tc qdisc show dev br-lan":
		return "qdisc noqueue 0: root refcnt 2", nil
	case "tc filter show dev br-lan parent 6a10:":
		return "dst_mac " + trialMAC, nil
	case "nft list table inet homelab_devices":
		return "ether saddr " + trialMAC + " limit rate over 125000 bytes/second", nil
	}
	return "", nil
}

func TestDevicePolicyConfirmationRecovery(t *testing.T) {
	a := newTestPolicy6Agent(t)
	a.clients.ipToMac = map[string]string{"192.0.2.50": tOperator}
	c, _ := attachTestControl(t, a, true)
	s := a.sub.policy6
	s.command = mockDeviceCommand
	req := func(q policyRequest, code int) string {
		t.Helper()
		raw, _ := json.Marshal(q)
		r := httptest.NewRequest("POST", "/api/v1/policy/device-control", bytes.NewReader(raw))
		r.RemoteAddr = "192.0.2.50:8080"
		w := httptest.NewRecorder()
		(policy6Routes{deps: agentPolicyDeps{a}}).handleDevicePolicy(w, r)
		if w.Code != code {
			t.Fatalf("want %d got %d %s", code, w.Code, w.Body.String())
		}
		var x struct{ Ticket string }
		_ = json.Unmarshal(w.Body.Bytes(), &x)
		return x.Ticket
	}
	d := DevicePolicyRecord{MAC: trialMAC, Enabled: true, UpMbps: 5, DownMbps: 2}
	for _, mac := range []string{tOperator, tGateway, "FF:FF:FF:FF:FF:FF"} {
		req(policyRequest{Action: "prepare", Preview: DevicePolicyRecord{MAC: mac, Enabled: true}}, 403)
	}
	req(policyRequest{Action: "upsert", Device: d}, 403)
	prepare := func() string { return req(policyRequest{Action: "prepare", Preview: d}, 200) }
	q := policyRequest{Action: "upsert", Device: d, Ticket: prepare()}
	q.Device.UpMbps = 8
	req(q, 403)
	q.Device = d
	req(q, 403)
	ticketClock := time.Now()
	c.Now = func() time.Time { return ticketClock }
	q.Ticket = prepare()
	ticketClock = ticketClock.Add(ctlTicketTTL + time.Second)
	req(q, 403)
	c.Now = nil
	q.Ticket = prepare()
	req(q, 200)
	req(q, 409)
	reloaded := newPolicy6State(a)
	reloaded.command = mockDeviceCommand
	reloaded.refreshDevices(context.Background())
	if reloaded.applied.Up[trialMAC] != 5 || reloaded.applied.Down[trialMAC] != 2 {
		t.Fatalf("not restored %+v", reloaded.applied)
	}
	d = s.snapshot().Devices[trialMAC]
	d.DownMbps = 9
	q.Device = d
	q.Ticket = prepare()
	oldPath := s.devPath
	s.devPath = a.life.cfg.DataDir
	req(q, 503)
	s.devPath = oldPath
	if s.snapshot().Devices[trialMAC].DownMbps != 2 || s.applied.Down[trialMAC] != 2 {
		t.Fatal("failed save left a live cap")
	}
	q.Ticket = prepare()
	fail := true
	s.command = func(ctx context.Context, input, bin string, args ...string) (string, error) {
		if bin == "tc" && strings.Contains(input, "9mbit") && fail {
			fail = false
			return "", errors.New("injected failure")
		}
		return mockDeviceCommand(ctx, input, bin, args...)
	}
	req(q, 503)
	if fail || s.applied.Down[trialMAC] != 2 || s.snapshot().Devices[trialMAC].DownMbps != 2 || s.deviceError != "" {
		t.Fatal("kernel failure was not rolled back")
	}
	q.Ticket = prepare()
	if saved, err := c.Clear(context.Background()); !saved || err != nil {
		t.Fatalf("rescue %v %v", saved, err)
	}
	req(q, 409)
	if len(s.applied.Up)+len(s.applied.Down) != 0 || newPolicy6State(a).snapshot().Devices[trialMAC].Enabled {
		t.Fatal("rescue did not persist")
	}
}

func TestDevicePolicyReleaseSurvivesFailedVolume(t *testing.T) {
	a := newTestPolicy6Agent(t)
	attachTestControl(t, a, true)
	s := newPolicy6State(a)
	a.sub.policy6 = s
	s.command = mockDeviceCommand
	s.devStore.Devices[trialMAC] = DevicePolicyRecord{MAC: trialMAC, PolicyVersion: 1, Enabled: true, UpMbps: 2, DownMbps: 4}
	if err := s.saveDevicesLocked(); err != nil {
		t.Fatal(err)
	}
	s.refreshDevices(context.Background())
	if s.activeCount.Load() != 1 {
		t.Fatal("no initial limit")
	}
	s.devPath = a.life.cfg.DataDir
	if err := s.clearDevices(context.Background()); err == nil || !s.releasePending.Load() {
		t.Fatal("failed clear reported as durable")
	}
	if len(s.applied.Down)+len(s.applied.Up) != 0 || !s.kernelUnknown.Load() || s.runtime != nil {
		t.Fatal("unconfirmed clear published as live")
	}
	restart := newPolicy6State(a)
	if !restart.releasePending.Load() || restart.snapshot().Devices[trialMAC].Enabled {
		t.Fatal("restrictions resurrected after failed volume")
	}
	restart.command = mockDeviceCommand
	restart.refreshDevices(context.Background())
	if restart.releasePending.Load() || restart.kernelUnknown.Load() || restart.activeCount.Load() != 0 {
		t.Fatal("recovery did not complete")
	}
	after := newPolicy6State(a)
	if after.snapshot().Devices[trialMAC].Enabled || after.releasePending.Load() {
		t.Fatal("retry not durable")
	}
}

func TestDevicePolicyQueueMigrationRescue(t *testing.T) {
	const root = "qdisc htb 1: root refcnt 2 r2q 100 default 0x999 direct_packets_stat 0\nqdisc fq_codel 10: parent 1:10 limit 10240p\nqdisc fq_codel 999: parent 1:999 limit 10240p"
	const classes = "class htb 1:10 parent 1:1 leaf 10: prio 0 rate 1Mbit ceil 1Mbit burst 1600b\nclass htb 1:999 parent 1:1 leaf 999: prio 0 rate 2500Mbit ceil 2500Mbit burst 1600b\nclass htb 1:1 root rate 2500Mbit ceil 2500Mbit burst 1600b"
	const filters = "filter protocol ip pref 1 u32 chain 0 \nfilter protocol ip pref 1 u32 chain 0 fh 800: ht divisor 1 \nfilter protocol ip pref 1 u32 chain 0 fh 800::10 order 16 key ht 800 bkt 0 flowid 1:10 not_in_hw\n  match c0000202/ffffffff at 16"
	ctx := context.Background()
	d := map[string]DevicePolicyRecord{trialMAC: {MAC: trialMAC, Enabled: true, DownMbps: 1, IP: "192.0.2.2"}}
	for _, fallback := range []bool{false, true} {
		deleted := false
		failOnce := true
		var run deviceCommand = func(_ context.Context, _ string, _ string, args ...string) (string, error) {
			switch args[0] + " " + args[1] {
			case "qdisc show":
				if deleted {
					return "qdisc noqueue 0: root ", nil
				}
				return root, nil
			case "filter show":
				return filters, nil
			case "class show":
				return classes, nil
			case "qdisc del":
				if failOnce {
					failOnce = false
					return "", errors.New("busy")
				}
				deleted = true
			}
			return "", nil
		}
		a := newTestPolicy6Agent(t)
		attachTestControl(t, a, true)
		s := newPolicy6State(a)
		s.devStore.Devices = d
		if err := s.saveDevicesLocked(); err != nil {
			t.Fatal(err)
		}
		if fallback {
			s.releasePath = ""
		}
		s.command = func(ctx context.Context, in, bin string, args ...string) (string, error) {
			if fallback {
				raw, err := os.ReadFile(s.devPath)
				var stored DeviceControlStore
				if err != nil || json.Unmarshal(raw, &stored) != nil || stored.ReleaseOwners == nil || !(*stored.ReleaseOwners)[trialMAC].Enabled || stored.Devices[trialMAC].Enabled {
					t.Fatal("no fallback release journal before kernel mutation")
				}
			} else if _, err := os.Stat(s.releasePath); err != nil {
				t.Fatal("no release journal before kernel mutation")
			}
			if bin != "tc" {
				return mockDeviceCommand(ctx, in, bin, args...)
			}
			return run(ctx, in, bin, args...)
		}
		if err := s.clearDevices(ctx); err == nil || deleted || !s.releasePending.Load() {
			t.Fatalf("missing failed delete: %v", err)
		}
		next := newPolicy6State(a)
		next.command = s.command
		if next.snapshot().Devices[trialMAC].Enabled {
			t.Fatal("restored pending limits")
		}
		next.refreshDevices(ctx)
		if !deleted || next.releasePending.Load() || next.kernelUnknown.Load() {
			t.Fatal("legacy ownership lost on retry")
		}
		if done := newPolicy6State(a); done.releasePending.Load() || done.snapshot().Devices[trialMAC].Enabled {
			t.Fatal("release state did not settle")
		}
	}
}

func TestDevicePolicyCategoryEvidence(t *testing.T) {
	for _, host := range []string{"store.steampowered.com", "cdn.steamcontent.com", "steamcommunity.com"} {
		if classifyAppCategory(host) != "gaming" {
			t.Fatal("review the new category before considering enforcement")
		}
	}
	if classifyAppCategory("192.0.2.5") != "other" {
		t.Fatal("bare IP treated as app identity")
	}
}

func TestDevicePolicyReleaseNoDurableStorage(t *testing.T) {
	a := newTestPolicy6Agent(t)
	s := a.sub.policy6
	s.devStore.Devices[trialMAC] = DevicePolicyRecord{MAC: trialMAC, Enabled: true, UpMbps: 3}
	s.releasePath = a.life.cfg.DataDir
	s.devPath = a.life.cfg.DataDir
	attempted := false
	s.command = func(ctx context.Context, input, bin string, args ...string) (string, error) {
		if !s.releasePending.Load() {
			t.Fatal("no rescue intent before applying")
		}
		attempted = true
		return mockDeviceCommand(ctx, input, bin, args...)
	}
	err := s.clearDevices(context.Background())
	if err == nil || !strings.Contains(err.Error(), ctlUnsavedLift) || !attempted || !s.kernelUnknown.Load() || s.snapshot().Devices[trialMAC].Enabled || !s.releasePending.Load() {
		t.Fatalf("double failure reported as safe %v", err)
	}
}

func TestDevicePolicyCorruptStoreIsNotOverwritten(t *testing.T) {
	a := newTestPolicy6Agent(t)
	if err := os.WriteFile(a.sub.policy6.devPath, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newPolicy6State(a)
	s.command = mockDeviceCommand
	s.refreshDevices(context.Background())
	if !s.kernelUnknown.Load() || s.saveDevicesLocked() == nil {
		t.Fatal("read error treated as empty state")
	}
	if raw, _ := os.ReadFile(s.devPath); string(raw) != "{" {
		t.Fatal("corrupt policy file overwritten")
	}
}
