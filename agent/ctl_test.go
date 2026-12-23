package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"homelab-agent/internal/policy"
)

const (
	tGateway  = "02:00:00:00:00:FE"
	tOperator = "02:00:00:00:02:50"
	tKid      = "02:00:00:00:02:01"
	tCamera   = "02:00:00:00:02:03"
)

var ctlHead = "table inet homelab_ctl\ndelete table inet homelab_ctl\n"

func testTopology() policy.Topology {
	return policy.Topology{
		LAN: "br-lan", Escape: "eth5", MgmtPorts: []int{80, 443, 4180, 4443},
		Immune:      []string{tGateway, "02:00:00:00:01:01"},
		ImmuneMasks: activeSite().InfraMACMasks,
	}
}

func setBody(s, name string) string {
	i := strings.Index(s, "set "+name+" {")
	if i < 0 {
		return ""
	}
	s = s[i:]
	return s[:strings.Index(s, "}\n")+1]
}

type fakeKernel struct {
	mu      sync.Mutex
	scripts []string
	table   bool
	flushed []string
	woken   []string
}

func (k *fakeKernel) runner() *policy.Runner {
	return &policy.Runner{
		NFT: func(_ context.Context, stdin string, args ...string) ([]byte, error) {
			k.mu.Lock()
			defer k.mu.Unlock()
			switch args[0] {
			case "-f":
				k.scripts = append(k.scripts, stdin)
				k.table = stdin != ctlHead
				return nil, nil
			case "delete":
				if !k.table {
					return []byte("Error: Could not process rule"), errors.New("exit 1")
				}
				k.table = false
				return nil, nil
			case "list":
				if args[1] != "tables" {
					if !k.table || len(k.scripts) == 0 {
						return nil, errors.New("table absent")
					}
					script := k.scripts[len(k.scripts)-1]
					if args[1] == "set" {
						return []byte(setBody(script, args[4])), nil
					}
					return []byte(strings.TrimPrefix(script, ctlHead)), nil
				}
				out := "table inet fw4\n"
				if k.table {
					out += "table inet homelab_ctl\n"
				}
				return []byte(out), nil
			}
			return nil, errors.New("unexpected nft " + strings.Join(args, " "))
		},
		Conntrack: func(_ context.Context, ip string) error { k.flushed = append(k.flushed, ip); return nil },
		Wake:      func(_ context.Context, mac string) error { k.woken = append(k.woken, mac); return nil },
		Neigh:     func(context.Context, string) string { return "" },
	}
}

func (k *fakeKernel) last() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.scripts[len(k.scripts)-1]
}

func (k *fakeKernel) loads() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.scripts)
}

type testClock struct{ ns atomic.Int64 }

func (c *testClock) now() time.Duration       { return time.Duration(c.ns.Load()) }
func newTestClock(d time.Duration) *testClock { c := &testClock{}; c.ns.Store(int64(d)); return c }

