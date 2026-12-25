package main

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"unicode/utf16"
)

func decodePowerShellEncodedCmd(t *testing.T, remoteCmd string) string {
	t.Helper()
	const marker = "-EncodedCommand "
	idx := strings.Index(remoteCmd, marker)
	if idx < 0 {
		t.Fatalf("expected -EncodedCommand in %q", remoteCmd)
	}
	b64 := strings.TrimSpace(remoteCmd[idx+len(marker):])
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatalf("decode base64 failed: %v", err)
	}
	if len(raw)%2 != 0 {
		t.Fatalf("UTF-16LE payload has odd byte count: %d", len(raw))
	}
	u16 := make([]uint16, len(raw)/2)
	for i := range u16 {
		u16[i] = uint16(raw[i*2]) | uint16(raw[i*2+1])<<8
	}
	return string(utf16.Decode(u16))
}

func TestResolveNativeHostMappingAndM2Block(t *testing.T) {
	if _, err := resolveNativeHost("m4a", "m2"); err == nil {
		t.Fatal("expected m2 to be blocked")
	}
	if _, err := resolveNativeHost("m4a", "m2-air"); err == nil {
		t.Fatal("expected m2-* to be blocked")
	}
	cases := []struct {
		host   string
		wantOS string
		wantTo string
	}{
		{"n305", "windows", "n305"},
		{"nucbox", "windows", "nucbox"},
		{"r4s", "openwrt", "r4s-direct"},
		{"datang", "openwrt", "datang-direct"},
		{"n100", "openwrt", "n100"},
		{"m5", "macos", "m5"},
		{"m4a", "macos", "m4a"},
		{"gen8", "linux", "farm-gen8-readonly"},
		{"leo-01", "linux", "leo-01"},
		{"ha500", "linux", "ha500"},
		{"vps-gcp", "linux", "vps-gcp"},
	}
	for _, tc := range cases {
		got, err := resolveNativeHost("other-spoke", tc.host)
		if err != nil {
			t.Fatalf("resolveNativeHost(%s) err = %v", tc.host, err)
		}
		if got.OS != tc.wantOS || got.SSHTarget != tc.wantTo {
			t.Fatalf("resolveNativeHost(%s) = (%s, %s), want (%s, %s)", tc.host, got.OS, got.SSHTarget, tc.wantOS, tc.wantTo)
		}
	}
}

func TestExecNativeServiceControlGuardrails(t *testing.T) {
	origSSH := nativeSSHRunner
	defer func() { nativeSSHRunner = origSSH }()

	var called bool
	nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
		called = true
		return []byte("ok"), nil
	}

	cfg := spokeConfig{SpokeID: "other-spoke"}

	// Critical service stops & com.apple.* & m2 must be blocked BEFORE touching SSH
	blocked := []map[string]any{
		{"host": "m2", "service": "ollama", "action": "restart"},
		{"host": "leo-01", "service": "sshd", "action": "stop"},
		{"host": "leo-01", "service": "tailscaled", "action": "stop"},
		{"host": "r4s", "service": "dropbear", "action": "stop"},
		{"host": "r4s", "service": "dnsmasq", "action": "stop"},
		{"host": "r4s", "service": "network", "action": "stop"},
		{"host": "n305", "service": "Winmgmt", "action": "stop"},
		{"host": "n305", "service": "RpcSs", "action": "stop"},
		{"host": "leo-01", "service": "systemd-networkd", "action": "stop"},
		{"host": "m4a", "service": "com.apple.Finder", "action": "restart"},
		{"host": "m4a", "service": "com.homelab.spoke", "action": "stop"},
	}
	for _, args := range blocked {
		called = false
		if _, err := cfg.execMachineServiceControl(context.Background(), args); err == nil {
			t.Fatalf("expected service_control(%v) to be blocked", args)
		}
		if called {
			t.Fatalf("SSH should not be invoked for blocked service_control(%v)", args)
		}
	}

	// Verify allowed cross-OS execution paths
	var lastTarget, lastCmd, lastStdin string
	nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
		lastTarget, lastCmd, lastStdin = sshTarget, remoteCmd, stdin
		return []byte("restarted"), nil
	}

	// OpenWrt
	if _, err := cfg.execMachineServiceControl(context.Background(), map[string]any{"host": "r4s", "service": "sing-box", "action": "restart"}); err != nil {
		t.Fatalf("openwrt restart failed: %v", err)
	}
	if lastTarget != "r4s-direct" || !strings.Contains(lastStdin, "/etc/init.d/") {
		t.Fatalf("unexpected openwrt ssh call: target=%s stdin=%s", lastTarget, lastStdin)
	}

	// Linux
	if _, err := cfg.execMachineServiceControl(context.Background(), map[string]any{"host": "leo-01", "service": "k3s", "action": "restart"}); err != nil {
		t.Fatalf("linux restart failed: %v", err)
	}
	if lastTarget != "leo-01" || !strings.Contains(lastStdin, "systemctl") {
		t.Fatalf("unexpected linux ssh call: target=%s stdin=%s", lastTarget, lastStdin)
	}

	// macOS LaunchAgent restart
	if _, err := cfg.execMachineServiceControl(context.Background(), map[string]any{"host": "m4a", "service": "com.homelab.spoke", "action": "restart"}); err != nil {
		t.Fatalf("macos restart failed: %v", err)
	}
	if lastTarget != "m4a" || !strings.Contains(lastStdin, "launchctl kickstart -k") {
		t.Fatalf("unexpected macos ssh call: target=%s stdin=%s", lastTarget, lastStdin)
	}

	// Windows UTF-16LE PowerShell
	if _, err := cfg.execMachineServiceControl(context.Background(), map[string]any{"host": "n305", "service": "CrossDesk", "action": "restart"}); err != nil {
		t.Fatalf("windows restart failed: %v", err)
	}
	ps := decodePowerShellEncodedCmd(t, lastCmd)
	if lastTarget != "n305" || !strings.Contains(ps, "Restart-Service") || !strings.Contains(ps, "CrossDesk") {
		t.Fatalf("unexpected windows ps: target=%s ps=%s", lastTarget, ps)
	}
}

