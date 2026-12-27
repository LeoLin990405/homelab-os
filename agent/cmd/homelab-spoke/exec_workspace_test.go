package main

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"homelab-agent/internal/model"
)

func TestRouterOverviewAndRestart(t *testing.T) {
	spokePolicy.resetForTest(model.SpokePolicy{
		BlockedHosts: []string{"isolated-host"},
		HostTargets: map[string]model.SpokeHostTarget{
			"router-1": {SSHTarget: "router-1-ssh", OS: "openwrt"},
		},
	})

	origSSH := nativeSSHRunner
	defer func() { nativeSSHRunner = origSSH }()

	var capturedTarget, capturedCmd, capturedStdin string
	nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
		capturedTarget, capturedCmd, capturedStdin = sshTarget, remoteCmd, stdin
		if remoteCmd == "sh -s" {
			return []byte(`===META===
hostname=router-1
model=FriendlyElec NanoPi R4S
uptime=90123.45 180000.00
load=0.14 0.18 0.15 1/112 9876
===IFACES===
lo UNKNOWN 127.0.0.1/8
br-lan UP 192.0.2.1/24
eth0 UP 198.51.100.2/24
===WIFI===
phy0-ap0  ESSID: "HomeLab-5G"
          Access Point: 02:00:00:00:01:01
          Mode: Master  Channel: 36 (5.180 GHz)
          Signal: -48 dBm  Noise: -95 dBm
===WIFI_CLIENTS===
phy0-ap0 3
===DHCP===
1735099999 02:00:00:00:02:10 192.0.2.42 workstation-1 *
===SERVICES===
dnsmasq 1 1
sing-box 1 1
uhttpd 0 0
===LOGS===
Fri Dec 27 01:00:00 daemon.info dnsmasq[100]: started
`), nil
		}
		return []byte("restarted ok\n"), nil
	}

	cfg := spokeConfig{SpokeID: "mac-1"}
	raw, err := cfg.execRouterOverview(context.Background(), map[string]any{"host": "router-1"})
	if err != nil {
		t.Fatalf("execRouterOverview failed: %v", err)
	}
	res, ok := raw.(routerOverviewResult)
	if !ok {
		t.Fatalf("expected routerOverviewResult, got %T", raw)
	}
	if capturedTarget != "router-1-ssh" || capturedCmd != "sh -s" || capturedStdin != openwrtOverviewScript {
		t.Fatalf("unexpected ssh invocation: target=%q cmd=%q", capturedTarget, capturedCmd)
	}
	if res.Hostname != "router-1" || res.Model != "FriendlyElec NanoPi R4S" || res.Uptime != "1d 1h 2m" || res.Load != "0.14 0.18 0.15" {
		t.Fatalf("unexpected router meta: %+v", res)
	}
	if len(res.Interfaces) != 3 || len(res.Wifi) != 1 || res.Wifi[0].Clients != 3 || res.Wifi[0].SSID != "HomeLab-5G" {
		t.Fatalf("unexpected ifaces/wifi: ifaces=%+v wifi=%+v", res.Interfaces, res.Wifi)
	}
	if len(res.DHCPLeases) != 1 || res.DHCPLeases[0].IP != "192.0.2.42" || len(res.Services) != 3 || !res.Services[0].Running || len(res.Logs) != 1 {
		t.Fatalf("unexpected dhcp/services/logs: %+v", res)
	}

	// Service restart uses positional argument (no shell concat).
	restartRes, err := cfg.execRouterServiceRestart(context.Background(), map[string]any{"host": "router-1", "service": "dnsmasq"})
	if err != nil {
		t.Fatalf("execRouterServiceRestart failed: %v", err)
	}
	m, _ := restartRes.(map[string]any)
	if m["ok"] != true || capturedCmd != "sh -s -- dnsmasq" {
		t.Fatalf("unexpected restart result/cmd: res=%#v cmd=%q", m, capturedCmd)
	}

	// Blocked host and unsafe service names rejected.
	if _, err := cfg.execRouterOverview(context.Background(), map[string]any{"host": "isolated-host"}); err == nil {
		t.Fatal("expected blocked host rejection for router.overview")
	}
	if _, err := cfg.execRouterServiceRestart(context.Background(), map[string]any{"host": "router-1", "service": "dnsmasq;id"}); err == nil {
		t.Fatal("expected injection service name rejection")
	}
}

