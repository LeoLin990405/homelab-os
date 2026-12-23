package policy

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

const (
	tGateway  = "02:00:00:00:00:FE"
	tOperator = "02:00:00:00:02:50"
	tKid      = "02:00:00:00:02:01"
	tCamera   = "02:00:00:00:02:03"
	tTV       = "02:00:00:00:02:05"
)

var ctlHead = "table inet homelab_ctl\ndelete table inet homelab_ctl\n"

func testSiteConfig() *config.SiteConfig {
	s := &config.SiteConfig{
		HostName:   "Lab-Gateway",
		GatewayIP:  "192.0.2.1",
		LANSubnet:  "192.0.2.0/24",
		RescuePort: 4443,
		InfraMACs:  []string{"02:00:00:00:01:01", "02:00:00:00:01:02", "02:00:00:00:01:03"},
		InfraMACMasks: [][2]string{
			{"00:ff:ff:ff:ff:00", "00:00:aa:bb:cc:00"},
			{"00:ff:ff:ff:ff:00", "00:00:dd:ee:ff:00"},
		},
	}
	s.Normalize()
	return s
}

func testTopology() Topology {
	site := testSiteConfig()
	return Topology{
		LAN: "br-lan", Escape: "eth5", MgmtPorts: []int{80, 443, 4180, 4443},
		Immune:      []string{tGateway, "02:00:00:00:01:01"},
		ImmuneMasks: site.InfraMACMasks,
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

// fakeKernel models the one table: a load replaces it atomically or changes
// nothing, a removal of an absent table fails, and a listing tells the truth.
type fakeKernel struct {
	mu         sync.Mutex
	scripts    []string // loads the kernel accepted
	table      bool
	deletes    int
	flushed    []string
	woken      []string
	fail       bool                // loads are refused
	failDelete bool                // removals fail and the table stays
	failList   bool                // listings fail
	onLoad     func(script string) // runs before a load takes effect, outside the lock
}

func (k *fakeKernel) set(fn func(*fakeKernel)) {
	k.mu.Lock()
	defer k.mu.Unlock()
	fn(k)
}

func (k *fakeKernel) runner() *Runner {
	return &Runner{
		NFT: func(_ context.Context, stdin string, args ...string) ([]byte, error) {
			if args[0] == "-f" {
				k.mu.Lock()
				hook := k.onLoad
				k.mu.Unlock()
				if hook != nil {
					hook(stdin)
				}
			}
			k.mu.Lock()
			defer k.mu.Unlock()
			switch args[0] {
			case "-f":
				if k.fail {
					return []byte("syntax error"), errors.New("exit 1")
				}
				k.scripts = append(k.scripts, stdin)
				k.table = stdin != ctlHead
				return nil, nil
			case "delete":
				k.deletes++
				if k.failDelete || !k.table {
					return []byte("Error: Could not process rule"), errors.New("exit 1")
				}
				k.table = false
				return nil, nil
			case "list":
				if k.failList {
					return nil, errors.New("exit 1")
				}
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
				out := "table inet fw4\ntable inet homelab_ctl_other\n"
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
func (k *fakeKernel) present() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.table
}

type testClock struct{ ns atomic.Int64 }

func (c *testClock) now() time.Duration       { return time.Duration(c.ns.Load()) }
func (c *testClock) add(d time.Duration)      { c.ns.Add(int64(d)) }
func newTestClock(d time.Duration) *testClock { c := &testClock{}; c.ns.Store(int64(d)); return c }

type auditSink struct {
	mu        sync.Mutex
	summaries []string
}

func (s *auditSink) record(_, _, summary string, _ map[string]string) {
	s.mu.Lock()
	s.summaries = append(s.summaries, summary)
	s.mu.Unlock()
}

func (s *auditSink) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.summaries, "\n")
}

func testControl(t *testing.T, armed bool) (*ControlPlane, *fakeKernel, *testClock, *auditSink) {
	t.Helper()
	dir := t.TempDir()
	up := newTestClock(100 * time.Second)
	k := &fakeKernel{}
	aud := &auditSink{}
	var clientMu sync.Mutex
	aliases := map[string]string{}
	ipToName := map[string]string{}
	macToIPv4 := map[string]string{tKid: "192.0.2.77"}
	ipToMac := map[string]string{"192.0.2.50": tOperator, "192.0.2.77": tKid, "fd00::77": tKid}
	c := NewControlPlane(ControlDeps{
		DeviceBookPath: filepath.Join(dir, "control-devices.json"),
		StatePath:      filepath.Join(dir, "ctl.json"),
		ArmedPath:      filepath.Join(dir, "armed"),
		Boot:           "boot-1",
		Uptime:         up.now,
		TopologyFn:     testTopology,
		Runner:         k.runner(),
		Site:           testSiteConfig,
		RecordAudit:    aud.record,
		Clients:        ClientMapRefs{Mu: &clientMu, Aliases: &aliases, IPToName: &ipToName, IPToMAC: &ipToMac, MACToIPv4: &macToIPv4},
	})
	if armed {
		if err := os.WriteFile(c.armedPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return c, k, up, aud
}

func reloadControl(c *ControlPlane, boot string) (*ControlPlane, *fakeKernel) {
	k := &fakeKernel{}
	deps := c.deps
	deps.Boot = boot
	deps.Runner = k.runner()
	n := NewControlPlane(deps)
	n.Devices = c.Devices
	n.Load()
	n.Restore()
	return n, k
}

func TestCtlScriptIdleAddsNothing(t *testing.T) {
	if got := BuildCtlScript(testTopology(), Ruleset{OperatorMAC: tOperator, OperatorIP: "192.0.2.50"}); got != ctlHead {
		t.Fatalf("idle policy must only remove the table:\n%s", got)
	}
	if got := BuildCtlScript(testTopology(), Ruleset{Paused: []Elem{{MAC: tGateway, Permanent: true}}}); got != ctlHead {
		t.Fatalf("immune-only policy rendered rules:\n%s", got)
	}
}

func TestCtlScriptRestrictions(t *testing.T) {
	rs := Ruleset{
		Paused: []Elem{{MAC: tKid, Timeout: 900}, {MAC: tGateway, Permanent: true}, {MAC: tOperator, Permanent: true},
			{MAC: "02:00:aa:bb:cc:9c", Permanent: true}, {MAC: "02:00:00:00:01:01", Permanent: true}},
		LANOnly:     []Elem{{MAC: tCamera, Permanent: true}},
		Emergency:   []Elem{{MAC: tCamera, Timeout: 3600}},
		OperatorMAC: tOperator, OperatorIP: "2001:db8:abcd:1234::50",
	}
	s := BuildCtlScript(testTopology(), rs)
	if !strings.HasPrefix(s, ctlHead+"table inet homelab_ctl {") {
		t.Fatal("replacement must be one transaction")
	}
	for _, want := range []string{
		"type filter hook prerouting priority mangle - 10; policy accept;",
		"type filter hook forward priority filter - 10; policy accept;",
		"type filter hook input priority filter - 10; policy accept;",
		`iifname "eth5" return`,
		`iifname != "br-lan" return`,
		"udp dport { 67, 68, 546, 547 } return",
		"meta l4proto { tcp, udp } th dport 53 return",
		"nd-router-solicit, nd-router-advert, nd-neighbor-solicit, nd-neighbor-advert, nd-redirect",
		"fib daddr type { local, broadcast, anycast, multicast } return",
		"meta l4proto { tcp, udp } th dport { 80, 443, 4180, 4443 } jump mgmt",
		"ether saddr @guard counter reject",
		"ether saddr & 00:ff:ff:ff:ff:00 == 00:00:aa:bb:cc:00 return",
		"02:00:00:00:02:01 timeout 900s",
		"02:00:00:00:02:03 timeout 3600s",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, chain := range []string{"chain prerouting", "chain forward", "chain input"} {
		body := s[strings.Index(s, chain):]
		lines := strings.Split(body, "\n")
		if strings.TrimSpace(lines[2]) != `iifname "eth5" return` {
			t.Errorf("%s: escape port is not the first rule", chain)
		}
	}
	restricted := s[strings.Index(s, "chain restricted"):]
	if strings.Index(restricted, "@immune return") > strings.Index(restricted, "drop") || strings.Index(restricted, "dport 53") > strings.Index(restricted, "drop") {
		t.Error("exemptions must precede the drop")
	}
	for _, set := range []string{"paused", "lanonly", "guard", "emergency"} {
		body := s[strings.Index(s, "set "+set+" {"):]
		body = body[:strings.Index(body, "}\n")+1]
		for _, mac := range []string{tGateway, tOperator, "02:00:aa:bb:cc:9c", "02:00:00:00:01:01"} {
			if strings.Contains(body, strings.ToLower(mac)) {
				t.Errorf("%s contains protected %s", set, mac)
			}
		}
	}
	if regexp.MustCompile(`(?i)\b[23][0-9a-f]{3}:`).MatchString(s) || strings.Contains(s, "2001:db8") {
		t.Errorf("global IPv6 literal in rules:\n%s", s)
	}
	if strings.Contains(BuildCtlScript(testTopology(), Ruleset{Paused: []Elem{{MAC: tKid, Permanent: true}}, OperatorIP: "203.0.113.1"}), "203.0.113") {
		t.Error("public IPv4 literal")
	}
	for _, ip := range []string{"fd00::5", "192.0.2.50"} {
		if got := BuildCtlScript(testTopology(), Ruleset{Paused: []Elem{{MAC: tKid, Permanent: true}}, OperatorIP: ip}); strings.Contains(got, "ip saddr") || strings.Contains(got, "ip6 saddr") {
			t.Errorf("source address exemption for %s:\n%s", ip, got)
		}
	}
}

func TestCtlImmuneAndRandomMAC(t *testing.T) {
	topo := testTopology()
	for mac, want := range map[string]bool{tGateway: true, "02:00:00:00:01:01": true, "02:00:AA:BB:CC:01": true, "02:00:dd:ee:ff:02": true,
		"ff:ff:ff:ff:ff:ff": true, "01:00:5e:00:00:fb": true, "00:00:00:00:00:00": true, "bogus": true, tKid: false} {
		if topo.IsImmune(mac) != want {
			t.Errorf("IsImmune(%s) != %v", mac, want)
		}
	}
	if !IsRandomMAC("02:00:00:00:02:50") || IsRandomMAC("00:00:5e:00:53:01") || IsRandomMAC("33:33:00:00:00:01") {
		t.Error("locally administered detection")
	}
}

func TestCtlLifecycle(t *testing.T) {
	c, k, up, _ := testControl(t, false)
	ctx := context.Background()
	op := Operator{IP: "192.0.2.50", MAC: tOperator}
	if err := c.Restrict(ctx, op, tKid, ModePause, 900); !errors.Is(err, ErrDisarmed) || k.loads() != 0 {
		t.Fatal("unverified policy writes must stay closed", err)
	}
	if err := os.WriteFile(c.armedPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, mac := range []string{tGateway, tOperator, "02:00:dd:ee:ff:01"} {
		if err := c.Restrict(ctx, op, mac, ModePause, 0); !errors.Is(err, ErrImmune) {
			t.Fatalf("%s: %v", mac, err)
		}
	}
	if k.loads() != 0 {
		t.Fatal("refused requests reached the kernel")
	}
	if err := c.Restrict(ctx, op, tKid, ModePause, 900); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(k.last(), "02:00:00:00:02:01 timeout 900s") || !strings.Contains(k.last(), "02:00:00:00:02:50") {
		t.Fatalf("timed pause or operator exemption missing:\n%s", k.last())
	}
	if len(k.flushed) != 2 {
		t.Fatalf("IPv4 and IPv6 conntrack entries must both be cleared: %v", k.flushed)
	}
	if err := c.Restrict(ctx, op, tCamera, ModeLAN, 0); err != nil {
		t.Fatal(err)
	}
	up.add(300 * time.Second)
	if err := c.Emergency(ctx, op, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(k.last(), "02:00:00:00:02:01 timeout 600s") || !strings.Contains(k.last(), "02:00:00:00:02:03 timeout 3600s") {
		t.Fatalf("emergency reload:\n%s", k.last())
	}
	st := c.Status(op)
	if len(st.Devices) != 2 || st.Devices[0].RemainingSec != 600 || st.Devices[1].EmergencySec != 3600 || st.Devices[0].IP != "192.0.2.77" {
		t.Fatalf("%+v", st.Devices)
	}
	if saved, err := c.Clear(ctx); err != nil || !saved {
		t.Fatal(saved, err)
	}
	s := k.last()
	if strings.Contains(s, "hook prerouting") || strings.Contains(s, "hook forward") || strings.Contains(s, "set paused") {
		t.Fatalf("business rules survived the kill switch:\n%s", s)
	}
	if !strings.Contains(s, "hook input") || !strings.Contains(s, "02:00:00:00:02:01, 02:00:00:00:02:03") {
		t.Fatalf("management protection lost:\n%s", s)
	}
	if st = c.Status(op); len(st.Devices) != 2 || st.Devices[0].Mode != "guard" {
		t.Fatalf("%+v", st.Devices)
	}
	for _, mac := range []string{tKid, tCamera} {
		if err := c.Release(ctx, op, mac); err != nil {
			t.Fatal(err)
		}
	}
	if k.last() != ctlHead {
		t.Fatalf("released gateway still carries rules:\n%s", k.last())
	}
}

func TestCtlExpiryRemovesChains(t *testing.T) {
	c, k, up, aud := testControl(t, true)
	ctx := context.Background()
	if err := c.Restrict(ctx, Operator{IP: "127.0.0.1"}, tKid, ModePause, 900); err != nil {
		t.Fatal(err)
	}
	c.Mu.Lock()
	armedTimer := c.timer != nil
	c.Mu.Unlock()
	up.add(901 * time.Second)
	c.Expire()
	if !armedTimer || k.last() != ctlHead || k.present() || len(c.Status(Operator{}).Devices) != 0 {
		t.Fatalf("expired pause must leave no rules: timer=%v\n%s", armedTimer, k.last())
	}
	if !strings.Contains(aud.text(), "限时设备限制到期自动解除") {
		t.Fatal("expiry not audited")
	}
}

func TestCtlLoadFailureFailsOpen(t *testing.T) {
	c, k, _, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tCamera, ModeLAN, 0); err != nil {
		t.Fatal(err)
	}
	k.set(func(k *fakeKernel) { k.fail = true })
	err := c.Restrict(ctx, op, tKid, ModePause, 0)
	if err == nil || !strings.Contains(err.Error(), "已放行全部设备") {
		t.Fatal("expected a confirmed fail-open", err)
	}
	if k.deletes < 1 || k.present() {
		t.Fatal("failed load must delete the table")
	}
	if st := c.Status(op); len(st.Devices) != 1 || st.Devices[0].MAC != tCamera || !strings.Contains(st.Error, "设备未受限") {
		t.Fatalf("state must revert and report: %+v", st)
	}
	k.set(func(k *fakeKernel) { k.fail = false })
	if err := c.Restrict(ctx, op, tKid, ModePause, 0); err != nil || c.Status(op).Error != "" || !strings.Contains(k.last(), "set lanonly") {
		t.Fatal("recovery", err, c.Status(op).Error)
	}
}

func TestCtlPersistence(t *testing.T) {
	c, _, _, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if c.Restrict(ctx, op, tKid, ModePause, 900) != nil || c.Restrict(ctx, op, tCamera, ModeLAN, 0) != nil {
		t.Fatal("setup")
	}
	if fi, err := os.Stat(c.path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatal("state file", err)
	}
	same, k := reloadControl(c, "boot-1")
	if len(same.St.Entries) != 2 || !strings.Contains(k.last(), "timeout 900s") {
		t.Fatal("agent restart must keep both entries")
	}
	next, k := reloadControl(c, "boot-2")
	if len(next.St.Entries) != 1 || next.St.Entries[0].MAC != tCamera || strings.Contains(k.last(), "02:00:00:00:02:01") || !strings.Contains(k.last(), "set lanonly") {
		t.Fatalf("reboot must restore only the permanent entry:\n%s", k.last())
	}
}

func TestCtlTickets(t *testing.T) {
	c, _, _, _ := testControl(t, true)
	ip := "192.0.2.50"
	tk, _ := c.Issue(ModePause, tKid+"|15m", ip)
	if c.Redeem(tk, ModePause, tKid+"|forever", ip) == nil {
		t.Fatal("ticket accepted for other parameters")
	}
	if c.Redeem(tk, ModePause, tKid+"|15m", ip) == nil {
		t.Fatal("a failed attempt must spend the ticket")
	}
	tk, _ = c.Issue(ModePause, tKid+"|15m", ip)
	if c.Redeem(tk, ModePause, tKid+"|15m", "192.0.2.51") == nil {
		t.Fatal("ticket accepted from another address")
	}
	tk, _ = c.Issue(ModePause, tKid+"|15m", ip)
	if c.Redeem(tk, ModePause, tKid+"|15m", ip) != nil || c.Redeem(tk, ModePause, tKid+"|15m", ip) == nil {
		t.Fatal("ticket must work exactly once")
	}
	tk, _ = c.Issue("clear", "", ip)
	c.Mu.Lock()
	if tr, ok := c.tickets[tk]; ok {
		tr.exp = time.Now().Add(-time.Minute)
		c.tickets[tk] = tr
	}
	c.Mu.Unlock()
	if c.Redeem(tk, "clear", "", ip) == nil {
		t.Fatal("expired ticket accepted")
	}
	for i := 0; i < 3*MaxTicket; i++ {
		_, _ = c.Issue("clear", "", ip)
	}
	if len(c.tickets) > MaxTicket {
		t.Fatal("ticket store is unbounded")
	}
}

func TestDeviceBookCorruptAndOversizedLockout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "control-devices.json")
	if err := os.WriteFile(path, []byte(`{"roles":{"02:00:00:00:00:01":"iot"},bad`), 0o644); err != nil {
		t.Fatal(err)
	}
	book := NewDeviceBookAt(path)
	if !book.Corrupt() {
		t.Fatal("expected corrupt lockout")
	}
	if err := book.SetRole("02:00:00:00:00:02", "iot"); err == nil {
		t.Fatal("expected SetRole to fail while corrupt")
	}
	dir2 := t.TempDir()
	path2 := filepath.Join(dir2, "control-devices.json")
	if err := os.WriteFile(path2, bytes.Repeat([]byte(" "), DevicesMaxSize+16), 0o644); err != nil {
		t.Fatal(err)
	}
	if !NewDeviceBookAt(path2).Corrupt() {
		t.Fatal("expected oversized lockout")
	}
}
