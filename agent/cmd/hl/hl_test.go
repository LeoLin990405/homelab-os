package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLoadConfigSources(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "mcp.env")
	content := strings.Join([]string{
		"# HomelabOS config",
		`HOMELAB_MCP_URL="https://hub.example.test:8443/mcp/"`,
		`export HOMELAB_API_TOKEN='tok-from-file'`,
	}, "\n")
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}

	t.Setenv("HOMELAB_HUB_URL", "")
	t.Setenv("HOMELAB_MCP_URL", "")
	t.Setenv("HOMELAB_API_TOKEN", "")

	// 1. Derive Hub URL from HOMELAB_MCP_URL in mcp.env (stripping /mcp/).
	cfg, err := loadConfig("", 0, false, envPath)
	if err != nil {
		t.Fatalf("loadConfig from file: %v", err)
	}
	if cfg.HubURL != "https://hub.example.test:8443" {
		t.Fatalf("got HubURL %q, want stripped /mcp URL", cfg.HubURL)
	}
	if cfg.Token != "tok-from-file" {
		t.Fatalf("got Token %q, want tok-from-file", cfg.Token)
	}
	if cfg.Timeout != 30*time.Second {
		t.Fatalf("got Timeout %v, want 30s", cfg.Timeout)
	}

	// 2. Env vars override file; --hub overrides env.
	t.Setenv("HOMELAB_HUB_URL", "https://env-hub.example.test/")
	t.Setenv("HOMELAB_API_TOKEN", "tok-from-env")
	cfg, err = loadConfig("", 12, true, envPath)
	if err != nil {
		t.Fatalf("loadConfig from env: %v", err)
	}
	if cfg.HubURL != "https://env-hub.example.test" || cfg.Token != "tok-from-env" || !cfg.JSONOut || cfg.Timeout != 12*time.Second {
		t.Fatalf("unexpected env config: %+v", cfg)
	}

	cfg, err = loadConfig("https://flag-hub.example.test/", 5, false, envPath)
	if err != nil {
		t.Fatalf("loadConfig from flag: %v", err)
	}
	if cfg.HubURL != "https://flag-hub.example.test" {
		t.Fatalf("expected --hub override, got %q", cfg.HubURL)
	}

	// 3. Missing hub or token errors clearly.
	t.Setenv("HOMELAB_HUB_URL", "")
	t.Setenv("HOMELAB_API_TOKEN", "")
	if _, err := loadConfig("", 10, false, filepath.Join(dir, "missing.env")); err == nil {
		t.Fatal("expected error when hub and token are missing")
	}
}

func TestGlobalAndSubFlagParsing(t *testing.T) {
	// Global flags can appear before or after the subcommand.
	g, rest, err := extractGlobalFlags([]string{"ls", "--online", "--json", "--timeout", "15", "--hub=https://h.example.test"})
	if err != nil {
		t.Fatalf("extractGlobalFlags: %v", err)
	}
	if !g.jsonOut || g.timeoutSec != 15 || g.hub != "https://h.example.test" {
		t.Fatalf("unexpected global opts: %+v", g)
	}
	if strings.Join(rest, " ") != "ls --online" {
		t.Fatalf("unexpected rest args: %v", rest)
	}

	// Invalid --timeout rejected.
	if _, _, err := extractGlobalFlags([]string{"--timeout", "0", "status"}); err == nil {
		t.Fatal("expected error for --timeout 0")
	}

	// Subcommand flags after positionals (e.g. hl logs k3s-01 k3s -n 15).
	vals, pos, err := parseSubFlags([]string{"k3s-01", "k3s", "-n", "15"}, map[string]bool{"lines": true}, map[string]string{"n": "lines"})
	if err != nil {
		t.Fatalf("parseSubFlags: %v", err)
	}
	if vals["lines"] != "15" || len(pos) != 2 || pos[0] != "k3s-01" || pos[1] != "k3s" {
		t.Fatalf("unexpected sub flags: vals=%v pos=%v", vals, pos)
	}

	// Unknown flag rejected.
	if _, _, err := parseSubFlags([]string{"--bogus"}, map[string]bool{"online": false}, nil); err == nil {
		t.Fatal("expected unknown flag error")
	}
}

func TestCoerceArgValue(t *testing.T) {
	cases := []struct {
		in   string
		want any
	}{
		{"true", true},
		{"false", false},
		{"0", int64(0)},
		{"80", int64(80)},
		{"-12", int64(-12)},
		{"0123", "0123"},
		{"k3s-01", "k3s-01"},
		{"a=b", "a=b"},
		{"True", "True"},
	}
	for _, tc := range cases {
		got := coerceArgValue(tc.in)
		if got != tc.want {
			t.Errorf("coerceArgValue(%q) = %#v (%T), want %#v (%T)", tc.in, got, got, tc.want, tc.want)
		}
	}

	parsed, err := parseKeyValueArgs([]string{"host=k3s-01", "lines=50", "confirm=true", "filter=a=b"})
	if err != nil {
		t.Fatalf("parseKeyValueArgs: %v", err)
	}
	if parsed["host"] != "k3s-01" || parsed["lines"] != int64(50) || parsed["confirm"] != true || parsed["filter"] != "a=b" {
		t.Fatalf("unexpected parsed map: %#v", parsed)
	}
	if _, err := parseKeyValueArgs([]string{"noequals"}); err == nil {
		t.Fatal("expected error for missing '='")
	}
}

type recordedReq struct {
	Method string
	Path   string
	Query  string
	Auth   string
	Body   map[string]any
}

