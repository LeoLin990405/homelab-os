package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf16"

	"homelab-agent/internal/model"
)

func testFixturePolicy() model.SpokePolicy {
	return model.SpokePolicy{
		BlockedHosts:    []string{"isolated-host"},
		AllowedEgoNodes: []string{"mac-1", "win-1"},
		NASProfiles:     []string{"nas-1", "nas-2"},
		SweepHosts:      []string{"win-1", "router-1", "k3s-1", "nas-1"},
		KnowledgeHost:   "nas-1",
		ThermalDefault:  "mac-1",
		HostTargets: map[string]model.SpokeHostTarget{
			"win-1":    {SSHTarget: "win-1", OS: "windows"},
			"router-1": {SSHTarget: "router-1-direct", OS: "openwrt"},
			"mac-1":    {SSHTarget: "mac-1", OS: "macos"},
			"nas-2":    {SSHTarget: "nas-2-readonly", OS: "linux"},
			"k3s-1":    {SSHTarget: "k3s-1", OS: "linux"},
		},
	}
}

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

func TestSpokeHeartbeatPolicySyncAndIsolation(t *testing.T) {
	t.Cleanup(func() { spokePolicy.resetForTest(model.SpokePolicy{}) })
	spokePolicy.resetForTest(model.SpokePolicy{})

	want := testFixturePolicy()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/spokes/heartbeat" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "policy": want})
	}))
	defer srv.Close()

	cfg := spokeConfig{HubURL: srv.URL, Token: "tok-test", SpokeID: "mac-1", Priority: 10}
	if err := cfg.syncHeartbeat(context.Background(), srv.Client()); err != nil {
		t.Fatalf("syncHeartbeat failed: %v", err)
	}
	if !spokePolicy.isBlocked("isolated-host") || spokePolicy.isBlocked("router-1") {
		t.Fatal("unexpected blocked host state after heartbeat sync")
	}
	if !spokePolicy.isEgoAllowed("mac-1") || spokePolicy.isEgoAllowed("router-1") || spokePolicy.isEgoAllowed("isolated-host") {
		t.Fatal("unexpected ego allowlist state after heartbeat sync")
	}
	if got := spokePolicy.knowledgeHost(); got != "nas-1" {
		t.Fatalf("knowledgeHost = %q, want nas-1", got)
	}
	if got := spokePolicy.thermalDefault("fallback"); got != "mac-1" {
		t.Fatalf("thermalDefault = %q, want mac-1", got)
	}
	if len(spokePolicy.nasProfiles()) != 2 || len(spokePolicy.sweepHosts()) != 4 {
		t.Fatalf("unexpected profiles/sweep: %v / %v", spokePolicy.nasProfiles(), spokePolicy.sweepHosts())
	}
}

