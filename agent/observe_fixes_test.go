package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func rewriteFixture(t *testing.T) (*DNSRewriteStore, *fakeRewriteExec, string) {
	t.Helper()
	dir := t.TempDir()
	fake := &fakeRewriteExec{hosts: map[string]string{}}
	return &DNSRewriteStore{statePath: filepath.Join(dir, "state.json"), hostsPath: "/tmp/hosts/homelab-rewrites",
		exec: fake, writable: true, recovers: true}, fake, dir
}

// The record could not be committed after dnsmasq took the new list: the old
// answers go back at once and the list keeps matching what is served.
func TestDNSRewriteCommitFailureRestoresServedAnswers(t *testing.T) {
	s, fake, dir := rewriteFixture(t)
	ctx, now := context.Background(), time.Unix(1800000000, 0)
	if _, err := s.Change(ctx, DNSRewrite{Domain: "a.example.com", A: "192.0.2.9"}, false, now); err != nil {
		t.Fatal(err)
	}
	before, statePath := fake.hosts[s.hostsPath], s.statePath
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// The state directory stops accepting writes once the new hosts are live
	// and takes them again by the time the rollback has been checked.
	fake.log, fake.checks = nil, nil
	verifies := 0
	fake.onVerify = func() {
		if verifies++; verifies == 1 {
			s.statePath = filepath.Join(blocker, "state.json")
		} else {
			s.statePath = statePath
		}
	}
	_, err := s.Change(ctx, DNSRewrite{Domain: "b.example.com", A: "192.0.2.8"}, false, now)
	if !errors.Is(err, errRewriteRolled) {
		t.Fatalf("commit failure: %v", err)
	}
	if fake.hosts[s.hostsPath] != before || strings.Join(fake.log, ",") != "write,hup,verify,write,hup,verify" {
		t.Fatalf("served answers not restored: %v %q", fake.log, fake.hosts[s.hostsPath])
	}
	if back := fake.checks[1]; len(back) != 1 || back[0] != (rewriteCheck{Domain: "b.example.com", Network: "ip4", Gone: "192.0.2.8"}) {
		t.Fatalf("restore was not checked for the withdrawn answer: %+v", back)
	}
	if list, pending, _ := s.View(); pending || len(list) != 1 || list[0].Domain != "a.example.com" {
		t.Fatalf("view after rollback: %v %+v", pending, list)
	}
	// The disk stays broken through the rollback as well: the old answers are
	// served again, and the recovery record stays for the next attempt.
	fake.log = nil
	fake.onVerify = func() { s.statePath = filepath.Join(blocker, "state.json") }
	_, err = s.Change(ctx, DNSRewrite{Domain: "b.example.com", A: "192.0.2.8"}, false, now)
	fake.onVerify, s.statePath = nil, statePath
	if !errors.Is(err, errRewritePending) || fake.hosts[s.hostsPath] != before || strings.Join(fake.log, ",") != "write,hup,verify,write,hup,verify" {
		t.Fatalf("broken disk: %v %v", err, fake.log)
	}
	list, pending, _ := s.View()
	if !pending || len(list) != 1 || list[0].Domain != "a.example.com" {
		t.Fatalf("view after failed commit: %v %+v", pending, list)
	}
	// New writes cannot bypass recovery backoff.
	if _, err = s.Change(ctx, DNSRewrite{Domain: "c.example.com", A: "192.0.2.7"}, false, now); err != errRewritePending {
		t.Fatalf("pending change admitted: %v", err)
	}
	if err = s.Rebuild(ctx); !errors.Is(err, errRewritePending) {
		t.Fatalf("no recovery backoff: %v", err)
	}
	s.retry.RetryAt = 0
	if err = s.Rebuild(ctx); err != nil {
		t.Fatal(err)
	}
	if list, err = s.Change(ctx, DNSRewrite{Domain: "c.example.com", A: "192.0.2.7"}, false, now); err != nil || len(list) != 2 {
		t.Fatalf("change after recovery: %v %+v", err, list)
	}
	if _, pending, _ = s.View(); pending || strings.Contains(fake.hosts[s.hostsPath], "b.example.com") {
		t.Fatalf("still pending or half-applied: %q", fake.hosts[s.hostsPath])
	}
}

// Closing new writes keeps recovery open: a crash between publish and commit
// converges at the next start, and a failed restore keeps its record.
func TestDNSRewriteRecoveryRunsWithWritesClosed(t *testing.T) {
	s, fake, _ := rewriteFixture(t)
	ctx := context.Background()
	prev := []DNSRewrite{{Domain: "old.example.com", A: "192.0.2.3", AAAA: "fd00::3"}}
	half := []DNSRewrite{{Domain: "half.example.com", A: "192.0.2.4"}, {Domain: "old.example.com", A: "192.0.2.3"}}
	crash := func() {
		t.Helper()
		s.retry = nil
		if err := s.save(dnsRewriteState{Entries: half, Previous: &prev}); err != nil {
			t.Fatal(err)
		}
		fake.hosts[s.hostsPath] = string(renderRewriteHosts(half)) // dnsmasq already serves the new list
		fake.log, fake.checks = nil, nil
	}
	crash()
	s.writable = false
	if _, err := s.Change(ctx, DNSRewrite{Domain: "x.example.com", A: "192.0.2.5"}, false, time.Now()); !errors.Is(err, errRewriteClosed) || len(fake.log) != 0 {
		t.Fatalf("closed store accepted a change: %v %v", err, fake.log)
	}
	if err := s.Rebuild(ctx); err != nil {
		t.Fatal(err)
	}
	if got := fake.hosts[s.hostsPath]; strings.Contains(got, "half") || !strings.Contains(got, "fd00::3 old.example.com") {
		t.Fatalf("not converged: %q", got)
	}
	want := []rewriteCheck{{Domain: "half.example.com", Network: "ip4", Gone: "192.0.2.4"}, {Domain: "old.example.com", Network: "ip4", Want: "192.0.2.3"}, {Domain: "old.example.com", Network: "ip6", Want: "fd00::3"}}
	if len(fake.checks) != 1 || fmt.Sprint(fake.checks[0]) != fmt.Sprint(want) {
		t.Fatalf("restore checks %+v", fake.checks)
	}
	if list, pending, _ := s.View(); pending || len(list) != 1 || list[0].AAAA != "fd00::3" {
		t.Fatalf("after recovery: %v %+v", pending, list)
	}
	// A restore that cannot be verified, or cannot be written, stays pending.
	for _, breakIt := range []func(){
		func() { fake.failNext = errors.New("old answer still served") },
		func() { fake.failWrite = errors.New("read-only") },
	} {
		crash()
		breakIt()
		if err := s.Rebuild(ctx); err == nil {
			t.Fatal("failed restore reported success")
		}
		fake.failWrite = nil
		if list, pending, _ := s.View(); !pending || len(list) != 1 || list[0].Domain != "old.example.com" {
			t.Fatalf("recovery record dropped: %v %+v", pending, list)
		}
	}
	if err := s.Rebuild(ctx); err != nil {
		t.Fatal(err)
	}
	if _, pending, _ := s.View(); pending {
		t.Fatal("retry did not converge")
	}
	// Off the router nothing is touched at all.
	crash()
	s.recovers = false
	if err := s.Rebuild(ctx); err != nil || len(fake.log) != 0 {
		t.Fatalf("recovery ran off the router: %v %v", err, fake.log)
	}
}

