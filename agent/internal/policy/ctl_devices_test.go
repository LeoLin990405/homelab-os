package policy

import (
	"homelab-agent/internal/config"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// brokenBook has a parent path that is a file, so every write fails until repaired.
func brokenBook(t *testing.T) (*DeviceBook, func()) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	b := NewDeviceBookAt(filepath.Join(dir, "control-devices.json"))
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	b.corrupt = false // loading reported the unreadable parent, not a corrupt book
	return b, func() {
		if err := os.Remove(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTrustFailureLeavesBookUnchanged(t *testing.T) {
	const mac = "02:00:00:00:00:21"
	b, repair := brokenBook(t)
	b.Pending = []Notice{{MAC: mac}}
	if b.Trust(mac, "iot") == nil || b.SetRole(mac, "iot") == nil {
		t.Fatal("expected the write to fail")
	}
	if len(b.Roles) != 0 || len(b.Known) != 0 || len(b.Pending) != 1 {
		t.Fatalf("failed write changed the book: %v %v %v", b.Roles, b.Known, b.Pending)
	}
	if b.Trust(mac, "no-such-role") == nil || len(b.Known) != 0 {
		t.Fatal("an invalid role must not acknowledge the device")
	}
	repair()
	if err := b.Trust(mac, "iot"); err != nil {
		t.Fatal(err)
	}
	got := NewDeviceBookAt(b.path)
	if got.Roles[mac] != "iot" || got.Known[mac] == 0 || len(got.Pending) != 0 {
		t.Fatalf("trust and role were not saved together: %+v", got)
	}
}

func TestObservedDevicesRetrySave(t *testing.T) {
	b, repair := brokenBook(t)
	b.Known["02:00:00:00:00:22"] = 1
	now := time.Now()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.saveObservedLocked(now)
	if !b.unsaved || !b.retryAt.Equal(now.Add(deviceSaveRetry)) {
		t.Fatal("failed save must stay pending with a delay")
	}
	repair()
	b.saveObservedLocked(now.Add(deviceSaveRetry))
	if b.unsaved || NewDeviceBookAt(b.path).Known["02:00:00:00:00:22"] != 1 {
		t.Fatal("retry did not persist the observation")
	}
}

func TestTopologyProtectsConfiguredRescuePort(t *testing.T) {
	top := DefaultTopology(func() *config.SiteConfig { return &config.SiteConfig{RescuePort: 5443} })
	if !slices.Contains(top.MgmtPorts, 5443) {
		t.Fatalf("management ports %v do not include the rescue port", top.MgmtPorts)
	}
}
