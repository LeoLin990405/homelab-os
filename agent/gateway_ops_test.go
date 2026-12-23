package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"homelab-agent/internal/safeops"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPortForwardValidationAndReservedPorts(t *testing.T) {
	installTestSite(t)
	if s, e, norm, err := parsePortRange("8443"); err != nil || s != 8443 || e != 8443 || norm != "8443" {
		t.Fatalf("parsePortRange single failed: %d %d %q %v", s, e, norm, err)
	}
	if s, e, norm, err := parsePortRange("10000-10010"); err != nil || s != 10000 || e != 10010 || norm != "10000-10010" {
		t.Fatalf("parsePortRange range failed: %d %d %q %v", s, e, norm, err)
	}
	for _, bad := range []string{"", "0", "65536", "100-50", "100-100", "1-5000", "abc"} {
		if _, _, _, err := parsePortRange(bad); err == nil {
			t.Fatalf("expected error for port %q", bad)
		}
	}
	for _, reserved := range []struct {
		s, e int
		hit  int
	}{
		{22, 22, 22},
		{75, 85, 80},
		{4170, 4190, 4180},
		{8080, 8081, 8080},
		{41640, 41645, 41641},
	} {
		rp, blocked := hitsReservedGatewayPort(reserved.s, reserved.e)
		if !blocked || rp != reserved.hit {
			t.Fatalf("expected reserved hit %d for %d-%d, got blocked=%v rp=%d", reserved.hit, reserved.s, reserved.e, blocked, rp)
		}
	}
	if _, blocked := hitsReservedGatewayPort(9000, 9010); blocked {
		t.Fatal("9000-9010 should not be blocked")
	}

	if ip, err := validateLanTargetIP("192.0.2.119"); err != nil || ip != "192.0.2.119" {
		t.Fatalf("valid LAN IP rejected: %q %v", ip, err)
	}
	for _, badIP := range []string{"192.0.2.1", "192.0.2.0", "192.0.2.255", "198.51.100.2", "::ffff:192.0.2.10", "not-an-ip"} {
		if _, err := validateLanTargetIP(badIP); err == nil {
			t.Fatalf("expected invalid LAN IP error for %q", badIP)
		}
	}

	if p, err := normalizeForwardProto("tcpudp"); err != nil || p != "tcp udp" {
		t.Fatalf("normalizeForwardProto failed: %q %v", p, err)
	}
	if !protosOverlap("tcp", "tcp udp") || protosOverlap("tcp", "udp") {
		t.Fatal("protosOverlap mismatch")
	}

	store := safeops.Installed(nil)
	if store.Config["firewall"] != "/etc/config/firewall" {
		t.Fatalf("expected firewall in safeops.Installed, got %v", store.Config)
	}

	existing := []portForwardRule{
		{ID: "hl_pf_1", Name: "Web", Enabled: true, Src: "wan", Proto: "tcp", SrcDport: "9000-9005"},
		{ID: "hl_pf_2", Name: "Off", Enabled: false, Src: "wan", Proto: "tcp", SrcDport: "9002"},
	}
	if err := checkPortForwardConflict(existing, "hl_pf_2", "tcp", 9002, 9002, "9002"); err == nil {
		t.Fatal("expected conflict when toggling rule onto active overlapping port range")
	}
	if err := checkPortForwardConflict(existing, "hl_pf_2", "udp", 9002, 9002, "9002"); err != nil {
		t.Fatalf("udp should not conflict with tcp rule: %v", err)
	}
}

func TestCPUFreqSysfsReadWrite(t *testing.T) {
	dir := t.TempDir()
	for _, cpu := range []string{"cpu0", "cpu1"} {
		p := filepath.Join(dir, cpu, "cpufreq")
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(p, "scaling_governor"), []byte("powersave\n"), 0644)
		_ = os.WriteFile(filepath.Join(p, "scaling_available_governors"), []byte("performance powersave\n"), 0644)
		_ = os.WriteFile(filepath.Join(p, "scaling_cur_freq"), []byte("962708\n"), 0644)
		_ = os.WriteFile(filepath.Join(p, "cpuinfo_min_freq"), []byte("700000\n"), 0644)
		_ = os.WriteFile(filepath.Join(p, "cpuinfo_max_freq"), []byte("3600000\n"), 0644)
	}

	st := readCPUFreqStatus(dir)
	if !st.Available || st.Governor != "powersave" || len(st.Governors) != 2 {
		t.Fatalf("unexpected cpufreq status: %+v", st)
	}
	if st.CurMhz == nil || *st.CurMhz != 963 || st.MaxMhz == nil || *st.MaxMhz != 3600 {
		t.Fatalf("unexpected MHz values: %+v", st)
	}
	if err := writeCPUFreqGovernor(dir, "performance"); err != nil {
		t.Fatalf("writeCPUFreqGovernor failed: %v", err)
	}
	next := readCPUFreqStatus(dir)
	if next.Governor != "performance" {
		t.Fatalf("expected performance, got %q", next.Governor)
	}

	missing := readCPUFreqStatus(filepath.Join(dir, "nope"))
	if missing.Available || missing.CurMhz != nil {
		t.Fatalf("missing sysfs must report unavailable with nil CurMhz: %+v", missing)
	}
}