func TestExecNativeServiceLogsAndOSInspect(t *testing.T) {
	origSSH := nativeSSHRunner
	defer func() { nativeSSHRunner = origSSH }()

	cfg := spokeConfig{SpokeID: "other-spoke"}

	// OpenWrt UCI secret redaction
	nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
		switch sshTarget {
		case "r4s-direct":
			if strings.Contains(stdin, "uci show") {
				return []byte("system.@system[0].hostname='r4s'\nnetwork.wan.proto='dhcp'\nnetwork.wg0.private_key='SUPERSECRET'\ndhcp.lan.start='100'\nfirewall.@zone[0].name='lan'\n"), nil
			}
			return []byte("sing-box - 1.11.0 - 1.12.0\ndnsmasq - 2.89 - 2.90\n"), nil
		case "n305":
			if strings.Contains(decodePowerShellEncodedCmd(t, remoteCmd), "wsl.exe") {
				return []byte("  NAME      STATE           VERSION\n* Ubuntu    Running         2\n  Debian    Stopped         2\n"), nil
			}
			return []byte("2026-12-25 10:00:00 [Information] CrossDesk: started"), nil
		case "m4a":
			if strings.Contains(stdin, "pmset -g") {
				return []byte("System-wide power settings:\n sleep 0\n displaysleep 10\n womp 1\n"), nil
			}
			return []byte(`{"formulae":[{"name":"ripgrep","installed_versions":["14.0.0"],"current_version":"14.1.0"}],"casks":[{"name":"orbstack","installed_versions":["1.7.0"],"current_version":"1.8.0"}]}`), nil
		case "leo-01":
			if strings.Contains(stdin, "apt list") {
				return []byte("MGR=apt\ncurl/noble-updates 8.5.0 amd64 [upgradable from: 8.4.0]\n"), nil
			}
			return []byte("Dec 25 10:00:00 leo-01 k3s[100]: ready"), nil
		}
		return []byte("ok"), nil
	}

	// OpenWrt UCI must redact private_key
	uciRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "r4s", "kind": "uci"})
	if err != nil {
		t.Fatalf("r4s uci failed: %v", err)
	}
	uciMap := uciRes.(map[string]any)
	if strings.Contains(uciMap["raw"].(string), "SUPERSECRET") {
		t.Fatalf("UCI output leaked secret: %s", uciMap["raw"])
	}

	// OpenWrt updates
	opkgRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "r4s", "kind": "updates"})
	if err != nil || opkgRes.(map[string]any)["upgradableCount"].(int) != 2 {
		t.Fatalf("r4s updates failed: %v %+v", err, opkgRes)
	}

	// Windows WSL
	wslRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "n305", "kind": "wsl"})
	if err != nil || wslRes.(map[string]any)["count"].(int) != 2 {
		t.Fatalf("n305 wsl failed: %v %+v", err, wslRes)
	}

	// macOS pmset + brew updates
	pmRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "m4a", "kind": "pmset"})
	if err != nil {
		t.Fatalf("m4a pmset failed: %v", err)
	}
	if pmRes.(map[string]any)["settings"].(map[string]any)["womp"] != "1" {
		t.Fatalf("unexpected pmset settings: %+v", pmRes)
	}
	brewRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "m4a", "kind": "updates"})
	if err != nil || brewRes.(map[string]any)["upgradableCount"].(int) != 2 {
		t.Fatalf("m4a updates failed: %v %+v", err, brewRes)
	}

	// Linux updates + service logs
	aptRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "leo-01", "kind": "updates"})
	if err != nil || aptRes.(map[string]any)["upgradableCount"].(int) != 1 {
		t.Fatalf("leo-01 updates failed: %v %+v", err, aptRes)
	}
	logRes, err := cfg.execMachineServiceLogs(context.Background(), map[string]any{"host": "leo-01", "service": "k3s", "lines": 20})
	if err != nil || !strings.Contains(logRes.(map[string]any)["logs"].(string), "ready") {
		t.Fatalf("leo-01 logs failed: %v %+v", err, logRes)
	}

	// Unsupported OS+kind combination fails cleanly
	if _, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "leo-01", "kind": "pmset"}); err == nil {
		t.Fatal("expected pmset on linux to fail")
	}
}

