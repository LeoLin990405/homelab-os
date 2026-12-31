package netdevices

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab-agent/internal/config"
)

func TestMiWiFiOfficialAPICollectAndActions(t *testing.T) {
	const testPwd = "unit-test-secret-pass"
	const validToken = "tok-miwifi-test-123"
	var sawSetWiFi bool
	var sawReboot bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/cgi-bin/luci/api/xqsystem/init_info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "hardware": "RA72", "romversion": "1.0.122", "routername": "ap-downstairs",
			})
		case r.URL.Path == "/cgi-bin/luci/api/xqsystem/login":
			_ = r.ParseForm()
			nonce := r.FormValue("nonce")
			expected := sha1Hex(nonce + sha1Hex(testPwd+miwifiLoginSalt))
			if r.FormValue("password") != expected {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "msg": "bad password"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "token": validToken})
		case strings.Contains(r.URL.Path, ";stok="+validToken+"/api/misystem/status"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"cpu":  map[string]any{"core": 2, "load": 0.28},
				"mem":  map[string]any{"usage": 0.42, "total": "512MB"},
				"count": map[string]any{"online": 2},
				"upTime": "86400",
			})
		case strings.Contains(r.URL.Path, ";stok="+validToken+"/api/misystem/devicelist"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"list": []map[string]any{
					{
						"mac": "02:00:00:00:01:01", "name": "iPhone-Leo", "online": 1, "type": 2, "signal": -58,
						"ip": []map[string]any{{"ip": "192.0.2.191", "downspeed": 1250000, "upspeed": 250000, "online": 3600}},
					},
					{
						"mac": "02:00:00:00:01:02", "name": "Offline-Pad", "online": 0, "type": 1,
					},
				},
			})
		case strings.Contains(r.URL.Path, ";stok="+validToken+"/api/xqnetwork/wifi_detail_all"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"info": []map[string]any{
					{"wifiIndex": 1, "ssid": "LJC10503-Lab", "password": "wifi-test-psk", "hidden": 0, "status": 1, "channel": 6, "bandwidth": "20", "txpwr": "mid", "encryption": "psk2", "bssid": "02:00:00:00:00:01"},
					{"wifiIndex": 2, "ssid": "LJC10503-Lab", "password": "wifi-test-psk", "hidden": 0, "status": 1, "channel": 52, "bandwidth": "80", "txpwr": "max", "encryption": "psk2", "bssid": "02:00:00:00:00:02"},
				},
			})
		case strings.Contains(r.URL.Path, ";stok="+validToken+"/api/xqnetwork/set_wifi"):
			_ = r.ParseForm()
			if r.FormValue("wifiIndex") == "2" &&
				r.FormValue("ssid") == "LJC10503-Lab" &&
				r.FormValue("pwd") == "wifi-test-psk" &&
				r.FormValue("encryption") == "psk2" &&
				r.FormValue("on") == "1" &&
				r.FormValue("bandwidth") == "80" &&
				r.FormValue("channel") == "149" &&
				r.FormValue("txpwr") == "mid" {
				sawSetWiFi = true
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0})
		case strings.Contains(r.URL.Path, ";stok="+validToken+"/api/xqsystem/reboot"):
			sawReboot = true
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. Without password file -> public init_info succeeds, authStatus == credentials_required
	emptyDir := t.TempDir()
	ap := config.APNode{
		ID: "ap-downstairs", Name: "楼下 AP", Model: "Xiaomi AX6000 (RA72)",
		IP: srv.URL, MAC: "02:00:00:00:00:10", Driver: "miwifi", UplinkSSID: "LJC10503-Lab",
	}
	stNoPwd := collectMiWiFiAPStatus(context.Background(), ap, emptyDir)
	if !stNoPwd.Online || stNoPwd.Hardware != "RA72" || stNoPwd.RomVersion != "1.0.122" || stNoPwd.AuthStatus != "credentials_required" {
		t.Fatalf("unexpected unauthenticated status: %+v", stNoPwd)
	}

	// 2. With 0600 password file -> full status, clients, radios, and actions succeed
	pwdDir := t.TempDir()
	pwdFile := filepath.Join(pwdDir, "miwifi.pass")
	if err := os.WriteFile(pwdFile, []byte(testPwd+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	site := &config.SiteConfig{APNodes: []config.APNode{ap}}
	clients, radios, statuses := CollectAllMiWiFiTelemetry(context.Background(), site, pwdDir)
	if len(statuses) != 1 || statuses[0].AuthStatus != "authenticated" || statuses[0].MemUsagePct != 42.0 {
		t.Fatalf("unexpected authenticated status: %+v", statuses)
	}
	if len(clients) != 1 || clients["02:00:00:00:01:01"].UplinkNode != "ap-downstairs" || clients["02:00:00:00:01:01"].Band != "5g" {
		t.Fatalf("unexpected clients map: %+v", clients)
	}
	if len(radios) != 2 || radios[1].Channel != 52 || radios[1].ClientsCount != 1 {
		t.Fatalf("unexpected radios: %+v", radios)
	}

	// 3. Official set_wifi & reboot actions
	if _, err := ExecuteMiWiFiAction(context.Background(), site, pwdDir, MiWiFiActionRequest{
		APID: "ap-downstairs", Action: "set_wifi", WifiIndex: 2, Channel: 149, TxPower: "mid",
	}); err != nil || !sawSetWiFi {
		t.Fatalf("set_wifi failed: err=%v saw=%v", err, sawSetWiFi)
	}
	if _, err := ExecuteMiWiFiAction(context.Background(), site, pwdDir, MiWiFiActionRequest{
		APID: "ap-downstairs", Action: "reboot",
	}); err != nil || !sawReboot {
		t.Fatalf("reboot failed: err=%v saw=%v", err, sawReboot)
	}
}
