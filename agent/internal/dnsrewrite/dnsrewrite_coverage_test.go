package dnsrewrite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

type scriptedExec struct {
	hosts    map[string]string
	reserved []string
	log      []string
	checks   [][]Check

	writeCalls  int
	reloadCalls int
	verifyCalls int

	onWrite  func(call int, path string, data []byte) error
	onReload func(call int) error
	onVerify func(call int, checks []Check) error
}

func (e *scriptedExec) WriteHosts(path string, data []byte) error {
	e.writeCalls++
	e.log = append(e.log, "write")
	if e.onWrite != nil {
		if err := e.onWrite(e.writeCalls, path, data); err != nil {
			return err
		}
	}
	if e.hosts == nil {
		e.hosts = map[string]string{}
	}
	if len(data) == 0 {
		delete(e.hosts, path)
	} else {
		e.hosts[path] = string(data)
	}
	return nil
}

func (e *scriptedExec) Reload() error {
	e.reloadCalls++
	e.log = append(e.log, "reload")
	if e.onReload != nil {
		return e.onReload(e.reloadCalls)
	}
	return nil
}

func (e *scriptedExec) Verify(_ context.Context, checks []Check) error {
	e.verifyCalls++
	e.log = append(e.log, "verify")
	e.checks = append(e.checks, checks)
	if e.onVerify != nil {
		return e.onVerify(e.verifyCalls, checks)
	}
	return nil
}

func (e *scriptedExec) Reserved() []string { return e.reserved }

func TestValidateDomainProtectedAndNormalizeEdgeCases(t *testing.T) {
	longLabel := strings.Repeat("a", 64) + ".example"
	longDomain := strings.Repeat("a.", 127) + "example"

	badDomains := []string{
		"",
		"ab",
		"localhost",
		"a..example",
		".a.example",
		"-a.example",
		"a-.example",
		"bad$char.example",
		"bad space.example",
		longLabel,
		longDomain,
	}
	for _, raw := range badDomains {
		if _, err := NormalizeDomain(raw); err == nil {
			t.Errorf("NormalizeDomain(%q) unexpectedly succeeded", raw)
		}
	}

	gotDom, err := NormalizeDomain(" _Svc_01.Sub-A.Example. ")
	if err != nil || gotDom != "_svc_01.sub-a.example" {
		t.Fatalf("NormalizeDomain valid failed: got=%q err=%v", gotDom, err)
	}

	// IsProtected with nil site uses DefaultProtectedDomains and Default().
	if !IsProtected("homeassistant.local", nil, nil) {
		t.Fatal("expected homeassistant.local protected with nil site")
	}
	if !IsProtected("box.local", nil, nil) {
		t.Fatal("expected subdomain of single-label .local protected")
	}
	if !IsProtected("box.invalid", nil, []string{"invalid", ""}) {
		t.Fatal("expected subdomain of single-label reserved name protected")
	}

	site := &config.SiteConfig{
		ProtectedDomains: []string{"console.lab.example"},
		AllowedHosts:     []string{"panel.lab.example:8443"},
		SpeedHosts:       []string{"speed.lab.example"},
	}
	site.Normalize()
	if !IsProtected("lab.example", site, nil) {
		t.Fatal("expected parent domain of protected domain to be protected")
	}
	if !IsProtected("panel.lab.example", site, nil) {
		t.Fatal("expected allowed host domain to be protected")
	}
	if !IsProtected("speed.lab.example", site, nil) {
		t.Fatal("expected speed host domain to be protected")
	}
	if IsProtected("app.other.example", site, nil) {
		t.Fatal("unexpected protection for unrelated domain")
	}

	// Normalize address validation edge cases.
	badEntries := []struct {
		name string
		in   DNSRewrite
	}{
		{"empty_addrs", DNSRewrite{Domain: "svc.example"}},
		{"bad_v4_syntax", DNSRewrite{Domain: "svc.example", A: "not-an-ip"}},
		{"v6_in_a", DNSRewrite{Domain: "svc.example", A: "2001:db8::1"}},
		{"unspecified_v4", DNSRewrite{Domain: "svc.example", A: "0.0.0.0"}},
		{"loopback_v4", DNSRewrite{Domain: "svc.example", A: "127.0.0.1"}},
		{"multicast_v4", DNSRewrite{Domain: "svc.example", A: "224.0.0.1"}},
		{"linklocal_v4", DNSRewrite{Domain: "svc.example", A: "169.254.1.1"}},
		{"bad_v6_syntax", DNSRewrite{Domain: "svc.example", AAAA: "not-v6"}},
		{"v4_in_aaaa", DNSRewrite{Domain: "svc.example", AAAA: "192.0.2.1"}},
		{"v4_in_v6", DNSRewrite{Domain: "svc.example", AAAA: "::ffff:192.0.2.1"}},
		{"unspecified_v6", DNSRewrite{Domain: "svc.example", AAAA: "::"}},
		{"loopback_v6", DNSRewrite{Domain: "svc.example", AAAA: "::1"}},
		{"multicast_v6", DNSRewrite{Domain: "svc.example", AAAA: "ff02::1"}},
		{"linklocal_v6", DNSRewrite{Domain: "svc.example", AAAA: "fe80::1"}},
		{"zone_v6", DNSRewrite{Domain: "svc.example", AAAA: "2001:db8::1%eth0"}},
	}
	for _, tc := range badEntries {
		if _, err := Normalize(tc.in, site, nil); err == nil {
			t.Errorf("%s: expected error for %+v", tc.name, tc.in)
		}
	}

	v6Only, err := Normalize(DNSRewrite{Domain: "v6.example", AAAA: "2001:db8::42"}, site, nil)
	if err != nil || v6Only.A != "" || v6Only.AAAA != "2001:db8::42" {
		t.Fatalf("v6Only normalize failed: %+v err=%v", v6Only, err)
	}
}

