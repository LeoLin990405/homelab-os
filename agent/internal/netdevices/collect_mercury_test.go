package netdevices

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab-agent/internal/config"
)

func TestMercurySecurityEncodeMatchesCrypNewJS(t *testing.T) {
	got := mercurySecurityEncode("admin")
	want := "WaQ7xbhc9TefbwK"
	if got != want {
		t.Fatalf("mercurySecurityEncode(admin) = %q, want %q", got, want)
	}
}

func TestMercurySwitchCollectAndSetPort(t *testing.T) {
	expectedEnc := mercurySecurityEncode("testpass123")
	var loggedIn bool
	var loggedOut bool
	var lastPortQuery string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			_, _ = w.Write([]byte(`<script>var logonInfo = new Array(0, 0, 0); var g_year=2026; var g_product = 0;</script><form action="/logon.cgi"></form><script src="cryp_new.js"></script>`))
		case "/logon.cgi":
			_ = r.ParseForm()
			if r.FormValue("username") == "admin" && r.FormValue("password") == expectedEnc && r.FormValue("logon") != "" {
				loggedIn = true
				_, _ = w.Write([]byte(`<script>var logonInfo = new Array(0, 0, 0);</script>`))
				return
			}
			_, _ = w.Write([]byte(`<script>var logonInfo = new Array(1, 0, 0);</script><form action="/logon.cgi"></form>`))
		case "/Logout.htm":
			loggedOut = true
			loggedIn = false
			_, _ = w.Write([]byte(`ok`))
		case "/SystemInfoRpm.htm":
			if !loggedIn {
				_, _ = w.Write([]byte(`<script>var logonInfo = new Array(5, 0, 0);</script><form action="/logon.cgi"></form>`))
				return
			}
			_, _ = w.Write([]byte(`<script>var info_ds = { descriStr:["SE106 Pro"], macStr:["02-00-00-00-01-01"], firmwareStr:["1.0.0 Build 20260101"], hardwareStr:["SE106 Pro 1.0"] };</script>`))
		case "/PortSettingRpm.htm":
			_, _ = w.Write([]byte(`<script>var max_port_num = 6; var all_info = { state:[1,1,1,1,0,1], spd_cfg:[1,1,1,1,1,1], spd_act:[7,6,5,0,0,8], fc_cfg:[0,1,0,0,0,0], fc_act:[0,1,0,0,0,0] };</script>`))
		case "/PortStatisticsRpm.htm":
			_, _ = w.Write([]byte(`<script>var max_port_num = 6; var all_info = { state:[1,1,1,1,0,1], link_status:[7,6,5,0,0,8], pkts:[1000,0,2000,1, 500,0,600,0, 100,2,120,0, 0,0,0,0, 0,0,0,0, 4300000,0,7100000,0] };</script>`))
		case "/port_setting.cgi":
			lastPortQuery = r.URL.RawQuery
			_, _ = w.Write([]byte(`ok`))
		case "/port_statistics_set.cgi":
			_, _ = w.Write([]byte(`ok`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	tmpDir := t.TempDir()
	sw := config.SwitchNode{
		ID:       "sw-test-a",
		Name:     "Test Switch A",
		IP:       srv.URL,
		MAC:      "02:00:00:00:01:01",
		Driver:   "mercury",
		Location: "Lab",
	}

	// 1. Missing password file -> online + credentials_required + firmwareYear detected.
	stNoCred := collectMercurySwitchStatus(context.Background(), sw, tmpDir)
	if !stNoCred.Online || stNoCred.AuthStatus != "credentials_required" || stNoCred.FirmwareYear != 2026 {
		t.Fatalf("unexpected no-cred status: %+v", stNoCred)
	}

	// 2. Wrong password -> auth_failed.
	passFile := filepath.Join(tmpDir, "mercury.pass")
	if err := os.WriteFile(passFile, []byte("wrongpass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stBad := collectMercurySwitchStatus(context.Background(), sw, tmpDir)
	if !stBad.Online || stBad.AuthStatus != "auth_failed" {
		t.Fatalf("expected auth_failed, got %+v", stBad)
	}

	// 3. Valid password -> authenticated + parsed ports + clean logout.
	if err := os.WriteFile(passFile, []byte("admin:testpass123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stOK := collectMercurySwitchStatus(context.Background(), sw, tmpDir)
	if !stOK.Online || stOK.AuthStatus != "authenticated" {
		t.Fatalf("expected authenticated, got %+v", stOK)
	}
	if stOK.Model != "SE106 Pro" || stOK.MaxPorts != 6 || stOK.PortsUp != 4 {
		t.Fatalf("unexpected parsed summary: %+v", stOK)
	}
	if len(stOK.Ports) != 6 || stOK.Ports[0].SpeedMbps != 2500 || stOK.Ports[1].SpeedMbps != 1000 || stOK.Ports[4].Enabled || stOK.Ports[5].SpeedMbps != 10000 {
		t.Fatalf("unexpected ports: %+v", stOK.Ports)
	}
	if stOK.Ports[0].RxGoodPkt != 2000 || stOK.Ports[0].RxBadPkt != 1 {
		t.Fatalf("unexpected port 1 counters: %+v", stOK.Ports[0])
	}
	if !loggedOut {
		t.Fatalf("expected switch session to log out cleanly after collection")
	}

	// 4. Safe Read-Modify-Write set_port preserves flowcontrol=1 on port 2 when only disabling/enabling.
	site := &config.SiteConfig{SwitchNodes: []config.SwitchNode{sw}}
	site.Normalize()
	enabled := false
	res, err := ExecuteMercurySwitchAction(context.Background(), site, tmpDir, MercurySwitchActionRequest{
		SwitchID: "sw-test-a",
		Action:   "set_port",
		Port:     2,
		Enabled:  &enabled,
	})
	if err != nil {
		t.Fatalf("set_port failed: %v", err)
	}
	if res["ok"] != true || !strings.Contains(lastPortQuery, "portid=2") || !strings.Contains(lastPortQuery, "state=0") || !strings.Contains(lastPortQuery, "flowcontrol=1") {
		t.Fatalf("unexpected set_port result=%v query=%q", res, lastPortQuery)
	}
}
