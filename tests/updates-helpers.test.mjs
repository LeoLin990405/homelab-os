import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

let helpers;
let vite;

test.before(async () => {
  vite = await createServer({
    configFile: false,
    appType: "custom",
    optimizeDeps: { noDiscovery: true },
    esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
  helpers = await vite.ssrLoadModule("/src/features/updates/updatesHelpers.ts");
});

test.after(() => vite.close());

const sampleHosts = [
  {
    id: "dev-mac",
    name: "Studio Mac",
    group: "workstation",
    role: "control",
    os: "macos",
    online: true,
    manager: "homebrew",
    permission: "ready",
    riskTier: "safe_1click",
    canUpgrade: true,
    requiresConfirm: false,
    upgradableCount: 4,
  },
  {
    id: "linux-box",
    name: "Arch Box",
    group: "server",
    role: "compute",
    os: "linux",
    online: true,
    manager: "pacman",
    permission: "needs_sudo",
    riskTier: "safe_1click",
    canUpgrade: false,
    requiresConfirm: false,
    upgradableCount: 12,
  },
  {
    id: "edge-rt",
    name: "Edge Router",
    group: "network",
    role: "router",
    os: "openwrt",
    online: true,
    manager: "apk",
    permission: "ready",
    riskTier: "guarded_confirm",
    canUpgrade: true,
    requiresConfirm: true,
    upgradableCount: 3,
  },
  {
    id: "nas-fnos",
    name: "Primary NAS",
    group: "nas",
    role: "storage",
    os: "linux",
    online: true,
    manager: "apt",
    permission: "advisory",
    riskTier: "advisory",
    canUpgrade: false,
    requiresConfirm: false,
    upgradableCount: 2,
  },
  {
    id: "nas-ro",
    name: "Readonly NAS",
    group: "nas",
    role: "storage",
    os: "linux",
    online: true,
    manager: "none",
    permission: "readonly",
    riskTier: "readonly",
    canUpgrade: false,
    requiresConfirm: false,
    upgradableCount: 0,
  },
  {
    id: "sleep-pc",
    name: "Standby PC",
    group: "desktop",
    role: "windows",
    os: "windows",
    online: false,
    manager: "winget",
    permission: "offline",
    riskTier: "safe_1click",
    canUpgrade: false,
    requiresConfirm: false,
    upgradableCount: 0,
  },
];

test("countFilterBuckets and matchesUpdateFilter classify ready, sudo, and protected hosts accurately", () => {
  const counts = helpers.countFilterBuckets(sampleHosts);
  assert.deepEqual(counts, {
    all: 6,
    upgradable: 4,
    ready: 2,
    needs_sudo: 1,
    protected: 3,
  });

  assert.deepEqual(
    sampleHosts.filter((h) => helpers.matchesUpdateFilter(h, "ready", "")).map((h) => h.id),
    ["dev-mac", "edge-rt"],
  );
  assert.deepEqual(
    sampleHosts.filter((h) => helpers.matchesUpdateFilter(h, "needs_sudo", "")).map((h) => h.id),
    ["linux-box"],
  );
  assert.deepEqual(
    sampleHosts.filter((h) => helpers.matchesUpdateFilter(h, "protected", "")).map((h) => h.id),
    ["edge-rt", "nas-fnos", "nas-ro"],
  );
  assert.deepEqual(
    sampleHosts.filter((h) => helpers.matchesUpdateFilter(h, "all", "pacman")).map((h) => h.id),
    ["linux-box"],
  );
});

test("isHostReadyForBatch only allows online ready safe_1click hosts with pending packages", () => {
  assert.deepEqual(
    sampleHosts.filter((h) => helpers.isHostReadyForBatch(h)).map((h) => h.id),
    ["dev-mac"],
  );
});

test("sortHostUpdates prioritizes running jobs, ready safe_1click, guarded, sudo, advisory, readonly, offline", () => {
  const withRunning = [
    ...sampleHosts,
    {
      id: "k3s-a",
      name: "K3s Node A",
      os: "linux",
      online: true,
      manager: "apt",
      permission: "ready",
      riskTier: "safe_1click",
      canUpgrade: true,
      requiresConfirm: false,
      upgradableCount: 7,
      lastUpgradeJob: { id: "j1", host: "k3s-a", cmd: "machine.upgrade", status: "running", startedAt: Date.now() },
    },
  ];
  const sortedIds = helpers.sortHostUpdates(withRunning).map((h) => h.id);
  assert.deepEqual(sortedIds, ["k3s-a", "dev-mac", "edge-rt", "linux-box", "nas-fnos", "nas-ro", "sleep-pc"]);
});

test("filterUpgradeJobs, hasRunningUpgradeJob, formatManagerLabel, and formatElapsedMs work as expected", () => {
  const jobs = [
    { id: "job-1", host: "dev-mac", label: "upgrade:dev-mac", cmd: "machine.upgrade", status: "running", startedAt: Date.now() - 5000 },
    { id: "job-2", host: "linux-box", label: "build", cmd: "cargo build", status: "running", startedAt: Date.now() - 2000 },
    { id: "job-3", host: "edge-rt", label: "upgrade:edge-rt", cmd: "machine.upgrade", status: "ok", durationMs: 65000, startedAt: Date.now() - 70000 },
  ];
  const upg = helpers.filterUpgradeJobs(jobs);
  assert.deepEqual(upg.map((j) => j.id), ["job-1", "job-3"]);
  assert.equal(helpers.hasRunningUpgradeJob(jobs), true);
  assert.equal(helpers.hasRunningUpgradeJob([jobs[1], jobs[2]]), false);

  assert.equal(helpers.formatManagerLabel("macos", "homebrew"), "macOS / Homebrew");
  assert.equal(helpers.formatManagerLabel("openwrt", "apk"), "OpenWrt / apk");
  assert.equal(helpers.formatManagerLabel("linux", "pacman"), "Linux / pacman");
  assert.equal(helpers.formatManagerLabel("linux", "none"), "Linux");
  assert.equal(helpers.formatElapsedMs(420), "420ms");
  assert.equal(helpers.formatElapsedMs(4500), "4.5s");
  assert.equal(helpers.formatElapsedMs(125000), "2m 5s");
});