func TestChecksRebuildChecksHostsAndAnswerOK(t *testing.T) {
	if got := RenderHosts(nil); got != nil {
		t.Fatalf("RenderHosts(nil) = %q, want nil", got)
	}

	raw := strings.Join([]string{
		"",
		"# comment",
		"malformed-line-only-one-field",
		"not-an-ip ignored.example",
		"192.0.2.10 alpha.example.",
		"2001:db8::10 alpha.example",
		"2001:db8::20 beta.example",
	}, "\n")
	parsed := ParseHosts([]byte(raw))
	if len(parsed) != 3 {
		t.Fatalf("ParseHosts len = %d, want 3 (%+v)", len(parsed), parsed)
	}
	if parsed[1].Domain != "alpha.example" || parsed[1].A != "192.0.2.10" || parsed[1].AAAA != "2001:db8::10" {
		t.Fatalf("unexpected alpha entry: %+v", parsed[1])
	}
	if parsed[2].Domain != "beta.example" || parsed[2].A != "" || parsed[2].AAAA != "2001:db8::20" {
		t.Fatalf("unexpected beta entry: %+v", parsed[2])
	}

	from := []DNSRewrite{
		{Domain: "keep.example", A: "192.0.2.1"},
		{Domain: "swap.example", A: "192.0.2.2", AAAA: "2001:db8::2"},
		{Domain: "gone.example", A: "192.0.2.3", AAAA: "2001:db8::3"},
	}
	to := []DNSRewrite{
		{Domain: "keep.example", A: "192.0.2.1"},
		{Domain: "swap.example", A: "192.0.2.22", AAAA: "2001:db8::2"},
		{Domain: "added.example", A: "192.0.2.4"},
	}
	checks := Checks(from, to)
	if !HasGone(checks) {
		t.Fatalf("expected HasGone=true for %+v", checks)
	}
	if HasGone(Checks(nil, to)) {
		t.Fatal("expected HasGone=false when from is nil")
	}
	// Verify deterministic sorting by domain then network.
	for i := 1; i < len(checks); i++ {
		prev, cur := checks[i-1], checks[i]
		if prev.Domain > cur.Domain || (prev.Domain == cur.Domain && prev.Network > cur.Network) {
			t.Fatalf("checks not sorted: %+v", checks)
		}
	}

	rbNil := RebuildChecks(nil, to)
	if len(rbNil) != 4 {
		t.Fatalf("RebuildChecks(nil, to) len = %d, want 4", len(rbNil))
	}
	rbWithBasis := RebuildChecks(from, to)
	if !HasGone(rbWithBasis) || len(rbWithBasis) <= len(rbNil) {
		t.Fatalf("RebuildChecks(from, to) missing Gone checks: %+v", rbWithBasis)
	}
	// Deduplication check when basis equals entries.
	rbSame := RebuildChecks(to, to)
	if len(rbSame) != len(rbNil) {
		t.Fatalf("RebuildChecks(to, to) duplicated checks: got %d want %d", len(rbSame), len(rbNil))
	}

	// AnswerOK extra cases.
	if AnswerOK(Check{Domain: "a.example", Network: "ip4", Gone: "192.0.2.1"}, nil, errors.New("boom")) {
		t.Fatal("non-DNSError must not pass AnswerOK")
	}
	if AnswerOK(Check{Domain: "a.example", Network: "ip4", Gone: "192.0.2.1"}, nil, &net.DNSError{IsNotFound: false}) {
		t.Fatal("non-NotFound DNSError must not pass AnswerOK")
	}
	if AnswerOK(Check{Domain: "a.example", Network: "ip4", Want: "192.0.2.1"}, nil, &net.DNSError{IsNotFound: true}) {
		t.Fatal("NotFound must not pass when Want is set")
	}
	mapped := netip.MustParseAddr("::ffff:192.0.2.20")
	if !AnswerOK(Check{Domain: "a.example", Network: "ip4", Want: "192.0.2.20"}, []netip.Addr{mapped}, nil) {
		t.Fatal("expected IPv4-mapped IPv6 address to match via Unmap")
	}
	both := []netip.Addr{netip.MustParseAddr("192.0.2.20"), netip.MustParseAddr("192.0.2.10")}
	if AnswerOK(Check{Domain: "a.example", Network: "ip4", Want: "192.0.2.20", Gone: "192.0.2.10"}, both, nil) {
		t.Fatal("expected false when Gone IP is still returned alongside Want IP")
	}
}

