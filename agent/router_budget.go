package main

import (
	"fmt"
	"homelab-agent/internal/config"
	"homelab-agent/internal/sysx"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var installedRouter bool // immutable after startup

var routerDataDir = "/var/lib/homelab-agent"

// Testable hooks; production code uses defaults.
var (
	routerGOOS            = runtime.GOOS
	routerExecutable      = os.Executable
	routerOpenWrtRelease  = "/etc/openwrt_release"
	routerInitScriptPath  = "/etc/init.d/homelab-agent"
	routerCgroupBudgetDir = "/sys/fs/cgroup/homelab-agent"
	routerMountedPathsFn  = func() map[string]bool { return mountedPaths() }
	routerEnterBudgetFn   = enterBudget
	routerSetMaxProcs     = runtime.GOMAXPROCS
)

func sameCleanPath(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	return a != "" && b != "" && filepath.Clean(a) == filepath.Clean(b)
}

func isInstalledRouterEnv(dataDir string) bool {
	if strings.TrimSpace(os.Getenv("HOMELAB_ROUTER_MODE")) == "1" {
		return true
	}
	if _, err := os.Stat(routerOpenWrtRelease); err == nil {
		return true
	}
	if initDir := sysx.InitScriptDataDir(routerInitScriptPath); initDir != "" && sameCleanPath(dataDir, initDir) {
		return true
	}
	return false
}

func routerStorageMountForSite(site *config.SiteConfig, dataDir string) string {
	if site == nil {
		return ""
	}
	if p := strings.TrimSpace(site.PrimaryStorageMount()); p != "" {
		return filepath.Clean(p)
	}
	cleanData := ""
	if raw := strings.TrimSpace(dataDir); raw != "" {
		cleanData = filepath.Clean(raw)
	}
	bestMatch := ""
	for _, r := range site.DriveRoots {
		rp := strings.TrimSpace(r.Path)
		if rp == "" {
			continue
		}
		cleanRoot := filepath.Clean(rp)
		if cleanRoot == "/" || cleanRoot == "." {
			continue
		}
		if cleanData != "" && (cleanData == cleanRoot || strings.HasPrefix(cleanData, cleanRoot+string(filepath.Separator))) {
			if len(cleanRoot) > len(bestMatch) {
				bestMatch = cleanRoot
			}
		}
	}
	return bestMatch
}

func routerStorageMount(dataDir string) string {
	return routerStorageMountForSite(activeSite(), dataDir)
}

func routerVolumeReady(dataDir string) bool {
	if !sameCleanPath(dataDir, routerDataDir) {
		return true
	}
	if mount := routerStorageMount(dataDir); mount != "" {
		return routerMountedPathsFn()[mount]
	}
	_, err := os.Stat(dataDir)
	return err == nil
}

// The installed service alone joins this cgroup before starting any workers.
// Leave the root, procd services, networking daemons and Docker untouched.
// Short helpers inherit this budget. Large jobs start inside their own cgroup.
func prepareRouter(cfg Config) error {
	if routerGOOS != "linux" {
		return nil
	}
	exe, err := routerExecutable()
	if err != nil {
		return err
	}
	if exe != "/usr/local/bin/homelab-agent" {
		return nil
	}
	site := activeSite()
	if site.PrimaryStorageMount() == "" && site.RouterDataDirPath() == "" && len(site.DriveRoots) == 0 && cfg.DataDir != "" {
		site = config.Load(cfg.DataDir)
	}
	if expectedDir := site.RouterDataDirPath(); expectedDir != "" {
		routerDataDir = filepath.Clean(expectedDir)
	} else if cfg.DataDir != "" && isInstalledRouterEnv(cfg.DataDir) {
		routerDataDir = filepath.Clean(cfg.DataDir)
		log.Printf("WARN: site.json missing or omits routerDataDir; binding routerDataDir=%s to preserve router protection (cgroup/guardian/policy6)", routerDataDir)
	}
	if !sameCleanPath(cfg.DataDir, routerDataDir) {
		return nil
	}
	if primaryMount := routerStorageMountForSite(site, cfg.DataDir); primaryMount != "" && !routerMountedPathsFn()[filepath.Clean(primaryMount)] {
		return fmt.Errorf("primary storage %s not mounted, refusing to write to the system partition", primaryMount)
	}
	if err := routerEnterBudgetFn(routerCgroupBudgetDir, os.Getpid()); err != nil {
		return err
	}
	installedRouter = true
	if os.Getenv("GOMAXPROCS") == "" {
		routerSetMaxProcs(2)
	}
	return nil
}

func enterBudget(dir string, pid int) error {
	if err := os.Mkdir(dir, 0755); err != nil && !os.IsExist(err) {
		return err
	}
	// Attach last. A deployment without working limits must fail its health
	// check and roll back, never start collecting without resource protection.
	for _, setting := range []struct{ key, value string }{
		{"memory.max", "536870912"},  // 512 MiB hard limit including helpers
		{"memory.high", "402653184"}, // reclaim above 384 MiB
		{"cpu.max", "30000 20000"},   // 1.5 cores, 20ms period
		{"cpu.weight", "25"},
		{"memory.oom.group", "1"}, // no orphaned workers after a cgroup OOM
		{"pids.max", "512"},
		{"cgroup.procs", fmt.Sprint(pid)},
	} {
		f, err := os.OpenFile(filepath.Join(dir, setting.key), os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		_, err = f.WriteString(setting.value + "\n")
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