func TestTerminalExecAndDesktopActions(t *testing.T) {
	spokePolicy.resetForTest(model.SpokePolicy{
		BlockedHosts: []string{"isolated-host"},
		HostTargets: map[string]model.SpokeHostTarget{
			"mac-2":  {SSHTarget: "mac-2-ssh", OS: "macos"},
			"win-1":  {SSHTarget: "win-1-ssh", OS: "windows"},
			"k3s-01": {SSHTarget: "k3s-01-ssh", OS: "linux"},
		},
	})

	origTerm := terminalExecRunner
	origLaunch := desktopAppLauncher
	origShot := screenshotRunner
	defer func() {
		terminalExecRunner = origTerm
		desktopAppLauncher = origLaunch
		screenshotRunner = origShot
	}()

	terminalExecRunner = func(_ context.Context, target nativeHostTarget, cmdText, cwd string) (terminalExecOutcome, error) {
		return terminalExecOutcome{
			ExitCode: 0,
			Stdout:   "host=" + target.Host + " cwd=" + cwd + " cmd=" + cmdText,
		}, nil
	}

	cfg := spokeConfig{SpokeID: "mac-1"}
	termRaw, err := cfg.execTerminalExec(context.Background(), map[string]any{"host": "k3s-01", "cmd": "uptime", "cwd": "/tmp"})
	if err != nil {
		t.Fatalf("execTerminalExec failed: %v", err)
	}
	termMap, _ := termRaw.(map[string]any)
	if termMap["ok"] != true || termMap["exitCode"] != 0 || !strings.Contains(termMap["stdout"].(string), "cmd=uptime") {
		t.Fatalf("unexpected terminal output: %#v", termMap)
	}

	// Reject multiline command, traversal cwd, and blocked host.
	if _, err := cfg.execTerminalExec(context.Background(), map[string]any{"host": "k3s-01", "cmd": "ls\nid"}); err == nil {
		t.Fatal("expected multiline cmd rejection")
	}
	if _, err := cfg.execTerminalExec(context.Background(), map[string]any{"host": "k3s-01", "cmd": "ls", "cwd": "../../etc"}); err == nil {
		t.Fatal("expected traversal cwd rejection")
	}
	if _, err := cfg.execTerminalExec(context.Background(), map[string]any{"host": "isolated-host", "cmd": "uptime"}); err == nil {
		t.Fatal("expected blocked host rejection for terminal.exec")
	}

	// desktop.launch
	var launchedID string
	desktopAppLauncher = func(_ context.Context, crossdeskID string) error {
		launchedID = crossdeskID
		return nil
	}
	launchRaw, err := cfg.execDesktopLaunch(context.Background(), map[string]any{"host": "win-1", "crossdeskId": "123 456 789"})
	if err != nil {
		t.Fatalf("execDesktopLaunch failed: %v", err)
	}
	launchMap, _ := launchRaw.(map[string]any)
	if launchMap["launched"] != true || launchedID != "123 456 789" {
		t.Fatalf("unexpected desktop.launch result: %#v launchedID=%q", launchMap, launchedID)
	}

	// desktop.screenshot: macOS success, Windows locked fallback, headless Linux fallback.
	fakeJPEG := base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10})
	screenshotRunner = func(_ context.Context, target nativeHostTarget) ([]byte, error) {
		if target.OS == "macos" {
			return []byte(fakeJPEG), nil
		}
		if target.OS == "windows" {
			return nil, errors.New("session locked")
		}
		return nil, nil
	}

	macShotRaw, err := cfg.execDesktopScreenshot(context.Background(), map[string]any{"host": "mac-2"})
	if err != nil {
		t.Fatalf("macOS desktop.screenshot failed: %v", err)
	}
	macShot, _ := macShotRaw.(map[string]any)
	if macShot["ok"] != true || !strings.HasPrefix(macShot["dataUrl"].(string), "data:image/jpeg;base64,") {
		t.Fatalf("unexpected macOS screenshot payload: %#v", macShot)
	}

	// macOS screencapture failure (headless / TCC missing) returns graceful locked fallback.
	screenshotRunner = func(_ context.Context, _ nativeHostTarget) ([]byte, error) {
		return nil, errors.New("exit status 1")
	}
	macFailRaw, err := cfg.execDesktopScreenshot(context.Background(), map[string]any{"host": "mac-2"})
	if err != nil {
		t.Fatalf("macOS locked desktop.screenshot should return graceful payload, got err: %v", err)
	}
	macFail, _ := macFailRaw.(map[string]any)
	if macFail["ok"] != false || macFail["locked"] != true || !strings.Contains(macFail["reason"].(string), "CrossDesk") {
		t.Fatalf("unexpected macOS graceful fallback: %#v", macFail)
	}

	screenshotRunner = func(_ context.Context, target nativeHostTarget) ([]byte, error) {
		if target.OS == "windows" {
			return nil, errors.New("session locked")
		}
		return nil, nil
	}

	winShotRaw, err := cfg.execDesktopScreenshot(context.Background(), map[string]any{"host": "win-1"})
	if err != nil {
		t.Fatalf("Windows locked desktop.screenshot should return graceful payload, got err: %v", err)
	}
	winShot, _ := winShotRaw.(map[string]any)
	if winShot["ok"] != false || winShot["reason"] != errWinLockedScreenshot {
		t.Fatalf("unexpected Windows screenshot fallback: %#v", winShot)
	}

	linuxShotRaw, err := cfg.execDesktopScreenshot(context.Background(), map[string]any{"host": "k3s-01"})
	if err != nil {
		t.Fatalf("headless Linux desktop.screenshot failed: %v", err)
	}
	linuxShot, _ := linuxShotRaw.(map[string]any)
	if linuxShot["ok"] != false || linuxShot["headless"] != true || linuxShot["reason"] != errHeadlessLinuxScreenshot {
		t.Fatalf("unexpected Linux screenshot fallback: %#v", linuxShot)
	}
}