func TestMixinEdgeCasesAndErrors(t *testing.T) {
	entries := []DNSRewrite{
		{Domain: "dual.example", A: "192.0.2.10", AAAA: "2001:db8::10"},
		{Domain: "v6only.example", AAAA: "2001:db8::11"},
	}

	// Empty entries without any marker blocks returns input as-is.
	plain := []byte("dns:\n  fake-ip-filter:\n    - \"*.example\"\n")
	out, err := RenderMixin(plain, nil)
	if err != nil || string(out) != string(plain) {
		t.Fatalf("empty entries on clean mixin changed content: err=%v out=%q", err, out)
	}

	// Error cases.
	errCases := []struct {
		name    string
		mixin   string
		entries []DNSRewrite
	}{
		{
			name:    "handwritten_hosts",
			mixin:   "dns:\n  fake-ip-filter: []\nhosts:\n  a.example: 192.0.2.1\n",
			entries: entries,
		},
		{
			name:    "duplicate_fake_ip_filter",
			mixin:   "dns:\n  fake-ip-filter: []\n  fake-ip-filter: []\n",
			entries: entries,
		},
		{
			name:    "unclosed_hosts_marker",
			mixin:   "dns:\n  fake-ip-filter: []\n" + MixinHostsBegin + "\nhosts:\n",
			entries: entries,
		},
		{
			name:    "unclosed_filter_marker",
			mixin:   "dns:\n  fake-ip-filter:\n    " + MixinFilterBegin + "\n    - \"a.example\"\n",
			entries: entries,
		},
		{
			name:    "missing_fake_ip_filter",
			mixin:   "dns:\n  enable: true\n",
			entries: entries,
		},
		{
			name:    "inline_non_empty_filter",
			mixin:   "dns:\n  fake-ip-filter: [\"*.example\"] # inline\n",
			entries: entries,
		},
	}
	for _, tc := range errCases {
		if _, err := RenderMixin([]byte(tc.mixin), tc.entries); err == nil {
			t.Errorf("%s: expected error from RenderMixin", tc.name)
		}
	}

	// Inline empty array with comment: adding entries expands it, removing restores exact inline line.
	inlineEmpty := "dns:\n  fake-ip-filter: [] # keep comment\n  enable: true\n"
	rendered, err := RenderMixin([]byte(inlineEmpty), entries)
	if err != nil {
		t.Fatalf("RenderMixin inlineEmpty add failed: %v", err)
	}
	if !strings.Contains(string(rendered), `"dual.example": ["192.0.2.10", "2001:db8::10"]`) ||
		!strings.Contains(string(rendered), `"v6only.example": ["2001:db8::11"]`) {
		t.Fatalf("unexpected hosts block:\n%s", rendered)
	}
	restored, err := RenderMixin(rendered, nil)
	wantRestored := "dns:\n  fake-ip-filter: []\n  enable: true\n"
	if err != nil || string(restored) != wantRestored {
		t.Fatalf("inlineEmpty restore mismatch:\ngot:\n%s\nwant:\n%s\nerr=%v", restored, wantRestored, err)
	}
	// When a mixin has both inline empty array and a hosts marker block, clearing restores inlineEmpty verbatim.
	withInlineAndHosts := "dns:\n  fake-ip-filter: [] # keep comment\n" + MixinHostsBegin + "\nhosts:\n" + MixinHostsEnd + "\n"
	restoredInline, err := RenderMixin([]byte(withInlineAndHosts), nil)
	if err != nil || string(restoredInline) != "dns:\n  fake-ip-filter: [] # keep comment\n" {
		t.Fatalf("inlineEmpty verbatim restore mismatch: err=%v out=%q", err, restoredInline)
	}

	// Block with only marked filter items (comment before next key, no other '-' items):
	// removing entries converts `fake-ip-filter:` to `fake-ip-filter: []`.
	markedOnly := strings.Join([]string{
		"dns:",
		"  fake-ip-filter: # comment",
		"    " + MixinFilterBegin,
		`    - "dual.example"`,
		"    " + MixinFilterEnd,
		"    # trailing comment",
		"  enable: true",
		"",
	}, "\n")
	cleared, err := RenderMixin([]byte(markedOnly), nil)
	if err != nil {
		t.Fatalf("RenderMixin clear markedOnly failed: %v", err)
	}
	if !strings.Contains(string(cleared), "  fake-ip-filter: [] # comment") {
		t.Fatalf("expected empty array restoration, got:\n%s", cleared)
	}

	// Comment/blank lines before an existing list item still detect item indent.
	withComments := "dns:\n  fake-ip-filter:\n\n    # comment\n    - \"*.invalid\"\n"
	outWithComments, err := RenderMixin([]byte(withComments), entries[:1])
	if err != nil || !strings.Contains(string(outWithComments), "    "+MixinFilterBegin) {
		t.Fatalf("RenderMixin withComments failed: err=%v out=\n%s", err, outWithComments)
	}
}

