package gateway

import (
	"strings"
	"testing"
)

const (
	testDiagKid      = "02:00:00:00:06:01"
	testDiagOperator = "02:00:00:00:06:02"
)

const dnsLogSample = `Dec 15 23:26:01 dnsmasq[1]: 5970 192.0.2.20/1111 query[A] blocked.example from 192.0.2.20
Dec 15 23:26:01 dnsmasq[1]: 5970 192.0.2.20/1111 config blocked.example is NXDOMAIN
Dec 15 23:26:05 dnsmasq[1]: 5973 192.0.2.77/26805 query[A] video.example.com from 192.0.2.77
Dec 15 23:26:05 dnsmasq[1]: 5973 192.0.2.77/26805 forwarded video.example.com to 198.51.100.46
Dec 15 23:26:05 dnsmasq[1]: 5973 192.0.2.77/26805 reply video.example.com is 203.0.113.1
Dec 15 23:26:14 dnsmasq[1]: 5974 192.0.2.77/62831 query[A] video.example.com from 192.0.2.77
Dec 15 23:26:14 dnsmasq[1]: 5974 192.0.2.77/62831 cached video.example.com is 198.18.0.42
Dec 15 23:26:15 dnsmasq[1]: 5975 192.0.2.20/62832 query[AAAA] other.example.com from 192.0.2.20
Dec 15 23:26:15 dnsmasq[1]: 5975 192.0.2.20/62832 reply other.example.com is 2001:db8::1
Dec 15 23:26:16 dnsmasq[1]: 5976 192.0.2.20/62833 query[A] silent.example.com from 192.0.2.20
truncated line without structure video.example.com
Dec 15 23:26:20 dnsmasq[1]: 5977 FD00:0:0:0:0:0:0:77/40001 query[AAAA] v6.example.com from fd00::77
Dec 15 23:26:20 dnsmasq[1]: 5977 FD00:0:0:0:0:0:0:77/40001 reply v6.example.com is 2001:db8::9
`

func TestParseDnsmasqTail(t *testing.T) {
	kid := map[string]bool{"192.0.2.77": true, "fd00::77": true}
	d := ParseDnsmasqTail([]byte(dnsLogSample), "Video.Example.com", kid)
	if d.Queries != 2 || !d.FakeIP || len(d.Answers) != 1 || d.Answers[0] != "198.18.0.42" || d.LastAt != "Dec 15 23:26:14" || d.OtherOnly {
		t.Fatalf("%+v", d)
	}
	if d = ParseDnsmasqTail([]byte(dnsLogSample), "blocked.example", nil); !d.NXDomain || d.Queries != 1 {
		t.Fatalf("%+v", d)
	}
	if d = ParseDnsmasqTail([]byte(dnsLogSample), "other.example.com", kid); !d.OtherOnly || d.Queries != 1 || d.Answers[0] != "2001:db8::1" {
		t.Fatalf("%+v", d)
	}
	if d = ParseDnsmasqTail([]byte(dnsLogSample), "silent.example.com", nil); d.Queries != 1 || len(d.Answers) != 0 {
		t.Fatalf("%+v", d)
	}
	if d = ParseDnsmasqTail([]byte(dnsLogSample), "example.com", nil); d.Queries != 0 {
		t.Fatal("suffix must not match as the queried name")
	}
	// A lookup the device made over IPv6 is its own, whatever form the log uses.
	if d = ParseDnsmasqTail([]byte(dnsLogSample), "v6.example.com", kid); d.OtherOnly || d.Queries != 1 || len(d.Answers) != 1 {
		t.Fatalf("IPv6 lookup not attributed to the device: %+v", d)
	}
	if d = ParseDnsmasqTail([]byte(dnsLogSample), "v6.example.com", map[string]bool{"192.0.2.77": true}); !d.OtherOnly {
		t.Fatalf("IPv4 alone must miss the IPv6 lookup, which is the reported defect: %+v", d)
	}
	// A named device with no known address owns no lookup.
	if d = ParseDnsmasqTail([]byte(dnsLogSample), "blocked.example", map[string]bool{}); !d.OtherOnly || !d.NXDomain {
		t.Fatalf("%+v", d)
	}
}

