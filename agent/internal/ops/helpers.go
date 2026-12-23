package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"sync"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
	"homelab-agent/internal/traffic"
)

func LookupLocked(mu *sync.Mutex, m map[string]string, ips []string) map[string]string {
	mu.Lock()
	defer mu.Unlock()
	out := make(map[string]string, len(ips))
	for _, ip := range ips {
		if n := m[ip]; n != "" {
			out[ip] = n
		}
	}
	return out
}

func HasKeyLocked(mu *sync.Mutex, m map[string]string, key string) bool {
	mu.Lock()
	defer mu.Unlock()
	_, ok := m[key]
	return ok
}

func CappedWrite(buf *bytes.Buffer, max int, overflow *bool, stop func(), p []byte) (int, error) {
	if buf.Len()+len(p) > max {
		*overflow = true
		if stop != nil {
			stop()
		}
		return len(p), nil
	}
	return buf.Write(p)
}

var CW = CappedWrite

func LatestSummarySafe[T any](p *T, get func(*T) *traffic.LiveMihomoConnSummary) *traffic.LiveMihomoConnSummary {
	if p == nil {
		return nil
	}
	return get(p)
}

func LatestSummaryFn[T any](p *T, get func(*T) *traffic.LiveMihomoConnSummary) func() *traffic.LiveMihomoConnSummary {
	return func() *traffic.LiveMihomoConnSummary {
		return LatestSummarySafe(p, get)
	}
}

func ApplyMihomoMeta(r MihomoMetaResult, rss *float64, ver, mode *string, proxies *map[string]json.RawMessage, sel *map[string]string, at *time.Time) {
	*rss = r.RSSMB
	if r.Version != "" {
		*ver = r.Version
	}
	if r.Mode != "" {
		*mode = r.Mode
	}
	if r.Proxies != nil {
		*proxies = r.Proxies
		*sel = r.Selections
	}
	*at = time.Now()
}

func FetchMihomoRuleProvidersOrNil(ctx context.Context, cfg MihomoClientConfig) []model.MihomoRuleProvider {
	list, _ := FetchMihomoRuleProviders(ctx, cfg)
	return list
}

func NewToolSlots() (inv, logs, ct, capSlot, trace, probe, scan, auditRead chan struct{}) {
	return make(chan struct{}, 1), make(chan struct{}, 2), make(chan struct{}, 1), make(chan struct{}, 1),
		make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 2)
}

func ConfirmIssueMirror[T any](core *ConfirmStore, mu *sync.Mutex, items *map[string]T, op, target, client string, now time.Time, mk func(ConfirmItem) T) (string, bool) {
	tok, ok := core.Issue(op, target, client, now)
	if !ok {
		return "", false
	}
	mu.Lock()
	core.Mu.Lock()
	m := make(map[string]T, len(core.Items))
	for k, v := range core.Items {
		m[k] = mk(v)
	}
	*items = m
	core.Mu.Unlock()
	mu.Unlock()
	return tok, true
}

func ConfirmConsumeMirror[T any](core *ConfirmStore, mu *sync.Mutex, items map[string]T, tok, op, target, client string, now time.Time, issued func(T) time.Time) bool {
	mu.Lock()
	it, ok := items[tok]
	mu.Unlock()
	if ok {
		core.Mu.Lock()
		if cur, ex := core.Items[tok]; ex {
			cur.Issued = issued(it)
			core.Items[tok] = cur
		}
		core.Mu.Unlock()
	}
	res := core.Consume(tok, op, target, client, now)
	mu.Lock()
	delete(items, tok)
	mu.Unlock()
	return res
}

func ScanConntrackDep[T any](scan func(context.Context, string, bool) (*T, error), pathPtr *string, unwrap func(*T) *ConntrackSnapshot) func(context.Context, bool) (*ConntrackSnapshot, error) {
	return func(ctx context.Context, fresh bool) (*ConntrackSnapshot, error) {
		s, err := scan(ctx, *pathPtr, fresh)
		if err != nil {
			return nil, err
		}
		return unwrap(s), nil
	}
}

func UnwrapOrNil[T any](p *T, get func(*T) *Notifier) *Notifier {
	if p == nil {
		return nil
	}
	return get(p)
}

func IfEq(a, b, val string) string {
	if a == b {
		return val
	}
	return ""
}

func OnSpinningDiskFromRoots[T any](path string, site *config.SiteConfig, roots []T, sataMount func(T) string) bool {
	var extra []string
	for _, r := range roots {
		if mp := sataMount(r); mp != "" {
			extra = append(extra, mp)
		}
	}
	return OnSpinningDisk(path, site, extra)
}

func ReadMihomoTelemetryLocked(mu *sync.Mutex, sum *traffic.LiveMihomoConnSummary, ver, mode *string, proxies *map[string]json.RawMessage, sel *map[string]string, rss *float64, rprovs *[]model.MihomoRuleProvider) model.MihomoTelemetry {
	mu.Lock()
	snap := MihomoCachedSnapshot{
		Version: *ver, Mode: *mode, Proxies: *proxies, Selections: *sel, RSSMB: *rss,
		RuleProviders: append([]model.MihomoRuleProvider(nil), *rprovs...),
	}
	mu.Unlock()
	return BuildMihomoTelemetry(sum, snap)
}

func RefreshMihomoMetaDirect(ctx context.Context, cfg MihomoClientConfig, force bool, metaMu, stateMu *sync.Mutex, ver, mode *string, proxies *map[string]json.RawMessage, sel *map[string]string, rss *float64, at *time.Time, rssFn func() float64, selFn func(map[string]json.RawMessage) map[string]string) {
	RefreshMihomoMeta(ctx, cfg, force, MihomoMetaDeps{
		MetaMu: metaMu, StateMu: stateMu,
		CurrentVersion: func() string { return *ver }, LastMetaTime: func() time.Time { return *at },
		MihomoRSS: rssFn, GroupSelections: selFn,
		Apply: func(r MihomoMetaResult) { ApplyMihomoMeta(r, rss, ver, mode, proxies, sel, at) },
	})
}

func SecondaryStatPath(site *config.SiteConfig) (statPath, mount string) {
	if site == nil {
		return "", ""
	}
	if sb := config.BlockBaseName(site.SecondaryBlockDevice()); sb != "" {
		statPath = "/sys/block/" + sb + "/stat"
	}
	return statPath, site.SecondaryStorageMount()
}