func newMockHub(t *testing.T) (*httptest.Server, *[]recordedReq, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var reqs []recordedReq

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := recordedReq{
			Method: r.Method,
			Path:   r.URL.Path,
			Query:  r.URL.RawQuery,
			Auth:   r.Header.Get("Authorization"),
		}
		if r.Method == http.MethodPost {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
				rec.Body = body
			}
		}
		mu.Lock()
		reqs = append(reqs, rec)
		mu.Unlock()

		if rec.Auth != "Bearer test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v2/insights/live":
			_, _ = w.Write([]byte(`{
				"generatedAt": 1735000000000,
				"healthScore": 94,
				"statusLabel": "Healthy",
				"summary": "5/6 online | 1 standby",
				"items": [
					{"id":"thermal-mac-pro","severity":"warn","category":"thermal","nodeId":"mac-pro","title":"mac-pro warm","summary":"CPU 83C","cause":"ollama 95%"}
				]
			}`))
		case "/api/v2/machines":
			_, _ = w.Write([]byte(`{
				"fleet": {
					"total": 6, "online": 5, "alertCount": 1,
					"alerts": [{"nodeId":"mac-pro","nodeName":"Mac Pro","kind":"temp_high","severity":"warn","detail":"CPU 83C"}],
					"nodes": [
						{"id":"k3s-01","name":"K3s 01","group":"K3s 集群","tags":["k3s","ubuntu"],"host":"198.51.100.11","online":true,"latencyMs":1.4,"load1":0.42,"memUsedGb":6.2,"memTotalGb":32,"diskUsedGb":40,"diskTotalGb":200,"tempC":44.5},
						{"id":"mac-pro","name":"Mac Pro","group":"桌面与分身","tags":["macos","primary"],"host":"198.51.100.12","online":true,"latencyMs":0.8,"load1":3.10,"memUsedGb":48.0,"memTotalGb":64,"volumes":[{"mount":"/","usedGb":420,"totalGb":1000,"usedPct":42}],"tempC":83.2,"alerts":[{"nodeId":"mac-pro","nodeName":"Mac Pro","kind":"temp_high","severity":"warn","detail":"CPU 83C"}]},
						{"id":"win-box","name":"Win Box","group":"桌面与分身","tags":["windows","ego"],"host":"198.51.100.13","mac":"02:00:00:00:00:11","powerMode":"on-demand","online":false},
						{"id":"vps-us","name":"VPS US","group":"云端 VPS","tags":["vps","us"],"host":"198.51.100.14","online":true,"latencyMs":145.0,"load1":0.18,"tempC":38.0},
						{"id":"router-1","name":"Router 1","group":"路由与网络","tags":["router"],"host":"198.51.100.15","online":true,"latencyMs":0.5,"load1":0.12,"tempC":24.0},
						{"id":"nas-primary","name":"NAS Primary","group":"NAS 与存储","tags":["nas"],"host":"198.51.100.16","online":true,"latencyMs":1.1,"load1":0.25,"tempC":51.0}
					]
				},
				"spoke": {
					"source": "mac-mini",
					"hosts": [
						{"hostId":"k3s-01","services":[{"name":"k3s","state":"running"},{"name":"sshd","state":"running"}]},
						{"hostId":"mac-pro","services":[{"name":"homelab-spoke","state":"running"}]}
					]
				},
				"spokes": [
					{"id":"mac-mini","capabilities":["fnos","k3s","ops","thermal"],"priority":10,"lastSeen":1735000000000,"online":true}
				]
			}`))
		case "/api/v2/actions":
			_, _ = w.Write([]byte(`{
				"spokes": [{"id":"mac-mini","capabilities":["fnos","k3s","ops"],"priority":10,"lastSeen":1735000000000,"online":true}],
				"catalog": [{"name":"machine.services","tier":"L0","scope":"read","capability":"ops","timeoutSec":20,"description":"Inspect services"}],
				"recent": [{"id":"act_1","action":"machine.service_logs","target":"k3s-01/k3s","tier":"L0","actor":"cli","spokeId":"mac-mini","status":"ok","durationMs":142,"createdAt":1735000000000}]
			}`))
		case "/api/v2/egress/audit":
			_, _ = w.Write([]byte(`{
				"checkedAt": 1735000000000,
				"lanes": [
					{"id":"direct","label":"Direct","online":true,"ip":"198.51.100.1","countryCode":"CN","city":"Shanghai","isp":"ISP","ipType":"Direct","purityScore":96,"grade":"A","latencyMs":12},
					{"id":"proxy","label":"Proxy","online":true,"ip":"203.0.113.2","countryCode":"US","city":"LA","org":"Cloud","ipType":"DC","purityScore":62,"grade":"C","colo":"LAX","latencyMs":165},
					{"id":"residential","label":"Resi","online":true,"ip":"192.0.2.3","countryCode":"US","city":"NY","isp":"ResiISP","ipType":"Residential","purityScore":92,"grade":"A","colo":"EWR","latencyMs":210}
				],
				"targets": [
					{"name":"Claude Web","lane":"residential","url":"https://claude.ai/login","reachable":true,"httpStatus":200,"latencyMs":320},
					{"name":"Anthropic API","lane":"residential","url":"https://api.anthropic.com/v1/messages","reachable":true,"httpStatus":405,"latencyMs":180}
				],
				"guardrails": {"stunReject":true,"resiConfigured":true,"resiProxyListening":true,"failoverCronActive":true,"peerWatchActive":true,"weeklyAuditActive":true}
			}`))
		case "/api/v2/fleet/history":
			_, _ = w.Write([]byte(`{
				"windowHours": 24, "stepSec": 300,
				"nodes": {
					"k3s-01": [{"at":1735000000000,"online":true,"tempC":45.1,"load1":0.5,"memPct":21.3,"latencyMs":1.2}]
				}
			}`))
		case "/api/v2/actions/run":
			writeMockActionResponse(w, rec.Body)
		case "/api/v2/ai/triage":
			host, _ := rec.Body["host"].(string)
			if host == "" {
				host = "fleet"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"host":        host,
				"engine":      "rules",
				"model":       "",
				"generatedAt": 1735000000000,
				"severity":    "warn",
				"summary":     "High memory pressure and 2.4GB regenerable Go build cache",
				"findings": []map[string]any{
					{"category": "memory", "severity": "warn", "title": "Elevated RAM usage", "detail": "82% used (ollama 14.2GB)"},
					{"category": "storage", "severity": "warn", "title": "Go build cache large", "detail": "go_build uses 2400 MB"},
				},
				"recommendations": []map[string]any{
					{"id": "rec-1", "title": "Clean Go build cache", "reason": "Zero-risk regenerable cache", "tier": "L1", "action": "machine.cache_clean", "args": map[string]any{"host": host, "target": "go_build"}, "estimatedReclaim": "2.4 GB"},
				},
			})
		case "/api/v2/compute/capacity":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true, "generatedAt": 1735000000000,
				"summary": map[string]any{"total": 2, "online": 2, "idle": 1, "busy": 1, "hot": 0, "standby": 0},
				"nodes": []map[string]any{
					{"id": "k3s-01", "name": "K3s 01", "os": "linux", "online": true, "cores": 8, "load1": 0.4, "loadRatio": 0.05, "memTotalGb": 32, "memAvailGb": 24.5, "tempC": 43.0, "status": "idle", "idleScore": 92},
					{"id": "mac-pro", "name": "Mac Pro", "os": "macos", "online": true, "cores": 16, "load1": 9.6, "loadRatio": 0.60, "memTotalGb": 64, "memAvailGb": 18.0, "tempC": 71.0, "status": "busy", "idleScore": 45, "activeProcs": []map[string]any{{"pid": 501, "name": "cargo", "category": "compile", "cpuPct": 88.0, "memPct": 6.2}}},
				},
				"activeJobs": []map[string]any{{"hostId": "mac-pro", "hostName": "Mac Pro", "pid": 501, "name": "cargo", "category": "compile", "cpuPct": 88.0, "memPct": 6.2}},
			})
		case "/api/v2/jobs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"jobs": []map[string]any{
					{"id": "job_001", "host": "k3s-01", "label": "build", "cmd": "go test ./...", "status": "running", "durationMs": 4200},
				},
			})
		case "/api/v2/jobs/run":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"job": map[string]any{
					"id": "job_new", "host": rec.Body["host"], "label": rec.Body["label"], "cmd": rec.Body["cmd"], "cwd": rec.Body["cwd"], "status": "running",
				},
			})
		case "/api/v2/jobs/cancel":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":  true,
				"job": map[string]any{"id": rec.Body["id"], "host": "k3s-01", "status": "cancelled"},
			})
		case "/api/v2/topology/home":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true, "generatedAt": 1735000000000,
				"summary": map[string]any{"routers": 2, "aps": 2, "wired": 2, "vps": 1, "secondaryClients": 2},
				"tree": map[string]any{
					"id": "internet", "name": "Internet WAN", "kind": "internet", "online": true, "detail": "Up 24Mbps / Down 310Mbps",
					"children": []map[string]any{
						{
							"id": "modem-1", "name": "FTTR Modem", "kind": "modem", "host": "192.0.2.1", "online": true,
							"children": []map[string]any{
								{
									"id": "gateway", "name": "Primary Gateway", "kind": "router", "host": "198.51.100.1", "online": true,
									"latencyMs": 10.0, "load1": 0.56, "memPct": 18.0, "tempC": 23.0,
									"children": []map[string]any{
										{
											"id": "group-wired-backbone", "name": "Wired Backbone", "kind": "group", "online": true,
											"children": []map[string]any{
												{"id": "k3s-01", "name": "K3s Node 01", "kind": "server", "host": "198.51.100.11", "online": true, "interfaceCount": 2, "load1": 0.42, "memPct": 24.0},
												{"id": "win-box", "name": "Win Box", "kind": "desktop", "host": "198.51.100.20", "online": false, "standby": true},
											},
										},
										{
											"id": "group-cloud-egress", "name": "Cloud Egress", "kind": "group", "online": true,
											"children": []map[string]any{
												{"id": "vps-us", "name": "VPS US", "kind": "vps", "host": "203.0.113.10", "online": true, "latencyMs": 145.0},
											},
										},
									},
								},
								{
									"id": "router-2", "name": "Downstairs Router", "kind": "router", "host": "198.51.100.200", "online": true, "tempC": 28.0,
									"children": []map[string]any{
										{"id": "ap-2", "name": "Downstairs AP", "kind": "ap", "host": "198.51.100.208", "online": true},
										{"id": "client-on", "name": "Laptop-Down", "kind": "desktop", "host": "198.51.100.242", "online": true},
										{"id": "client-off", "name": "Tablet-Sleep", "kind": "phone", "host": "198.51.100.243", "online": false},
									},
								},
							},
						},
					},
				},
			})
		case "/api/v2/updates":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"generatedAt": 1735000000000, "cached": r.URL.Query().Get("refresh") != "1",
				"summary": map[string]any{"totalHosts": 2, "onlineHosts": 2, "upgradableHosts": 2, "totalPackages": 7, "readyHosts": 1, "needsSudoHosts": 1},
				"hosts": []map[string]any{
					{"id": "k3s-01", "name": "K3s 01", "os": "linux", "online": true, "manager": "apt", "permission": "ready", "riskTier": "safe_1click", "canUpgrade": true, "upgradableCount": 2},
					{"id": "arch-box", "name": "Arch Box", "os": "linux", "online": true, "manager": "pacman", "permission": "needs_sudo", "riskTier": "safe_1click", "canUpgrade": false, "upgradableCount": 5},
				},
			})
		case "/api/v2/updates/upgrade":
			host, _ := rec.Body["host"].(string)
			if host == "" {
				host = "k3s-01"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"jobs": []map[string]any{
					{"id": "job_upg1", "host": host, "label": "upgrade:" + host, "status": "running"},
				},
				"skipped": []map[string]any{
					{"host": "arch-box", "reason": "needs_sudo"},
				},
			})
		case "/api/v2/energy":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"configured":      true,
				"online":          true,
				"bridgeState":     "online",
				"updatedAt":       1735000000000,
				"tariffRmbPerKwh": 0.68,
				"currency":        "¥",
				"error":           "",
				"summary": map[string]any{
					"totalPowerW":    666.85,
					"avgVoltageV":    233.4,
					"totalCurrentA":  2.55,
					"totalEnergyKwh": 887.02,
					"todayKwh":       4.12,
					"last24hKwh":     15.8,
					"estDailyKwh":    16.0,
					"estMonthlyKwh":  480.1,
					"estDailyCost":   10.88,
					"estMonthlyCost": 326.49,
					"peakPower24hW":  712.4,
					"plugCount":      2,
					"onlinePlugs":    2,
				},
				"plugs": []map[string]any{
					{
						"id": "smart_plug_04", "alias": "Rack PDU #04", "ieeeAddr": "0x0200000000000004",
						"model": "ZNCZ15LM", "vendor": "Aqara", "state": "ON",
						"powerW": 246.51, "voltageV": 244.0, "currentA": 1.01, "energyKwh": 645.15,
						"todayKwh": 1.85, "estDailyKwh": 5.92, "estDailyCost": 4.02,
						"tempC": 22.0, "lqi": 214, "outageCount": 2, "sharePct": 37.0,
					},
					{
						"id": "smart_plug_05", "alias": "Storage Rail #05", "state": "ON",
						"powerW": 120.0, "voltageV": 230.0, "currentA": 0.52, "energyKwh": 241.87,
						"sharePct": 18.0,
					},
				},
				"history": []map[string]any{
					{"at": 1735000000000, "totalPowerW": 666.85, "totalEnergyKwh": 887.02},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &reqs, &mu
}