func TestResolveNativeHostMappingAndBlockedHost(t *testing.T) {
	spokePolicy.resetForTest(testFixturePolicy())
	t.Cleanup(func() { spokePolicy.resetForTest(model.SpokePolicy{}) })

	if _, err := resolveNativeHost("other-spoke", "isolated-host"); err == nil {
		t.Fatal("expected isolated-host to be blocked")
	}
	cases := []struct {
		host   string
		wantOS string
		wantTo string
	}{
		{"win-1", "windows", "win-1"},
		{"router-1", "openwrt", "router-1-direct"},
		{"mac-1", "macos", "mac-1"},
		{"nas-2", "linux", "nas-2-readonly"},
		{"k3s-1", "linux", "k3s-1"},
		{"vps-us", "linux", "vps-us"},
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
	spokePolicy.resetForTest(testFixturePolicy())
	t.Cleanup(func() { spokePolicy.resetForTest(model.SpokePolicy{}) })
	origSSH := nativeSSHRunner
	defer func() { nativeSSHRunner = origSSH }()

	var called bool
	nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
		called = true
		return []byte("ok"), nil
	}

	cfg := spokeConfig{SpokeID: "other-spoke"}

	blocked := []map[string]any{
		{"host": "isolated-host", "service": "ollama", "action": "restart"},
		{"host": "k3s-1", "service": "sshd", "action": "stop"},
		{"host": "k3s-1", "service": "tailscaled", "action": "stop"},
		{"host": "router-1", "service": "dropbear", "action": "stop"},
		{"host": "router-1", "service": "dnsmasq", "action": "stop"},
		{"host": "router-1", "service": "network", "action": "stop"},
		{"host": "win-1", "service": "Winmgmt", "action": "stop"},
		{"host": "win-1", "service": "RpcSs", "action": "stop"},
		{"host": "k3s-1", "service": "systemd-networkd", "action": "stop"},
		{"host": "mac-1", "service": "com.apple.Finder", "action": "restart"},
		{"host": "mac-1", "service": "com.homelab.spoke", "action": "stop"},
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

	var lastTarget, lastCmd, lastStdin string
	nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
		lastTarget, lastCmd, lastStdin = sshTarget, remoteCmd, stdin
		return []byte("restarted"), nil
	}

	if _, err := cfg.execMachineServiceControl(context.Background(), map[string]any{"host": "router-1", "service": "sing-box", "action": "restart"}); err != nil {
		t.Fatalf("openwrt restart failed: %v", err)
	}
	if lastTarget != "router-1-direct" || !strings.Contains(lastStdin, "/etc/init.d/") {
		t.Fatalf("unexpected openwrt ssh call: target=%s stdin=%s", lastTarget, lastStdin)
	}

	if _, err := cfg.execMachineServiceControl(context.Background(), map[string]any{"host": "k3s-1", "service": "k3s", "action": "restart"}); err != nil {
		t.Fatalf("linux restart failed: %v", err)
	}
	if lastTarget != "k3s-1" || !strings.Contains(lastStdin, "systemctl") {
		t.Fatalf("unexpected linux ssh call: target=%s stdin=%s", lastTarget, lastStdin)
	}

	if _, err := cfg.execMachineServiceControl(context.Background(), map[string]any{"host": "mac-1", "service": "com.homelab.spoke", "action": "restart"}); err != nil {
		t.Fatalf("macos restart failed: %v", err)
	}
	if lastTarget != "mac-1" || !strings.Contains(lastStdin, "launchctl kickstart -k") {
		t.Fatalf("unexpected macos ssh call: target=%s stdin=%s", lastTarget, lastStdin)
	}

	if _, err := cfg.execMachineServiceControl(context.Background(), map[string]any{"host": "win-1", "service": "CrossDesk", "action": "restart"}); err != nil {
		t.Fatalf("windows restart failed: %v", err)
	}
	ps := decodePowerShellEncodedCmd(t, lastCmd)
	if lastTarget != "win-1" || !strings.Contains(ps, "Restart-Service") || !strings.Contains(ps, "CrossDesk") {
		t.Fatalf("unexpected windows ps: target=%s ps=%s", lastTarget, ps)
	}
}

func TestExecNativeServiceLogsAndOSInspect(t *testing.T) {
	spokePolicy.resetForTest(testFixturePolicy())
	t.Cleanup(func() { spokePolicy.resetForTest(model.SpokePolicy{}) })
	origSSH := nativeSSHRunner
	defer func() { nativeSSHRunner = origSSH }()

	cfg := spokeConfig{SpokeID: "other-spoke"}

	nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
		switch sshTarget {
		case "router-1-direct":
			if strings.Contains(stdin, "uci show") {
				return []byte("system.@system[0].hostname='router-1'\nnetwork.wan.proto='dhcp'\nnetwork.wg0.private_key='SUPERSECRET'\ndhcp.lan.start='100'\nfirewall.@zone[0].name='lan'\n"), nil
			}
			return []byte("sing-box - 1.11.0 - 1.12.0\ndnsmasq - 2.89 - 2.90\n"), nil
		case "win-1":
			if strings.Contains(decodePowerShellEncodedCmd(t, remoteCmd), "wsl.exe") {
				return []byte("  NAME      STATE           VERSION\n* Ubuntu    Running         2\n  Debian    Stopped         2\n"), nil
			}
			return []byte("2026-12-25 10:00:00 [Information] CrossDesk: started"), nil
		case "mac-1":
			if strings.Contains(stdin, "pmset -g") {
				return []byte("System-wide power settings:\n sleep 0\n displaysleep 10\n womp 1\n"), nil
			}
			return []byte(`{"formulae":[{"name":"ripgrep","installed_versions":["14.0.0"],"current_version":"14.1.0"}],"casks":[{"name":"orbstack","installed_versions":["1.7.0"],"current_version":"1.8.0"}]}`), nil
		case "k3s-1":
			if strings.Contains(stdin, "apt list") {
				return []byte("MGR=apt\ncurl/noble-updates 8.5.0 amd64 [upgradable from: 8.4.0]\n"), nil
			}
			return []byte("Dec 25 10:00:00 k3s-1 k3s[100]: ready"), nil
		}
		return []byte("ok"), nil
	}

	uciRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "router-1", "kind": "uci"})
	if err != nil {
		t.Fatalf("router-1 uci failed: %v", err)
	}
	if strings.Contains(uciRes.(map[string]any)["raw"].(string), "SUPERSECRET") {
		t.Fatalf("UCI output leaked secret: %s", uciRes.(map[string]any)["raw"])
	}

	opkgRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "router-1", "kind": "updates"})
	if err != nil || opkgRes.(map[string]any)["upgradableCount"].(int) != 2 {
		t.Fatalf("router-1 updates failed: %v %+v", err, opkgRes)
	}

	wslRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "win-1", "kind": "wsl"})
	if err != nil || wslRes.(map[string]any)["count"].(int) != 2 {
		t.Fatalf("win-1 wsl failed: %v %+v", err, wslRes)
	}

	pmRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "mac-1", "kind": "pmset"})
	if err != nil || pmRes.(map[string]any)["settings"].(map[string]any)["womp"] != "1" {
		t.Fatalf("mac-1 pmset failed: %v %+v", err, pmRes)
	}
	brewRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "mac-1", "kind": "updates"})
	if err != nil || brewRes.(map[string]any)["upgradableCount"].(int) != 2 {
		t.Fatalf("mac-1 updates failed: %v %+v", err, brewRes)
	}

	aptRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "k3s-1", "kind": "updates"})
	if err != nil || aptRes.(map[string]any)["upgradableCount"].(int) != 1 {
		t.Fatalf("k3s-1 updates failed: %v %+v", err, aptRes)
	}
	logRes, err := cfg.execMachineServiceLogs(context.Background(), map[string]any{"host": "k3s-1", "service": "k3s", "lines": 20})
	if err != nil || !strings.Contains(logRes.(map[string]any)["logs"].(string), "ready") {
		t.Fatalf("k3s-1 logs failed: %v %+v", err, logRes)
	}

	if _, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "k3s-1", "kind": "pmset"}); err == nil {
		t.Fatal("expected pmset on linux to fail")
	}
}

