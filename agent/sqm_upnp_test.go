package main

import (
	"context"
	"strings"
	"testing"
)

// Captured read-only from the gateway: `uci show sqm`.
const sqmShowOff = `sqm.eth1=queue
sqm.eth1.enabled='0'
sqm.eth1.interface='pppoe-wan'
sqm.eth1.download='950000'
sqm.eth1.upload='45000'
sqm.eth1.qdisc='cake'
sqm.eth1.script='piece_of_cake.qos'
`

func TestSQMThreeStates(t *testing.T) {
	st := parseSQMMode(sqmShowOff, "pppoe-wan")
	if st.Mode != sqmOff || st.Section != "eth1" || st.DownKbps != 950000 || st.UpKbps != 45000 {
		t.Fatalf("%+v", st)
	}
	on := strings.Replace(sqmShowOff, "enabled='0'", "enabled='1'", 1)
	if st = parseSQMMode(on, "pppoe-wan"); st.Mode != sqmBoth {
		t.Fatal(st.Mode)
	}
	// download=0 is a real setting, not a missing value.
	if st = parseSQMMode(strings.Replace(on, "download='950000'", "download='0'", 1), "pppoe-wan"); st.Mode != sqmUpload || st.DownKbps != 0 {
		t.Fatalf("%+v", st)
	}
	ops, err := sqmOps("eth1", "pppoe-wan", sqmUpload, 950000, 45000)
	if err != nil {
		t.Fatal(err)
	}
	flat := ""
	for _, op := range ops {
		if len(op) != 2 || op[0] != "set" || !strings.HasPrefix(op[1], "sqm.eth1") {
			t.Fatal("only private UCI edits of the sqm section", op)
		}
		flat += op[1] + "\n"
	}
	for _, want := range []string{"sqm.eth1.download=0\n", "sqm.eth1.upload=45000\n", "sqm.eth1.enabled=1\n", "sqm.eth1.qdisc=cake\n", "sqm.eth1.script=piece_of_cake.qos\n"} {
		if !strings.Contains(flat, want) {
			t.Errorf("missing %q", want)
		}
	}
	if ops, _ = sqmOps("eth1", "pppoe-wan", sqmOff, 0, 0); len(ops) != 2 || ops[1][1] != "sqm.eth1.enabled=0" {
		t.Fatal("off keeps the saved rates", ops)
	}
	for _, bad := range [][3]any{{sqmUpload, 0, 500}, {sqmBoth, 0, 45000}, {sqmBoth, 950000, 20000000}, {"turbo", 1000, 1000}} {
		if _, err := sqmOps("eth1", "pppoe-wan", bad[0].(string), bad[1].(int), bad[2].(int)); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

func TestParseTCQdisc(t *testing.T) {
	cake := `[{"kind":"cake","handle":"8005:","root":true,"refcnt":2,"options":{"bandwidth":5625000,"diffserv":"besteffort"},
	 "bytes":123456,"packets":900,"drops":7,"overlimits":40,"requeues":0,"backlog":3028,"qlen":2,
	 "tins":[{"sent_bytes":1,"drops":7,"ecn_mark":3},{"ecn_mark":2}]}]`
	q, ok := parseTCQdisc([]byte(cake), "pppoe-wan", "up")
	if !ok || q.Kind != "cake" || q.BandwidthKbps != 45000 || q.Drops != 7 || q.EcnMarks != 5 || q.BacklogBytes != 3028 || q.BacklogPkts != 2 || q.Overlimits != 40 {
		t.Fatalf("%+v", q)
	}
	// Captured read-only from the gateway with SQM off: mq root, no shaper.
	idle := `[{"kind":"mq","handle":"0:","root":true,"options":{},"bytes":0,"packets":0,"drops":0,"overlimits":0,"requeues":0,"backlog":0,"qlen":0},
	 {"kind":"fq_codel","handle":"0:","parent":":4","options":{"limit":10240},"bytes":0,"packets":0,"drops":0,"overlimits":0,"requeues":0,"backlog":0,"qlen":0,"ecn_mark":0}]`
	if _, ok = parseTCQdisc([]byte(idle), "eth2", "up"); ok {
		t.Fatal("no shaper must not be reported as one")
	}
	if _, ok = parseTCQdisc([]byte("Cannot find device"), "x", "up"); ok {
		t.Fatal("garbage")
	}
	if regexpIface("pppoe-wan; reboot") || !regexpIface("pppoe-wan") {
		t.Fatal("interface name filter")
	}
}

func TestUPnPAuditAndRevoke(t *testing.T) {
	leases := "TCP:51413:192.0.2.40:51413:1765900000:Transmission\nUDP:51413:192.0.2.40:51413:0:Transmission\nbroken\nTCP:99999:192.0.2.2:1:0:x\nTCP:8080:198.51.100.300:80:0:x\n"
	files := map[string]string{"/var/run/miniupnpd.leases": leases}
	cfg := map[string]string{"upnpd.config.enabled": "1"}
	restarts := 0
	d := upnpDeps{
		uci:     func(k string) string { return cfg[k] },
		read:    func(p string) ([]byte, error) { return []byte(files[p]), nil },
		write:   func(p string, b []byte) error { files[p] = string(b); return nil },
		restart: func(context.Context) error { restarts++; return nil },
	}
	st := d.status()
	if !st.Enabled || len(st.Leases) != 2 || st.Leases[0].Desc != "Transmission" || st.Leases[0].Expires != 1765900000 || st.Leases[1].Proto != "UDP" {
		t.Fatalf("%+v", st)
	}
	if err := d.revoke(context.Background(), "tcp", 51413); err != nil || restarts != 1 {
		t.Fatal(err, restarts)
	}
	if got := files["/var/run/miniupnpd.leases"]; strings.Contains(got, "TCP:51413") || !strings.Contains(got, "UDP:51413:192.0.2.40") {
		t.Fatalf("only the chosen mapping is removed:\n%s", got)
	}
	if err := d.revoke(context.Background(), "TCP", 51413); err == nil || restarts != 1 {
		t.Fatal("a missing mapping must not restart the service")
	}
	if err := d.revoke(context.Background(), "ICMP", 1); err == nil {
		t.Fatal("protocol")
	}
	// The lease path comes from configuration and is confined to runtime directories.
	for _, path := range []string{"/etc/passwd", "/var/run/../../etc/shadow", "/mnt/sata/x"} {
		cfg["upnpd.config.upnp_lease_file"] = path
		if err := d.revoke(context.Background(), "UDP", 51413); err == nil || len(d.status().Leases) != 0 {
			t.Errorf("accepted lease file %s", path)
		}
	}
}
