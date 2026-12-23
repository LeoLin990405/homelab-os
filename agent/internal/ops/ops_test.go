package ops

import (
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSQMParseAndPlan(t *testing.T) {
	show := "sqm.eth1=queue\nsqm.eth1.interface='pppoe-wan'\nsqm.eth1.download='0'\nsqm.eth1.upload='45000'\nsqm.eth1.enabled='1'\nsqm.eth1.qdisc='cake'\n"
	m := ParseSQMMode(show, "pppoe-wan")
	if m.Mode != SQMUpload || m.Section != "eth1" || m.UpKbps != 45000 || m.Conflict != "" {
		t.Fatalf("unexpected SQMMode: %+v", m)
	}
	old, next := SQMServicePlan(m, SQMOff, true)
	if !old.Active || next.Active || next.Boot {
		t.Fatalf("unexpected service plan: old=%+v next=%+v", old, next)
	}
	opsList, err := SQMOps("eth1", "pppoe-wan", SQMBoth, 500000, 50000)
	if err != nil || len(opsList) < 6 {
		t.Fatalf("SQMOps failed: %v %+v", err, opsList)
	}
}

func TestSnapshotRedactCreateAndDiff(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "network")
	if err := os.WriteFile(cfgPath, []byte("config interface 'wan'\n\toption username 'user1'\n\toption password 'supersecret'\n\toption proto 'pppoe'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := []SnapshotResource{{ID: "network", Label: "网络接口", Path: cfgPath, Secret: true}}
	snapDir := filepath.Join(dir, SnapshotDirName)
	snap, err := CreateSnapshot(snapDir, res, "test note")
	if err != nil || len(snap.Files) != 1 {
		t.Fatalf("CreateSnapshot: %v %+v", err, snap)
	}
	loaded, err := ReadSnapshot(snapDir, snap.ID)
	if err != nil || strings.Contains(string(loaded.Files[0].Data), "supersecret") || !strings.Contains(string(loaded.Files[0].Data), Redacted) {
		t.Fatalf("secret leaked or missing redaction: err=%v data=%q", err, string(loaded.Files[0].Data))
	}
	diff := DiffLines([]byte("a\nb\nc\n"), []byte("a\nB\nc\n"))
	if len(diff) == 0 {
		t.Fatal("expected non-empty diff")
	}
}

func TestConfirmStoreAndTargets(t *testing.T) {
	var c ConfirmStore
	now := time.Now()
	if _, ok := c.Issue("invalid.op", "x", "192.0.2.10", now); ok {
		t.Fatal("unknown op accepted")
	}
	tok, ok := c.Issue("capture.start", "wan", "192.0.2.10", now)
	if !ok || tok == "" {
		t.Fatal("failed to issue token")
	}
	if c.Consume(tok, "capture.start", "wan", "192.0.2.10", now.Add(100*time.Millisecond)) {
		t.Fatal("token consumed before min age")
	}
	if c.Consume(tok, "capture.start", "wan", "192.0.2.10", now.Add(time.Second)) {
		t.Fatal("rejected token should have been burned")
	}
	tok2, _ := c.Issue("cron.write", CronCreateTarget("0 * * * *", "/bin/true"), "192.0.2.10", now)
	if !IsValidCronCreateTarget(CronCreateTarget("0 * * * *", "/bin/true")) {
		t.Fatal("invalid cron target")
	}
	if !c.Consume(tok2, "cron.write", CronCreateTarget("0 * * * *", "/bin/true"), "192.0.2.10", now.Add(time.Second)) {
		t.Fatal("valid token rejected")
	}
}

func TestConntrackAndProbeParsers(t *testing.T) {
	line := "ipv4 2 tcp 6 300 ESTABLISHED src=192.0.2.10 dst=192.0.2.1 sport=50000 dport=445 packets=10 bytes=1024 src=192.0.2.1 dst=192.0.2.10 sport=445 dport=50000 packets=8 bytes=2048 [ASSURED] mark=0"
	row, ok := ParseConntrackRow(line)
	if !ok || row.Src != "192.0.2.10" || row.Dport != 445 || !row.Assured || row.InBytes != 2048 {
		t.Fatalf("unexpected conntrack row: %+v ok=%v", row, ok)
	}
	path := filepath.Join(t.TempDir(), "ct")
	if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var cache atomic.Pointer[ConntrackSnapshot]
	snap, err := ScanConntrack(context.Background(), &cache, path, false, nil)
	if err != nil || len(snap.Offsets) != 1 || len(snap.Samba) != 1 {
		t.Fatalf("ScanConntrack: %v %+v", err, snap)
	}

	hop, ok := ParseTraceHop(" 3  198.51.100.1  4.512 ms")
	if !ok || hop.TTL != 3 || hop.Scope != "public" || hop.Ms == nil || *hop.Ms != 4.512 {
		t.Fatalf("unexpected hop: %+v ok=%v", hop, ok)
	}
	svcs := ParseAvahiBrowse("=;br-lan;IPv4;Lab\\032Printer;_ipp._tcp;local;printer.local;192.0.2.50;631;\"key=secret\" \"txtvers=1\"\n")
	if len(svcs) != 1 || svcs[0].Name != "Lab Printer" || len(svcs[0].TXTKeys) != 2 {
		t.Fatalf("unexpected mdns: %+v", svcs)
	}
}

func TestTrimPcapAndMihomoClient(t *testing.T) {
	var raw []byte
	raw = append(raw, 0xd4, 0xc3, 0xb2, 0xa1)
	raw = append(raw, make([]byte, 20)...)
	hdr := make([]byte, 16)
	binary.LittleEndian.PutUint32(hdr[8:], 10)
	raw = append(raw, hdr...)
	raw = append(raw, make([]byte, 10)...)
	truncated := append(append([]byte(nil), raw...), make([]byte, 5)...)
	if got := TrimPcap(truncated); len(got) != len(raw) {
		t.Fatalf("TrimPcap len=%d want %d", len(got), len(raw))
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/providers/rules" {
			_, _ = w.Write([]byte(`{"providers":{"p1":{"name":"p1","behavior":"domain","ruleCount":42,"updatedAt":"2026-12-20T10:00:00Z"}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"version":"v1"}`))
	}))
	defer srv.Close()
	cfg := MihomoClientConfig{BaseURL: srv.URL, HTTPClient: srv.Client()}
	provs, err := FetchMihomoRuleProviders(context.Background(), cfg)
	if err != nil || len(provs) != 1 || provs[0].RuleCount != 42 {
		t.Fatalf("FetchMihomoRuleProviders: %v %+v", err, provs)
	}
	if !WaitMihomoHealthyDetached(cfg, time.Second) {
		t.Fatal("WaitMihomoHealthyDetached returned false")
	}
}
