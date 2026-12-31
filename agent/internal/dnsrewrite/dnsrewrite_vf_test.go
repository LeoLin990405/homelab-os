package dnsrewrite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVF_NormalizeDomainRejectsIPv4AndNumericTLD(t *testing.T) {
	bad := []string{
		"192.0.2.1",
		"198.51.100.1",
		"foo.123",
		"a.b.456",
		"ok.example\n198.51.100.4 evil.test",
	}
	for _, raw := range bad {
		if got, err := NormalizeDomain(raw); err == nil {
			t.Errorf("NormalizeDomain(%q) unexpectedly succeeded with %q", raw, got)
		}
	}
}

func TestVF_ReservedDnsmasqAddressBlocksSubdomains(t *testing.T) {
	reserved := []string{"nas.example.test", ".corp.lan"}
	for _, dom := range []string{"nas.example.test", "sub.nas.example.test", "a.b.nas.example.test", "api.corp.lan"} {
		if !IsProtected(dom, nil, reserved) {
			t.Errorf("IsProtected(%q, nil, %v) = false, want true (dnsmasq address= shadows entire subtree)", dom, reserved)
		}
	}
	if _, err := Normalize(DNSRewrite{Domain: "sub.nas.example.test", A: "192.0.2.10"}, nil, reserved); !errors.Is(err, ErrProtected) {
		t.Fatalf("expected ErrProtected for subdomain of reserved address=, got %v", err)
	}
}

func TestVF_RenderHostsAndStoreLoadRejectInjectionAndDuplicates(t *testing.T) {
	// Direct RenderHosts must never emit injected lines or malformed tokens.
	injected := []DNSRewrite{
		{Domain: "ok.example\n198.51.100.4 evil.test", A: "192.0.2.10"},
		{Domain: "space.example", A: "192.0.2.11 evil.test"},
		{Domain: "192.0.2.1", A: "192.0.2.12"},
		{Domain: "valid.example", A: "192.0.2.20"},
		{Domain: "valid.example", A: "192.0.2.21"}, // duplicate domain
	}
	rendered := string(RenderHosts(injected))
	if strings.Contains(rendered, "evil.test") || strings.Contains(rendered, "192.0.2.1 ") || strings.Contains(rendered, " 192.0.2.1\n") {
		t.Fatalf("RenderHosts leaked injected/invalid entries:\n%s", rendered)
	}
	if strings.Count(rendered, "valid.example") != 1 {
		t.Fatalf("RenderHosts emitted duplicate domain lines:\n%s", rendered)
	}

	// Store.load() must fail closed when persisted state.json contains injected or duplicate entries.
	dir := t.TempDir()
	sp := filepath.Join(dir, "state.json")
	s := &Store{
		StatePath: sp,
		HostsPath: filepath.Join(dir, "hosts"),
		Exec:      &fakeExec{hosts: map[string]string{}},
		Writable:  true,
		Recovers:  true,
	}
	tampered := []string{
		`{"entries":[{"domain":"ok.example\n1.2.3.4 evil.test","a":"192.0.2.10"}]}`,
		`{"entries":[{"domain":"a.example","a":"192.0.2.10 extra.host"}]}`,
		`{"entries":[{"domain":"a.example","a":"192.0.2.10"},{"domain":"a.example","a":"192.0.2.11"}]}`,
		`{"entries":[{"domain":"192.0.2.1","a":"192.0.2.10"}]}`,
	}
	for i, payload := range tampered {
		if err := os.WriteFile(sp, []byte(payload), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.View(); err == nil {
			t.Errorf("case %d: View() accepted tampered state %s", i, payload)
		}
		if err := s.Rebuild(context.Background()); err == nil {
			t.Errorf("case %d: Rebuild() accepted tampered state %s", i, payload)
		}
		if _, err := s.Change(context.Background(), DNSRewrite{Domain: "c.example", A: "192.0.2.9"}, false, time.Unix(1800000000, 0)); err == nil {
			t.Errorf("case %d: Change() accepted tampered state %s", i, payload)
		}
	}
}