func TestParseAndCollectSecondaryRouterClients(t *testing.T) {
	raw := strings.Join([]string{
		"1735099999 02:00:00:00:03:01 192.0.2.50 tv-living *",
		"1735099999 02:00:00:00:03:02 192.0.2.51 tablet-sleep *",
		"1735099999 02:00:00:00:03:03 192.0.2.52 * *",
		"===ARP===",
		"192.0.2.50 lladdr 02:00:00:00:03:01 REACHABLE",
		"192.0.2.52 lladdr 02:00:00:00:03:03 STALE",
		"192.0.2.53 lladdr 02:00:00:00:03:04 FAILED",
		"192.0.2.54 INCOMPLETE",
		"192.0.2.55 lladdr 02:00:00:00:03:05 DELAY",
	}, "\n")

	clients := parseSecondaryRouterClients(raw)
	if len(clients) != 4 {
		t.Fatalf("expected 4 clients (3 ARP online + 1 offline DHCP; FAILED/INCOMPLETE excluded), got %d: %+v", len(clients), clients)
	}
	byIP := make(map[string]model.SpokeRouterClient, len(clients))
	for _, c := range clients {
		byIP[c.IP] = c
	}
	if c := byIP["192.0.2.50"]; !c.Online || c.Hostname != "tv-living" || c.Source != "arp" {
		t.Fatalf("unexpected .50 client: %+v", c)
	}
	if c := byIP["192.0.2.52"]; !c.Online || c.Hostname != "" || c.Source != "arp" {
		t.Fatalf("unexpected .52 client (wildcard hostname should be empty): %+v", c)
	}
	if c := byIP["192.0.2.55"]; !c.Online || c.Source != "arp" {
		t.Fatalf("unexpected .55 DELAY client: %+v", c)
	}
	if c := byIP["192.0.2.51"]; c.Online || c.Hostname != "tablet-sleep" || c.Source != "dhcp" {
		t.Fatalf("unexpected .51 offline DHCP client: %+v", c)
	}

	// Verify collectSecondaryRouterClients skips blocked routers, normalizes MACs,
	// uses 45s TTL, and keeps empty-lease router keys present in RouterClients.
	if routerClientsCacheTTL.Seconds() != 45 {
		t.Fatalf("expected 45s secondary router cache TTL, got %v", routerClientsCacheTTL)
	}
	if norm := normalizeRouterMAC("02-00-00-00-03-AA"); norm != "02:00:00:00:03:aa" {
		t.Fatalf("expected normalized MAC, got %q", norm)
	}

	spokePolicy.resetForTest(model.SpokePolicy{
		BlockedHosts:     []string{"isolated-host"},
		SecondaryRouters: []string{"router-2", "router-empty", "isolated-host"},
		HostTargets: map[string]model.SpokeHostTarget{
			"router-2":     {SSHTarget: "router-2-ssh", OS: "openwrt"},
			"router-empty": {SSHTarget: "router-empty-ssh", OS: "openwrt"},
		},
	})
	routerClientsMu.Lock()
	routerClientsData = nil
	routerClientsLast = routerClientsLast.Add(-routerClientsCacheTTL * 2)
	routerClientsMu.Unlock()

	origSSH := nativeSSHRunner
	defer func() { nativeSSHRunner = origSSH }()
	nativeSSHRunner = func(_ context.Context, sshTarget, _, _ string) ([]byte, error) {
		switch sshTarget {
		case "router-2-ssh":
			return []byte(raw), nil
		case "router-empty-ssh":
			return []byte("===ARP===\n"), nil
		default:
			t.Fatalf("unexpected SSH target %q", sshTarget)
			return nil, nil
		}
	}

	got := collectSecondaryRouterClients(context.Background(), spokePolicy.secondaryRouters())
	if len(got["router-2"]) != 4 || len(got["isolated-host"]) != 0 {
		t.Fatalf("unexpected collected router clients map: %+v", got)
	}
	emptyList, hasEmptyKey := got["router-empty"]
	if !hasEmptyKey || emptyList == nil || len(emptyList) != 0 {
		t.Fatalf("expected non-nil empty slice for router-empty, got present=%v list=%#v", hasEmptyKey, emptyList)
	}
}