func attachTestControl(t *testing.T, a *Agent, armed bool) (*controlPlane, *fakeKernel) {
	t.Helper()
	dir := t.TempDir()
	up := newTestClock(100 * time.Second)
	k := &fakeKernel{}
	armedPath := filepath.Join(dir, "armed")
	if armed {
		if err := os.WriteFile(armedPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	in := policy.NewControlPlane(policy.ControlDeps{
		DeviceBookPath: filepath.Join(dir, "control-devices.json"),
		StatePath:      filepath.Join(dir, "ctl.json"),
		ArmedPath:      armedPath,
		Boot:           "boot-1",
		Uptime:         up.now,
		TopologyFn:     testTopology,
		Runner:         k.runner(),
		Site:           activeSite,
		BaseContext:    a.agentBaseContext,
		RecordAudit:    a.recordAudit,
		Notify:         a.sub.notify.publish,
		Clients:        policy.ClientMapRefs{Mu: &a.clients.mu, Aliases: &a.clients.aliases, IPToName: &a.clients.ipToName, IPToMAC: &a.clients.ipToMac, MACToIPv4: &a.clients.macToIPv4},
		Policy6: func() policy.Policy6State {
			if s := a.sub.policy6; s != nil {
				return policy.Policy6State{
					AntiRandomMAC:  s.snapshot().AntiRandomMAC,
					ActiveCount:    int(s.activeCount.Load()),
					KernelUnknown:  s.kernelUnknown.Load(),
					ReleasePending: s.releasePending.Load(),
					Clear:          s.clearDevices,
				}
			}
			return policy.Policy6State{}
		},
	})
	c := &controlPlane{in, &in.Mu, &in.St, &ctlRunner{in.Runner.Wake}, wrapBook(in.Devices)}
	a.sub.ctl = c
	return c, k
}

func testControl(t *testing.T, armed bool) (*Agent, *controlPlane, *fakeKernel) {
	t.Helper()
	a := &Agent{
		clients: agentClientIdentity{
			aliases:   map[string]string{},
			ipToName:  map[string]string{},
			macToIPv4: map[string]string{tKid: "192.0.2.77"},
			ipToMac:   map[string]string{"192.0.2.50": tOperator, "192.0.2.77": tKid, "fd00::77": tKid},
		},
	}
	c, k := attachTestControl(t, a, armed)
	return a, c, k
}

func ctlCall(t *testing.T, h http.Handler, from, path, body string) (int, string) {
	t.Helper()
	method := "POST"
	if body == "" {
		method = "GET"
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = from + ":5555"
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, r)
	return rr.Code, rr.Body.String()
}

func TestControlRoutes(t *testing.T) {
	installTestSite(t)
	a, c, k := testControl(t, true)
	mux := http.NewServeMux()
	(controlRoutes{deps: agentPolicyDeps{a}}).register(mux)
	lan := "192.0.2.50"
	ticket := func(body string) string {
		code, out := ctlCall(t, mux, lan, "/api/v1/control/prepare", body)
		if code != 200 {
			t.Fatalf("prepare %s = %d %s", body, code, out)
		}
		return out[strings.Index(out, `"ticket":"`)+10:][:32]
	}
	pause := `{"action":"pause","mac":"` + tKid + `","duration":"15m"`
	if code, _ := ctlCall(t, mux, lan, "/api/v1/control/device", pause+`}`); code != 403 || k.loads() != 0 {
		t.Fatal("write accepted without a server ticket", code)
	}
	tk := ticket(pause + `}`)
	if code, _ := ctlCall(t, mux, lan, "/api/v1/control/device", `{"action":"pause","mac":"`+tKid+`","duration":"forever","ticket":"`+tk+`"}`); code != 403 {
		t.Fatal("ticket reused for a different duration", code)
	}
	tk = ticket(pause + `}`)
	if code, out := ctlCall(t, mux, lan, "/api/v1/control/device", pause+`,"ticket":"`+tk+`"}`); code != 200 || !strings.Contains(out, `"mode":"pause"`) {
		t.Fatal(code, out)
	}
	if code, _ := ctlCall(t, mux, lan, "/api/v1/control/device", pause+`,"ticket":"`+tk+`"}`); code != 403 {
		t.Fatal("ticket replayed", code)
	}
	for _, mac := range []string{tOperator, tGateway} {
		if code, _ := ctlCall(t, mux, lan, "/api/v1/control/prepare", `{"action":"pause","mac":"`+mac+`","duration":"1h"}`); code != 403 {
			t.Fatalf("%s prepare = %d", mac, code)
		}
	}
	if code, _ := ctlCall(t, mux, "192.0.2.99", "/api/v1/control/prepare", pause+`}`); code != 403 {
		t.Fatal("unidentified operator", code)
	}
	if code, _ := ctlCall(t, mux, "192.0.2.99", "/api/v1/control/prepare", `{"action":"clear"}`); code != 200 {
		t.Fatal("unidentified operator must reach the kill switch", code)
	}
	if err := c.Restrict(context.Background(), ctlOperator{IP: "192.0.2.99", Unverified: true}, tCamera, ctlModeLAN, 0); !errors.Is(err, errCtlOperator) {
		t.Fatal(err)
	}
	if code, _ := ctlCall(t, mux, lan, "/api/v1/control/prepare", `{"action":"pause","mac":"`+tKid+`","duration":"2h"}`); code != 400 {
		t.Fatal("arbitrary duration", code)
	}
	if code, out := ctlCall(t, mux, lan, "/api/v1/control/status", ""); code != 200 || !strings.Contains(out, `"operator":{"ip":"192.0.2.50","mac":"`+tOperator) {
		t.Fatal(code, out)
	}
	if code, _ := ctlCall(t, mux, lan, "/api/v1/control/clear", `{}`); code != 403 {
		t.Fatal("kill switch without ticket", code)
	}
	if code, _ := ctlCall(t, mux, lan, "/api/v1/control/clear", `{"ticket":"`+ticket(`{"action":"clear"}`)+`"}`); code != 200 || strings.Contains(k.last(), "hook forward") {
		t.Fatal("kill switch", code)
	}
	if code, _ := ctlCall(t, mux, lan, "/api/v1/control/device", `{"action":"release","mac":"`+tKid+`"}`); code != 200 || k.last() != ctlHead {
		t.Fatal("release", code)
	}
	if code, _ := ctlCall(t, mux, lan, "/api/v1/control/wol", `{"mac":"`+tKid+`"}`); code != 200 || len(k.woken) != 1 {
		t.Fatal("wake", code)
	}
	if code, _ := ctlCall(t, mux, lan, "/api/v1/control/role", `{"mac":"`+tKid+`","role":"admin"}`); code != 400 {
		t.Fatal("unknown role", code)
	}
	if code, out := ctlCall(t, mux, lan, "/api/v1/control/role", `{"mac":"`+tKid+`","role":"iot"}`); code != 200 || !strings.Contains(out, `"`+tKid+`":"iot"`) {
		t.Fatal(code, out)
	}
	if code, _ := ctlCall(t, mux, lan, "/api/v1/control/diagnose?domain=bad_domain/..", ""); code != 400 {
		t.Fatal("diagnose input", code)
	}
	for _, path := range []string{"status", "prepare", "device", "emergency", "clear", "wol", "role", "trust", "diagnose", "upnp", "upnp/revoke"} {
		if _, pattern := mux.Handler(&http.Request{Method: "GET", URL: &url.URL{Path: "/api/v1/control/" + path}}); pattern != "/api/v1/control/"+path {
			t.Errorf("%s routed to %q", path, pattern)
		}
	}
	if _, pattern := mux.Handler(&http.Request{Method: "GET", URL: &url.URL{Path: "/api/v1/system/sqm-mode"}}); pattern != "/api/v1/system/sqm-mode" {
		t.Error("sqm-mode route")
	}
	guarded := securityMiddleware(mux)
	r := httptest.NewRequest("POST", "/api/v1/control/clear", strings.NewReader(`{}`))
	r.Host, r.RemoteAddr = "console.example", "127.0.0.1:1"
	r.Header.Set("Origin", "http://evil.example")
	rr := httptest.NewRecorder()
	guarded.ServeHTTP(rr, r)
	if rr.Code != 403 || !strings.Contains(rr.Body.String(), "cross-origin") {
		t.Fatal("CSRF", rr.Code)
	}
	src, _ := os.ReadFile("telemetry.go")
	if strings.Count(string(src), "a.sub.ctl.observeDevices(clients)") != 1 {
		t.Fatal("the client sampler no longer feeds device discovery")
	}
}

func TestRestrictionsShareNetworkChangeSlot(t *testing.T) {
	a, _, k := testControl(t, true)
	mux := http.NewServeMux()
	(controlRoutes{deps: agentPolicyDeps{a}}).register(mux)
	entered, release := make(chan struct{}), make(chan struct{})
	mux.HandleFunc("/api/v1/system/hold", func(http.ResponseWriter, *http.Request) { close(entered); <-release })
	h := (opsBridge{a}).networkChanges(mux)
	lan := "192.0.2.50"
	pause := `{"action":"pause","mac":"` + tKid + `","duration":"15m"`
	_, out := ctlCall(t, h, lan, "/api/v1/control/prepare", pause+`}`)
	tk := out[strings.Index(out, `"ticket":"`)+10:][:32]

	held := make(chan struct{})
	go func() { defer close(held); ctlCall(t, h, lan, "/api/v1/system/hold", `{}`) }()
	<-entered
	for _, tc := range [][2]string{
		{"/api/v1/control/device", pause + `,"ticket":"` + tk + `"}`},
		{"/api/v1/control/device", `{"action":"lan","mac":"` + tKid + `","duration":"forever"}`},
		{"/api/v1/control/emergency", `{}`},
	} {
		if code, body := ctlCall(t, h, lan, tc[0], tc[1]); code != 409 || !strings.Contains(body, "网络配置正在变更") {
			t.Fatalf("%s %s ran beside a network change: %d %s", tc[0], tc[1], code, body)
		}
	}
	if k.loads() != 0 {
		t.Fatal("kernel touched during a network change")
	}
	if code, _ := ctlCall(t, h, lan, "/api/v1/control/device", `{"action":"release","mac":"`+tKid+`"}`); code != 200 {
		t.Fatal("release waited for a network change", code)
	}
	if code, _ := ctlCall(t, h, lan, "/api/v1/control/prepare", `{"action":"clear"}`); code != 200 {
		t.Fatal("prepare", code)
	}
	if code, body := ctlCall(t, h, lan, "/api/v1/control/clear", `{}`); code != 403 || strings.Contains(body, "网络配置") {
		t.Fatal("clear was held back", code, body)
	}
	if code, _ := ctlCall(t, h, lan, "/api/v1/control/status", ""); code != 200 {
		t.Fatal("status", code)
	}
	close(release)
	<-held
	if code, body := ctlCall(t, h, lan, "/api/v1/control/device", pause+`,"ticket":"`+tk+`"}`); code != 200 || !strings.Contains(body, `"mode":"pause"`) {
		t.Fatal(code, body)
	}
	for body, want := range map[string]bool{
		`{"action":"pause"}`: true, `{"action":"lan"}`: true, `{"action":"release"}`: false, `{"action":"wat"}`: false, `nonsense`: false, ``: false,
	} {
		r := httptest.NewRequest("POST", "/api/v1/control/device", strings.NewReader(body))
		if ctlRestricts(r) != want {
			t.Errorf("ctlRestricts(%s) != %v", body, want)
		}
	}
	for _, path := range []string{"/api/v1/control/clear", "/api/v1/control/prepare", "/api/v1/control/trust", "/api/v1/control/role"} {
		if ctlRestricts(httptest.NewRequest("POST", path, strings.NewReader(`{"action":"pause"}`))) {
			t.Errorf("%s must not wait for a network change", path)
		}
	}
	src, _ := os.ReadFile(filepath.Join("internal", "ops", "config_change.go"))
	if !strings.Contains(string(src), "h.CtlRestricts(r)") || !strings.Contains(string(src), "safeops.Installed(nil).HasPending()") {
		t.Fatal("restrictions left the pending-change admission")
	}
}