func writeMockActionResponse(w http.ResponseWriter, body map[string]any) {
	action, _ := body["action"].(string)
	args, _ := body["args"].(map[string]any)
	var result any
	switch action {
	case "machine.services":
		result = map[string]any{
			"hostId": "mac-pro", "hostname": "mac-pro.local", "os": "macOS 15.4", "arch": "arm64",
			"load1": 2.1, "load5": 1.9, "load15": 1.7, "memUsedGb": 32.0, "memTotalGb": 64.0, "diskUsedGb": 400.0, "diskTotalGb": 1000.0, "diskPct": 40.0,
			"services": []map[string]any{{"name": "com.homelabos.spoke", "state": "running", "kind": "launchd", "pid": 421}},
			"ports":    []map[string]any{{"port": 52888, "process": "CrossDesk", "addr": "*", "pid": 512}},
			"topProcs": []map[string]any{
				{"pid": 1, "cpuPct": 45.2, "memPct": 8.1, "name": "ollama"},
				{"pid": 2, "cpuPct": 12.0, "memPct": 2.0, "name": "go"},
			},
		}
	case "machine.service_logs":
		result = map[string]any{
			"host": args["host"], "os": "linux", "service": args["service"], "lines": args["lines"],
			"logs": "Dec 25 10:00:01 k3s-01 k3s[100]: ready\nDec 25 10:00:02 k3s-01 k3s[100]: synced",
		}
	case "compute.k3s_overview":
		result = map[string]any{
			"online": true, "nodeCount": 3, "readyNodes": 3, "totalPods": 40, "runningPods": 39, "unhealthyCount": 1,
			"nodes":         []map[string]any{{"name": "k3s-01", "ready": true, "roles": []string{"control-plane"}, "ip": "198.51.100.11", "version": "v1.31.1"}},
			"namespaces":    []map[string]any{{"name": "default", "total": 10, "running": 10}},
			"unhealthyPods": []map[string]any{{"namespace": "apps", "name": "worker-0", "phase": "Pending", "reason": "Unschedulable", "restarts": 2, "node": "k3s-02"}},
		}
	case "compute.k3s_pods":
		result = map[string]any{"total": 1, "pods": []map[string]any{{"namespace": "apps", "name": "web-1", "phase": "Running", "node": "k3s-01", "restarts": 0}}}
	case "compute.k3s_pod_logs":
		result = map[string]any{"namespace": args["namespace"], "pod": args["pod"], "logs": "pod started ok"}
	case "compute.velero_status":
		result = map[string]any{
			"healthyBsls": 1, "totalBsls": 1,
			"bsls":          []map[string]any{{"name": "default", "phase": "Available", "bucket": "homelab-velero"}},
			"recentBackups": []map[string]any{{"name": "daily-01", "phase": "Completed", "errors": 0, "warnings": 0, "startedAt": "2026-12-25T01:00:00Z"}},
		}
	case "compute.longhorn_status":
		result = map[string]any{
			"total": 1, "attached": 1, "degraded": 0,
			"volumes": []map[string]any{{"name": "pvc-123", "pvc": "pg-data", "namespace": "db", "state": "attached", "robustness": "healthy", "node": "k3s-01", "sizeGb": 20.0, "actualGb": 4.2}},
		}
	case "nas.status":
		result = map[string]any{
			"profile": args["profile"], "online": true, "cpuModel": "N100", "tempC": 41.0, "load1": 0.35, "memUsedGb": 8.0, "memTotalGb": 16.0,
			"dockerRunning": 5, "dockerTotal": 6, "appsTotal": 12, "appsUpgradeable": 1,
			"arrays": []map[string]any{{"name": "vol1", "level": "raid1", "mountpoint": "/vol1", "usedGb": 1000, "totalGb": 4000, "usedPct": 25.0}},
			"disks":  []map[string]any{{"name": "sda", "model": "WDC Red", "sizeGb": 4000, "tempC": 34, "health": "PASSED", "powerOnHours": 1200}},
		}
	case "nas.storage":
		result = map[string]any{
			"profile": args["profile"],
			"arrays":  []map[string]any{{"name": "vol1", "level": "raid1", "mountpoint": "/vol1", "usedGb": 1000, "totalGb": 4000, "usedPct": 25.0}},
		}
	case "nas.docker_ls":
		result = map[string]any{
			"profile": args["profile"], "available": true, "total": 1, "running": 1,
			"containers": []map[string]any{{"id": "abc123456789", "name": "qdrant", "state": "running", "status": "Up 3 days", "project": "ai", "ports": []string{"6333->6333/tcp"}}},
		}
	case "thermal.status":
		result = []map[string]any{{
			"telemetry": map[string]any{
				"host_id": "mac-pro", "driver": "applesmc",
				"temperatures": map[string]any{"cpu_avg": 52.3, "cpu_max": 64.1},
				"fans":         []map[string]any{{"rpm": 1800}},
			},
			"policy": map[string]any{"thermal_profile": "server_balanced"},
			"guard":  map[string]any{"hard_guard_triggered": false, "status": "clear"},
		}}
	case "machine.memory_inspect":
		result = map[string]any{
			"host": args["host"], "os": "macOS 15.4", "totalGb": 64.0, "usedGb": 48.5, "availGb": 15.5,
			"wiredGb": 12.2, "compressedGb": 6.4, "cacheGb": 9.1, "swapUsedGb": 1.5, "swapTotalGb": 8.0,
			"pressure": "elevated", "oomEvents": 0,
			"topMemProcs":  []map[string]any{{"pid": 4201, "name": "ollama", "rssMb": 14200.5, "memPct": 22.2, "cmd": "ollama serve"}},
			"ollamaLoaded": []map[string]any{{"name": "qwen2.5:14b", "size": "9.0 GB", "processor": "100% GPU", "until": "4 minutes"}},
		}
	case "machine.storage_inspect":
		result = map[string]any{
			"host": args["host"], "os": "macOS 15.4",
			"mounts": []map[string]any{{"mount": "/", "fs": "apfs", "totalGb": 1000.0, "usedGb": 520.0, "availGb": 480.0, "usedPct": 52.0}},
			"caches": []map[string]any{{"target": "go_build", "label": "Go build cache", "path": "~/Library/Caches/go-build", "sizeMb": 2400.0, "safeAuto": true, "note": "regenerable"}},
		}
	default:
		result = map[string]any{"ok": true, "echo": args}
	}

	rawResult, _ := json.Marshal(result)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":         "act_test",
		"action":     action,
		"target":     "mock",
		"tier":       "L0",
		"actor":      "cli",
		"spokeId":    "mac-mini",
		"status":     "ok",
		"durationMs": 42,
		"result":     json.RawMessage(rawResult),
	})
}

