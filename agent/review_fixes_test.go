package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"homelab-agent/internal/sysx"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Regression tests for the phase 3 review findings.

func TestDNSLogNeverThereIsMissingWithoutGap(t *testing.T) {
	g, m := fixtureTracker(t)
	g.dnsObs = newDNSObserver()
	now := time.Now()
	g.MaintainDNSLog(m, now)
	if !g.dnsMissing || !g.Health().DNSLogMissing {
		t.Fatal("a log that was never there must be reported as missing")
	}
	if _, _, _, gaps := g.dnsObs.Page(0, 10); len(gaps) != 0 {
		t.Fatalf("nothing was read before, so nothing was lost: %+v", gaps)
	}
	writeFixture(t, g.dnsLogPath, "")
	g.MaintainDNSLog(m, now.Add(time.Second))
	if g.dnsMissing || g.dnsIno == 0 {
		t.Fatal("missing flag kept after the log appeared")
	}
	if err := os.Remove(g.dnsLogPath); err != nil {
		t.Fatal(err)
	}
	g.MaintainDNSLog(m, now.Add(2*time.Second))
	g.MaintainDNSLog(m, now.Add(3*time.Second))
	if _, _, _, gaps := g.dnsObs.Page(0, 10); !g.dnsMissing || len(gaps) != 1 || gaps[0].Reason != "missing" {
		t.Fatalf("a log that disappears is one gap: %v %+v", g.dnsMissing, gaps)
	}
}

func pcapStream(order binary.ByteOrder, sizes ...int) []byte {
	b := make([]byte, 24)
	order.PutUint32(b, 0xa1b2c3d4)
	for _, n := range sizes {
		rec := make([]byte, 16+n)
		order.PutUint32(rec[8:], uint32(n))
		order.PutUint32(rec[12:], uint32(n))
		b = append(b, rec...)
	}
	return b
}