func TestExecNativePowerConfirmAndGuards(t *testing.T) {
	spokePolicy.resetForTest(testFixturePolicy())
	t.Cleanup(func() { spokePolicy.resetForTest(model.SpokePolicy{}) })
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

	for _, args := range []map[string]any{
		{"host": "k3s-1", "action": "reboot"},
		{"host": "k3s-1", "action": "reboot", "confirm": false},
		{"host": "isolated-host", "action": "reboot", "confirm": true},
		{"host": "mac-1", "action": "reboot", "confirm": true},
	} {
		called = false
		if _, err := cfg.execMachinePower(context.Background(), args); err == nil {
			t.Fatalf("expected power(%v) to be rejected", args)
		}
		if called {
			t.Fatalf("SSH should not run for rejected power(%v)", args)
		}
	}

	res, err := cfg.execMachinePower(context.Background(), map[string]any{"host": "win-1", "action": "reboot", "confirm": true})
	if err != nil {
		t.Fatalf("windows reboot failed: %v", err)
	}
	ps := decodePowerShellEncodedCmd(t, lastCmd)
	if lastTarget != "win-1" || !strings.Contains(ps, "shutdown.exe /r /t 10") || res.(map[string]any)["scheduled"] != true {
		t.Fatalf("unexpected windows reboot: target=%s ps=%s res=%+v", lastTarget, ps, res)
	}
}

func TestNativeStdoutNoiseResilienceAndPSPreamble(t *testing.T) {
	spokePolicy.resetForTest(testFixturePolicy())
	t.Cleanup(func() { spokePolicy.resetForTest(model.SpokePolicy{}) })
	origSSH := nativeSSHRunner
	defer func() { nativeSSHRunner = origSSH }()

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

	noisyBrew := "==> Downloading Homebrew API data\n✔ JSON API formula.jws.json\n" +
		`{"formulae":[{"name":"jq","installed_versions":["1.7"],"current_version":"1.7.1"}],"casks":[]}`
	brewItems := parseBrewOutdated([]byte(noisyBrew))
	if len(brewItems) != 1 || brewItems[0]["name"] != "jq" {
		t.Fatalf("unexpected parsed brew items: %+v", brewItems)
	}

	var capturedPS string
	nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
		capturedPS = decodePowerShellEncodedCmd(t, remoteCmd)
		return []byte(`{"hostname":"WIN-1","osName":"Windows 11 Pro","version":"10.0.26100","build":"26100","arch":"AMD64","totalMemGb":32,"uptimeSec":1200}` + "\n#< CLIXML\n<Objs Version=\"1.1.0.1\"></Objs>"), nil
	}
	cfg := spokeConfig{SpokeID: "other-spoke"}
	infoRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "win-1", "kind": "info"})
	if err != nil {
		t.Fatalf("windows info failed: %v", err)
	}
	if !strings.Contains(capturedPS, "$ProgressPreference='SilentlyContinue'") || !strings.Contains(capturedPS, "[System.Text.Encoding]::UTF8") {
		t.Fatalf("expected UTF-8 + silent progress preamble in PS script: %s", capturedPS)
	}
	infoMap := infoRes.(map[string]any)
	if infoMap["hostname"] != "WIN-1" || infoMap["osName"] != "Windows 11 Pro" {
		t.Fatalf("failed to parse windows info with trailing CLIXML: %+v", infoMap)
	}
}