func runWithMock(t *testing.T, srvURL string, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv("HOMELAB_HUB_URL", srvURL)
	t.Setenv("HOMELAB_API_TOKEN", "test-token")
	var out, errBuf bytes.Buffer
	code := runCLI(args, &out, &errBuf, filepath.Join(t.TempDir(), "none.env"))
	return code, out.String(), errBuf.String()
}

func TestStatusLsAndJSONRendering(t *testing.T) {
	srv, reqs, mu := newMockHub(t)

	// 1. hl status (table)
	code, out, errOut := runWithMock(t, srv.URL, "status")
	if code != 0 {
		t.Fatalf("hl status failed (code=%d): %s", code, errOut)
	}
	for _, want := range []string{"Fleet Health: 94/100", "Smart Insights (1)", "mac-pro warm", "Online Spokes (1)", "Key Alerts (1)"} {
		if !strings.Contains(out, want) {
			t.Errorf("hl status missing %q in:\n%s", want, out)
		}
	}

	// 2. hl status --json
	code, out, errOut = runWithMock(t, srv.URL, "status", "--json")
	if code != 0 {
		t.Fatalf("hl status --json failed: %s", errOut)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("hl status --json not valid JSON: %v\n%s", err, out)
	}

	// 3. hl ls --online --sort temp (all nodes sorted by temp descending)
	code, out, errOut = runWithMock(t, srv.URL, "ls", "--online", "--sort", "temp")
	if code != 0 {
		t.Fatalf("hl ls failed: %s", errOut)
	}
	idxMac := strings.Index(out, "\nmac-pro")
	idxK3s := strings.Index(out, "\nk3s-01")
	if idxMac < 0 || idxK3s < 0 || idxMac > idxK3s {
		t.Errorf("expected mac-pro (83.2C) sorted before k3s-01 (44.5C):\n%s", out)
	}
	mu.Lock()
	last := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	if last.Path != "/api/v2/machines" || !strings.Contains(last.Query, "onlineOnly=1") {
		t.Errorf("unexpected ls query: %+v", last)
	}

	// 4. hl ls --json --sort services
	code, out, errOut = runWithMock(t, srv.URL, "--json", "ls", "--sort", "services")
	if code != 0 {
		t.Fatalf("hl --json ls failed: %s", errOut)
	}
	var lsDoc MachinesResponse
	if err := json.Unmarshal([]byte(out), &lsDoc); err != nil {
		t.Fatalf("hl ls --json invalid: %v", err)
	}
	if len(lsDoc.Fleet.Nodes) != 6 || lsDoc.Fleet.Nodes[0].ID != "k3s-01" {
		t.Errorf("expected k3s-01 (2 svcs) first when sorted by services, got %+v", lsDoc.Fleet.Nodes)
	}
}