func TestCaptureKeepsWholePacketsAtTheSizeLimit(t *testing.T) {
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		whole := pcapStream(order, 60, 0, 256)
		for cut := 1; cut < 16+256; cut += 37 {
			if got := trimPcap(whole[:len(whole)-cut]); len(got) != 24+76+16 {
				t.Fatalf("%v cut %d: kept %d bytes", order, cut, len(got))
			}
		}
		if got := trimPcap(whole); len(got) != len(whole) {
			t.Fatal("complete stream shortened", len(got))
		}
		if got := trimPcap(whole[:30]); len(got) != 24 {
			t.Fatal("header only", len(got))
		}
	}
	if got := trimPcap([]byte("not a capture, left for the magic check")); len(got) != 39 {
		t.Fatal("foreign data rewritten")
	}

	a, fx, mux := toolAgent(t)
	wanDevice := captureWanDevice
	captureWanDevice = func() string { return "pppoe-wan" }
	t.Cleanup(func() { captureWanDevice = wanDevice })
	full := pcapStream(binary.LittleEndian, 100, 200, 300)
	fx.reply = func(context.Context, toolCmd) ([]byte, error) { return full[:len(full)-9], errToolOverflow }
	rr := call(mux, "POST", "/api/v1/tools/capture", `{"template":"wan"}`, agedToken(a, "capture.start", "wan"))
	kept := 24 + 116 + 216
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"capped":true`) || !strings.Contains(rr.Body.String(), fmt.Sprintf(`"bytes":%d`, kept)) {
		t.Fatal(rr.Code, rr.Body.String())
	}
	if _, data, ok := a.toolbox().capture.take(a.toolbox().capture.id); !ok || len(data) != kept {
		t.Fatal("stored capture is not cut at a packet boundary", len(data))
	}
	fx.reply = func(context.Context, toolCmd) ([]byte, error) { return full, nil }
	if rr := call(mux, "POST", "/api/v1/tools/capture", `{"template":"wan"}`, agedToken(a, "capture.start", "wan")); rr.Code != 200 || !strings.Contains(rr.Body.String(), `"capped":false`) {
		t.Fatal(rr.Code, rr.Body.String())
	}
}

func TestCaptureResolvesWanDeviceWhenStarted(t *testing.T) {
	a, fx, mux := toolAgent(t)
	wanDevice := captureWanDevice
	t.Cleanup(func() { captureWanDevice = wanDevice })
	dev := "eth0"
	captureWanDevice = func() string { return dev }
	fx.reply = func(context.Context, toolCmd) ([]byte, error) { return pcapStream(binary.LittleEndian, 10), nil }
	post := func() *httptest.ResponseRecorder {
		return call(mux, "POST", "/api/v1/tools/capture", `{"template":"wan"}`, agedToken(a, "capture.start", "wan"))
	}
	if rr := post(); rr.Code != 200 || fx.calls[0].Args[1] != "eth0" {
		t.Fatal(rr.Code, fx.calls[0].Args)
	}
	dev = "wan.35"
	if rr := post(); rr.Code != 200 || fx.calls[1].Args[1] != "wan.35" {
		t.Fatal("device not looked up again for the next capture", fx.calls[1].Args)
	}
	for _, bad := range []string{"", "eth0; reboot", "-w/etc/passwd x", "averyveryverylongname"} {
		dev = bad
		if rr := post(); rr.Code != http.StatusServiceUnavailable || fx.count() != 2 {
			t.Fatalf("interface %q reached tcpdump: %d", bad, rr.Code)
		}
	}
	// The other templates never ask.
	captureWanDevice = func() string { t.Error("WAN lookup for a LAN template"); return "eth0" }
	if rr := call(mux, "POST", "/api/v1/tools/capture", `{"template":"lan-dns"}`, agedToken(a, "capture.start", "lan-dns")); rr.Code != 200 || fx.calls[2].Args[1] != "br-lan" {
		t.Fatal(rr.Code)
	}
}

func TestHealthSamplerLeavesUnprobedWanEmpty(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	hour := time.Now().UnixMilli() / 3600000
	// Restored from the last run: these are not probes of this process.
	a := &Agent{life: agentLifecycle{cfg: Config{DataDir: dir}, ctx: ctx}, sub: agentSubsystems{traffic: NewTrafficCollector(dir)}, rates: agentRateState{wanHours: []WANHour{{Hour: hour, Samples: 7, Online: 7}}}}
	h := NewHealthHistory(dir, false)
	a.sub.traffic.direct.conntrackSnap.Store(&ConntrackSnapshot{Total: 5, SampledAt: time.Now()}) // without a snapshot the kernel count stays empty
	done := make(chan struct{})
	go func() { defer close(done); (gatewayBridge{a}).healthSampler(h) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.mu.Lock()
		n := len(h.minutes)
		h.mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no first sample")
		}
		time.Sleep(2 * time.Millisecond)
	}
	cancel()
	<-done
	now := time.Now()
	var hit *HealthPoint
	for _, p := range h.Series(now, "1h", nil, nil) {
		if p.Kernel != nil {
			hit = &p
		}
	}
	if hit == nil || hit.Probes != 0 || hit.ProbesOK != 0 || hit.LatencyMs != nil {
		t.Fatalf("a sample taken before the first WAN probe was recorded as an outage: %+v", hit)
	}
	for _, p := range h.Series(now, "1d", nil, nil) {
		if p.Probes != 0 {
			t.Fatalf("hour roll-up counts a probe that never ran: %+v", p)
		}
	}
	// Survives the restart file, and real probe results still count.
	if again := NewHealthHistory(dir, false); len(again.minutes) != 1 || !again.minutes[0].NoWan || again.hours[len(again.hours)-1].NoWan != 1 {
		t.Fatalf("%+v %+v", again.minutes, again.hours)
	}
	h2 := NewHealthHistory(t.TempDir(), false)
	base := time.Now().Truncate(time.Hour)
	h2.record(base, 10, 0, false, 0, false, false)
	h2.record(base.Add(time.Minute), 10, 0, false, 0, false, true)
	h2.record(base.Add(2*time.Minute), 10, 0, false, 8, true, true)
	if hr := h2.hours[len(h2.hours)-1]; hr.Samples != 3 || hr.NoWan != 1 || hr.Online != 1 {
		t.Fatalf("%+v", hr)
	}
	if !a.rates.wanProbeAt.IsZero() {
		t.Fatal("restored hours counted as a fresh probe")
	}
	now = time.Now()
	a.recordWAN(now.UnixMilli(), SystemTelemetry{})
	a.life.workers.Wait()
	if got := (gatewayBridge{a}).healthSample(now); !got.WanAt.Equal(time.UnixMilli(now.UnixMilli())) || got.WanOnline {
		t.Fatal("a completed failed probe was not recorded")
	}
}

func TestToolJobFailureIsNotReportedAsBusy(t *testing.T) {
	prepare := prepareToolJob
	t.Cleanup(func() { prepareToolJob = prepare })
	cmd := toolCmd{Class: "probe", Name: "/bin/sh", Args: []string{"-c", "true"}, Timeout: time.Second, MaxOut: 16}
	prepareToolJob = func(*exec.Cmd, string, bool) (func(), error) {
		return nil, fmt.Errorf("job memory.max: %w", os.ErrPermission)
	}
	if _, err := runToolCmd(context.Background(), cmd); err != errToolUnavailable {
		t.Fatal("a broken cgroup must not look like contention:", err)
	}
	prepareToolJob = func(*exec.Cmd, string, bool) (func(), error) { return nil, fmt.Errorf("slot: %w", sysx.ErrJobBusy) }
	if _, err := runToolCmd(context.Background(), cmd); err != errToolBusy {
		t.Fatal(err)
	}
	// What the real function says when the environment cannot run jobs at all.
	if _, err := sysx.PrepareToolJob(exec.Command("true"), "no-such-class", true); err == nil || errors.Is(err, sysx.ErrJobBusy) {
		t.Fatal("environment fault reported as busy:", err)
	}

	_, nvme := testDrives(t)
	a, fx, mux := toolAgent(t)
	wanDevice := captureWanDevice
	captureWanDevice = func() string { return "pppoe-wan" }
	t.Cleanup(func() { captureWanDevice = wanDevice })
	os.MkdirAll(filepath.Join(nvme, "media"), 0700)
	fx.reply = func(context.Context, toolCmd) ([]byte, error) { return nil, errToolUnavailable }
	if rr := call(mux, "POST", "/api/v1/tools/storage/usage", `{"root":"nvme","path":"/media"}`, ""); rr.Code != http.StatusServiceUnavailable || rr.Header().Get("Retry-After") != "" {
		t.Fatal("scan", rr.Code)
	}
	if rr := call(mux, "POST", "/api/v1/tools/capture", `{"template":"wan"}`, agedToken(a, "capture.start", "wan")); rr.Code != http.StatusServiceUnavailable {
		t.Fatal("capture", rr.Code)
	}
	fx.reply = func(context.Context, toolCmd) ([]byte, error) { return nil, errToolBusy }
	if rr := call(mux, "POST", "/api/v1/tools/storage/usage", `{"root":"nvme","path":"/media"}`, ""); rr.Code != http.StatusTooManyRequests {
		t.Fatal("scan", rr.Code)
	}
}

func TestUsageOfEmptyDirectoryIsZero(t *testing.T) {
	_, nvme := testDrives(t)
	_, fx, mux := toolAgent(t)
	os.MkdirAll(filepath.Join(nvme, "empty"), 0700)
	fx.reply = func(_ context.Context, c toolCmd) ([]byte, error) {
		return []byte("0\t" + c.Args[len(c.Args)-1] + "\n"), nil
	}
	rr := call(mux, "POST", "/api/v1/tools/storage/usage", `{"root":"nvme","path":"/empty"}`, "")
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"totalKb":0`) || !strings.Contains(rr.Body.String(), `"entries":[]`) {
		t.Fatal(rr.Code, rr.Body.String())
	}
	if rr := call(mux, "GET", "/api/v1/tools/storage/usage?root=nvme&path=/empty", "", ""); !strings.Contains(rr.Body.String(), `"cached":true`) {
		t.Fatal("zero result not cached: " + rr.Body.String())
	}
	// No line for the directory at all is still a failed scan.
	fx.reply = func(context.Context, toolCmd) ([]byte, error) { return []byte("du: cannot read\n"), nil }
	if rr := call(mux, "POST", "/api/v1/tools/storage/usage", `{"root":"nvme","path":"/"}`, ""); rr.Code != http.StatusBadGateway {
		t.Fatal(rr.Code)
	}
}