func TestDiagSourceIPsCoverEveryAddress(t *testing.T) {
	ips := DiagSourceIPs(testDiagKid, "", map[string]string{"192.0.2.77": testDiagKid, "FD00:0:0:0:0:0:0:77": strings.ToLower(testDiagKid), "192.0.2.20": testDiagOperator}, "192.0.2.78", "192.0.2.20", "")
	for _, want := range []string{"192.0.2.77", "192.0.2.78", "fd00::77"} {
		if !ips[want] {
			t.Errorf("missing %s in %v", want, ips)
		}
	}
	if len(ips) != 3 {
		t.Fatalf("%v", ips)
	}
	if ips = DiagSourceIPs("", "192.0.2.9", nil); len(ips) != 1 || !ips["192.0.2.9"] {
		t.Fatalf("%v", ips)
	}
}

// Another device's failed lookup must not become the target's fault.
func TestDiagnoseOtherDeviceDNSIsOnlySupporting(t *testing.T) {
	base := DiagFacts{Domain: "blocked.example", HasDevice: true, Online: true, Name: "Room-A TV", MAC: testDiagKid, IP: "192.0.2.77",
		WanKnown: true, WanOnline: true, MihomoOnline: true}
	for name, dns := range map[string]DiagDNS{
		"nxdomain": {Available: true, OtherOnly: true, Queries: 1, LastAt: "Dec 15 23:26:01", NXDomain: true},
		"blocked":  {Available: true, OtherOnly: true, Queries: 1, LastAt: "Dec 15 23:26:01", Blocked: true},
		"silent":   {Available: true, OtherOnly: true, Queries: 1, LastAt: "Dec 15 23:26:01"},
	} {
		f := base
		f.DNS = dns
		r := Diagnose(f)
		if r.Level != "none" || !strings.Contains(r.Conclusion, "近期没有访问") {
			t.Errorf("%s: other device's lookup decided the verdict: %s %q", name, r.Level, r.Conclusion)
		}
		step := r.Steps[0]
		if step.ID != "dns" || step.Status != "none" || !strings.Contains(step.Summary, "Room-A TV近期没有查询") {
			t.Errorf("%s: dns step %+v", name, step)
		}
		if !strings.Contains(strings.Join(step.Evidence, "|"), "其他设备查询 1 次") {
			t.Errorf("%s: supporting evidence dropped: %v", name, step.Evidence)
		}
	}
	// With live connections of its own the device is fine, whatever others saw.
	f := base
	f.DNS = DiagDNS{Available: true, OtherOnly: true, Queries: 1, NXDomain: true}
	f.Conns, f.ConnTotal = []DiagConn{{Host: "blocked.example", Chain: []string{"DIRECT"}}}, 1
	if r := Diagnose(f); r.Level != "ok" {
		t.Fatalf("%s %q", r.Level, r.Conclusion)
	}
	// The same result from the device itself still decides.
	f = base
	f.DNS = DiagDNS{Available: true, Queries: 1, NXDomain: true}
	if r := Diagnose(f); r.Level != "bad" || !strings.Contains(r.Conclusion, "域名不存在") {
		t.Fatalf("%s %q", r.Level, r.Conclusion)
	}
}