func TestStorePathsViewVerifySidecarAndCorruptStates(t *testing.T) {
	dir := t.TempDir()
	sp := filepath.Join(dir, "state.json")
	hp := filepath.Join(dir, "hosts")
	customSite := &config.SiteConfig{ProtectedDomains: []string{"guard.example"}}
	customSite.Normalize()

	s := &Store{
		StatePathFn: func() string { return sp },
		HostsPathFn: func() string { return hp },
		SiteFn:      func() *config.SiteConfig { return customSite },
	}
	if s.stateFilePath() != sp || s.hostsFilePath() != hp || s.siteConfig() != customSite {
		t.Fatal("dynamic path/site getters failed")
	}
	s.SiteFn = func() *config.SiteConfig { return nil }
	if s.siteConfig() == nil {
		t.Fatal("nil SiteFn return should fall back to config.Default()")
	}

	// Empty state View.
	entries, pending, err := s.View()
	if err != nil || pending || len(entries) != 0 {
		t.Fatalf("empty View = (%+v, %v, %v)", entries, pending, err)
	}

	// SaveState with nil Entries normalizes to [].
	if err := s.SaveState(State{Entries: nil}); err != nil {
		t.Fatalf("SaveState(nil entries): %v", err)
	}
	entries, pending, err = s.View()
	if err != nil || pending || len(entries) != 0 {
		t.Fatalf("saved empty View = (%+v, %v, %v)", entries, pending, err)
	}

	// Verify sidecar Save / Load / View / Clear.
	basis := []DNSRewrite{{Domain: "old.example", A: "192.0.2.1"}}
	if err := s.SaveVerifyFrom(basis); err != nil {
		t.Fatalf("SaveVerifyFrom: %v", err)
	}
	gotBasis, err := s.LoadVerifyFrom()
	if err != nil || len(gotBasis) != 1 || gotBasis[0].Domain != "old.example" {
		t.Fatalf("LoadVerifyFrom = (%+v, %v)", gotBasis, err)
	}
	_, pending, err = s.View()
	if err != nil || !pending {
		t.Fatalf("View with verify sidecar = (pending=%v, err=%v)", pending, err)
	}
	if err := s.clearVerifyFrom(); err != nil {
		t.Fatalf("clearVerifyFrom: %v", err)
	}
	// Idempotent second clear.
	if err := s.clearVerifyFrom(); err != nil {
		t.Fatalf("second clearVerifyFrom: %v", err)
	}

	// Corrupt verify sidecars: bad JSON, JSON null, and directory read error.
	if err := os.WriteFile(s.VerifyPath(), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, pending, err := s.View(); err == nil || !pending {
		t.Fatalf("expected error+pending for corrupt verify JSON, got pending=%v err=%v", pending, err)
	}
	if err := os.WriteFile(s.VerifyPath(), []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadVerifyFrom(); err == nil {
		t.Fatal("expected error for null verify JSON")
	}
	_ = os.Remove(s.VerifyPath())
	if err := os.MkdirAll(filepath.Join(s.VerifyPath(), "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadVerifyFrom(); err == nil {
		t.Fatal("expected error reading directory as verify file")
	}
	if err := s.clearVerifyFrom(); err == nil {
		t.Fatal("expected error removing non-empty directory as verify file")
	}
	_ = os.RemoveAll(s.VerifyPath())

	// Pending state via .pending file & s.Retry cache.
	prev := []DNSRewrite{{Domain: "prev.example", A: "192.0.2.9"}}
	pendState := State{
		Entries:  []DNSRewrite{{Domain: "next.example", A: "192.0.2.10"}},
		Previous: &prev,
	}
	if err := s.SaveState(pendState); err != nil {
		t.Fatalf("SaveState pending: %v", err)
	}
	gotPrev, pending, err := s.View()
	if err != nil || !pending || len(gotPrev) != 1 || gotPrev[0].Domain != "prev.example" {
		t.Fatalf("View with .pending = (%+v, %v, %v)", gotPrev, pending, err)
	}
	_ = os.Remove(sp + ".pending")

	s.Retry = &pendState
	gotPrev, pending, err = s.View()
	if err != nil || !pending || len(gotPrev) != 1 {
		t.Fatalf("View with Retry = (%+v, %v, %v)", gotPrev, pending, err)
	}
	s.Retry = nil

	// Corrupt state files.
	tooMany := make([]DNSRewrite, MaxEntries+1)
	tooManyJSON, _ := json.Marshal(State{Entries: tooMany})
	tooManyPrevJSON, _ := json.Marshal(State{Entries: []DNSRewrite{}, Previous: &tooMany})
	negAttemptsJSON, _ := json.Marshal(State{Entries: []DNSRewrite{}, Attempts: -1})
	corruptCases := []struct {
		name    string
		pending bool
		data    []byte
	}{
		{"bad_json", false, []byte("{corrupt")},
		{"oversized", false, make([]byte, (64<<10)+1)},
		{"too_many_entries", false, tooManyJSON},
		{"too_many_prev", false, tooManyPrevJSON},
		{"neg_attempts", false, negAttemptsJSON},
		{"journal_missing_prev", true, []byte(`{"entries":[]}`)},
	}
	for _, tc := range corruptCases {
		_ = os.Remove(sp)
		_ = os.Remove(sp + ".pending")
		target := sp
		if tc.pending {
			target = sp + ".pending"
		}
		if err := os.WriteFile(target, tc.data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.View(); err == nil {
			t.Errorf("%s: expected error from View()", tc.name)
		}
	}
	_ = os.Remove(sp)
	_ = os.Remove(sp + ".pending")

	// Unreadable state path (directory).
	if err := os.Mkdir(sp, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.View(); err == nil {
		t.Fatal("expected read error when state path is a directory")
	}
}

func TestStoreChangeComprehensivePaths(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1800000000, 0)

	// Closed / nil Exec checks.
	if _, err := (&Store{Writable: false, Exec: &scriptedExec{}}).Change(ctx, DNSRewrite{Domain: "a.example", A: "192.0.2.1"}, false, now); !errors.Is(err, ErrClosed) {
		t.Fatalf("expected ErrClosed when !Writable, got %v", err)
	}
	if _, err := (&Store{Writable: true, Exec: nil}).Change(ctx, DNSRewrite{Domain: "a.example", A: "192.0.2.1"}, false, now); !errors.Is(err, ErrClosed) {
		t.Fatalf("expected ErrClosed when Exec==nil, got %v", err)
	}

	dir := t.TempDir()
	exec := &scriptedExec{}
	s := &Store{
		StatePath: filepath.Join(dir, "state.json"),
		HostsPath: filepath.Join(dir, "hosts"),
		Exec:      exec,
		Writable:  true,
		Recovers:  true,
	}

	// Add, update existing, remove invalid/missing, remove existing.
	list, err := s.Change(ctx, DNSRewrite{Domain: "a.example", A: "192.0.2.1"}, false, now)
	if err != nil || len(list) != 1 {
		t.Fatalf("add a.example failed: %v", err)
	}
	list, err = s.Change(ctx, DNSRewrite{Domain: "a.example", A: "192.0.2.2"}, false, now.Add(time.Second))
	if err != nil || len(list) != 1 || list[0].A != "192.0.2.2" {
		t.Fatalf("update a.example failed: %+v err=%v", list, err)
	}
	if _, err := s.Change(ctx, DNSRewrite{Domain: "bad..example"}, true, now); err == nil {
		t.Fatal("expected error removing invalid domain")
	}
	if _, err := s.Change(ctx, DNSRewrite{Domain: "missing.example"}, true, now); err == nil {
		t.Fatal("expected error removing nonexistent domain")
	}
	if _, err := s.Change(ctx, DNSRewrite{Domain: "homeassistant.local", A: "192.0.2.9"}, false, now); !errors.Is(err, ErrProtected) {
		t.Fatalf("expected ErrProtected, got %v", err)
	}
	list, err = s.Change(ctx, DNSRewrite{Domain: "a.example"}, true, now)
	if err != nil || len(list) != 0 {
		t.Fatalf("remove a.example failed: %+v err=%v", list, err)
	}

	// MaxEntries limit.
	full := make([]DNSRewrite, MaxEntries)
	for i := 0; i < MaxEntries; i++ {
		full[i] = DNSRewrite{Domain: fmt.Sprintf("h%02d.example", i), A: fmt.Sprintf("192.0.2.%d", (i%200)+1)}
	}
	if err := s.SaveState(State{Entries: full}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Change(ctx, DNSRewrite{Domain: "overflow.example", A: "192.0.2.250"}, false, now); err == nil || !strings.Contains(err.Error(), "最多") {
		t.Fatalf("expected max entries error, got %v", err)
	}
	// Reset to 1 entry for rollback & failure tests.
	if err := s.SaveState(State{Entries: []DNSRewrite{{Domain: "base.example", A: "192.0.2.10"}}}); err != nil {
		t.Fatal(err)
	}

	// Blocked by pending verify sidecar & corrupt verify sidecar.
	if err := s.SaveVerifyFrom([]DNSRewrite{{Domain: "old.example", A: "192.0.2.5"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Change(ctx, DNSRewrite{Domain: "c.example", A: "192.0.2.3"}, false, now); !errors.Is(err, ErrPending) {
		t.Fatalf("expected ErrPending when verify sidecar exists, got %v", err)
	}
	if err := os.WriteFile(s.VerifyPath(), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Change(ctx, DNSRewrite{Domain: "c.example", A: "192.0.2.3"}, false, now); err == nil || errors.Is(err, ErrPending) {
		t.Fatalf("expected verify parse error, got %v", err)
	}
	_ = os.Remove(s.VerifyPath())

	// Blocked by pending journal & corrupt state.
	prev := []DNSRewrite{{Domain: "base.example", A: "192.0.2.10"}}
	if err := s.SaveState(State{Entries: prev, Previous: &prev}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Change(ctx, DNSRewrite{Domain: "c.example", A: "192.0.2.3"}, false, now); !errors.Is(err, ErrPending) {
		t.Fatalf("expected ErrPending when .pending exists, got %v", err)
	}
	if err := os.WriteFile(s.StatePath+".pending", []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Change(ctx, DNSRewrite{Domain: "c.example", A: "192.0.2.3"}, false, now); err == nil {
		t.Fatal("expected load error for corrupt .pending")
	}
	_ = os.Remove(s.StatePath + ".pending")

	// WriteHosts error on forward apply -> rollback succeeds -> ErrRolledBack.
	exec.onWrite = func(call int, _ string, _ []byte) error {
		if call == 1 {
			return errors.New("write boom")
		}
		return nil
	}
	exec.writeCalls = 0
	if _, err := s.Change(ctx, DNSRewrite{Domain: "c.example", A: "192.0.2.3"}, false, now); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("expected ErrRolledBack on write error, got %v", err)
	}
	exec.onWrite = nil

	// Reload error on forward apply -> rollback succeeds -> ErrRolledBack.
	exec.reloadCalls = 0
	exec.onReload = func(call int) error {
		if call == 1 {
			return errors.New("reload boom")
		}
		return nil
	}
	if _, err := s.Change(ctx, DNSRewrite{Domain: "c.example", A: "192.0.2.3"}, false, now); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("expected ErrRolledBack on reload error, got %v", err)
	}
	exec.onReload = nil

	// Commit fails (statePath replaced by dir during Verify), rollback also fails -> ErrPending.
	exec.verifyCalls = 0
	exec.onVerify = func(call int, _ []Check) error {
		if call == 1 {
			_ = os.Remove(s.StatePath)
			return os.Mkdir(s.StatePath, 0o700)
		}
		return nil
	}
	if _, err := s.Change(ctx, DNSRewrite{Domain: "c.example", A: "192.0.2.3"}, false, now); !errors.Is(err, ErrPending) {
		t.Fatalf("expected ErrPending when commit and rollback commit both fail, got %v", err)
	}
	exec.onVerify = nil
	_ = os.RemoveAll(s.StatePath)
	_ = os.Remove(s.StatePath + ".pending")
	s.Retry = nil
	if err := s.SaveState(State{Entries: prev}); err != nil {
		t.Fatal(err)
	}

	// SaveState(pending) failure when state parent is not a directory.
	badStore := &Store{
		StatePath: filepath.Join(dir, "not-a-dir", "state.json"),
		HostsPath: filepath.Join(dir, "hosts"),
		Exec:      &scriptedExec{},
		Writable:  true,
	}
	if err := os.WriteFile(filepath.Join(dir, "not-a-dir"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := badStore.Change(ctx, DNSRewrite{Domain: "x.example", A: "192.0.2.55"}, false, now); err == nil {
		t.Fatal("expected SaveState(pending) error when parent is a file")
	}

	// SaveState(pending) failure when .pending already exists as a directory (stat succeeds -> ErrPending).
	dir2 := t.TempDir()
	s2 := &Store{
		StatePath: filepath.Join(dir2, "state.json"),
		HostsPath: filepath.Join(dir2, "hosts"),
		Exec:      &scriptedExec{},
		Writable:  true,
	}
	if err := s2.SaveState(State{Entries: prev}); err != nil {
		t.Fatal(err)
	}
	// Make keepPending fail when SaveState fails.
	badKeep := &Store{StatePath: filepath.Join(dir, "not-a-dir", "state.json")}
	if err := badKeep.keepPending(State{Entries: prev, Previous: &prev}); err == nil || badKeep.Retry == nil {
		t.Fatalf("expected keepPending error and in-memory Retry fallback, err=%v retry=%v", err, badKeep.Retry)
	}
	_ = s2
}

func TestStoreRestoreLockedAndRebuildPaths(t *testing.T) {
	ctx := context.Background()

	// Disabled Rebuild is a no-op.
	if err := (&Store{Writable: false, Recovers: false, Exec: &scriptedExec{}}).Rebuild(ctx); err != nil {
		t.Fatalf("disabled Rebuild returned %v", err)
	}
	if err := (&Store{Writable: true, Recovers: true, Exec: nil}).Rebuild(ctx); err != nil {
		t.Fatalf("nil Exec Rebuild returned %v", err)
	}

	dir := t.TempDir()
	exec := &scriptedExec{}
	s := &Store{
		StatePath: filepath.Join(dir, "state.json"),
		HostsPath: filepath.Join(dir, "hosts"),
		Exec:      exec,
		Writable:  true,
		Recovers:  true,
	}

	// restoreLocked: Attempts >= 3 -> manual intervention error.
	prev := []DNSRewrite{{Domain: "base.example", A: "192.0.2.10"}}
	next := []DNSRewrite{{Domain: "next.example", A: "192.0.2.11"}}
	if err := s.SaveState(State{Entries: next, Previous: &prev, Attempts: 3}); err != nil {
		t.Fatal(err)
	}
	if err := s.Rebuild(ctx); err == nil || !strings.Contains(err.Error(), "人工检查") {
		t.Fatalf("expected Attempts>=3 error, got %v", err)
	}

	// restoreLocked: RetryAt in the future -> ErrPending.
	if err := s.SaveState(State{Entries: next, Previous: &prev, Attempts: 1, RetryAt: time.Now().Add(time.Minute).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	if err := s.Rebuild(ctx); !errors.Is(err, ErrPending) {
		t.Fatalf("expected ErrPending before RetryAt, got %v", err)
	}

	// restoreLocked: WriteHosts error, Reload error, Verify error, then success.
	if err := s.SaveState(State{Entries: next, Previous: &prev, Attempts: 0, RetryAt: 0}); err != nil {
		t.Fatal(err)
	}
	exec.onWrite = func(int, string, []byte) error { return errors.New("write fail") }
	if err := s.Rebuild(ctx); err == nil {
		t.Fatal("expected WriteHosts error in restoreLocked")
	}
	exec.onWrite = nil

	exec.onReload = func(int) error { return errors.New("reload fail") }
	if err := s.Rebuild(ctx); err == nil {
		t.Fatal("expected Reload error in restoreLocked")
	}
	exec.onReload = nil
	s.Retry = nil

	if err := s.SaveState(State{Entries: next, Previous: &prev, Attempts: 0, RetryAt: 0}); err != nil {
		t.Fatal(err)
	}
	exec.onVerify = func(int, []Check) error { return errors.New("verify fail") }
	if err := s.Rebuild(ctx); err == nil {
		t.Fatal("expected Verify error in restoreLocked")
	}
	exec.onVerify = nil
	s.Retry = nil

	if err := s.SaveState(State{Entries: next, Previous: &prev, Attempts: 0, RetryAt: 0}); err != nil {
		t.Fatal(err)
	}
	if err := s.Rebuild(ctx); err != nil {
		t.Fatalf("expected restoreLocked success, got %v", err)
	}

	// Rebuild with matching hosts file (bytes.Equal(have, want)): Reload error, Verify error, then success.
	wantBytes := RenderHosts(prev)
	if err := os.WriteFile(s.HostsPath, wantBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	exec.onReload = func(int) error { return errors.New("reload err") }
	if err := s.Rebuild(ctx); err == nil {
		t.Fatal("expected Reload error on equal hosts")
	}
	exec.onReload = nil

	exec.onVerify = func(int, []Check) error { return errors.New("verify err") }
	if err := s.Rebuild(ctx); err == nil {
		t.Fatal("expected Verify error on equal hosts")
	}
	exec.onVerify = nil

	if err := s.Rebuild(ctx); err != nil {
		t.Fatalf("equal hosts Rebuild failed: %v", err)
	}

	// Rebuild with stale hosts file containing deleted domain -> HasGone saves .verify sidecar;
	// first verify fails keeping .verify, second Rebuild loads basis and clears .verify.
	stale := []DNSRewrite{
		{Domain: "base.example", A: "192.0.2.10"},
		{Domain: "stale.example", A: "192.0.2.99"},
	}
	if err := os.WriteFile(s.HostsPath, RenderHosts(stale), 0o600); err != nil {
		t.Fatal(err)
	}
	exec.onWrite = func(_ int, path string, data []byte) error {
		return os.WriteFile(path, data, 0o600)
	}
	exec.onVerify = func(call int, _ []Check) error {
		return errors.New("still resolving stale")
	}
	if err := s.Rebuild(ctx); err == nil {
		t.Fatal("expected verify failure on first Rebuild with stale hosts")
	}
	if _, err := os.Stat(s.VerifyPath()); err != nil {
		t.Fatalf("expected .verify sidecar to be persisted: %v", err)
	}
	exec.onVerify = nil
	exec.checks = nil
	if err := s.Rebuild(ctx); err != nil {
		t.Fatalf("second Rebuild with persisted basis failed: %v", err)
	}
	if _, err := os.Stat(s.VerifyPath()); !os.IsNotExist(err) {
		t.Fatalf("expected .verify sidecar cleared, stat err=%v", err)
	}
	if len(exec.checks) == 0 || !HasGone(exec.checks[len(exec.checks)-1]) {
		t.Fatalf("expected Gone check from persisted basis, got %+v", exec.checks)
	}

	// Rebuild publish error when hosts differs.
	_ = os.Remove(s.HostsPath)
	exec.onWrite = func(int, string, []byte) error { return errors.New("publish fail") }
	if err := s.Rebuild(ctx); err == nil {
		t.Fatal("expected publish error in Rebuild")
	}
	exec.onWrite = nil

	// Rebuild error when hosts path is a directory.
	if err := os.Mkdir(s.HostsPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.Rebuild(ctx); err == nil {
		t.Fatal("expected ReadFile error when hosts path is a directory")
	}
	_ = os.RemoveAll(s.HostsPath)

	// Rebuild error on corrupt verify sidecar.
	if err := os.WriteFile(s.VerifyPath(), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Rebuild(ctx); err == nil {
		t.Fatal("expected error for corrupt verify sidecar in Rebuild")
	}
	_ = os.Remove(s.VerifyPath())

	// Rebuild error on corrupt state file.
	if err := os.WriteFile(s.StatePath, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Rebuild(ctx); err == nil {
		t.Fatal("expected error for corrupt state in Rebuild")
	}
}

func TestRouterExecutorBasicBehavior(t *testing.T) {
	var re RouterExecutor
	dir := t.TempDir()
	hostsFile := filepath.Join(dir, "homelab-rewrites")

	// Write non-empty hosts file.
	body := RenderHosts([]DNSRewrite{{Domain: "svc.example", A: "192.0.2.40"}})
	if err := re.WriteHosts(hostsFile, body); err != nil {
		t.Fatalf("WriteHosts create: %v", err)
	}
	got, err := os.ReadFile(hostsFile)
	if err != nil || string(got) != string(body) {
		t.Fatalf("WriteHosts content mismatch: got=%q err=%v", got, err)
	}

	// Remove existing hosts file with empty data.
	if err := re.WriteHosts(hostsFile, nil); err != nil {
		t.Fatalf("WriteHosts remove: %v", err)
	}
	if _, err := os.Stat(hostsFile); !os.IsNotExist(err) {
		t.Fatalf("expected hosts file removed, stat err=%v", err)
	}

	// Removing non-existent file is a no-op.
	if err := re.WriteHosts(hostsFile, []byte{}); err != nil {
		t.Fatalf("WriteHosts remove nonexistent: %v", err)
	}

	// Removing a non-empty directory returns an error.
	nonEmptyDir := filepath.Join(dir, "nonempty")
	if err := os.MkdirAll(filepath.Join(nonEmptyDir, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := re.WriteHosts(nonEmptyDir, nil); err == nil {
		t.Fatal("expected error removing non-empty directory")
	}

	// Verify canceled context returns immediately.
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := re.Verify(canceled, []Check{{Domain: "svc.example", Network: "ip4", Want: "192.0.2.40"}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Verify(canceled) = %v, want context.Canceled", err)
	}

	// On test hosts without router dnsmasq, exercise DnsmasqPIDs, Reload, Verify, Reserved, DnsmasqFiltersAAAA.
	pids := DnsmasqPIDs()
	if len(pids) == 0 {
		if err := re.Reload(); err == nil {
			t.Fatal("expected Reload error when no dnsmasq PIDs exist")
		}
		if err := re.Verify(context.Background(), []Check{{Domain: "svc.example", Network: "ip4", Want: "192.0.2.40"}}); err == nil {
			t.Fatal("expected Verify error when no dnsmasq PIDs exist")
		}
	}
	_ = re.Reserved()
	_, _ = DnsmasqFiltersAAAA()
}