func TestDNSRewriteCrashAfterStateReplacement(t *testing.T) {
	s, fake, _ := rewriteFixture(t)
	old := []DNSRewrite{{Domain: "old.example.com", A: "192.0.2.3"}}
	next := []DNSRewrite{{Domain: "old.example.com", A: "192.0.2.4"}}
	pending := dnsRewriteState{Entries: next, Previous: &old}
	if err := s.save(pending); err != nil {
		t.Fatal(err)
	}
	// Confirmed file renamed, but sync or process failed before retiring the journal.
	if err := s.save(dnsRewriteState{Entries: next}); err != nil {
		t.Fatal(err)
	}
	s.writable = false
	if list, waiting, err := s.View(); err != nil || !waiting || list[0] != old[0] {
		t.Fatalf("lost journal: %v %v %v", list, waiting, err)
	}
	if err := s.Rebuild(context.Background()); err != nil {
		t.Fatal(err)
	}
	if list, waiting, err := s.View(); err != nil || waiting || list[0] != old[0] || fake.hosts[s.hostsPath] != string(renderRewriteHosts(old)) {
		t.Fatalf("not restored: %v %v %v", list, waiting, err)
	}
	// Old releases stored Previous inline. On restart failed reloads must
	// retain that recovery basis and their budget even with new writes off.
	b, _ := json.Marshal(pending)
	if err := os.WriteFile(s.statePath, b, 0600); err != nil {
		t.Fatal(err)
	}
	fake.reloads = 0
	for attempt := 1; attempt <= 3; attempt++ {
		fake.failNext = errors.New("stale answer")
		if err := s.Rebuild(context.Background()); err == nil {
			t.Fatal("failed verify accepted")
		}
		s.retry = nil // restart, read from disk
		saved, err := s.load()
		if err != nil || saved.Previous == nil || saved.Attempts != attempt {
			t.Fatalf("retry journal %+v %v", saved, err)
		}
		if err = s.Rebuild(context.Background()); err == nil || fake.reloads != attempt {
			t.Fatalf("reloaded during backoff %d: %v", attempt, err)
		}
		saved.RetryAt = 0
		if err = s.save(saved); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Rebuild(context.Background()); err == nil || fake.reloads != 3 {
		t.Fatalf("retry cap: %v %d", err, fake.reloads)
	}
}

// State already empty while hosts still lists the last rewrite: Rebuild must
// publish the empty file and verify the deleted name is Gone.
func TestDNSRewriteRebuildVerifiesLastDeletion(t *testing.T) {
	s, fake, dir := rewriteFixture(t)
	s.hostsPath = filepath.Join(dir, "hosts")
	old := []DNSRewrite{{Domain: "last.example.com", A: "192.0.2.9"}}
	if err := os.WriteFile(s.hostsPath, renderRewriteHosts(old), 0o644); err != nil {
		t.Fatal(err)
	}
	fake.hosts[s.hostsPath] = string(renderRewriteHosts(old))
	if err := s.save(dnsRewriteState{Entries: nil}); err != nil {
		t.Fatal(err)
	}
	fake.log, fake.checks = nil, nil
	if err := s.Rebuild(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := fake.hosts[s.hostsPath]; got != "" {
		t.Fatalf("last rewrite still published: %q", got)
	}
	want := []rewriteCheck{{Domain: "last.example.com", Network: "ip4", Gone: "192.0.2.9"}}
	if len(fake.checks) != 1 || fmt.Sprint(fake.checks[0]) != fmt.Sprint(want) {
		t.Fatalf("missing Gone check for last deletion: %+v", fake.checks)
	}
	if strings.Join(fake.log, ",") != "write,hup,verify" {
		t.Fatalf("rebuild order: %v", fake.log)
	}
}

// After a failed verify emptied the hosts file, a retry must still use the
// durable Gone basis instead of succeeding with an empty check list.
func TestDNSRewriteRebuildKeepsGoneBasisAcrossRetry(t *testing.T) {
	s, fake, dir := rewriteFixture(t)
	s.hostsPath = filepath.Join(dir, "hosts")
	old := []DNSRewrite{{Domain: "last.example.com", A: "192.0.2.9"}}
	if err := os.WriteFile(s.hostsPath, renderRewriteHosts(old), 0o644); err != nil {
		t.Fatal(err)
	}
	fake.hosts[s.hostsPath] = string(renderRewriteHosts(old))
	if err := s.save(dnsRewriteState{Entries: nil}); err != nil {
		t.Fatal(err)
	}
	fake.failNext = errors.New("still answered")
	fake.log, fake.checks = nil, nil
	if err := s.Rebuild(context.Background()); err == nil {
		t.Fatal("expected verify failure on first rebuild")
	}
	if _, err := os.Stat(s.verifyPath()); err != nil {
		t.Fatal("verify basis was not retained after failure")
	}
	// Hosts already empty from the failed attempt; retry must still Gone-check.
	fake.hosts[s.hostsPath] = ""
	_ = os.WriteFile(s.hostsPath, nil, 0o644)
	fake.failNext, fake.log, fake.checks = nil, nil, nil
	s.writable = false
	if err := s.Rebuild(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []rewriteCheck{{Domain: "last.example.com", Network: "ip4", Gone: "192.0.2.9"}}
	if len(fake.checks) != 1 || fmt.Sprint(fake.checks[0]) != fmt.Sprint(want) {
		t.Fatalf("retry lost Gone basis: %+v", fake.checks)
	}
	if _, err := os.Stat(s.verifyPath()); !os.IsNotExist(err) {
		t.Fatal("verify basis survived success")
	}
}

// A leftover empty [] .verify must not hide Gone names still present in hosts.
func TestDNSRewriteEmptyVerifyDoesNotHideHostsGone(t *testing.T) {
	s, fake, dir := rewriteFixture(t)
	s.hostsPath = filepath.Join(dir, "hosts")
	kept := DNSRewrite{Domain: "keep.example.com", A: "192.0.2.9"}
	drop := DNSRewrite{Domain: "drop.example.com", A: "192.0.2.8"}
	if err := s.save(dnsRewriteState{Entries: []DNSRewrite{kept}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.hostsPath, renderRewriteHosts([]DNSRewrite{kept, drop}), 0o644); err != nil {
		t.Fatal(err)
	}
	fake.hosts[s.hostsPath] = string(renderRewriteHosts([]DNSRewrite{kept, drop}))
	if err := os.WriteFile(s.verifyPath(), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	fake.log, fake.checks = nil, nil
	if err := s.Rebuild(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := rebuildChecks([]DNSRewrite{kept, drop}, []DNSRewrite{kept})
	if len(fake.checks) != 1 || fmt.Sprint(fake.checks[0]) != fmt.Sprint(want) {
		t.Fatalf("empty verify hid hosts Gone: %+v want %v", fake.checks, want)
	}
}

// Cold start with empty hosts and non-empty confirmed list must not create an
// empty .verify just because Want checks are non-empty.
func TestDNSRewriteColdStartDoesNotPersistEmptyVerify(t *testing.T) {
	s, fake, dir := rewriteFixture(t)
	s.hostsPath = filepath.Join(dir, "hosts")
	if err := s.save(dnsRewriteState{Entries: []DNSRewrite{{Domain: "a.example.com", A: "192.0.2.9"}}}); err != nil {
		t.Fatal(err)
	}
	fake.failNext = errors.New("dnsmasq not ready")
	fake.log, fake.checks = nil, nil
	if err := s.Rebuild(context.Background()); err == nil {
		t.Fatal("expected first rebuild failure")
	}
	if _, err := os.Stat(s.verifyPath()); !os.IsNotExist(err) {
		t.Fatal("cold-start Want-only rebuild wrote an empty verify sidecar")
	}
}

func TestDNSRewriteViewReportsVerifyPending(t *testing.T) {
	s, _, dir := rewriteFixture(t)
	s.hostsPath = filepath.Join(dir, "hosts")
	if err := s.save(dnsRewriteState{Entries: []DNSRewrite{{Domain: "a.example.com", A: "192.0.2.9"}}}); err != nil {
		t.Fatal(err)
	}
	if _, pending, err := s.View(); err != nil || pending {
		t.Fatalf("clean view: pending=%v err=%v", pending, err)
	}
	if err := s.saveVerifyFrom([]DNSRewrite{{Domain: "gone.example.com", A: "192.0.2.8"}}); err != nil {
		t.Fatal(err)
	}
	if _, pending, err := s.View(); err != nil || !pending {
		t.Fatalf("verify basis must be pending: pending=%v err=%v", pending, err)
	}
}

// Partial deletion with a retained basis must still Want-check kept names on
// the unequal-file Rebuild path (e.g. after /tmp hosts were cleared).
func TestDNSRewriteRebuildUnequalPathKeepsWantWithBasis(t *testing.T) {
	s, fake, dir := rewriteFixture(t)
	s.hostsPath = filepath.Join(dir, "hosts")
	kept := DNSRewrite{Domain: "keep.example.com", A: "192.0.2.9"}
	gone := DNSRewrite{Domain: "drop.example.com", A: "192.0.2.8"}
	if err := s.save(dnsRewriteState{Entries: []DNSRewrite{kept}}); err != nil {
		t.Fatal(err)
	}
	if err := s.saveVerifyFrom([]DNSRewrite{kept, gone}); err != nil {
		t.Fatal(err)
	}
	// hosts absent (cold boot); basis still lists both names.
	fake.log, fake.checks = nil, nil
	if err := s.Rebuild(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := rebuildChecks([]DNSRewrite{kept, gone}, []DNSRewrite{kept})
	if len(fake.checks) != 1 || fmt.Sprint(fake.checks[0]) != fmt.Sprint(want) {
		t.Fatalf("unequal rebuild skipped Want for kept name: %+v want %v", fake.checks, want)
	}
	if got := fake.hosts[s.hostsPath]; !strings.Contains(got, "keep.example.com") || strings.Contains(got, "drop.example.com") {
		t.Fatalf("hosts after unequal rebuild: %q", got)
	}
}

// An outstanding Gone basis must block unrelated Changes so commit cannot
// drop .verify before Rebuild finishes verifying the deletion.
func TestDNSRewriteChangeBlockedWhileVerifyPending(t *testing.T) {
	s, fake, dir := rewriteFixture(t)
	s.hostsPath = filepath.Join(dir, "hosts")
	ctx, now := context.Background(), time.Unix(1800000000, 0)
	old := []DNSRewrite{{Domain: "last.example.com", A: "192.0.2.9"}}
	if err := os.WriteFile(s.hostsPath, renderRewriteHosts(old), 0o644); err != nil {
		t.Fatal(err)
	}
	fake.hosts[s.hostsPath] = string(renderRewriteHosts(old))
	if err := s.save(dnsRewriteState{Entries: nil}); err != nil {
		t.Fatal(err)
	}
	fake.failNext = errors.New("still answered")
	if err := s.Rebuild(ctx); err == nil {
		t.Fatal("expected first rebuild verify failure")
	}
	if _, err := s.Change(ctx, DNSRewrite{Domain: "other.example.com", A: "192.0.2.8"}, false, now); !errors.Is(err, errRewritePending) {
		t.Fatalf("change admitted with outstanding verify basis: %v", err)
	}
	if _, err := os.Stat(s.verifyPath()); err != nil {
		t.Fatal("unrelated change retired the verify basis")
	}
}

func TestDNSRewriteVerifyReadErrorDoesNotSkipChecks(t *testing.T) {
	s, fake, dir := rewriteFixture(t)
	s.hostsPath = filepath.Join(dir, "hosts")
	if err := s.save(dnsRewriteState{Entries: nil}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.verifyPath(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	fake.log, fake.checks = nil, nil
	if err := s.Rebuild(context.Background()); err == nil {
		t.Fatal("damaged verify basis was treated as absent")
	}
	if len(fake.checks) != 0 {
		t.Fatalf("verify ran with empty checks despite damaged basis: %+v", fake.checks)
	}
	if _, err := os.Stat(s.verifyPath()); err != nil {
		t.Fatal("damaged verify basis was removed")
	}
}

// Empty hosts with a non-empty confirmed list must not leave a sticky empty
// .verify that permanently blocks Rebuild/Change after a first verify failure.
func TestDNSRewriteEmptyVerifyBasisDoesNotBlockRecovery(t *testing.T) {
	s, fake, dir := rewriteFixture(t)
	s.hostsPath = filepath.Join(dir, "hosts")
	want := []DNSRewrite{{Domain: "a.example.com", A: "192.0.2.9"}}
	if err := s.save(dnsRewriteState{Entries: want}); err != nil {
		t.Fatal(err)
	}
	// Simulate a prior failed attempt that wrote a legitimate empty basis.
	if err := os.WriteFile(s.verifyPath(), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	fake.failNext = errors.New("no answer yet")
	fake.log, fake.checks = nil, nil
	if err := s.Rebuild(context.Background()); err == nil {
		t.Fatal("expected first rebuild verify failure")
	}
	from, err := s.loadVerifyFrom()
	if err != nil || from == nil {
		t.Fatalf("empty basis rejected as corrupt: %v %#v", err, from)
	}
	fake.failNext, fake.log, fake.checks = nil, nil, nil
	if err := s.Rebuild(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := fake.hosts[s.hostsPath]; !strings.Contains(got, "a.example.com") {
		t.Fatalf("confirmed rewrite not published: %q", got)
	}
	if _, err := os.Stat(s.verifyPath()); !os.IsNotExist(err) {
		t.Fatal("empty verify basis survived successful recovery")
	}
	if _, err := s.Change(context.Background(), DNSRewrite{Domain: "b.example.com", A: "192.0.2.8"}, false, time.Unix(1800000000, 0)); err != nil {
		t.Fatalf("change still blocked after recovery: %v", err)
	}
}

func TestDNSRewriteVerifiesRemovalsAndBothFamilies(t *testing.T) {
	s, fake, _ := rewriteFixture(t)
	ctx, now := context.Background(), time.Unix(1800000000, 0)
	last := func() string { return fmt.Sprint(fake.checks[len(fake.checks)-1]) }
	if _, err := s.Change(ctx, DNSRewrite{Domain: "a.example.com", A: "192.0.2.9", AAAA: "fd00::9"}, false, now); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprint([]rewriteCheck{
		{Domain: "a.example.com", Network: "ip4", Want: "192.0.2.9", Gone: ""},
		{Domain: "a.example.com", Network: "ip6", Want: "fd00::9", Gone: ""},
	}); last() != want {
		t.Fatalf("add: %s", last())
	}
	// Dual stack to single: the dropped family must stop answering, the kept one is unchanged.
	if _, err := s.Change(ctx, DNSRewrite{Domain: "a.example.com", A: "192.0.2.9"}, false, now); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprint([]rewriteCheck{
		{Domain: "a.example.com", Network: "ip4", Want: "192.0.2.9", Gone: ""},
		{Domain: "a.example.com", Network: "ip6", Want: "", Gone: "fd00::9"},
	}); last() != want {
		t.Fatalf("dual to single: %s", last())
	}
	if _, err := s.Change(ctx, DNSRewrite{Domain: "a.example.com", A: "192.0.2.10"}, false, now); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprint([]rewriteCheck{
		{Domain: "a.example.com", Network: "ip4", Want: "192.0.2.10", Gone: "192.0.2.9"},
	}); last() != want {
		t.Fatalf("replace: %s", last())
	}
	// A removal that is still answered is rolled back, and the rollback is checked too.
	fake.failNext, fake.log = errors.New("still answered"), nil
	if _, err := s.Change(ctx, DNSRewrite{Domain: "a.example.com"}, true, now); !errors.Is(err, errRewriteRolled) {
		t.Fatalf("unverified removal: %v", err)
	}
	if strings.Join(fake.log, ",") != "write,hup,verify,write,hup,verify" || !strings.Contains(fake.hosts[s.hostsPath], "192.0.2.10") {
		t.Fatalf("removal rollback: %v", fake.log)
	}
	if _, err := s.Change(ctx, DNSRewrite{Domain: "a.example.com"}, true, now); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprint([]rewriteCheck{
		{Domain: "a.example.com", Network: "ip4", Want: "", Gone: "192.0.2.10"},
	}); last() != want {
		t.Fatalf("removal: %s", last())
	}

	addr := func(v ...string) (out []netip.Addr) {
		for _, x := range v {
			out = append(out, netip.MustParseAddr(x))
		}
		return
	}
	notFound := &net.DNSError{Err: "no such host", IsNotFound: true}
	timeout := &net.DNSError{Err: "i/o timeout", IsTimeout: true}
	gone := rewriteCheck{Domain: "a.example.com", Network: "ip4", Gone: "192.0.2.9"}
	swap := rewriteCheck{Domain: "a.example.com", Network: "ip4", Want: "192.0.2.10", Gone: "192.0.2.9"}
	for _, c := range []struct {
		check rewriteCheck
		got   []netip.Addr
		err   error
		ok    bool
	}{
		{gone, nil, notFound, true}, {gone, addr("93.184.216.34"), nil, true},
		{gone, addr("192.0.2.9"), nil, false}, {gone, nil, timeout, false},
		{swap, addr("192.0.2.10"), nil, true}, {swap, addr("192.0.2.9"), nil, false},
		{swap, addr("192.0.2.9", "192.0.2.10"), nil, false}, {swap, nil, notFound, false},
	} {
		if rewriteAnswerOK(c.check, c.got, c.err) != c.ok {
			t.Errorf("%+v got %v err %v: want ok=%v", c.check, c.got, c.err, c.ok)
		}
	}
}

func TestMixinRewritesTolerateLayoutAndRefuseWhatTheyCannotEdit(t *testing.T) {
	entries := []DNSRewrite{{Domain: "b.example.com", A: "192.0.2.9"}}
	round := func(mixin string) string {
		t.Helper()
		out, err := renderMixinRewrites([]byte(mixin), entries)
		if err != nil {
			t.Fatalf("%q: %v", mixin, err)
		}
		if again, _ := renderMixinRewrites(out, entries); string(again) != string(out) {
			t.Fatalf("%q: not idempotent\n%s", mixin, again)
		}
		return string(out)
	}
	// Four-space keys with trailing spaces and a comment.
	out := round("dns:\n    fake-ip-filter:   # local names\n        - \"*.lan\"\n")
	if !strings.Contains(out, "    fake-ip-filter:   # local names\n        "+mixinFilterBegin+"\n        - \"b.example.com\"\n        "+mixinFilterEnd+"\n        - \"*.lan\"\n") {
		t.Fatalf("wide indent:\n%s", out)
	}
	if back, _ := renderMixinRewrites([]byte(out), nil); string(back) != "dns:\n    fake-ip-filter:   # local names\n        - \"*.lan\"\n" {
		t.Fatalf("removal:\n%s", back)
	}
	// Items at the key's own indentation.
	if out = round("dns:\n  fake-ip-filter:\n  - \"*.lan\"\n"); !strings.Contains(out, "  fake-ip-filter:\n  "+mixinFilterBegin+"\n  - \"b.example.com\"\n") {
		t.Fatalf("flush items:\n%s", out)
	}
	// An empty inline list becomes a block and goes back to an empty list.
	for _, empty := range []string{"dns:\n  fake-ip-filter: []\n", "dns:\n  enable: true\n  fake-ip-filter:  [ ]  \nrules: []\n"} {
		out = round(empty)
		if !strings.Contains(out, "  fake-ip-filter:\n    "+mixinFilterBegin+"\n    - \"b.example.com\"\n    "+mixinFilterEnd+"\n") {
			t.Fatalf("inline empty:\n%s", out)
		}
		back, err := renderMixinRewrites([]byte(out), nil)
		if err != nil || !strings.Contains(string(back), "fake-ip-filter: []\n") || strings.Contains(string(back), "homelab") {
			t.Fatalf("empty list not restored: %v\n%s", err, back)
		}
		if same, _ := renderMixinRewrites([]byte(empty), nil); string(same) != empty {
			t.Fatalf("an untouched mixin reads as unsynced:\n%s", same)
		}
	}
	// Nothing to edit safely is an error, never a hosts block without its filter.
	if unchanged, err := renderMixinRewrites([]byte("mode: rule"), nil); err != nil || string(unchanged) != "mode: rule" {
		t.Fatal("untouched config reported unsynced")
	}
	for _, bad := range []string{
		"dns:\n  fake-ip-filter: [\"*.lan\"]\n", // inline list with items
		"dns:\n  enable: true\n",                // no filter key
		"mode: rule\n",                          // no dns section
		"proxy:\n  fake-ip-filter:\n    - a\n",  // the key outside dns
	} {
		if out, err := renderMixinRewrites([]byte(bad), entries); err == nil {
			t.Errorf("%q accepted:\n%s", bad, out)
		}
		if _, err := renderMixinRewrites([]byte(bad), nil); err != nil {
			t.Errorf("%q with nothing to write: %v", bad, err)
		}
	}
}

// Real summary to chart: one Mihomo connection plus one active gateway-direct
// flow. The combined count stays 2, the health chart's proxy line reads 1.
func TestHealthMihomoLineExcludesGatewayDirect(t *testing.T) {
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"connections":[{"id":"x","metadata":{"network":"tcp","sourceIP":"192.0.2.21","sourcePort":50009,"destinationIP":"1.1.1.1","destinationPort":"443"}}]}`)
	}))
	defer core.Close()
	g, m := fixtureTracker(t)
	dir := t.TempDir()
	tc := NewTrafficCollector(dir)
	tc.direct = g
	a := &Agent{life: agentLifecycle{cfg: Config{MihomoURL: core.URL, DataDir: dir}, httpClient: core.Client()}, sub: agentSubsystems{traffic: tc}, clients: agentClientIdentity{ipToMac: m}}
	writeFixture(t, g.dnsLogPath, "")
	for _, n := range []int{100, 200} {
		writeFixture(t, g.conntrackPath, fixtureLine("ESTABLISHED", n, 2*n))
		tc.lastPoll = time.Now().Add(-2 * time.Second)
		tc.pollOnce(a)
	}
	sum := tc.LatestSummary()
	if !sum.Online || sum.Connections != 2 || sum.MihomoConnections != 1 {
		t.Fatalf("summary: online %v combined %d mihomo %d", sum.Online, sum.Connections, sum.MihomoConnections)
	}
	h := NewHealthHistory(dir, false)
	now := time.Now()
	h.recordSample((gatewayBridge{a}).healthSample(now))
	pts := h.Series(now, "1h", nil, nil)
	p := pts[len(pts)-1]
	if p.Mihomo == nil || *p.Mihomo != 1 || *p.MihomoMax != 1 {
		t.Fatalf("proxy line carries gateway-direct flows: %+v", p)
	}
	if p.Kernel == nil || *p.Kernel != g.LatestConntrackSnapshot().Total {
		t.Fatalf("kernel line: %+v", p)
	}
	for _, day := range h.Series(now, "1d", nil, nil) {
		if day.Mihomo != nil && *day.Mihomo != 1 {
			t.Fatalf("hour roll-up: %+v", day)
		}
	}
}

func TestHealthSampleLeavesUnsampledAndStaleSourcesEmpty(t *testing.T) {
	dir := t.TempDir()
	g, _ := fixtureTracker(t)
	tc := NewTrafficCollector(dir)
	tc.direct = g
	hourNow := time.Now().UnixMilli() / 3600000
	a := &Agent{life: agentLifecycle{cfg: Config{DataDir: dir}}, sub: agentSubsystems{traffic: tc}, rates: agentRateState{wanHours: []WANHour{{Hour: hourNow, Samples: 3, Online: 3}}, wanLatencyMs: 9}}
	h := NewHealthHistory(dir, false)
	t0 := time.Now().Truncate(time.Minute).Add(-10 * time.Minute)
	at := func(now time.Time) HealthPoint {
		t.Helper()
		h.recordSample((gatewayBridge{a}).healthSample(now))
		for _, p := range h.Series(t0.Add(10*time.Minute), "1h", nil, nil) {
			if p.Ts == now.Unix() {
				return p
			}
		}
		t.Fatal("no bucket")
		return HealthPoint{}
	}
	// Nothing has been collected yet: not zero connections, not an outage.
	if p := at(t0); p.Kernel != nil || p.Mihomo != nil || p.Probes != 0 || p.LatencyMs != nil {
		t.Fatalf("unsampled sources recorded: %+v", p)
	}
	// All three sources report.
	g.conntrackSnap.Store(&ConntrackSnapshot{Total: 3200, SampledAt: t0.Add(time.Minute)})
	tc.latestSummary.Store(&LiveMihomoConnSummary{Online: true, Connections: 44, MihomoConnections: 40, SampledAt: t0.Add(time.Minute)})
	tc.lastPoll = t0.Add(time.Minute)
	lat9 := 9.0
	a.recordWAN(t0.Add(time.Minute).UnixMilli(), SystemTelemetry{WanOnline: true, WanLatencyMs: &lat9})
	a.life.workers.Wait()
	if p := at(t0.Add(time.Minute)); p.Kernel == nil || *p.Kernel != 3200 || p.Mihomo == nil || *p.Mihomo != 40 || p.Probes != 1 || p.ProbesOK != 1 || *p.LatencyMs != 9 {
		t.Fatalf("fresh sample: %+v", p)
	}
	// Re-reading the same old samples must not increase any denominator.
	if p := at(t0.Add(2 * time.Minute)); p.Kernel != nil || p.Probes != 0 || p.Mihomo != nil {
		t.Fatalf("one period old: %+v", p)
	}
	if p := at(t0.Add(5 * time.Minute)); p.Kernel != nil || p.Mihomo != nil || p.Probes != 0 || p.ProbesOK != 0 || p.LatencyMs != nil {
		t.Fatalf("stale sources recorded as current: %+v", p)
	}
	// Missing samples stay out of the averages: 3200 once, never (3200+3200+0+0)/4.
	hr := healthAcc{}
	for _, x := range h.hours {
		hr.add(x)
	}
	if p := hr.point(0); hr.Samples != 4 || hr.CTN != 1 || *p.Kernel != 3200 || p.Probes != 1 || *p.Mihomo != 40 {
		t.Fatalf("denominators: %+v %+v", hr.healthHour, p)
	}
	// A new snapshot and a new probe bring the lines back; a failed probe is an outage.
	g.conntrackSnap.Store(&ConntrackSnapshot{Total: 10, SampledAt: t0.Add(6 * time.Minute)})
	a.rates.wanLatencyMs = 0
	a.recordWAN(t0.Add(6*time.Minute).UnixMilli(), SystemTelemetry{})
	a.life.workers.Wait()
	if p := at(t0.Add(6 * time.Minute)); p.Kernel == nil || *p.Kernel != 10 || p.Probes != 1 || p.ProbesOK != 0 {
		t.Fatalf("recovered sample: %+v", p)
	}
	// Real zero counts and rounded-zero latency are valid.
	fresh := t0.Add(7 * time.Minute)
	g.conntrackSnap.Store(&ConntrackSnapshot{SampledAt: fresh})
	tc.latestSummary.Store(&LiveMihomoConnSummary{Online: true, SampledAt: fresh})
	a.recordWAN(fresh.UnixMilli(), SystemTelemetry{WanOnline: true})
	a.life.workers.Wait()
	if p := at(fresh); p.Kernel == nil || *p.Kernel != 0 || p.Mihomo == nil || *p.Mihomo != 0 || p.ProbesOK != 1 || p.LatencyMs == nil || *p.LatencyMs != 0 {
		t.Fatalf("measured zero lost: %+v", p)
	}
	// Hour files written before validity was tracked keep their kernel average.
	old, _ := json.Marshal(healthHourFile{Backfilled: true, Hours: []healthHour{{Ts: time.Now().Unix()/3600*3600 - 7200, Samples: 60, MHN: 60, MHSum: 6000, CTSum: 60 * 3000, CTMax: 3100}}})
	legacy := t.TempDir()
	if err := os.WriteFile(filepath.Join(legacy, "health-hours.json"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if hh := NewHealthHistory(legacy, false); len(hh.hours) != 1 || hh.hours[0].CTN != 60 || hh.hours[0].MHN != 0 || hh.backfilled {
		t.Fatalf("legacy hour: %+v", hh.hours)
	}
}

func TestHealthBackfillCancelledPassIsNotComplete(t *testing.T) {
	dir := t.TempDir()
	tc := NewTrafficCollector(dir)
	hour := time.Now().Truncate(time.Hour).Unix()
	tc.hourly[hour-3600] = &HourlyTrafficRollup{HourUnix: hour - 3600, ProxyDown: 10, DirectDown: 5}
	tc.hourly[hour-7200] = &HourlyTrafficRollup{HourUnix: hour - 7200, ProxyDown: 20}
	h := NewHealthHistory(dir, false)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	h.backfill(gone, tc)
	if h.backfilled {
		t.Fatal("a cancelled pass was recorded as a finished backfill")
	}
	h.persist(true)
	if NewHealthHistory(dir, false).backfilled {
		t.Fatal("the unfinished state was persisted as finished")
	}
	// The viewer leaving is not a damaged archive: the next request reads it.
	h.backfill(context.Background(), tc)
	if !h.backfilled || h.hourLocked(hour-7200).ProxyDown != 20 {
		t.Fatalf("retry after cancel did not complete: %+v", h.hours)
	}
	// Running out of time keeps the half-hour backoff and still is not complete.
	h2 := NewHealthHistory(t.TempDir(), false)
	late, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	h2.backfill(late, tc)
	h2.backfill(context.Background(), tc)
	if h2.backfilled {
		t.Fatal("a timed-out pass was retried at once or marked complete")
	}
}

func TestMonthTrafficCompleteness(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 6, 3, 10, 30, 0, 0, loc)
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, loc).Unix()
	cur := now.Unix() / 3600 * 3600
	fill := func(from int64, skip ...int64) *HealthHistory {
		h := NewHealthHistory(t.TempDir(), false)
	hours:
		for ts := from; ts <= cur; ts += 3600 {
			for _, s := range skip {
				if s == ts {
					continue hours
				}
			}
			h.hours = append(h.hours, healthHour{Ts: ts, HasTraffic: true, DirectDown: 100, ProxyUp: 1})
		}
		return h
	}
	tc := NewTrafficCollector(t.TempDir())
	if mt := fill(start-7200).Month(now, tc); mt == nil || !mt.Complete || mt.Missing != 0 || mt.Since != start || mt.Down != 100*59 {
		t.Fatalf("full month: %+v", mt)
	}
	// The first record predates the month, but an hour in the middle has none.
	if mt := fill(start-7200, start+5*3600, start+9*3600).Month(now, tc); mt.Complete || mt.Missing != 2 {
		t.Fatalf("hole in the middle shown as complete: %+v", mt)
	}
	if mt := fill(start+24*3600).Month(now, tc); mt.Complete || mt.Since != start+24*3600 || mt.Missing != 0 {
		t.Fatalf("late start: %+v", mt)
	}
	// Every hour has a record, but the archive lost part of one of them.
	tc.lostHours[start+3*3600] = true
	if mt := fill(start-7200).Month(now, tc); mt.Complete {
		t.Fatalf("archive gap ignored: %+v", mt)
	}
	delete(tc.lostHours, start+3*3600)
	tc.badDays["2026-06-02"] = true
	if mt := fill(start-7200).Month(now, tc); mt.Complete {
		t.Fatalf("invalid archive day ignored: %+v", mt)
	}
	delete(tc.badDays, "2026-06-02")
	tc.lostHours[start-3600] = true // last month's loss does not taint this month
	if mt := fill(start-7200).Month(now, tc); !mt.Complete {
		t.Fatalf("gap outside the month counted: %+v", mt)
	}
	if fill(cur+3600).Month(now, tc) != nil {
		t.Fatal("month without records")
	}
}

func TestDNSStreamDeliversLateAnswersAndReportsSkippedRows(t *testing.T) {
	o := newDNSObserver()
	now := time.Now()
	o.Watch(now.Add(time.Hour))
	query := func(serial, name string) {
		o.record(now, now, serial, "192.0.2.1", "", []string{"query[A]", name, "from", "192.0.2.1"})
	}
	query("1", "slow.test")
	first, cursor, _, _ := o.Page(0, 0)
	if len(first) != 1 || first[0].Result != "pending" || first[0].ID != 1 {
		t.Fatalf("first page %+v", first)
	}
	// The answer arrives after the client already holds the row.
	o.record(now, now, "1", "192.0.2.1", "", []string{"forwarded", "slow.test", "to", "223.5.5.5"})
	o.record(now, now, "1", "192.0.2.1", "", []string{"reply", "slow.test", "is", "9.9.9.9"})
	late, next, _, gaps := o.Page(cursor, 0)
	if len(late) != 1 || late[0].ID != first[0].ID || late[0].Seq <= cursor || late[0].Answer != "9.9.9.9" || late[0].Upstream != "223.5.5.5" || next != late[0].Seq || len(gaps) != 0 {
		t.Fatalf("late answer not delivered as an update of the same row: %+v gaps %+v", late, gaps)
	}
	// A repeated line that changes nothing does not move the cursor.
	o.record(now, now, "1", "192.0.2.1", "", []string{"reply", "slow.test", "is", "9.9.9.10"})
	if again, same, _, _ := o.Page(next, 0); len(again) != 0 || same != next {
		t.Fatalf("unchanged row resent: %+v", again)
	}
	// More rows than one page: the reader learns how many it did not get.
	cursor = next
	sec := 0
	burst := func(prefix, name string, n int) {
		for i := 0; i < n; i++ { // spread over seconds to stay under the capture rate cap
			sec++
			ts := now.Add(time.Duration(sec/100) * time.Second)
			o.record(now, ts, fmt.Sprint(prefix, i), "192.0.2.1", "", []string{"query[A]", name, "from", "192.0.2.1"})
		}
	}
	burst("p", "burst.test", dnsStreamPageLimit+30)
	page, next, dropped, gaps := o.Page(cursor, 0)
	if len(page) != dnsStreamPageLimit || dropped != 0 || len(gaps) != 1 || gaps[0].Reason != "limit" || gaps[0].Count != 30 || gaps[0].At != page[0].Ts {
		t.Fatalf("limit cut not reported: %d rows gaps %+v", len(page), gaps)
	}
	if fresh, _, _, g := o.Page(0, 0); len(fresh) != dnsStreamPageLimit || len(g) != 1 || g[0].Reason != "limit" {
		t.Fatalf("first burst after an empty poll was silently truncated: %+v", g)
	}
	// The ring wraps past rows the reader never fetched.
	cursor = next
	burst("w", "wrap.test", dnsStreamCapacity+10)
	_, _, _, gaps = o.Page(cursor, dnsStreamPageLimit)
	reasons := map[string]bool{}
	for _, g := range gaps {
		reasons[g.Reason] = true
	}
	if !reasons["overwritten"] || !reasons["limit"] {
		t.Fatalf("ring overwrite not reported: %+v", gaps)
	}
	// A reader that kept up sees no gap, and reused slots drop their open entry.
	_, next, _, _ = o.Page(0, 0)
	burst("z", "calm.test", 1)
	if rows, _, _, g := o.Page(next, 0); len(rows) != 1 || len(g) != 0 {
		t.Fatalf("in-step reader got a gap: %+v", g)
	}
	if len(o.open) > dnsStreamCapacity {
		t.Fatalf("open map grew to %d", len(o.open))
	}
	for key, id := range o.open {
		if slot := o.ring[id%dnsStreamCapacity]; slot.ev.ID != id || slot.key != key {
			t.Fatalf("open entry %s points at a reused slot", key)
		}
	}
	// An answer for a row whose slot was reused is not written into the new row.
	o.record(now, now, "p0", "192.0.2.1", "", []string{"reply", "burst.test", "is", "8.8.8.8"})
	for i := range o.ring {
		if o.ring[i].ev.Name == "wrap.test" && o.ring[i].ev.Answer != "" {
			t.Fatal("late answer landed on another query")
		}
	}
}

func TestCompactTelemetryCarriesBoundedActiveApps(t *testing.T) {
	installTestSite(t)
	tc := NewTrafficCollector(t.TempDir())
	// Exercise the real domain accumulation, including hosts below the top 30.
	var hosts []string
	for i := 0; i < 40; i++ {
		hosts = append(hosts, fmt.Sprintf("x%d.invalid", i))
	}
	hosts = append(hosts, "203.0.113.9", "openai.com", "www.youtube.com", "api.github.com", "apple.com", "qq.com", "google.com", "mi.com", "steampowered.com", "console.example")
	for i := 0; i < 20; i++ {
		hosts = append(hosts, "chatgpt.openai.com")
	}
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rows []string
		for i, host := range hosts {
			rows = append(rows, fmt.Sprintf(`{"id":"%d","download":%d,"metadata":{"host":%q}}`, i, len(hosts)-i, host))
		}
		fmt.Fprintf(w, `{"connections":[%s]}`, strings.Join(rows, ","))
	}))
	defer core.Close()
	tc.direct = nil
	a := &Agent{life: agentLifecycle{cfg: Config{MihomoURL: core.URL, DataDir: t.TempDir()}, httpClient: core.Client()}, sub: agentSubsystems{traffic: tc}}
	tc.pollOnce(a)
	sum := tc.LatestSummary()
	if sum.ActiveApps == nil || len(sum.DomainStats) != 30 {
		t.Fatalf("summary: %+v", sum)
	}
	render := func(pollAge time.Duration, compact bool) map[string]any {
		t.Helper()
		snap := TelemetrySnapshot{Timestamp: sum.SampledAt.Add(pollAge).UnixMilli(), ActiveApps: sum.ActiveApps, Mihomo: MihomoTelemetry{Online: true, Flows: sum.Flows}}
		var out map[string]any
		if err := json.Unmarshal(encodeTelemetry(snap).render(compact, false), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := render(time.Second, true)
	if flows := out["mihomo"].(map[string]any)["flows"]; flows != nil {
		t.Fatalf("compact telemetry carries flows again: %v", flows)
	}
	apps, _ := out["activeApps"].(map[string]any)
	list, _ := apps["apps"].([]any)
	if len(list) != activeAppsMax || apps["ts"] == nil {
		t.Fatalf("summary: %+v", apps)
	}
	top := list[0].(map[string]any)
	if top["id"] != "ai" || top["conns"] != float64(21) || top["label"] == "" || top["color"] == "" {
		t.Fatalf("top app: %+v", top)
	}
	for i, raw := range list {
		app := raw.(map[string]any)
		if app["id"] == "other" || app["conns"] == float64(0) || i > 0 && app["conns"].(float64) > list[i-1].(map[string]any)["conns"].(float64) {
			t.Fatalf("row %d: %+v", i, list)
		}
	}
	if full := render(time.Second, false); full["activeApps"] == nil || full["mihomo"].(map[string]any)["flows"] == nil {
		t.Fatal("full telemetry lost the summary or its flows")
	}
	// The connection poll stopped: no summary instead of an old one.
	if stale := render(activeAppsMaxAge+time.Second, true); stale["activeApps"] != nil {
		t.Fatalf("stale summary sent: %v", stale["activeApps"])
	}
	if buildActiveApps(nil, time.Time{}) != nil {
		t.Fatal("summary without a poll")
	}
	if got := render(-time.Second, true); got["activeApps"] != nil {
		t.Fatal("summary came from a future poll")
	}
}

func TestClassifyPingSeparatesLossFromUnmeasured(t *testing.T) {
	exit := errors.New("exit status 1")
	for _, c := range []struct {
		name     string
		out      string
		err      error
		timedOut bool
		ms       float64
		state    string
	}{
		{"busybox reply", "64 bytes from 1.1.1.1: seq=0 ttl=57 time=4.321 ms\n1 packets transmitted, 1 packets received, 0% packet loss\n", nil, false, 4.3, pingOK},
		{"iputils reply", "64 bytes from 8.8.8.8: icmp_seq=1 ttl=117 time=31.2 ms\n", nil, false, 31.2, pingOK},
		{"real loss", "PING 8.8.8.8 (8.8.8.8): 56 data bytes\n\n--- 8.8.8.8 ping statistics ---\n1 packets transmitted, 0 packets received, 100% packet loss\n", exit, false, 0, pingTimeout},
		{"killed at the deadline", "PING 8.8.8.8 (8.8.8.8): 56 data bytes\n", errors.New("signal: killed"), true, 0, pingUnavailable},
		{"no route", "ping: sendto: Network unreachable\n", exit, false, 0, pingUnavailable},
		{"not installed", "", errors.New(`exec: "ping": executable file not found in $PATH`), false, 0, pingUnavailable},
		{"not permitted", "ping: permission denied (are you root?)\n", exit, false, 0, pingUnavailable},
		{"garbled time", "64 bytes from 1.1.1.1: time=abc ms\n", nil, false, 0, pingUnparsed},
		{"no time field", "64 bytes from 1.1.1.1: seq=0 ttl=57\n", nil, false, 0, pingUnparsed},
	} {
		if ms, state := classifyPing(c.out, c.err, c.timedOut); ms != c.ms || state != c.state {
			t.Errorf("%s: %v %s, want %v %s", c.name, ms, state, c.ms, c.state)
		}
	}
}