func TestDiagnoseVerdicts(t *testing.T) {
	ok := DiagFacts{Domain: "video.example.com", HasDevice: true, Online: true, Name: "Room-A TV", MAC: testDiagKid, IP: "192.0.2.77",
		WanKnown: true, WanOnline: true, MihomoOnline: true, DNS: DiagDNS{Available: true, Queries: 2, Answers: []string{"198.18.0.42"}, FakeIP: true},
		Conns: []DiagConn{{Host: "video.example.com", Rule: "RuleSet", Payload: "stream", Chain: []string{"US-01", "Proxy"}, Up: 2048, Down: 5 << 20}}, ConnTotal: 1,
		Node: DiagNode{Name: "US-01", Known: true, DelayMs: 180}}
	r := Diagnose(ok)
	if r.Level != "ok" || !strings.Contains(r.Conclusion, "US-01 ← Proxy") || len(r.Steps) != 4 {
		t.Fatalf("%+v", r)
	}
	if ids := r.Steps[0].ID + r.Steps[1].ID + r.Steps[2].ID + r.Steps[3].ID; ids != "dnsproxycontrolegress" {
		t.Fatal("chain order", ids)
	}
	if !strings.Contains(strings.Join(r.Steps[1].Evidence, ""), "RuleSet(stream)") || !strings.Contains(strings.Join(r.Steps[1].Evidence, ""), "5.0 MB") {
		t.Fatal(r.Steps[1].Evidence)
	}
	cases := []struct {
		name  string
		edit  func(*DiagFacts)
		level string
		want  string
	}{
		{"paused", func(f *DiagFacts) { f.Ctl = ctlModePause }, "bad", "Room-A TV已被暂停上网"},
		{"lan only", func(f *DiagFacts) { f.Ctl = ctlModeLAN }, "bad", "仅留内网"},
		{"emergency lifts", func(f *DiagFacts) { f.Ctl, f.EmergencySec = ctlModePause, 1200 }, "ok", "链路正常"},
		{"wan", func(f *DiagFacts) { f.WanOnline = false }, "bad", "WAN 离线"},
		{"nxdomain", func(f *DiagFacts) { f.DNS = DiagDNS{Available: true, Queries: 1, NXDomain: true} }, "bad", "域名不存在"},
		{"core", func(f *DiagFacts) { f.MihomoOnline, f.Conns = false, nil }, "bad", "代理内核未响应"},
		{"reject", func(f *DiagFacts) { f.Conns[0].Chain = []string{"REJECT"}; f.Node = DiagNode{} }, "bad", "被代理规则拒绝"},
		{"node", func(f *DiagFacts) { f.Node.DelayMs = 0 }, "bad", "出口节点 US-01 不可用"},
		{"offline", func(f *DiagFacts) { f.Online = false; f.Conns = nil; f.Node = DiagNode{} }, "warn", "当前离线"},
		{"no record", func(f *DiagFacts) { f.DNS = DiagDNS{Available: true}; f.Conns = nil; f.Node = DiagNode{} }, "none", "近期没有访问"},
	}
	for _, tc := range cases {
		f := ok
		f.Conns = append([]DiagConn{}, ok.Conns...)
		tc.edit(&f)
		if r := Diagnose(f); r.Level != tc.level || !strings.Contains(r.Conclusion, tc.want) {
			t.Errorf("%s: %s %q", tc.name, r.Level, r.Conclusion)
		}
	}
	// A domain-only question has no device step and must not report limits.
	if r := Diagnose(DiagFacts{Domain: "a.example.com", MihomoOnline: true, DNS: DiagDNS{Available: true}}); len(r.Steps) != 3 || r.Steps[2].Summary != "—" {
		t.Fatalf("%+v", r)
	}
}

func TestMatchDiagConns(t *testing.T) {
	var list MihomoConnList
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
	}, 10)
	for i := range list.Connections {
		c := &list.Connections[i]
		c.Metadata.SourceIP, c.Metadata.Host = "192.0.2.77", "cdn.video.example.com"
		if i == 0 {
			c.Metadata.SourceIP = "192.0.2.20"
		}
		if i == 1 {
			c.Metadata.Host = "notvideo.example.org"
		}
	}
	if _, n := MatchDiagConns(&list, "video.example.com", DiagSourceIPs(testDiagKid, "", nil)); n != 0 {
		t.Fatal("a device without addresses matched another device's connections")
	}
	if _, n := MatchDiagConns(&list, "video.example.com", DiagSourceIPs("", "", nil)); n != 9 {
		t.Fatal("a domain-only search must still see every source")
	}
	got, total := MatchDiagConns(&list, "video.example.com", map[string]bool{"192.0.2.77": true})
	if total != 8 || len(got) != diagMaxConns {
		t.Fatal(total, len(got))
	}
}
