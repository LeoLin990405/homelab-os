package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const fixtureMAC = "02:00:00:00:01:01"
const fixtureIP = "192.0.2.20"

func fixtureTracker(t testing.TB) (*DirectGatewayTracker, map[string]string) {
	t.Helper()
	dir := t.TempDir()
	g := NewDirectGatewayTracker()
	g.nikkiConfigPath = filepath.Join(dir, "nikki")
	g.dnsLogPath = filepath.Join(dir, "dns")
	g.conntrackPath = filepath.Join(dir, "ct")
	g.bypassedMACs[fixtureMAC] = struct{}{}
	g.lastNetRefresh = time.Now()
	g.lastNikkiCheck = time.Now()
	return g, map[string]string{fixtureIP: fixtureMAC}
}

func fixtureLine(state string, up, down int) string {
	return fmt.Sprintf("ipv4 2 tcp 6 100 %s src=%s dst=8.8.8.8 sport=50001 dport=443 packets=2 bytes=%d src=8.8.8.8 dst=192.0.2.1 sport=443 dport=50001 packets=2 bytes=%d zone=4 mark=0 use=1\n", state, fixtureIP, up, down)
}

func writeFixture(t testing.TB, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestOfflineRecoveryTailAndTuple(t *testing.T) {
	var mode atomic.Int32
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case 0:
			w.WriteHeader(503)
		case 1:
			fmt.Fprint(w, "{\"connections\":[],\"downloadTotal\":8000000}")
		case 2:
			fmt.Fprint(w, "{\"connections\":[{\"id\":\"x\",\"metadata\":{\"network\":\"tcp\",\"sourceIP\":\"::ffff:192.0.2.20\",\"sourcePort\":50001,\"destinationIP\":\"::ffff:8.8.8.8\",\"destinationPort\":\"443\"}}],\"downloadTotal\":8000000}")
		case 3:
			fmt.Fprint(w, "{\"connections\":[{}],")
		}
	}))
	defer core.Close()
	g, m := fixtureTracker(t)
	tc := NewTrafficCollector(t.TempDir())
	tc.direct = g
	a := &Agent{life: agentLifecycle{cfg: Config{MihomoURL: core.URL}, httpClient: core.Client()}, sub: agentSubsystems{traffic: tc}, clients: agentClientIdentity{ipToMac: m}}
	g.maxDNSLogBytes = 4
	writeFixture(t, g.dnsLogPath, "padding\n")
	poll := func(state string, n int) *LiveMihomoConnSummary {
		writeFixture(t, g.conntrackPath, fixtureLine(state, n, 2*n))
		tc.lastPoll = time.Now().Add(-2 * time.Second)
		tc.pollOnce(a)
		return tc.LatestSummary()
	}
	poll("ESTABLISHED", 100)
	s := poll("ESTABLISHED", 200)
	if s.Online || s.Connections != 1 || s.ConnsByIP[fixtureIP] != 1 || len(s.Flows) != 1 || s.Flows[0].Controllable || s.Flows[0].Source != "gateway" || s.DirectRateMbps <= 0 || s.DirectBytes != 600 || s.ClientRxMbps[fixtureMAC] <= 0 || s.ClientTxMbps[fixtureMAC] <= 0 || g.truncateCount != 1 {
		t.Fatal(s)
	}
	mode.Store(3)
	if s = poll("ESTABLISHED", 300); s.Online || s.Connections != 1 {
		t.Fatal(s)
	}
	mode.Store(1)
	if s = poll("ESTABLISHED", 400); !s.Online || tc.current.DirectDown != 600 || tc.current.DirectUp != 300 {
		t.Fatal(s, tc.current)
	}
	if s = poll("TIME_WAIT", 500); s.Connections != 0 || len(s.Flows) != 0 || tc.activeConns != 0 || tc.current.DirectDown != 800 || tc.current.DirectUp != 400 || s.DirectRateMbps <= 0 {
		t.Fatal(s, tc.current)
	}
	mode.Store(2)
	if s = poll("ESTABLISHED", 600); s.Connections != 1 || s.Flows[0].Source != "mihomo" || !s.Flows[0].Controllable || tc.current.DirectDown != 800 {
		t.Fatal(s)
	}
	mode.Store(0)
	if s = poll("ESTABLISHED", 700); s.Connections != 0 || tc.current.DirectDown != 800 {
		t.Fatal("Mihomo replay", s)
	}
}

func TestGatewayCloseRejected(t *testing.T) {
	installTestSite(t)
	a := &Agent{}
	r := httptest.NewRequest("POST", "/api/v1/mihomo/connections/close", strings.NewReader("{\"id\":\"gw:test\",\"all\":true}"))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Host = "console.example"
	r.Header.Set("Origin", "http://console.example")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "网关直连流由内核管理，不支持通过 Mihomo 断开") {
		t.Fatal(w.Code, w.Body)
	}
}

func TestLANNeighborFailureGrace(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	ip := filepath.Join(dir, "ip")
	writeFixture(t, ip, "#!/bin/sh\n"+
		"[ \"$*\" = '-6 neigh show dev br-lan' ] || exit 1\n"+
		"echo '2001:db8::20 lladdr 02:00:00:00:01:01 STALE'\n"+
		"echo '2001:db8::21 lladdr 02:00:00:00:01:02 FAILED'\n"+
		"echo '2001:db8::22 lladdr 02:00:00:00:01:03 INCOMPLETE'\n")
	if err := os.Chmod(ip, 0700); err != nil {
		t.Fatal(err)
	}
	a := &Agent{clients: agentClientIdentity{aliases: map[string]string{fixtureMAC: "test"}}}
	a.readClients(nil)
	if a.clients.ipToMac["2001:db8::20"] != fixtureMAC || a.clients.ipToName["2001:db8::20"] != "test" || a.clients.ipToMac["2001:db8::21"] != "" || a.clients.ipToMac["2001:db8::22"] != "" {
		t.Fatal("neighbor scope or state")
	}
	writeFixture(t, ip, "#!/bin/sh\nexit 1\n")
	a.readClients(nil)
	if a.clients.ipToMac["2001:db8::20"] != fixtureMAC {
		t.Fatal("lost neighbor on failed command")
	}
	a.clients.lastIPv6OK = time.Now().Add(-time.Minute)
	a.readClients(nil)
	if a.clients.ipToMac["2001:db8::20"] != "" {
		t.Fatal("stale neighbor retained indefinitely")
	}
}