func TestWakeTracerSurvivesSectorCounterWrap(t *testing.T) {
	stat := filepath.Join(t.TempDir(), "stat")
	w := &wakeTracer{statPath: stat, procRoot: t.TempDir(), mount: "/nonexistent"}
	write := func(reads, rsect, writes, wsect uint64) {
		os.WriteFile(stat, []byte(fmt.Sprintf("%d 0 %d 0 %d 0 %d 0 0 0 0", reads, rsect, writes, wsect)), 0600)
	}
	now := time.Now()
	write(100, 5000, 10, 800)
	w.sample(now, "standby")
	// The I/O counts moved on, the sector counters started over.
	write(140, 64, 12, 16)
	if ev := w.sample(now.Add(10*time.Second), "standby"); ev != nil {
		t.Fatalf("wrapped counters produced an event: %+v", ev)
	}
	if w.prev.ReadSectors != 64 || w.prev.WriteSectors != 16 || !w.havePrev {
		t.Fatalf("baseline not rebuilt: %+v", w.prev)
	}
	write(150, 144, 12, 16)
	ev := w.sample(now.Add(20*time.Second), "standby")
	if ev == nil || ev.Reads != 10 || ev.ReadKB != 40 || ev.WriteKB != 0 {
		t.Fatalf("first sample after the new baseline: %+v", ev)
	}
}