func TestHDIdleParsing(t *testing.T) {
	secs := []inventorySection{
		{
			id:   "@hd-idle[0]",
			kind: "hd-idle",
			options: map[string]string{
				"disk":               "sda",
				"enabled":            "1",
				"idle_time_unit":     "minutes",
				"idle_time_interval": "15",
			},
		},
	}
	cfg := parseHDIdleUCI(secs)
	if !cfg.Available || !cfg.Enabled || cfg.Disk != "sda" || cfg.IdleMinutes != 15 {
		t.Fatalf("unexpected hd-idle config: %+v", cfg)
	}
	secs[0].options["idle_time_unit"] = "hours"
	secs[0].options["idle_time_interval"] = "2"
	cfg = parseHDIdleUCI(secs)
	if cfg.IdleMinutes != 120 {
		t.Fatalf("expected 120 minutes for 2 hours, got %d", cfg.IdleMinutes)
	}
}

func TestSambaPathGuardAndUsers(t *testing.T) {
	// Without SiteConfig mounts configured, samba path validation fails closed.
	if _, err := validateSambaPath("/mnt/data/media", false); err == nil {
		t.Fatal("expected fail-closed rejection when SiteConfig storage mounts are unset")
	}
	installTestSite(t)
	for _, okPath := range []string{"/mnt/app/cam-archive", "/mnt/data", "/mnt/data/media"} {
		if _, err := validateSambaPath(okPath, false); err != nil {
			t.Fatalf("expected allowed path %q, got err: %v", okPath, err)
		}
	}
	for _, badPath := range []string{
		"/", "/etc", "/etc/config", "/overlay", "/mnt/app",
		"/mnt/app/apps", "/mnt/app/apps/hl-home",
		"/mnt/app/caddy/data", "/mnt/app/../etc",
		"/mnt/data/../../etc", "relative/path",
	} {
		if _, err := validateSambaPath(badPath, false); err == nil {
			t.Fatalf("expected rejected samba path %q", badPath)
		}
	}
	if u, err := validateSambaUsers("user1, user2"); err != nil || u != "user1 user2" {
		t.Fatalf("validateSambaUsers failed: %q %v", u, err)
	}
	if _, err := validateSambaUsers("root;rm -rf /"); err == nil {
		t.Fatal("expected invalid samba user error")
	}
}

