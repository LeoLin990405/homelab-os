package policy

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/sysx"
)

// InitDeviceRescue checks router-local and fallback rescue journals on startup.
// A failed data-volume write must not resurrect restrictions when the agent
// restarts or when the volume becomes available again.
func InitDeviceRescue(ctlPath string, hasRunner bool, devices map[string]DevicePolicyRecord, savedOwners *map[string]DevicePolicyRecord) (releasePath string, pending bool, owners, disabled map[string]DevicePolicyRecord) {
	var journaled bool
	if hasRunner && ctlPath != "" {
		releasePath = filepath.Join(filepath.Dir(ctlPath), "device-policy-release")
		_, err := os.Stat(releasePath)
		journaled = !errors.Is(err, os.ErrNotExist)
	}
	if journaled || savedOwners != nil {
		pending = true
		owners = devices
		if savedOwners != nil {
			owners = *savedOwners
		}
		disabled = DisableDeviceMap(devices)
	}
	return releasePath, pending, owners, disabled
}

// DisableDeviceMap returns a copy of devices with all policies disabled and overrides cleared.
func DisableDeviceMap(devices map[string]DevicePolicyRecord) map[string]DevicePolicyRecord {
	next := maps.Clone(devices)
	for mac, d := range next {
		d.Enabled = false
		d.UpdatedAt = max(time.Now().Unix(), d.UpdatedAt+1)
		d.OverrideUntil = 0
		next[mac] = d
	}
	return next
}

// ReleaseDevices journals rescue intent first, applies the cleared plan, and
// retires the journal only after both kernel and storage settle cleanly.
func ReleaseDevices(
	ctx context.Context,
	mu *sync.Mutex,
	releasePath string,
	releasePending *atomic.Bool,
	captureOwners func(),
	applyStoreLocked func(journaled bool) error,
	clearOwnersLocked func() error,
	applyPlan func(ctx context.Context, p DevicePlan, force bool) error,
	clearLocalOwners func(),
	publishPlan func(p DevicePlan, err error),
	p DevicePlan,
) error {
	if !releasePending.Swap(true) && captureOwners != nil {
		captureOwners()
	}
	journaled := false
	if releasePath != "" {
		data, err := os.ReadFile(releasePath)
		journaled = err == nil && string(data) == "release\n"
		if !journaled {
			journaled = sysx.Replace(releasePath, []byte("release\n"), 0o600, true) == nil
		}
	}
	mu.Lock()
	saveErr := applyStoreLocked(journaled)
	mu.Unlock()
	kernelErr := applyPlan(ctx, p, true)
	if kernelErr == nil && saveErr == nil {
		mu.Lock()
		saveErr = clearOwnersLocked()
		mu.Unlock()
	}
	if saveErr != nil {
		saveErr = errors.New(UnsavedLift)
	}
	err := errors.Join(kernelErr, saveErr)
	if err == nil && releasePath != "" {
		if e := os.Remove(releasePath); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.New("救援标记清理失败，等待重试")
		}
	}
	if err == nil {
		releasePending.Store(false)
		if clearLocalOwners != nil {
			clearLocalOwners()
		}
	}
	publishPlan(p, err)
	return err
}

// PlanFor builds a DevicePlan for generic device records using ctl's topology and optional DB byte query.
func PlanFor[D any](
	ctx context.Context,
	devices map[string]D,
	ctl *ControlPlane,
	siteFn func() *config.SiteConfig,
	query func(context.Context, time.Time, []string) (map[string]int64, error),
	now time.Time,
	toPol func(D) DevicePolicyRecord,
) DevicePlan {
	t := DefaultTopology(siteFn)
	if ctl != nil {
		t = ctl.Topology()
	}
	return PlanDevicesWithQuota(ctx, ConvertMap(devices, toPol), t, now, query)
}