func TestRedactMihomoAuthenticationAndCaddyCredentials(t *testing.T) {
	mihomo := "mixed-port: 7890\nauthentication:\n  - \"alice:s3cret-one\"\n  # comment\n  - bob:s3cret-two\nallow-lan: true\nskip-auth-prefixes:\n  - 127.0.0.1/8\nauthentication: [\"carol:s3cret-three\"]\ndns:\n  nameserver:\n    - 223.5.5.5\n"
	caddy := "{\n\tacme_dns cloudflare cf-global-token\n}\nhome.example.com {\n\tbasic_auth /admin/* {\n\t\tdave $2a$14$hashhashhash\n\t\t# note\n\t\terin JDJhJDE0JGhhc2g= c2FsdA==\n\t}\n\ttls {\n\t\tdns cloudflare cf-inline-token\n\t\tdns alidns {\n\t\t\taccess_key_id ali-id\n\t\t\taccess_key_secret ali-secret\n\t\t}\n\t}\n\tbasicauth {\n\t\tfrank oldstylehash\n\t}\n\treverse_proxy 127.0.0.1:8080\n\tencode gzip\n}\n"
	out := string(redactConfig([]byte(mihomo + caddy)))
	for _, leak := range []string{"s3cret", "alice", "bob:", "carol", "cf-global-token", "cf-inline-token", "hashhashhash", "JDJhJDE0", "c2FsdA", "dave", "erin", "frank", "oldstylehash", "ali-id", "ali-secret"} {
		if strings.Contains(out, leak) {
			t.Fatalf("leaked %q in\n%s", leak, out)
		}
	}
	for _, keep := range []string{"mixed-port: 7890", "allow-lan: true", "- 127.0.0.1/8", "- 223.5.5.5", "authentication:\n  - " + redacted, "basic_auth /admin/* {", "\t\t# note", "dns cloudflare " + redacted, "acme_dns cloudflare " + redacted, "dns alidns {", "reverse_proxy 127.0.0.1:8080", "encode gzip", "home.example.com {"} {
		if !strings.Contains(out, keep) {
			t.Fatalf("over-redacted %q in\n%s", keep, out)
		}
	}
	if strings.Count(out, "\n") != strings.Count(mihomo+caddy, "\n") {
		t.Fatal("line count changed: the diff would no longer line up")
	}
}