func TestLsGroupAliasAndTagFiltering(t *testing.T) {
	srv, reqs, mu := newMockHub(t)

	cases := []struct {
		group      string
		wantIDs    []string
		wantOnline int
		wantAlerts int
	}{
		{"k3s", []string{"k3s-01"}, 1, 0},
		{"vps", []string{"vps-us"}, 1, 0},
		{"cloud", []string{"vps-us"}, 1, 0},
		{"nas", []string{"nas-primary"}, 1, 0},
		{"storage", []string{"nas-primary"}, 1, 0},
		{"router", []string{"router-1"}, 1, 0},
		{"network", []string{"router-1"}, 1, 0},
		{"desktop", []string{"mac-pro", "win-box"}, 1, 1},
		{"workstation", []string{"mac-pro", "win-box"}, 1, 1},
		{"路由与网络", []string{"router-1"}, 1, 0},
		{"nonexistent", []string{}, 0, 0},
	}

	for _, tc := range cases {
		code, out, errOut := runWithMock(t, srv.URL, "ls", "--group", tc.group, "--json")
		if code != 0 {
			t.Fatalf("hl ls --group %s failed: %s", tc.group, errOut)
		}
		var doc MachinesResponse
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatalf("hl ls --group %s invalid JSON: %v", tc.group, err)
		}
		if doc.Fleet.Total != len(tc.wantIDs) || doc.Fleet.Online != tc.wantOnline || doc.Fleet.AlertCount != tc.wantAlerts {
			t.Errorf("group=%q stats got total=%d online=%d alerts=%d, want total=%d online=%d alerts=%d",
				tc.group, doc.Fleet.Total, doc.Fleet.Online, doc.Fleet.AlertCount, len(tc.wantIDs), tc.wantOnline, tc.wantAlerts)
		}
		gotIDs := make([]string, 0, len(doc.Fleet.Nodes))
		for _, n := range doc.Fleet.Nodes {
			gotIDs = append(gotIDs, n.ID)
		}
		if strings.Join(gotIDs, ",") != strings.Join(tc.wantIDs, ",") {
			t.Errorf("group=%q got nodes %v, want %v", tc.group, gotIDs, tc.wantIDs)
		}
	}

	// Verify --tag is forwarded to Hub query string.
	if code, _, errOut := runWithMock(t, srv.URL, "ls", "--tag", "vps"); code != 0 {
		t.Fatalf("hl ls --tag vps failed: %s", errOut)
	}
	mu.Lock()
	tagReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	if !strings.Contains(tagReq.Query, "tag=vps") {
		t.Errorf("expected tag=vps in query, got %q", tagReq.Query)
	}
}

func TestPowerConfirmGuardAndWake(t *testing.T) {
	srv, reqs, mu := newMockHub(t)

	// L2 reboot without --confirm MUST refuse locally without touching Hub.
	code, _, errOut := runWithMock(t, srv.URL, "power", "k3s-01", "reboot")
	if code == 0 {
		t.Fatal("expected non-zero exit when rebooting without --confirm")
	}
	if !strings.Contains(errOut, "--confirm") {
		t.Errorf("expected --confirm hint in stderr, got: %s", errOut)
	}
	mu.Lock()
	reqCount := len(*reqs)
	mu.Unlock()
	if reqCount != 0 {
		t.Fatalf("expected 0 HTTP calls when --confirm missing, got %d", reqCount)
	}

	// L2 reboot WITH --confirm calls machine.power with confirm:true.
	code, _, errOut = runWithMock(t, srv.URL, "power", "k3s-01", "reboot", "--confirm")
	if code != 0 {
		t.Fatalf("hl power reboot --confirm failed: %s", errOut)
	}
	mu.Lock()
	rebootReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	args, _ := rebootReq.Body["args"].(map[string]any)
	if rebootReq.Body["action"] != "machine.power" || args["host"] != "k3s-01" || args["action"] != "reboot" || args["confirm"] != true {
		t.Fatalf("unexpected reboot payload: %#v", rebootReq.Body)
	}

	// Wake resolves MAC from /api/v2/machines and dispatches machine.wake.
	code, _, errOut = runWithMock(t, srv.URL, "power", "win-box", "wake")
	if code != 0 {
		t.Fatalf("hl power wake failed: %s", errOut)
	}
	mu.Lock()
	wakeReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	wArgs, _ := wakeReq.Body["args"].(map[string]any)
	if wakeReq.Body["action"] != "machine.wake" || wArgs["mac"] != "02:00:00:00:00:11" || wArgs["nodeId"] != "win-box" {
		t.Fatalf("unexpected wake payload: %#v", wakeReq.Body)
	}
}

func TestHostAndPlatformCommands(t *testing.T) {
	srv, reqs, mu := newMockHub(t)

	// ps
	code, out, errOut := runWithMock(t, srv.URL, "ps", "mac-pro")
	if code != 0 || !strings.Contains(out, "com.homelabos.spoke") || !strings.Contains(out, "52888") || !strings.Contains(out, "ollama") {
		t.Fatalf("hl ps failed: code=%d err=%s out=\n%s", code, errOut, out)
	}

	// logs with -n after positionals
	code, out, errOut = runWithMock(t, srv.URL, "logs", "k3s-01", "k3s", "-n", "15")
	if code != 0 || !strings.Contains(out, "k3s-01 k3s[100]: ready") {
		t.Fatalf("hl logs failed: code=%d err=%s out=\n%s", code, errOut, out)
	}
	mu.Lock()
	logArgs, _ := (*reqs)[len(*reqs)-1].Body["args"].(map[string]any)
	mu.Unlock()
	if logArgs["lines"] != float64(15) {
		t.Fatalf("expected lines=15, got %#v", logArgs)
	}

	// svc + os
	if code, _, errOut := runWithMock(t, srv.URL, "svc", "k3s-01", "nginx", "restart"); code != 0 {
		t.Fatalf("hl svc failed: %s", errOut)
	}
	if code, _, _ := runWithMock(t, srv.URL, "svc", "k3s-01", "nginx", "kill"); code == 0 {
		t.Fatal("expected invalid svc action to fail")
	}
	if code, _, errOut := runWithMock(t, srv.URL, "os", "win-box", "wsl"); code != 0 {
		t.Fatalf("hl os failed: %s", errOut)
	}
	if code, _, _ := runWithMock(t, srv.URL, "os", "win-box", "badkind"); code == 0 {
		t.Fatal("expected invalid os kind to fail")
	}

	// egress --refresh
	code, out, errOut = runWithMock(t, srv.URL, "egress", "--refresh")
	if code != 0 || !strings.Contains(out, "residential") || !strings.Contains(out, "Claude Web") || !strings.Contains(out, "stun_reject=yes") {
		t.Fatalf("hl egress failed: code=%d err=%s out=\n%s", code, errOut, out)
	}
	mu.Lock()
	egReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	if egReq.Path != "/api/v2/egress/audit" || egReq.Query != "refresh=1" {
		t.Fatalf("unexpected egress request: %+v", egReq)
	}
}

func TestK3sNASThermalAIRunAndHistory(t *testing.T) {
	srv, reqs, mu := newMockHub(t)

	for _, cmd := range [][]string{
		{"k3s", "overview"},
		{"k3s", "pods", "--ns", "apps", "--unhealthy"},
		{"k3s", "logs", "apps", "web-1", "-n", "40"},
		{"k3s", "restart", "apps", "web", "--kind", "deployment"},
		{"k3s", "velero"},
		{"k3s", "longhorn"},
		{"nas", "nas-primary", "status"},
		{"nas", "nas-primary", "storage"},
		{"nas", "nas-primary", "docker"},
		{"nas", "nas-backup", "files", "/vol1"},
		{"thermal", "status", "mac-pro"},
		{"thermal", "diagnose", "mac-pro"},
		{"thermal", "policy", "mac-pro", "--thermal", "heavy_compute", "--ttl", "60"},
		{"ai", "spokes"},
		{"ai", "audit"},
		{"ai", "catalog"},
		{"history", "k3s-01"},
	} {
		code, out, errOut := runWithMock(t, srv.URL, cmd...)
		if code != 0 {
			t.Fatalf("hl %s failed (code=%d): %s", strings.Join(cmd, " "), code, errOut)
		}
		if strings.TrimSpace(out) == "" {
			t.Errorf("hl %s produced empty output", strings.Join(cmd, " "))
		}
	}

	// Verify hl run auto-coercion on wire payload.
	code, _, errOut := runWithMock(t, srv.URL, "run", "compute.k3s_events", "namespace=apps", "warningsOnly=false", "limit=25")
	if code != 0 {
		t.Fatalf("hl run failed: %s", errOut)
	}
	mu.Lock()
	runReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	args, _ := runReq.Body["args"].(map[string]any)
	if runReq.Body["action"] != "compute.k3s_events" || args["warningsOnly"] != false || args["limit"] != float64(25) || args["namespace"] != "apps" {
		t.Fatalf("unexpected hl run payload: %#v", runReq.Body)
	}

	// Verify --help returns 0 without needing config.
	var out, errBuf bytes.Buffer
	if code := runCLI([]string{"--help"}, &out, &errBuf, ""); code != 0 || !strings.Contains(out.String(), "HomelabOS Unified Control-Plane CLI") {
		t.Fatalf("--help failed: code=%d out=%s", code, out.String())
	}
}