func TestCrontabValidationAndHandler(t *testing.T) {
	if s, err := validateCronSchedule("*/5 * * * *"); err != nil || s != "*/5 * * * *" {
		t.Fatalf("valid cron schedule failed: %q %v", s, err)
	}
	if _, err := validateCronSchedule("0 3 * * 0"); err != nil {
		t.Fatalf("valid weekly schedule failed: %v", err)
	}
	for _, bad := range []string{"* * *", "60 * * * *", "* 25 * * *", "* * 0 * *", "*/0 * * * *", "@reboot"} {
		if _, err := validateCronSchedule(bad); err == nil {
			t.Fatalf("expected invalid cron schedule %q", bad)
		}
	}

	tmp := filepath.Join(t.TempDir(), "root")
	initial := "*/5 * * * * /etc/init.d/nikki clear_logs #nikki log scheduled clear\n" +
		"0 4 * * * /usr/bin/true #daily check\n"
	if err := os.WriteFile(tmp, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	origPath := crontabFilePath
	crontabFilePath = tmp
	t.Cleanup(func() { crontabFilePath = origPath })

	a := &Agent{life: agentLifecycle{cfg: Config{DataDir: t.TempDir()}}}
	_, jobs := parseCrontab([]byte(initial))
	if len(jobs) != 2 || !jobs[0].System || jobs[1].System {
		t.Fatalf("unexpected parsed cron jobs: %+v", jobs)
	}

	issueToken := func(op, target string) string {
		tok, ok := a.toolbox().confirm.issue(op, target, "192.0.2.119", time.Now().Add(-time.Second))
		if !ok {
			t.Fatalf("failed to issue confirm token for %s %s", op, target)
		}
		return tok
	}

	// Deleting protected system job must return 403.
	body, _ := json.Marshal(map[string]any{"action": "delete", "id": jobs[0].ID})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/system/crontab", bytes.NewReader(body))
	req.RemoteAddr = "192.0.2.119:50000"
	req.Header.Set("X-HL-Confirm", issueToken("cron.write", "delete:"+jobs[0].ID))
	rec := httptest.NewRecorder()
	(gatewayCronRoutes{deps: agentGatewayDeps{a}}).handleCrontabPost(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 deleting system cron job, got %d: %s", rec.Code, rec.Body.String())
	}

	// Toggle custom job off then back on.
	toggleBody, _ := json.Marshal(map[string]any{"action": "toggle", "id": jobs[1].ID})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/system/crontab", bytes.NewReader(toggleBody))
	req.RemoteAddr = "192.0.2.119:50000"
	req.Header.Set("X-HL-Confirm", issueToken("cron.write", "toggle:"+jobs[1].ID))
	rec = httptest.NewRecorder()
	(gatewayCronRoutes{deps: agentGatewayDeps{a}}).handleCrontabPost(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("toggle off failed: %d %s", rec.Code, rec.Body.String())
	}
	afterOff, _ := os.ReadFile(tmp)
	if !strings.Contains(string(afterOff), disabledPref+"0 4 * * * /usr/bin/true #daily check") {
		t.Fatalf("expected disabled prefix in crontab, got:\n%s", string(afterOff))
	}

	// Schedule-only confirmation token for cron create must be rejected (428), and command swap must fail.
	createBody, _ := json.Marshal(map[string]any{
		"action": "create", "schedule": "30 2 * * *", "command": "/bin/echo ok", "comment": "nightly",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/system/crontab", bytes.NewReader(createBody))
	req.RemoteAddr = "192.0.2.119:50000"
	req.Header.Set("X-HL-Confirm", issueToken("cron.write", "create:30 2 * * *"))
	rec = httptest.NewRecorder()
	(gatewayCronRoutes{deps: agentGatewayDeps{a}}).handleCrontabPost(rec, req)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 for schedule-only cron confirm token, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "/bin/echo ok") {
		t.Fatalf("expected full command in 428 confirmation metadata, got: %s", rec.Body.String())
	}

	// Token bound to "/bin/echo ok" must fail if caller swaps command to "/bin/evil".
	swapBody, _ := json.Marshal(map[string]any{
		"action": "create", "schedule": "30 2 * * *", "command": "/bin/evil", "comment": "nightly",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/system/crontab", bytes.NewReader(swapBody))
	req.RemoteAddr = "192.0.2.119:50000"
	req.Header.Set("X-HL-Confirm", issueToken("cron.write", cronCreateTarget("30 2 * * *", "/bin/echo ok")))
	rec = httptest.NewRecorder()
	(gatewayCronRoutes{deps: agentGatewayDeps{a}}).handleCrontabPost(rec, req)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 on swapped cron command, got %d: %s", rec.Code, rec.Body.String())
	}

	// Create new custom job with matching schedule+command SHA-256 confirmation target.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/system/crontab", bytes.NewReader(createBody))
	req.RemoteAddr = "192.0.2.119:50000"
	req.Header.Set("X-HL-Confirm", issueToken("cron.write", cronCreateTarget("30 2 * * *", "/bin/echo ok")))
	rec = httptest.NewRecorder()
	(gatewayCronRoutes{deps: agentGatewayDeps{a}}).handleCrontabPost(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("create cron job failed: %d %s", rec.Code, rec.Body.String())
	}
	afterCreate, _ := os.ReadFile(tmp)
	if !strings.Contains(string(afterCreate), "30 2 * * * /bin/echo ok #nightly") {
		t.Fatalf("created cron job missing:\n%s", string(afterCreate))
	}

	// Verify /api/v1/tools/confirm rejects schedule-only create target and returns full command metadata when bound.
	badConfirm := httptest.NewRequest(http.MethodPost, "/api/v1/tools/confirm", strings.NewReader(`{"op":"cron.write","target":"create:30 2 * * *"}`))
	badConfirm.RemoteAddr = "192.0.2.119:50000"
	rec = httptest.NewRecorder()
	(toolsRoutes{a}).handleConfirm(rec, badConfirm)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for legacy schedule-only confirm request, got %d: %s", rec.Code, rec.Body.String())
	}

	okConfirm := httptest.NewRequest(http.MethodPost, "/api/v1/tools/confirm", strings.NewReader(`{"op":"cron.write","target":"create","schedule":"30 2 * * *","command":"/bin/echo ok"}`))
	okConfirm.RemoteAddr = "192.0.2.119:50000"
	rec = httptest.NewRecorder()
	(toolsRoutes{a}).handleConfirm(rec, okConfirm)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for bound cron confirm, got %d: %s", rec.Code, rec.Body.String())
	}
	var meta map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
		t.Fatal(err)
	}
	if meta["command"] != "/bin/echo ok" || meta["target"] != cronCreateTarget("30 2 * * *", "/bin/echo ok") {
		t.Fatalf("unexpected confirm metadata: %+v", meta)
	}
}

