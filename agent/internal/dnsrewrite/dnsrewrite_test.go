package dnsrewrite

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

type fakeExec struct {
	hosts    map[string]string
	reserved []string
	failNext error
	log      []string
	checks   [][]Check
}

func (f *fakeExec) WriteHosts(path string, data []byte) error {
	f.log = append(f.log, "write")
	if len(data) == 0 {
		delete(f.hosts, path)
	} else {
		f.hosts[path] = string(data)
	}
	return nil
}

func (f *fakeExec) Reload() error {
	f.log = append(f.log, "hup")
	return nil
}

func (f *fakeExec) Verify(_ context.Context, checks []Check) error {
	f.log = append(f.log, "verify")
	f.checks = append(f.checks, checks)
	err := f.failNext
	f.failNext = nil
	return err
}

func (f *fakeExec) Reserved() []string { return f.reserved }

func TestNormalizeAndProtected(t *testing.T) {
	site := &config.SiteConfig{
		ProtectedDomains: []string{"console.example.test"},
	}
	site.Normalize()

	if _, err := Normalize(DNSRewrite{Domain: "console.example.test", A: "192.0.2.10"}, site, nil); !errors.Is(err, ErrProtected) {
		t.Fatalf("expected ErrProtected for site private domain, got %v", err)
	}
	if _, err := Normalize(DNSRewrite{Domain: "nas.example.test", A: "192.0.2.10"}, site, []string{"nas.example.test"}); !errors.Is(err, ErrProtected) {
		t.Fatalf("expected ErrProtected for reserved domain, got %v", err)
	}
	if _, err := Normalize(DNSRewrite{Domain: "bad..example", A: "192.0.2.10"}, site, nil); err == nil {
		t.Fatal("expected error for invalid domain")
	}
	if _, err := Normalize(DNSRewrite{Domain: "ok.example.test", A: "127.0.0.1"}, site, nil); err == nil {
		t.Fatal("expected error for loopback A record")
	}
	got, err := Normalize(DNSRewrite{Domain: " App.Example.Test. ", A: "192.0.2.25", AAAA: "2001:db8::25"}, site, nil)
	if err != nil || got.Domain != "app.example.test" || got.A != "192.0.2.25" || got.AAAA != "2001:db8::25" {
		t.Fatalf("unexpected normalize result: %+v, err=%v", got, err)
	}
}

func TestHostsRoundTripAndAnswerOK(t *testing.T) {
	entries := []DNSRewrite{
		{Domain: "app.example.test", A: "192.0.2.10", AAAA: "2001:db8::10"},
		{Domain: "box.example.test", A: "192.0.2.11"},
	}
	raw := RenderHosts(entries)
	parsed := ParseHosts(raw)
	if len(parsed) != 2 || parsed[0].Domain != "app.example.test" || parsed[0].AAAA != "2001:db8::10" || parsed[1].A != "192.0.2.11" {
		t.Fatalf("round-trip mismatch: %+v", parsed)
	}

	c := Check{Domain: "app.example.test", Network: "ip4", Want: "192.0.2.20", Gone: "192.0.2.10"}
	if !AnswerOK(c, []netip.Addr{netip.MustParseAddr("192.0.2.20")}, nil) {
		t.Fatal("expected AnswerOK true for swapped IP")
	}
	if AnswerOK(c, []netip.Addr{netip.MustParseAddr("192.0.2.10")}, nil) {
		t.Fatal("expected AnswerOK false when old IP still returned")
	}
	goneOnly := Check{Domain: "app.example.test", Network: "ip4", Gone: "192.0.2.10"}
	if !AnswerOK(goneOnly, nil, &net.DNSError{IsNotFound: true}) {
		t.Fatal("expected AnswerOK true on NXDOMAIN for gone-only check")
	}
}

func TestRenderMixin(t *testing.T) {
	mixin := "dns:\n  fake-ip-filter:\n    - \"*.lan\"\nlisteners:\n  - name: a\n"
	entries := []DNSRewrite{{Domain: "svc.example.test", A: "192.0.2.30"}}
	out, err := RenderMixin([]byte(mixin), entries)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), MixinFilterBegin) || !strings.Contains(string(out), MixinHostsBegin) {
		t.Fatalf("missing markers in mixin:\n%s", out)
	}
	again, err := RenderMixin(out, entries)
	if err != nil || string(again) != string(out) {
		t.Fatalf("RenderMixin not idempotent: err=%v", err)
	}
	back, err := RenderMixin(out, nil)
	if err != nil || string(back) != mixin {
		t.Fatalf("removal did not restore mixin:\n%s", back)
	}
}

func TestStoreChangeRollbackAndRebuild(t *testing.T) {
	dir := t.TempDir()
	exec := &fakeExec{hosts: map[string]string{}}
	store := &Store{
		StatePath: filepath.Join(dir, "state.json"),
		HostsPath: filepath.Join(dir, "hosts"),
		Exec:      exec,
		Writable:  true,
		Recovers:  true,
	}
	ctx, now := context.Background(), time.Unix(1800000000, 0)

	list, err := store.Change(ctx, DNSRewrite{Domain: "a.example.test", A: "192.0.2.10"}, false, now)
	if err != nil || len(list) != 1 {
		t.Fatalf("first change failed: err=%v list=%+v", err, list)
	}

	exec.failNext = errors.New("verify failed")
	exec.log = nil
	if _, err := store.Change(ctx, DNSRewrite{Domain: "b.example.test", A: "192.0.2.11"}, false, now); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("expected ErrRolledBack, got %v", err)
	}
	if strings.Join(exec.log, ",") != "write,hup,verify,write,hup,verify" {
		t.Fatalf("unexpected rollback sequence: %v", exec.log)
	}

	delete(exec.hosts, store.HostsPath)
	if err := store.Rebuild(ctx); err != nil {
		t.Fatalf("rebuild failed: %v", err)
	}
	if !strings.Contains(exec.hosts[store.HostsPath], "192.0.2.10 a.example.test") {
		t.Fatalf("hosts not rebuilt: %q", exec.hosts[store.HostsPath])
	}
}