func TestResourceAndTriageCommands(t *testing.T) {
	srv, reqs, mu := newMockHub(t)

	// 1. hl mem <host> (table & --json)
	code, out, errOut := runWithMock(t, srv.URL, "mem", "mac-pro")
	if code != 0 || !strings.Contains(out, "Pressure: elevated") || !strings.Contains(out, "qwen2.5:14b") || !strings.Contains(out, "ollama") {
		t.Fatalf("hl mem failed: code=%d err=%s out=\n%s", code, errOut, out)
	}
	code, out, errOut = runWithMock(t, srv.URL, "mem", "mac-pro", "--json")
	if code != 0 || !json.Valid([]byte(out)) {
		t.Fatalf("hl mem --json failed: code=%d err=%s", code, errOut)
	}

	// 2. hl disk <host>
	code, out, errOut = runWithMock(t, srv.URL, "disk", "mac-pro")
	if code != 0 || !strings.Contains(out, "apfs") || !strings.Contains(out, "go_build") || !strings.Contains(out, "2400.0") {
		t.Fatalf("hl disk failed: code=%d err=%s out=\n%s", code, errOut, out)
	}

	// 3. hl unload <host> <model>
	code, _, errOut = runWithMock(t, srv.URL, "unload", "mac-pro", "qwen2.5:14b")
	if code != 0 {
		t.Fatalf("hl unload failed: %s", errOut)
	}
	mu.Lock()
	unloadReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	uArgs, _ := unloadReq.Body["args"].(map[string]any)
	if unloadReq.Body["action"] != "machine.ollama_unload" || uArgs["host"] != "mac-pro" || uArgs["model"] != "qwen2.5:14b" {
		t.Fatalf("unexpected unload payload: %#v", unloadReq.Body)
	}

	// 4. hl clean <host> <target> — strict enum rejection (0 Hub calls) & valid target
	mu.Lock()
	beforeClean := len(*reqs)
	mu.Unlock()
	if code, _, errOut := runWithMock(t, srv.URL, "clean", "mac-pro", "/tmp/evil"); code == 0 || !strings.Contains(errOut, "invalid cache target") {
		t.Fatalf("expected invalid cache target rejection, got code=%d err=%s", code, errOut)
	}
	mu.Lock()
	afterBadClean := len(*reqs)
	mu.Unlock()
	if afterBadClean != beforeClean {
		t.Fatalf("expected 0 HTTP calls for invalid cache target, got %d", afterBadClean-beforeClean)
	}
	if code, _, errOut := runWithMock(t, srv.URL, "clean", "mac-pro", "go_build"); code != 0 {
		t.Fatalf("hl clean go_build failed: %s", errOut)
	}

	// 5. hl kill <host> <pid> --confirm — local L2 guard & pid > 1 validation
	mu.Lock()
	beforeKill := len(*reqs)
	mu.Unlock()
	if code, _, errOut := runWithMock(t, srv.URL, "kill", "mac-pro", "4201"); code == 0 || !strings.Contains(errOut, "--confirm") {
		t.Fatalf("expected L2 --confirm rejection, got code=%d err=%s", code, errOut)
	}
	if code, _, errOut := runWithMock(t, srv.URL, "kill", "mac-pro", "1", "--confirm"); code == 0 || !strings.Contains(errOut, "invalid pid") {
		t.Fatalf("expected pid<=1 rejection, got code=%d err=%s", code, errOut)
	}
	mu.Lock()
	afterBlockedKill := len(*reqs)
	mu.Unlock()
	if afterBlockedKill != beforeKill {
		t.Fatalf("expected 0 HTTP calls when kill blocked locally, got %d", afterBlockedKill-beforeKill)
	}
	if code, _, errOut := runWithMock(t, srv.URL, "kill", "mac-pro", "4201", "--confirm"); code != 0 {
		t.Fatalf("hl kill --confirm failed: %s", errOut)
	}
	mu.Lock()
	killReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	kArgs, _ := killReq.Body["args"].(map[string]any)
	if killReq.Body["action"] != "machine.process_kill" || kArgs["pid"] != float64(4201) || kArgs["confirm"] != true {
		t.Fatalf("unexpected kill payload: %#v", killReq.Body)
	}

	// 6. hl triage [host] [--focus memory|storage|all]
	if code, _, errOut := runWithMock(t, srv.URL, "triage", "mac-pro", "--focus", "bad"); code == 0 || !strings.Contains(errOut, "invalid --focus") {
		t.Fatalf("expected invalid --focus rejection, got code=%d err=%s", code, errOut)
	}
	code, out, errOut = runWithMock(t, srv.URL, "triage", "mac-pro", "--focus", "memory")
	if code != 0 || !strings.Contains(out, "AI Triage: mac-pro") || !strings.Contains(out, "Clean Go build cache") || !strings.Contains(out, "2.4 GB") {
		t.Fatalf("hl triage failed: code=%d err=%s out=\n%s", code, errOut, out)
	}
	mu.Lock()
	triageReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	if triageReq.Path != "/api/v2/ai/triage" || triageReq.Body["host"] != "mac-pro" || triageReq.Body["focus"] != "memory" {
		t.Fatalf("unexpected triage request: %+v", triageReq)
	}
	code, out, errOut = runWithMock(t, srv.URL, "triage", "--json")
	if code != 0 || !json.Valid([]byte(out)) {
		t.Fatalf("hl triage --json failed: code=%d err=%s", code, errOut)
	}

	// 7. hl router & hl exec shortcuts
	if code, _, errOut := runWithMock(t, srv.URL, "router", "router-1"); code != 0 {
		t.Fatalf("hl router failed: %s", errOut)
	}
	if code, _, errOut := runWithMock(t, srv.URL, "router", "router-1", "restart", "dnsmasq"); code != 0 {
		t.Fatalf("hl router restart failed: %s", errOut)
	}
	if code, _, errOut := runWithMock(t, srv.URL, "exec", "k3s-01", "--cwd", "/tmp", "uptime"); code != 0 {
		t.Fatalf("hl exec failed: %s", errOut)
	}
	mu.Lock()
	execReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	execArgs, _ := execReq.Body["args"].(map[string]any)
	if execReq.Body["action"] != "terminal.exec" || execArgs["host"] != "k3s-01" || execArgs["cmd"] != "uptime" || execArgs["cwd"] != "/tmp" {
		t.Fatalf("unexpected hl exec payload: %#v", execReq.Body)
	}

	// hl exec passes command flags (-a, -h, --failed) literally without requiring --.
	for _, tc := range []struct {
		args    []string
		wantCmd string
		wantCwd string
	}{
		{[]string{"exec", "k3s-01", "uname", "-a"}, "uname -a", ""},
		{[]string{"--json", "exec", "k3s-01", "df", "-h"}, "df -h", ""},
		{[]string{"exec", "--cwd", "/var", "k3s-01", "systemctl", "--failed"}, "systemctl --failed", "/var"},
	} {
		if code, _, errOut := runWithMock(t, srv.URL, tc.args...); code != 0 {
			t.Fatalf("hl %v failed: %s", tc.args, errOut)
		}
		mu.Lock()
		req := (*reqs)[len(*reqs)-1]
		mu.Unlock()
		a, _ := req.Body["args"].(map[string]any)
		if req.Body["action"] != "terminal.exec" || a["host"] != "k3s-01" || a["cmd"] != tc.wantCmd {
			t.Fatalf("hl %v payload = %#v, want cmd=%q", tc.args, req.Body, tc.wantCmd)
		}
		gotCwd, _ := a["cwd"].(string)
		if gotCwd != tc.wantCwd {
			t.Fatalf("hl %v cwd = %q, want %q", tc.args, gotCwd, tc.wantCwd)
		}
	}
}