func TestOTAParsing(t *testing.T) {
	rel := []byte("DISTRIB_ID='OpenWrt'\nDISTRIB_RELEASE='25.12.6'\nDISTRIB_REVISION='r32000-abcdef'\nDISTRIB_DESCRIPTION='OpenWrt 25.12.6 r32000-abcdef'\n")
	if got := parseOpenWrtRelease(rel); got != "OpenWrt 25.12.6 r32000-abcdef" {
		t.Fatalf("parseOpenWrtRelease got %q", got)
	}

	now := time.Unix(1797410000, 0)
	upToDate := parseOTACheckResult("OpenWrt 25.12.6 r32000-abcdef", []byte("<h3>25.12.6 2026112721</h3>\n<p>Bug fixes</p>"), 1, errors.New("exit 1"), now)
	if upToDate.Status != "up_to_date" || upToDate.LatestVersion != "25.12.6 2026112721" {
		t.Fatalf("unexpected up_to_date parse: %+v", upToDate)
	}

	avail := parseOTACheckResult("OpenWrt 25.12.6 r32000-abcdef", []byte("<h3>25.12.7 2026122001</h3>\n<a href=\"https://fw.example/firmware.img.gz\">Download</a>"), 0, nil, now)
	if avail.Status != "update_available" || avail.LatestVersion != "25.12.7 2026122001" || !strings.HasPrefix(avail.DownloadURL, "https://fw.example/") {
		t.Fatalf("unexpected update_available parse: %+v", avail)
	}

	failed := parseOTACheckResult("OpenWrt 25.12.6 r32000-abcdef", nil, 255, errors.New("exit 255"), now)
	if failed.Status != "error" || failed.Error == "" {
		t.Fatalf("unexpected error parse: %+v", failed)
	}
}

// Stock OpenWrt has no vendor update tool, so the check asks OpenWrt itself.
func TestOpenWrtReleaseCheck(t *testing.T) {
	origRel, origURL := openwrtRelPath, openwrtVersionsURL
	t.Cleanup(func() { openwrtRelPath, openwrtVersionsURL = origRel, origURL })
	body := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
	defer srv.Close()
	openwrtVersionsURL = srv.URL
	openwrtRelPath = filepath.Join(t.TempDir(), "openwrt_release")
	for _, c := range []struct{ installed, body, want string }{
		{"25.12.6", `{"stable_version":"25.12.7"}`, "update_available"},
		{"24.10.8", `{"stable_version":"25.12.7"}`, "update_available"},
		{"25.12.9", `{"stable_version":"25.12.10"}`, "update_available"},
		{"25.12.7-rc1", `{"stable_version":"25.12.7"}`, "update_available"},
		{"25.12.7", `{"stable_version":"25.12.7"}`, "up_to_date"},
		{"26.02.0", `{"stable_version":"25.12.7"}`, "up_to_date"},
		{"SNAPSHOT", `{"stable_version":"25.12.7"}`, "error"},
		{"25.12.7", `not json`, "error"},
		{"25.12.7", `{}`, "error"},
	} {
		body = c.body
		if err := os.WriteFile(openwrtRelPath, []byte("DISTRIB_RELEASE='"+c.installed+"'\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := checkOpenWrtRelease(context.Background(), c.installed)
		if got.Status != c.want || (got.Error == "") == (c.want == "error") {
			t.Fatalf("%s with %s: %+v, want %s", c.installed, c.body, got, c.want)
		}
	}
}
