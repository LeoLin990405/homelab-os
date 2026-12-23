package main

import (
	"context"
	"sync"
	"time"

	"homelab-agent/internal/dnsrewrite"
)

// Thin compatibility bridge forwarding local DNS rewrites to internal/dnsrewrite.
const (
	dnsRewriteHostsPath     = dnsrewrite.HostsPath
	dnsRewriteStatePath     = dnsrewrite.StatePath
	dnsRewriteMax           = dnsrewrite.MaxEntries
	mixinHostsBegin         = dnsrewrite.MixinHostsBegin
	mixinHostsEnd           = dnsrewrite.MixinHostsEnd
	mixinFilterBegin        = dnsrewrite.MixinFilterBegin
	mixinFilterEnd          = dnsrewrite.MixinFilterEnd
	dnsRewriteVerifyTimeout = dnsrewrite.VerifyTimeout
)

var (
	errRewriteClosed        = dnsrewrite.ErrClosed
	errRewriteProtected     = dnsrewrite.ErrProtected
	errRewriteRolled        = dnsrewrite.ErrRolledBack
	errRewritePending       = dnsrewrite.ErrPending
	protectedRewriteDomains = dnsrewrite.DefaultProtectedDomains
)

type (
	DNSRewrite        = dnsrewrite.DNSRewrite
	rewriteExecutor   = dnsrewrite.Executor
	dnsRewriteState   = dnsrewrite.State
	rewriteCheck      = dnsrewrite.Check
	routerRewriteExec = dnsrewrite.RouterExecutor
)

type DNSRewriteStore struct {
	mu        sync.Mutex
	statePath string
	hostsPath string
	exec      rewriteExecutor
	writable  bool
	recovers  bool
	retry     *dnsRewriteState
	inner     *dnsrewrite.Store
}

func (s *DNSRewriteStore) withStore(fn func(*dnsrewrite.Store)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inner == nil {
		s.inner = &dnsrewrite.Store{
			StatePathFn: func() string { return s.statePath },
			HostsPathFn: func() string { return s.hostsPath },
			SiteFn:      activeSite,
		}
	}
	s.inner.StatePath = s.statePath
	s.inner.HostsPath = s.hostsPath
	s.inner.Exec = s.exec
	s.inner.Writable = s.writable
	s.inner.Recovers = s.recovers
	s.inner.Retry = s.retry
	defer func() { s.retry = s.inner.Retry }()
	fn(s.inner)
}

func (s *DNSRewriteStore) View() (entries []DNSRewrite, pending bool, err error) {
	s.withStore(func(st *dnsrewrite.Store) { entries, pending, err = st.View() })
	return
}

func (s *DNSRewriteStore) Change(ctx context.Context, in DNSRewrite, remove bool, now time.Time) (entries []DNSRewrite, err error) {
	s.withStore(func(st *dnsrewrite.Store) { entries, err = st.Change(ctx, in, remove, now) })
	return
}

func (s *DNSRewriteStore) Rebuild(ctx context.Context) (err error) {
	s.withStore(func(st *dnsrewrite.Store) { err = st.Rebuild(ctx) })
	return
}

func normalizeRewriteDomain(raw string) (string, error) { return dnsrewrite.NormalizeDomain(raw) }
func renderMixinRewrites(mixin []byte, entries []DNSRewrite) ([]byte, error) {
	return dnsrewrite.RenderMixin(mixin, entries)
}
func dnsmasqFiltersAAAA() (bool, bool) { return dnsrewrite.DnsmasqFiltersAAAA() }