func TestComputeIdleAndJobCommands(t *testing.T) {
	srv, reqs, mu := newMockHub(t)

	// 1. hl compute idle --os linux --min-mem 4
	code, out, errOut := runWithMock(t, srv.URL, "compute", "idle", "--os", "linux", "--min-mem", "4")
	if code != 0 || !strings.Contains(out, "Compute Capacity: 2/2 online") || !strings.Contains(out, "k3s-01") || !strings.Contains(out, "cargo(88%)") {
		t.Fatalf("hl compute idle failed: code=%d err=%s out=\n%s", code, errOut, out)
	}
	mu.Lock()
	capReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	if capReq.Path != "/api/v2/compute/capacity" || !strings.Contains(capReq.Query, "os=linux") || !strings.Contains(capReq.Query, "minMemGb=4") {
		t.Fatalf("unexpected compute capacity request: %+v", capReq)
	}
	if code, _, _ := runWithMock(t, srv.URL, "compute", "idle", "--os", "plan9"); code == 0 {
		t.Fatal("expected invalid --os rejection")
	}

	// 2. hl job ls
	code, out, errOut = runWithMock(t, srv.URL, "job", "ls")
	if code != 0 || !strings.Contains(out, "job_001") || !strings.Contains(out, "build: go test ./...") {
		t.Fatalf("hl job ls failed: code=%d err=%s out=\n%s", code, errOut, out)
	}

	// 3. hl job run <host> [--label] [--cwd] <cmd...> (passes -a / -h verbatim without --)
	code, out, errOut = runWithMock(t, srv.URL, "job", "run", "k3s-01", "--label", "check", "--cwd", "/srv", "uname", "-a", "-h")
	if code != 0 || !strings.Contains(out, "job_new") {
		t.Fatalf("hl job run failed: code=%d err=%s out=\n%s", code, errOut, out)
	}
	mu.Lock()
	runReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	if runReq.Path != "/api/v2/jobs/run" || runReq.Body["host"] != "k3s-01" || runReq.Body["label"] != "check" || runReq.Body["cwd"] != "/srv" || runReq.Body["cmd"] != "uname -a -h" {
		t.Fatalf("unexpected job run payload: %+v", runReq)
	}

	// 4. hl job cancel <jobId>
	code, out, errOut = runWithMock(t, srv.URL, "job", "cancel", "job_001")
	if code != 0 || !strings.Contains(out, "CANCELLED") {
		t.Fatalf("hl job cancel failed: code=%d err=%s out=\n%s", code, errOut, out)
	}
	mu.Lock()
	cancelReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	if cancelReq.Path != "/api/v2/jobs/cancel" || cancelReq.Body["id"] != "job_001" {
		t.Fatalf("unexpected job cancel payload: %+v", cancelReq)
	}
}

func TestTopologyCommand(t *testing.T) {
	srv, reqs, mu := newMockHub(t)

	// 1. hl topology (full tree with box-drawing, bullets, kind badges, NICs, compact metrics)
	code, out, errOut := runWithMock(t, srv.URL, "topology")
	if code != 0 {
		t.Fatalf("hl topology failed (code=%d): %s", code, errOut)
	}
	for _, want := range []string{
		"Full-Home Topology: 7/9 online | routers=2 aps=2 wired=2 vps=1 downstairs=2",
		"● [WAN] Internet WAN",
		"└── ● [MODEM] FTTR Modem 192.0.2.1",
		"├── ● [ROUTER] Primary Gateway 198.51.100.1 (10ms, L 0.56, RAM 18%, 23C)",
		"[2 NICs]",
		"◌ [DESKTOP] Win Box",
		"○ [PHONE] Tablet-Sleep",
		"└── ● [ROUTER] Downstairs Router",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("hl topology missing %q in:\n%s", want, out)
		}
	}
	mu.Lock()
	topoReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	if topoReq.Path != "/api/v2/topology/home" {
		t.Fatalf("unexpected topology path: %+v", topoReq)
	}

	// 2. hl topo --router router-2 (alias + subtree)
	code, out, errOut = runWithMock(t, srv.URL, "topo", "--router", "router-2")
	if code != 0 {
		t.Fatalf("hl topo --router router-2 failed: %s", errOut)
	}
	if !strings.Contains(out, "● [ROUTER] Downstairs Router") || !strings.Contains(out, "Laptop-Down") || strings.Contains(out, "Primary Gateway") {
		t.Errorf("unexpected --router subtree:\n%s", out)
	}

	// 3. hl topology --online (hides offline/standby leaves while keeping ancestors)
	code, out, errOut = runWithMock(t, srv.URL, "topology", "--online")
	if code != 0 {
		t.Fatalf("hl topology --online failed: %s", errOut)
	}
	if strings.Contains(out, "Win Box") || strings.Contains(out, "Tablet-Sleep") || !strings.Contains(out, "K3s Node 01") || !strings.Contains(out, "Laptop-Down") {
		t.Errorf("unexpected --online filtered tree:\n%s", out)
	}

	// 4. hl topology --json
	code, out, errOut = runWithMock(t, srv.URL, "topology", "--json")
	if code != 0 || !json.Valid([]byte(out)) {
		t.Fatalf("hl topology --json failed: code=%d err=%s", code, errOut)
	}

	// 5. unknown --router returns error
	if code, _, errOut := runWithMock(t, srv.URL, "topo", "--router", "no-such-node"); code == 0 || !strings.Contains(errOut, "not found") {
		t.Fatalf("expected not found error, got code=%d err=%s", code, errOut)
	}
}