func TestAuditWriterIsAWorkerThatDrainsOnShutdown(t *testing.T) {
	testDrives(t)
	ctx, cancel := context.WithCancel(context.Background())
	a := &Agent{life: agentLifecycle{cfg: Config{DataDir: t.TempDir()}, ctx: ctx}}
	for i := 0; i < 200; i++ {
		a.recordAudit("operation", "info", fmt.Sprintf("event %d", i), nil)
	}
	l := a.toolbox().audit
	if l.dropped.Load() != 0 {
		t.Fatal("queue overflowed in the test")
	}
	cancel()
	waited := make(chan struct{})
	go func() { a.life.workers.Wait(); close(waited) }()
	select {
	case <-waited:
	case <-time.After(5 * time.Second):
		t.Fatal("audit writer never finished")
	}
	select {
	case <-l.stopped:
	default:
		t.Fatal("workers.Wait returned while the audit writer was still running")
	}
	b, err := os.ReadFile(filepath.Join(l.dir, "audit-"+auditDay(time.Now().UnixMilli())+".jsonl"))
	if err != nil || strings.Count(string(b), "\n") != 200 || len(l.queue) != 0 {
		t.Fatalf("queue not on disk after shutdown: %v, %d lines, %d queued", err, strings.Count(string(b), "\n"), len(l.queue))
	}
	// A zero value agent can still record: nothing to wait for, nothing to crash.
	var bare Agent
	bare.recordAudit("operation", "info", "bare", nil)
}

func TestToolRequestBodiesAreBounded(t *testing.T) {
	_, nvme := testDrives(t)
	a, fx, mux := toolAgent(t)
	wanDevice := captureWanDevice
	captureWanDevice = func() string { return "pppoe-wan" }
	t.Cleanup(func() { captureWanDevice = wanDevice })
	os.MkdirAll(filepath.Join(nvme, "media"), 0700)
	pad := strings.Repeat(" ", 8192)
	for url, body := range map[string]string{
		"/api/v1/tools/confirm":         `{"op":"capture.start",` + pad + `"target":"wan"}`,
		"/api/v1/tools/storage/usage":   `{"root":"nvme",` + pad + `"path":"/media"}`,
		"/api/v1/tools/capture":         `{"template":"wan",` + pad + `"ip":""}`,
		"/api/v1/system/config-restore": `{"id":"20261216-000000-abcdef",` + pad + `"resource":"dhcp"}`,
	} {
		if rr := call(mux, "POST", url, body, agedToken(a, "capture.start", "wan")); rr.Code != http.StatusBadRequest && rr.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s accepted a body over the limit: %d", url, rr.Code)
		}
	}
	if fx.count() != 0 {
		t.Fatal("oversized request reached a command")
	}
	// A snapshot note is optional: an oversized body is ignored, not stored.
	rr := call(mux, "POST", "/api/v1/tools/snapshots", `{`+pad+`"note":"kept"}`, "")
	if strings.Contains(rr.Body.String(), "kept") {
		t.Fatal("note read from beyond the limit: " + rr.Body.String())
	}
	if rr := call(mux, "POST", "/api/v1/tools/confirm", `{"op":"capture.start","target":"wan"}`, ""); rr.Code != 200 {
		t.Fatal("ordinary body refused", rr.Code)
	}
}