func TestUpdatesInspectAllManagersAndMachineUpgrade(t *testing.T) {
	spokePolicy.resetForTest(testFixturePolicy())
	t.Cleanup(func() { spokePolicy.resetForTest(model.SpokePolicy{}) })
	origSSH := nativeSSHRunner
	origUpgSSH := upgradeSSHRunner
	defer func() {
		nativeSSHRunner = origSSH
		upgradeSSHRunner = origUpgSSH
	}()

	cfg := spokeConfig{SpokeID: "other-spoke"}

	// 1. Linux pacman + needs_sudo + user
	nativeSSHRunner = func(_ context.Context, sshTarget, _, _ string) ([]byte, error) {
		switch sshTarget {
		case "k3s-1":
			return []byte("USER=opsuser\nMGR=pacman\nPERM=needs_sudo\nlinux 6.12.1-1 -> 6.12.3-1\nmesa 24.3.0-1 -> 24.3.2-1\n"), nil
		case "router-1-direct":
			return []byte("USER=root\nMGR=apk\nInstalled:                                Available:\ncurl-8.11.0-r1                          < 8.12.0-r1\n"), nil
		case "win-1":
			return []byte("USER=winuser\nMGR=winget\nName            Id              Version  Available  Source\n----------------------------------------------------------\nGit             Git.Git         2.47.0   2.48.0     winget\n1 upgrades available.\n"), nil
		}
		return nil, nil
	}

	pacRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "k3s-1", "kind": "updates"})
	if err != nil {
		t.Fatalf("pacman updates inspect failed: %v", err)
	}
	pm := pacRes.(map[string]any)
	if pm["manager"] != "pacman" || pm["permission"] != "needs_sudo" || pm["user"] != "opsuser" || pm["upgradableCount"].(int) != 2 {
		t.Fatalf("unexpected pacman inspect: %+v", pm)
	}
	pItems := pm["items"].([]map[string]any)
	if pItems[0]["name"] != "linux" || pItems[0]["current"] != "6.12.1-1" || pItems[0]["target"] != "6.12.3-1" {
		t.Fatalf("unexpected pacman item[0]: %+v", pItems[0])
	}

	apkRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "router-1", "kind": "updates"})
	if err != nil {
		t.Fatalf("apk updates inspect failed: %v", err)
	}
	am := apkRes.(map[string]any)
	if am["manager"] != "apk" || am["permission"] != "ready" || am["upgradableCount"].(int) != 1 {
		t.Fatalf("unexpected apk inspect: %+v", am)
	}
	aItems := am["items"].([]map[string]any)
	if aItems[0]["name"] != "curl" || aItems[0]["current"] != "8.11.0-r1" || aItems[0]["target"] != "8.12.0-r1" {
		t.Fatalf("unexpected apk item[0]: %+v", aItems[0])
	}

	winRes, err := cfg.execMachineOSInspect(context.Background(), map[string]any{"host": "win-1", "kind": "updates"})
	if err != nil {
		t.Fatalf("winget updates inspect failed: %v", err)
	}
	wm := winRes.(map[string]any)
	if wm["manager"] != "winget" || wm["permission"] != "ready" || wm["user"] != "winuser" || wm["upgradableCount"].(int) != 1 {
		t.Fatalf("unexpected winget inspect: %+v", wm)
	}

	// 2. machine.upgrade guardrails: blocked, q2c, NAS profile, openwrt without confirm.
	var called bool
	upgradeSSHRunner = func(_ context.Context, _, _, _ string) ([]byte, error) {
		called = true
		return []byte("MGR=apt\n0 upgraded\n"), nil
	}
	for _, args := range []map[string]any{
		{"host": "isolated-host"},
		{"host": "q2c"},
		{"host": "nas-1"},
		{"host": "router-1"},
		{"host": "router-1", "confirm": false},
	} {
		called = false
		if _, err := cfg.execMachineUpgrade(context.Background(), args); err == nil {
			t.Fatalf("expected machine.upgrade(%v) to be rejected", args)
		}
		if called {
			t.Fatalf("upgrade SSH should not run for rejected args %v", args)
		}
	}

	// 3. machine.upgrade allowed for linux & confirmed openwrt.
	res, err := cfg.execMachineUpgrade(context.Background(), map[string]any{"host": "k3s-1"})
	if err != nil {
		t.Fatalf("linux machine.upgrade failed: %v", err)
	}
	if rm := res.(map[string]any); rm["ok"] != true || rm["manager"] != "apt" {
		t.Fatalf("unexpected linux upgrade result: %+v", rm)
	}
	if _, err := cfg.execMachineUpgrade(context.Background(), map[string]any{"host": "router-1", "confirm": true}); err != nil {
		t.Fatalf("confirmed openwrt machine.upgrade failed: %v", err)
	}
}