// ApplyPlanFor reconciles tc and nftables for generic device records and updates *applied on success.
func ApplyPlanFor[D any](
	ctx context.Context,
	cmd DeviceCommand,
	applied *DevicePlan,
	p DevicePlan,
	snapshotDevices map[string]D,
	releasePending *atomic.Bool,
	releaseOwners map[string]D,
	force, installedRouter bool,
	toPol func(D) DevicePolicyRecord,
) error {
	existing := snapshotDevices
	if releasePending.Load() && releaseOwners != nil {
		existing = releaseOwners
	}
	next, err := ApplyDevicePlan(ctx, cmd, *applied, p, ConvertMap(existing, toPol), force, installedRouter)
	if err == nil {
		*applied = next
	}
	return err
}

// InitRescueFor restores pending rescue state on generic device stores at startup.
func InitRescueFor[D any](
	releasePath *string,
	releasePending *atomic.Bool,
	releaseOwners *map[string]D,
	devices *map[string]D,
	savedOwners *map[string]D,
	ctl *ControlPlane,
	toPol func(D) DevicePolicyRecord,
	fromPol func(DevicePolicyRecord) D,
) {
	var ctlPath string
	var hasRun bool
	if ctl != nil {
		ctlPath, hasRun = ctl.Path(), ctl.Runner != nil
	}
	var ro *map[string]DevicePolicyRecord
	if savedOwners != nil {
		m := ConvertMap(*savedOwners, toPol)
		ro = &m
	}
	rp, pending, owners, dis := InitDeviceRescue(ctlPath, hasRun, ConvertMap(*devices, toPol), ro)
	*releasePath = rp
	if pending {
		releasePending.Store(true)
		*releaseOwners = ConvertMap(owners, fromPol)
		*devices = ConvertMap(dis, fromPol)
	}
}

// ReleaseFor executes the durable rescue release sequence on a generic store.
func ReleaseFor[S, D any](
	ctx context.Context,
	mu *sync.Mutex,
	releasePath string,
	releasePending *atomic.Bool,
	releaseOwners *map[string]D,
	store *S,
	storeOwners **map[string]D,
	oldDevices map[string]D,
	nextStore S,
	saveLocked func() error,
	applyPlan func(context.Context, DevicePlan, bool) error,
	publishPlan func(DevicePlan, error),
	p DevicePlan,
) error {
	return ReleaseDevices(ctx, mu, releasePath, releasePending,
		func() { *releaseOwners = oldDevices },
		func(journaled bool) error {
			*store = nextStore
			if journaled {
				return nil
			}
			owners := *releaseOwners
			*storeOwners = &owners
			return saveLocked()
		},
		func() error {
			*storeOwners = nil
			return saveLocked()
		},
		applyPlan,
		func() { *releaseOwners = nil },
		publishPlan,
		p,
	)
}

// ClearFor acquires gate and commits a disabled snapshot unless already idle.
func ClearFor[S, D any](
	ctx context.Context,
	hasCmd bool,
	gate *Gate,
	releasePending, kernelUnknown *atomic.Bool,
	checkedAt int64,
	snapshot func() S,
	getDevs func(S) map[string]D,
	setDevs func(*S, map[string]D),
	commit func(context.Context, S, S) error,
	toPol func(D) DevicePolicyRecord,
	fromPol func(DevicePolicyRecord) D,
) error {
	return ClearDevices(ctx, hasCmd, gate,
		func() bool {
			return len(getDevs(snapshot())) == 0 && !releasePending.Load() && !kernelUnknown.Load() && checkedAt != 0
		},
		func(ctx context.Context) error {
			old := snapshot()
			next := old
			setDevs(&next, ConvertMap(DisableDeviceMap(ConvertMap(getDevs(old), toPol)), fromPol))
			return commit(ctx, old, next)
		},
	)
}

// ClearDevices acquires the device gate and commits a rescue clear unless already idle.
func ClearDevices(ctx context.Context, hasCmd bool, gate *Gate, isIdle func() bool, commit func(context.Context) error) error {
	if !hasCmd {
		return nil
	}
	if err := gate.Acquire(ctx); err != nil {
		return err
	}
	defer gate.Release()
	if isIdle() {
		return nil
	}
	return commit(ctx)
}