func TestUpdatesAndUpgradeCommands(t *testing.T) {
	srv, reqs, mu := newMockHub(t)

	// 1. hl updates --refresh
	code, out, errOut := runWithMock(t, srv.URL, "updates", "--refresh")
	if code != 0 || !strings.Contains(out, "Fleet Updates (live)") || !strings.Contains(out, "linux/pacman") || !strings.Contains(out, "needs_sudo") {
		t.Fatalf("hl updates failed: code=%d err=%s out=\n%s", code, errOut, out)
	}
	mu.Lock()
	uReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	if uReq.Path != "/api/v2/updates" || uReq.Query != "refresh=1" {
		t.Fatalf("unexpected updates request: %+v", uReq)
	}

	// 2. hl updates --json
	code, out, errOut = runWithMock(t, srv.URL, "updates", "--json")
	if code != 0 || !json.Valid([]byte(out)) {
		t.Fatalf("hl updates --json failed: code=%d err=%s", code, errOut)
	}

	// 3. hl upgrade <host> --confirm
	code, out, errOut = runWithMock(t, srv.URL, "upgrade", "router-1", "--confirm")
	if code != 0 || !strings.Contains(out, "job_upg1") || !strings.Contains(out, "arch-box") {
		t.Fatalf("hl upgrade host failed: code=%d err=%s out=\n%s", code, errOut, out)
	}
	mu.Lock()
	upgReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	if upgReq.Path != "/api/v2/updates/upgrade" || upgReq.Body["host"] != "router-1" || upgReq.Body["confirm"] != true || upgReq.Body["allReady"] != false {
		t.Fatalf("unexpected upgrade payload: %+v", upgReq)
	}

	// 4. hl upgrade --all-ready
	if code, _, errOut := runWithMock(t, srv.URL, "upgrade", "--all-ready"); code != 0 {
		t.Fatalf("hl upgrade --all-ready failed: %s", errOut)
	}
	mu.Lock()
	allReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	if allReq.Body["allReady"] != true || allReq.Body["host"] != "" {
		t.Fatalf("unexpected upgrade --all-ready payload: %+v", allReq)
	}

	// 5. Reject missing target or combining host + --all-ready.
	if code, _, _ := runWithMock(t, srv.URL, "upgrade"); code == 0 {
		t.Fatal("expected error when neither host nor --all-ready provided")
	}
	if code, _, _ := runWithMock(t, srv.URL, "upgrade", "k3s-01", "--all-ready"); code == 0 {
		t.Fatal("expected error when combining host and --all-ready")
	}
}

func TestEnergyCommand(t *testing.T) {
	srv, reqs, mu := newMockHub(t)

	// 1. hl energy --refresh
	code, out, errOut := runWithMock(t, srv.URL, "energy", "--refresh")
	if code != 0 {
		t.Fatalf("hl energy --refresh failed (code=%d): %s", code, errOut)
	}
	for _, want := range []string{
		"Total Power:",
		"666.9 W",
		"Today / Est Daily:",
		"4.12 / 16.00 kWh",
		"Est Monthly:",
		"480.1 kWh (¥326.49/mo)",
		"24h Peak / Last 24h:",
		"712.4 W",
		"Cumulative: 887.02 kWh",
		"Bridge State:",
		"PLUG", "ALIAS", "STATE", "POWER", "SHARE", "ENERGY", "VOLTAGE", "CURRENT", "TEMP", "LQI",
		"smart_plug_04", "Rack PDU #04", "246.5W", "37.0%", "645.15kWh", "244.0V", "1.01A", "22C", "214",
		"smart_plug_05", "Storage Rail #05", "120.0W",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("hl energy output missing %q in:\n%s", want, out)
		}
	}
	mu.Lock()
	eReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	if eReq.Path != "/api/v2/energy" || eReq.Query != "refresh=1" {
		t.Fatalf("unexpected energy request: %+v", eReq)
	}

	// 2. hl energy --json
	code, out, errOut = runWithMock(t, srv.URL, "energy", "--json")
	if code != 0 || !json.Valid([]byte(out)) {
		t.Fatalf("hl energy --json failed: code=%d err=%s", code, errOut)
	}

	// 3. hl power (alias for hl energy) & hl power --refresh
	code, out, errOut = runWithMock(t, srv.URL, "power")
	if code != 0 || !strings.Contains(out, "smart_plug_04") || !strings.Contains(out, "666.9 W") {
		t.Fatalf("hl power alias failed: code=%d err=%s out=\n%s", code, errOut, out)
	}
	code, _, errOut = runWithMock(t, srv.URL, "power", "--refresh")
	if code != 0 {
		t.Fatalf("hl power --refresh alias failed: %s", errOut)
	}
	mu.Lock()
	pReq := (*reqs)[len(*reqs)-1]
	mu.Unlock()
	if pReq.Path != "/api/v2/energy" || pReq.Query != "refresh=1" {
		t.Fatalf("unexpected hl power --refresh request: %+v", pReq)
	}

	// 4. Existing hl power <host> reboot still refuses without --confirm (not hijacked by energy alias).
	if code, _, errOut := runWithMock(t, srv.URL, "power", "k3s-01", "reboot"); code == 0 || !strings.Contains(errOut, "--confirm") {
		t.Fatalf("expected --confirm refusal for hl power k3s-01 reboot, got code=%d err=%s", code, errOut)
	}

	// 5. Reject unexpected positional args for hl energy.
	if code, _, _ := runWithMock(t, srv.URL, "energy", "extra"); code == 0 {
		t.Fatal("expected error for positional argument on hl energy")
	}

	// 6. Unconfigured Hub renders graceful message.
	var buf bytes.Buffer
	if err := renderFleetEnergy(&buf, FleetEnergyResponse{Configured: false}); err != nil {
		t.Fatalf("renderFleetEnergy unconfigured failed: %v", err)
	}
	if !strings.Contains(buf.String(), "not configured") {
		t.Fatalf("unexpected unconfigured output: %s", buf.String())
	}
}

func TestVectorWorkflowCLI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/actions/run" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Action string         `json:"action"`
			Args   map[string]any `json:"args"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		snap := map[string]any{
			"lancedb": map[string]any{"online": true, "version": "0.42.1", "embedModel": "bge-m3", "ollamaOk": true, "diskMb": 12.4, "sources": 600, "chunks": 2100, "links": 0},
			"qdrant":  map[string]any{"online": true, "collection": "fleet-memfw-view", "points": 1862},
			"qmd":     map[string]any{"available": true, "activeDocs": 42410, "vectorDocs": 41437, "coveragePct": 98.4},
			"vectorWorkflow": map[string]any{
				"nodeId":      "ha500",
				"status":      "ok",
				"ok":          true,
				"running":     false,
				"timerActive": true,
				"finishedAt":  "2026-12-27T16:30:00+00:00",
				"durationMs":  42100,
				"embedder":    map[string]any{"id": "m4a-metal-bge-m3", "label": "M4a Metal (bge-m3 via SSH tunnel)", "model": "bge-m3", "online": true, "latencyMs": 14.2, "tunnelActive": true},
				"sources": []map[string]any{
					{"id": "memfw-memory", "domain": "memory", "total": 1862, "indexed": 600, "pending": 1262, "upsertedLastRun": 600, "chunksLastRun": 2100},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		if req.Action == "knowledge.status" {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "act_1", "action": req.Action, "status": "ok", "result": snap})
			return
		}
		if req.Action == "knowledge.vector_run" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "act_2", "action": req.Action, "status": "ok",
				"result": map[string]any{"ok": true, "host": "ha500", "pipeline": req.Args["pipeline"], "output": "started:lancedb:memory", "knowledge": snap},
			})
			return
		}
		http.Error(w, "unexpected action", http.StatusBadRequest)
	}))
	defer srv.Close()

	code, out, errOut := runWithMock(t, srv.URL, "vector", "status")
	if code != 0 {
		t.Fatalf("hl vector status failed: code=%d err=%s", code, errOut)
	}
	for _, want := range []string{"Vector Workflow (ha500)", "M4a Metal", "14.2ms", "memfw-memory", "LanceDB: online=true", "sources=600"} {
		if !strings.Contains(out, want) {
			t.Errorf("hl vector status missing %q in:\n%s", want, out)
		}
	}

	code, out, errOut = runWithMock(t, srv.URL, "vector", "run", "lancedb", "--scope", "memory")
	if code != 0 || !strings.Contains(out, "Triggered vector workflow: pipeline=lancedb scope=memory") {
		t.Fatalf("hl vector run failed: code=%d err=%s out=\n%s", code, errOut, out)
	}
}
