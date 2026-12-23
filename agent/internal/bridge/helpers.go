package bridge

import (
	"context"
	"maps"
	"sync"

	"homelab-agent/internal/store"
	"homelab-agent/internal/traffic"
)

func UnwrapPtr[T, U any](p *T, get func(*T) *U) *U {
	if p == nil {
		return nil
	}
	return get(p)
}

func CloneIPMaps(mu *sync.Mutex, ipToMac, macToIPv4 map[string]string) (map[string]string, map[string]string) {
	mu.Lock()
	defer mu.Unlock()
	return maps.Clone(ipToMac), maps.Clone(macToIPv4)
}

func LookupIP(mu *sync.Mutex, ipToMac map[string]string, ip string) string {
	mu.Lock()
	defer mu.Unlock()
	return ipToMac[ip]
}

func SetLocked[T any](mu *sync.Mutex, dst *T, v T) {
	mu.Lock()
	*dst = v
	mu.Unlock()
}

func MigrateAliasesLocked(ctx context.Context, db *store.Store, aliasMu, mu *sync.Mutex, ipToMac, macToIPv4, aliases, models map[string]string) (map[string]string, map[string]string) {
	aliasMu.Lock()
	defer aliasMu.Unlock()
	mu.Lock()
	i2m, m2i, al, mo := maps.Clone(ipToMac), maps.Clone(macToIPv4), maps.Clone(aliases), maps.Clone(models)
	mu.Unlock()
	UpsertAliasesAndModels(ctx, db, al, mo)
	return i2m, m2i
}

func SyncPoliciesIfPresent[P, D, Z any](p *P, muOf func(*P) *sync.Mutex, storesOf func(*P) (D, Z), syncFn func(D, Z)) {
	if p == nil {
		return
	}
	mu := muOf(p)
	mu.Lock()
	ds, zs := storesOf(p)
	mu.Unlock()
	syncFn(ds, zs)
}

func SyncSpeedsIfAny[T any](load func() ([]T, error), syncFn func([]T)) {
	if hist, err := load(); err == nil && len(hist) > 0 {
		syncFn(hist)
	}
}

func MigrateAliasesFn(db *store.Store, aliasMu, mu *sync.Mutex, ipToMac, macToIPv4, aliases, models map[string]string) func(context.Context) (map[string]string, map[string]string) {
	return func(ctx context.Context) (map[string]string, map[string]string) {
		return MigrateAliasesLocked(ctx, db, aliasMu, mu, ipToMac, macToIPv4, aliases, models)
	}
}

func SyncPoliciesFn[P, D, Z any](p *P, muOf func(*P) *sync.Mutex, storesOf func(*P) (D, Z), syncFn func(D, Z)) func(context.Context) {
	return func(context.Context) {
		SyncPoliciesIfPresent(p, muOf, storesOf, syncFn)
	}
}

func WireAgentHooks(h Host, hasTraffic, hasAudit bool, setTraffic func(func(*traffic.TrafficMinuteBucket) error, func(context.Context, int64, int64) ([]*traffic.HourlyTrafficRollup, error)), setAudit func(func([]traffic.ClientEvent))) {
	if onSeal, hourLoader, onEvents := WireHooks(h); onSeal != nil {
		if hasTraffic && setTraffic != nil {
			setTraffic(onSeal, hourLoader)
		}
		if hasAudit && setAudit != nil {
			setAudit(onEvents)
		}
	}
}