func TestExecNativePowerConfirmAndGuards(t *testing.T) {
	origSSH := nativeSSHRunner
	defer func() { nativeSSHRunner = origSSH }()

	var called bool
	var lastTarget, lastCmd string
	nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
		called = true
		lastTarget, lastCmd = sshTarget, remoteCmd
		return []byte("scheduled"), nil
	}

	cfg := spokeConfig{SpokeID: "other-spoke"}

	// Confirm required, m2 blocked, macOS blocked
	for _, args := range []map[string]any{
		{"host": "leo-01", "action": "reboot"},
		{"host": "leo-01", "action": "reboot", "confirm": false},
		{"host": "m2", "action": "reboot", "confirm": true},
		{"host": "m4a", "action": "reboot", "confirm": true},
	} {
		called = false
		if _, err := cfg.execMachinePower(context.Background(), args); err == nil {
			t.Fatalf("expected power(%v) to be rejected", args)
		}
		if called {
			t.Fatalf("SSH should not run for rejected power(%v)", args)
		}
	}

	// Confirmed Windows reboot uses shutdown /r /t 10
	res, err := cfg.execMachinePower(context.Background(), map[string]any{"host": "n305", "action": "reboot", "confirm": true})
	if err != nil {
		t.Fatalf("windows reboot failed: %v", err)
	}
	ps := decodePowerShellEncodedCmd(t, lastCmd)
	if lastTarget != "n305" || !strings.Contains(ps, "shutdown.exe /r /t 10") || res.(map[string]any)["scheduled"] != true {
		t.Fatalf("unexpected windows reboot: target=%s ps=%s res=%+v", lastTarget, ps, res)
	}
}

func TestNativeStdoutNoiseResilienceAndPSPreamble(t *testing.T) {
	origSSH := nativeSSHRunner
	defer func() { nativeSSHRunner = origSSH }()

	// 1. WSL parser ignores SSH warnings, blank lines, \r/\x00, and NAME STATE VERSION header at non-zero index.
	noisyWSL := "** WARNING: connection is not using a post-quantum key exchange algorithm.\n" +
		"** This session may be vulnerable to \"store now, decrypt later\" attacks.\n" +
		"** The server may need to be upgraded.\n\n" +
		"  NAME      STATE           VERSION\r\n" +
		"* Ubuntu\x00    Running         2\r\n" +
		"  Debian    Stopped         2\r\n"
	wslItems := parseWSLList(noisyWSL)
	if len(wslItems) != 2 || wslItems[0]["name"] != "Ubuntu" || wslItems[0]["state"] != "Running" || wslItems[0]["default"] != true || wslItems[1]["name"] != "Debian" {
		t.Fatalf("unexpected parsed WSL items: %+v", wslItems)
	}

	// 2. Brew parser tolerates stderr prefix before JSON object.
	noisyBrew := "==> Downloading Homebrew API data\n✔ JSON API formula.jws.json\n" +
		`{"formulae":[{"name":"jq","installed_versions":["1.7"],"current_version":"1.7.1"}],"casks":[]}`
	brewItems := parseBrewOutdated([]byte(noisyBrew))
	if len(brewItems) != 1 || brewItems[0]["name"] != "jq" {
		t.Fatalf("unexpected parsed brew items: %+v", brewItems)
	}

	// 3. Windows PowerShell runner prepends UTF-8 + silent progress preamble and tolerates trailing CLIXML.
	var capturedPS string
	nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
		capturedPS = decodePowerShellEncodedCmd(t, remoteCmd)
		return []byte(`{"hostname":"N305","osName":"Windows 11 Pro","version":"10.0.26100","build":"26100","arch":"AMD64","totalMemGb":32,"uptimeSec":1200}` + "\n#< CLIXML\n<Objs Version=\"1.1.0.1\"></Objs>"), nil
	}
	cfg := spokeConfig{SpokeID: "other-spoke"}
	infoRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "n305", "kind": "info"})
	if err != nil {
		t.Fatalf("windows info failed: %v", err)
	}
	if !strings.Contains(capturedPS, "$ProgressPreference='SilentlyContinue'") || !strings.Contains(capturedPS, "[System.Text.Encoding]::UTF8") {
		t.Fatalf("expected UTF-8 + silent progress preamble in PS script: %s", capturedPS)
	}
	infoMap := infoRes.(map[string]any)
	if infoMap["hostname"] != "N305" || infoMap["osName"] != "Windows 11 Pro" {
		t.Fatalf("failed to parse windows info with trailing CLIXML: %+v", infoMap)
	}
}
