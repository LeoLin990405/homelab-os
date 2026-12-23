package main

import (
	"bytes"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab-agent/internal/config"
)

func saveRouterBudgetGlobals(t *testing.T) {
	t.Helper()
	origInstalled := installedRouter
	origDataDir := routerDataDir
	origGOOS := routerGOOS
	origExe := routerExecutable
	origOpenWrt := routerOpenWrtRelease
	origInitScript := routerInitScriptPath
	origBudgetDir := routerCgroupBudgetDir
	origMounted := routerMountedPathsFn
	origEnter := routerEnterBudgetFn
	origMaxProcs := routerSetMaxProcs
	origSite := activeSite()

	t.Cleanup(func() {
		installedRouter = origInstalled
		routerDataDir = origDataDir
		routerGOOS = origGOOS
		routerExecutable = origExe
		routerOpenWrtRelease = origOpenWrt
		routerInitScriptPath = origInitScript
		routerCgroupBudgetDir = origBudgetDir
		routerMountedPathsFn = origMounted
		routerEnterBudgetFn = origEnter
		routerSetMaxProcs = origMaxProcs
		setActiveSite(origSite)
	})
}

func TestRouterBudgetSameCleanPath(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want bool
	}{
		{name: "identical", a: "/srv/app/agent", b: "/srv/app/agent", want: true},
		{name: "trailing slash and spaces", a: " /srv/app/agent/ ", b: "/srv/app/./agent", want: true},
		{name: "different paths", a: "/srv/app/agent", b: "/srv/app/other", want: false},
		{name: "empty left", a: "", b: "/srv/app/agent", want: false},
		{name: "empty right", a: "/srv/app/agent", b: "   ", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameCleanPath(tc.a, tc.b); got != tc.want {
				t.Fatalf("sameCleanPath(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestRouterBudgetStorageMount(t *testing.T) {
	saveRouterBudgetGlobals(t)

	cases := []struct {
		name    string
		site    *config.SiteConfig
		dataDir string
		want    string
	}{
		{
			name:    "nil site returns empty",
			site:    nil,
			dataDir: "/mnt/lab-app/agent",
			want:    "",
		},
		{
			name:    "neutral default does not guess /mnt prefix",
			site:    config.Default(),
			dataDir: "/mnt/lab-app/apps/hl-home",
			want:    "",
		},
		{
			name: "explicit primaryStorageMount wins",
			site: &config.SiteConfig{
				StorageMounts: config.StorageMountsConfig{PrimaryMount: "/srv/primary/"},
				DriveRoots:    []config.DriveRoot{{Key: "app", Path: "/srv/other"}},
			},
			dataDir: "/srv/other/agent",
			want:    "/srv/primary",
		},
		{
			name: "matches deepest DriveRoot when primaryMount unset",
			site: &config.SiteConfig{
				DriveRoots: []config.DriveRoot{
					{Key: "root", Path: "/"},
					{Key: "parent", Path: "/srv"},
					{Key: "app", Path: "/srv/storage-app", RequireMount: true},
					{Key: "blank", Path: "   "},
				},
			},
			dataDir: "/srv/storage-app/apps/hl-home",
			want:    "/srv/storage-app",
		},
		{
			name: "unmatched dataDir outside DriveRoots returns empty",
			site: &config.SiteConfig{
				DriveRoots: []config.DriveRoot{
					{Key: "data", Path: "/srv/data-disk", RequireMount: true},
				},
			},
			dataDir: "/var/lib/homelab-agent",
			want:    "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.site != nil {
				tc.site.Normalize()
			}
			got := routerStorageMountForSite(tc.site, tc.dataDir)
			if got != tc.want {
				t.Fatalf("routerStorageMountForSite(%q) = %q, want %q", tc.dataDir, got, tc.want)
			}
			if tc.site != nil {
				setActiveSite(tc.site)
				if gotActive := routerStorageMount(tc.dataDir); gotActive != tc.want {
					t.Fatalf("routerStorageMount(%q) = %q, want %q", tc.dataDir, gotActive, tc.want)
				}
			}
		})
	}
}

func TestRouterBudgetIsInstalledRouterEnv(t *testing.T) {
	saveRouterBudgetGlobals(t)
	tmp := t.TempDir()
	missingFile := filepath.Join(tmp, "missing")
	openwrtFile := filepath.Join(tmp, "openwrt_release")
	if err := os.WriteFile(openwrtFile, []byte("DISTRIB_ID='OpenWrt'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	initFile := filepath.Join(tmp, "homelab-agent.init")
	if err := os.WriteFile(initFile, []byte("procd_set_param command /usr/local/bin/homelab-agent -data /srv/lab/agent\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name       string
		envMode    string
		openwrt    string
		initScript string
		dataDir    string
		want       bool
	}{
		{
			name:       "HOMELAB_ROUTER_MODE=1 enables router mode",
			envMode:    "1",
			openwrt:    missingFile,
			initScript: missingFile,
			dataDir:    "/srv/any",
			want:       true,
		},
		{
			name:       "openwrt_release file present",
			envMode:    "",
			openwrt:    openwrtFile,
			initScript: missingFile,
			dataDir:    "/srv/any",
			want:       true,
		},
		{
			name:       "init script -data matches dataDir",
			envMode:    "",
			openwrt:    missingFile,
			initScript: initFile,
			dataDir:    "/srv/lab/agent/",
			want:       true,
		},
		{
			name:       "init script -data mismatches dataDir",
			envMode:    "",
			openwrt:    missingFile,
			initScript: initFile,
			dataDir:    "/srv/lab/other",
			want:       false,
		},
		{
			name:       "dev host without env openwrt or init script",
			envMode:    "0",
			openwrt:    missingFile,
			initScript: missingFile,
			dataDir:    "/srv/lab/agent",
			want:       false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOMELAB_ROUTER_MODE", tc.envMode)
			routerOpenWrtRelease = tc.openwrt
			routerInitScriptPath = tc.initScript
			if got := isInstalledRouterEnv(tc.dataDir); got != tc.want {
				t.Fatalf("isInstalledRouterEnv(%q) = %v, want %v", tc.dataDir, got, tc.want)
			}
		})
	}
}

func TestRouterBudgetVolumeReady(t *testing.T) {
	saveRouterBudgetGlobals(t)
	tmp := t.TempDir()
	existingDir := filepath.Join(tmp, "existing-data")
	if err := os.MkdirAll(existingDir, 0o700); err != nil {
		t.Fatal(err)
	}
	missingDir := filepath.Join(tmp, "missing-data")

	cases := []struct {
		name         string
		routerDir    string
		dataDir      string
		primaryMount string
		mounted      map[string]bool
		want         bool
	}{
		{
			name:         "non-router dataDir is always ready",
			routerDir:    "/srv/app/agent",
			dataDir:      "/tmp/dev-agent",
			primaryMount: "/srv/app",
			mounted:      map[string]bool{},
			want:         true,
		},
		{
			name:         "configured mount present",
			routerDir:    "/srv/app/agent",
			dataDir:      "/srv/app/agent",
			primaryMount: "/srv/app",
			mounted:      map[string]bool{"/srv/app": true},
			want:         true,
		},
		{
			name:         "configured mount missing",
			routerDir:    "/srv/app/agent",
			dataDir:      "/srv/app/agent",
			primaryMount: "/srv/app",
			mounted:      map[string]bool{"/srv/other": true},
			want:         false,
		},
		{
			name:         "no primaryMount falls back to existing dataDir stat",
			routerDir:    existingDir,
			dataDir:      existingDir,
			primaryMount: "",
			mounted:      map[string]bool{},
			want:         true,
		},
		{
			name:         "no primaryMount fails when dataDir missing",
			routerDir:    missingDir,
			dataDir:      missingDir,
			primaryMount: "",
			mounted:      map[string]bool{},
			want:         false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			routerDataDir = tc.routerDir
			site := config.Default()
			site.StorageMounts.PrimaryMount = tc.primaryMount
			site.Normalize()
			setActiveSite(site)
			routerMountedPathsFn = func() map[string]bool { return tc.mounted }
			if got := routerVolumeReady(tc.dataDir); got != tc.want {
				t.Fatalf("routerVolumeReady(%q) = %v, want %v", tc.dataDir, got, tc.want)
			}
		})
	}
}

type prepareRouterScenario struct {
	name            string
	goos            string
	exe             string
	exeErr          error
	envRouterMode   string
	initScript      string
	dataDir         string
	mounted         map[string]bool
	enterErr        error
	wantErrSubstr   string
	wantInstalled   bool
	wantEnterCalled bool
	wantMaxProcs    int
	wantWarnLog     bool
}

func runPrepareRouterScenario(t *testing.T, missingFile string, tc prepareRouterScenario) {
	t.Helper()
	saveRouterBudgetGlobals(t)
	installedRouter = false
	routerDataDir = "/var/lib/homelab-agent"
	setActiveSite(config.Default())
	routerGOOS = tc.goos
	routerExecutable = func() (string, error) { return tc.exe, tc.exeErr }
	routerOpenWrtRelease = missingFile
	routerInitScriptPath = tc.initScript
	routerMountedPathsFn = func() map[string]bool { return tc.mounted }
	t.Setenv("HOMELAB_ROUTER_MODE", tc.envRouterMode)
	t.Setenv("GOMAXPROCS", "")

	enterCalled := false
	routerEnterBudgetFn = func(dir string, pid int) error {
		enterCalled = true
		if dir != routerCgroupBudgetDir || pid <= 0 {
			t.Errorf("unexpected enterBudget args: dir=%q pid=%d", dir, pid)
		}
		return tc.enterErr
	}
	maxProcsGot := 0
	routerSetMaxProcs = func(n int) int {
		maxProcsGot = n
		return n
	}

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	err := prepareRouter(Config{DataDir: tc.dataDir})
	if tc.wantErrSubstr != "" {
		if err == nil || !strings.Contains(err.Error(), tc.wantErrSubstr) {
			t.Fatalf("prepareRouter() err = %v, want substring %q", err, tc.wantErrSubstr)
		}
	} else if err != nil {
		t.Fatalf("prepareRouter() unexpected error: %v", err)
	}
	if installedRouter != tc.wantInstalled {
		t.Fatalf("installedRouter = %v, want %v", installedRouter, tc.wantInstalled)
	}
	if enterCalled != tc.wantEnterCalled {
		t.Fatalf("enterBudget called = %v, want %v", enterCalled, tc.wantEnterCalled)
	}
	if maxProcsGot != tc.wantMaxProcs {
		t.Fatalf("GOMAXPROCS set = %d, want %d", maxProcsGot, tc.wantMaxProcs)
	}
	if tc.wantWarnLog && !strings.Contains(logBuf.String(), "WARN: site.json missing or omits routerDataDir") {
		t.Fatalf("expected WARN log, got %q", logBuf.String())
	}
}

func TestRouterBudgetPrepareRouter(t *testing.T) {
	tmp := t.TempDir()
	missingFile := filepath.Join(tmp, "missing")

	siteDir := filepath.Join(tmp, "site-present")
	if err := os.MkdirAll(siteDir, 0o700); err != nil {
		t.Fatal(err)
	}
	siteJSON := `{"storageMounts":{"primaryMount":"/srv/lab-primary","routerDataDir":"` + siteDir + `"}}`
	if err := os.WriteFile(filepath.Join(siteDir, "site.json"), []byte(siteJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	noSiteDir := filepath.Join(tmp, "no-site")
	if err := os.MkdirAll(noSiteDir, 0o700); err != nil {
		t.Fatal(err)
	}

	initMatch := filepath.Join(tmp, "init-match")
	if err := os.WriteFile(initMatch, []byte("procd_set_param command /usr/local/bin/homelab-agent -data "+noSiteDir+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	initMismatch := filepath.Join(tmp, "init-mismatch")
	if err := os.WriteFile(initMismatch, []byte("procd_set_param command /usr/local/bin/homelab-agent -data /srv/different/dir\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []prepareRouterScenario{
		{
			name:            "a) site.json present with routerDataDir and mounted storage",
			goos:            "linux",
			exe:             "/usr/local/bin/homelab-agent",
			initScript:      missingFile,
			dataDir:         siteDir,
			mounted:         map[string]bool{"/srv/lab-primary": true},
			wantInstalled:   true,
			wantEnterCalled: true,
			wantMaxProcs:    2,
		},
		{
			name:          "a2) site.json present but primaryMount unmounted refuses start",
			goos:          "linux",
			exe:           "/usr/local/bin/homelab-agent",
			initScript:    missingFile,
			dataDir:       siteDir,
			mounted:       map[string]bool{},
			wantErrSubstr: "not mounted",
		},
		{
			name:            "b) site.json missing + HOMELAB_ROUTER_MODE=1 preserves router protection",
			goos:            "linux",
			exe:             "/usr/local/bin/homelab-agent",
			envRouterMode:   "1",
			initScript:      missingFile,
			dataDir:         noSiteDir,
			mounted:         map[string]bool{},
			wantInstalled:   true,
			wantEnterCalled: true,
			wantMaxProcs:    2,
			wantWarnLog:     true,
		},
		{
			name:            "c1) site.json missing + init script -data matching",
			goos:            "linux",
			exe:             "/usr/local/bin/homelab-agent",
			initScript:      initMatch,
			dataDir:         noSiteDir,
			mounted:         map[string]bool{},
			wantInstalled:   true,
			wantEnterCalled: true,
			wantMaxProcs:    2,
			wantWarnLog:     true,
		},
		{
			name:       "c2) site.json missing + init script -data mismatching skips router mode",
			goos:       "linux",
			exe:        "/usr/local/bin/homelab-agent",
			initScript: initMismatch,
			dataDir:    noSiteDir,
			mounted:    map[string]bool{},
		},
		{
			name:       "d1) non-router dev host (darwin)",
			goos:       "darwin",
			exe:        "/usr/local/bin/homelab-agent",
			initScript: missingFile,
			dataDir:    siteDir,
			mounted:    map[string]bool{"/srv/lab-primary": true},
		},
		{
			name:       "d2) non-router dev binary path on linux",
			goos:       "linux",
			exe:        "/tmp/go-build/homelab-agent",
			initScript: missingFile,
			dataDir:    siteDir,
			mounted:    map[string]bool{"/srv/lab-primary": true},
		},
		{
			name:          "executable error propagates",
			goos:          "linux",
			exeErr:        errors.New("exe lookup failed"),
			initScript:    missingFile,
			dataDir:       siteDir,
			wantErrSubstr: "exe lookup failed",
		},
		{
			name:            "enterBudget failure propagates without setting installedRouter",
			goos:            "linux",
			exe:             "/usr/local/bin/homelab-agent",
			initScript:      missingFile,
			dataDir:         siteDir,
			mounted:         map[string]bool{"/srv/lab-primary": true},
			enterErr:        errors.New("cgroup write failed"),
			wantErrSubstr:   "cgroup write failed",
			wantEnterCalled: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runPrepareRouterScenario(t, missingFile, tc)
		})
	}
}

func TestRouterBudgetEnterBudget(t *testing.T) {
	t.Run("writes all cgroup limit files", func(t *testing.T) {
		cgDir := filepath.Join(t.TempDir(), "cgroup-homelab")
		if err := os.MkdirAll(cgDir, 0o755); err != nil {
			t.Fatal(err)
		}
		keys := []string{"memory.max", "memory.high", "cpu.max", "cpu.weight", "memory.oom.group", "pids.max", "cgroup.procs"}
		for _, k := range keys {
			if err := os.WriteFile(filepath.Join(cgDir, k), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := enterBudget(cgDir, 4242); err != nil {
			t.Fatalf("enterBudget() error: %v", err)
		}
		gotProcs, err := os.ReadFile(filepath.Join(cgDir, "cgroup.procs"))
		if err != nil || strings.TrimSpace(string(gotProcs)) != "4242" {
			t.Fatalf("cgroup.procs = %q (%v), want 4242", string(gotProcs), err)
		}
		gotMem, err := os.ReadFile(filepath.Join(cgDir, "memory.max"))
		if err != nil || strings.TrimSpace(string(gotMem)) != "536870912" {
			t.Fatalf("memory.max = %q (%v), want 536870912", string(gotMem), err)
		}
	})

	t.Run("fails when cgroup files absent", func(t *testing.T) {
		cgDir := filepath.Join(t.TempDir(), "new-cgroup")
		if err := enterBudget(cgDir, 1234); err == nil {
			t.Fatal("expected error when cgroup control files do not exist")
		}
	})

	t.Run("fails when parent path is a regular file", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "blocker")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := enterBudget(filepath.Join(blocker, "cg"), 1234); err == nil {
			t.Fatal("expected error when Mkdir fails")
		}
	})
}