func TestConfirmTokenIsBoundToTheRequestAddress(t *testing.T) {
	a, fx, mux := toolAgent(t)
	wanDevice := captureWanDevice
	captureWanDevice = func() string { return "pppoe-wan" }
	t.Cleanup(func() { captureWanDevice = wanDevice })
	fx.reply = func(context.Context, toolCmd) ([]byte, error) { return pcapStream(binary.LittleEndian, 10), nil }
	issue := func(remote string) string {
		req := httptest.NewRequest("POST", "/api/v1/tools/confirm", strings.NewReader(`{"op":"capture.start","target":"wan"}`))
		req.RemoteAddr = remote
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		var res struct{ Token string }
		json.Unmarshal(rr.Body.Bytes(), &res)
		tok := res.Token
		if rr.Code != 200 || len(tok) != 32 {
			t.Fatal(rr.Code, rr.Body.String())
		}
		// Old enough to spend without sleeping.
		c := &a.toolbox().confirm
		c.mu.Lock()
		it := c.items[tok]
		it.issued = it.issued.Add(-time.Second)
		c.items[tok] = it
		c.mu.Unlock()
		return tok
	}
	spend := func(remote, tok string) int {
		req := httptest.NewRequest("POST", "/api/v1/tools/capture", strings.NewReader(`{"template":"wan"}`))
		req.RemoteAddr = remote
		req.Header.Set("X-HL-Confirm", tok)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr.Code
	}
	tok := issue("192.0.2.10:50000")
	if code := spend("192.0.2.66:50001", tok); code != http.StatusPreconditionRequired || fx.count() != 0 {
		t.Fatal("token spent from another address", code)
	}
	if code := spend("192.0.2.10:50002", tok); code != http.StatusPreconditionRequired {
		t.Fatal("a refused token must stay burnt", code)
	}
	if code := spend("192.0.2.10:50003", issue("192.0.2.10:50000")); code != 200 || fx.count() != 1 {
		t.Fatal("same address, another port", code)
	}
}

func TestDiagSourceIPsKeepsAnUnknownAddress(t *testing.T) {
	known := map[string]string{"192.0.2.77": "02:00:00:00:06:01", "fd00::77": "02:00:00:00:06:01", "192.0.2.20": "02:00:00:00:06:02"}
	if ips := diagSourceIPs("", "192.0.2.99", known); len(ips) != 1 || !ips["192.0.2.99"] {
		t.Fatalf("address without a known device dropped from the filter: %v", ips)
	}
	if ips := diagSourceIPs("", "::ffff:192.0.2.99", known); !ips["192.0.2.99"] {
		t.Fatalf("not canonical: %v", ips)
	}
	if ips := diagSourceIPs("02:00:00:00:06:01", "192.0.2.77", known); len(ips) != 2 || !ips["192.0.2.77"] || !ips["fd00::77"] {
		t.Fatalf("device addresses: %v", ips)
	}
	if ips := diagSourceIPs("", "", known); len(ips) != 0 {
		t.Fatal(ips)
	}
	if ips := diagSourceIPs("", "not an address", known); len(ips) != 0 {
		t.Fatal(ips)
	}
	// End to end: only the asked address's connections are counted.
	var list mihomoConnList
	list.Connections = make([]struct {
		Metadata struct {
			SourceIP        string `json:"sourceIP"`
			Host            string `json:"host"`
			DestinationIP   string `json:"destinationIP"`
			DestinationPort string `json:"destinationPort"`
			SniffHost       string `json:"sniffHost"`
		} `json:"metadata"`
		Upload      int64    `json:"upload"`
		Download    int64    `json:"download"`
		Chains      []string `json:"chains"`
		Rule        string   `json:"rule"`
		RulePayload string   `json:"rulePayload"`
	}, 3)
	list.Connections[0].Metadata.SourceIP = "192.0.2.99"
	list.Connections[1].Metadata.SourceIP = "192.0.2.20"
	list.Connections[2].Metadata.SourceIP = "192.0.2.99"
	if got, total := matchDiagConns(&list, "", diagSourceIPs("", "192.0.2.99", known)); total != 2 || len(got) != 2 {
		t.Fatal(total, len(got))
	}
}

// Home names under .lan are the common case for a local rewrite; only the
// console, the router and mDNS names stay protected.
func TestRewriteAllowsLanNames(t *testing.T) {
	installTestSite(t)
	for domain, want := range map[string]bool{"nas.lan": false, "pve.lan": false, "console.example": true, "x.homeassistant.local": true, "printer.local": true} {
		if got := rewriteProtected(domain, nil); got != want {
			t.Errorf("%s protected=%v", domain, got)
		}
	}
}
