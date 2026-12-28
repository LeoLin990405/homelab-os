import assert from "node:assert/strict";
import test from "node:test";
import {
  dedupeHumanMounts,
  formatHumanJobDuration,
  formatPowerOnHours,
  isNoiseCacheItem,
  isNoiseProcess,
  isNoiseRouterIface,
  resolveComputeNodeStatus,
  resolveComputeRoleSummary,
  resolveDiskHealthLabel,
  resolveEgressLane,
  resolveFieldLabel,
  resolveJobStatus,
  resolveManagedJobSummary,
  resolveMountLabel,
  resolveOpsDetailText,
  resolveOsDisplayName,
  resolvePortPurpose,
  resolveProxyGroup,
  resolveProxyMode,
  resolveRouterIface,
  resolveServiceOrProcess,
  resolveStorageRoleLabel,
  resolveThermalDriver,
  resolveThermalGuardStatus,
  resolveThermalPolicy,
  resolveWorkloadCategory,
  wanDisplayLabel,
} from "../src/semantic/index.ts";

test("network ontology maps WAN, interfaces, proxy modes, groups and egress lanes to plain Chinese", () => {
  assert.equal(wanDisplayLabel(), "宽带外网");
  assert.equal(isNoiseRouterIface("lo", "127.0.0.1/8"), true);
  assert.equal(resolveRouterIface("eth0").label, "上级宽带口 (WAN)");
  assert.equal(resolveRouterIface("br-lan").label, "局域网桥接 (LAN)");
  assert.equal(resolveRouterIface("singtun0").label, "智能分流虚拟口");
  assert.equal(resolveProxyMode("rule", true), "智能分流");
  assert.equal(resolveProxyMode("global", true), "全局代理");
  assert.equal(resolveProxyMode("direct", true), "全量直连");
  assert.equal(resolveProxyMode("rule", false), "引擎离线");
  assert.equal(resolveProxyGroup("ai-us"), "美国 AI");
  assert.equal(resolveProxyGroup("bulk"), "大流量下载");
  assert.equal(resolveEgressLane("residential"), "AI 住宅专线");
});

test("system ontology filters probe noise and translates services, mounts, and ports", () => {
  assert.equal(isNoiseProcess("head"), true);
  assert.equal(isNoiseProcess("sort"), true);
  assert.equal(isNoiseProcess("sing-box"), false);
  assert.equal(resolveServiceOrProcess("dropbear").label, "SSH 远程登录");
  assert.equal(resolveServiceOrProcess("dnsmasq").label, "DNS 与局域网分址");
  assert.equal(resolveServiceOrProcess("sing-box").label, "智能分流引擎");
  assert.equal(resolveMountLabel("/"), "系统主盘");
  assert.equal(resolvePortPurpose(9090, "sing-box"), "分流核心控制口");
  assert.equal(dedupeHumanMounts([
    { mount: "/", fs: "overlayfs:/overlay", usedGb: 0.5, totalGb: 105, usedPct: 0.5 },
    { mount: "/overlay", fs: "/dev/mmcblk1p3", usedGb: 0.5, totalGb: 105, usedPct: 0.5 },
    { mount: "/tmp", fs: "tmpfs", usedGb: 0, totalGb: 1.9, usedPct: 0 },
  ]).length, 1);
  assert.equal(isNoiseCacheItem({ target: "tmp", label: "OpenWrt /tmp RAMFS", sizeMb: 0.3 }), true);
  assert.equal(resolveThermalDriver("macos-smc"), "苹果本机温控");
  assert.equal(resolveThermalDriver("router-sysfs-ssh"), "路由器温度传感");
  assert.equal(resolveThermalPolicy("server_balanced"), "均衡散热策略");
  assert.equal(resolveThermalGuardStatus({ hardGuard: "clear", hasReading: true }).label, "正常");
  assert.equal(resolveThermalGuardStatus({ hardGuard: "clear", isStandby: true, hasReading: false }).label, "按需休眠");
  assert.equal(resolveOpsDetailText("CrossDesk DUP!"), "检测到重复远程桌面实例");
  assert.equal(resolveOpsDetailText("local · UP (52888=OPEN) · RUN/CLI"), "本机直连 · 桌面端口开放 · 浏览器运行中");
  assert.equal(resolveOpsDetailText("OK (249ms, load=0.79) · N/A (SSH-only) · N/A (SSH-only)"), "响应 249 毫秒 · 纯命令行路由模式");
  assert.equal(resolveStorageRoleLabel("vector"), "向量检索");
  assert.equal(resolveDiskHealthLabel("PASSED", false).label, "健康");
  assert.equal(resolveDiskHealthLabel(undefined, true).label, "休眠免检");
  assert.equal(formatPowerOnHours(2400), "通电 100 天");
});

test("compute and field ontologies translate job statuses, categories, and telemetry keys cleanly", () => {
  assert.equal(resolveJobStatus("ok").label, "已完成");
  assert.equal(resolveJobStatus("running").label, "运行中");
  assert.equal(resolveJobStatus("cancelled").label, "已取消");
  assert.equal(resolveJobStatus("error").label, "执行失败");
  assert.equal(resolveWorkloadCategory("agent"), "AI 代理");
  assert.equal(resolveWorkloadCategory("compile"), "代码编译");
  assert.equal(resolveComputeNodeStatus("idle", 32).label, "空闲可用");
  assert.equal(resolveComputeNodeStatus("idle", 1.9).label, "轻量空闲");
  assert.equal(resolveComputeNodeStatus("unmonitored").label, "待接入监控");
  assert.equal(resolveOsDisplayName("macos"), "macOS");
  assert.equal(resolveComputeRoleSummary("24×7 常驻分身 (macOS)", "macos"), "24×7 常驻分身 (macOS)");
  assert.equal(resolveComputeRoleSummary("香港节点", "linux"), "香港节点 · Linux");
  assert.equal(resolveServiceOrProcess("python").label, "Python 计算进程");
  assert.equal(resolveServiceOrProcess("rustc").label, "Rust 编译器");
  assert.equal(resolveManagedJobSummary({ label: "upgrade:nucbox", cmd: "machine.upgrade nucbox" }).title, "执行系统软件更新");
  assert.equal(resolveManagedJobSummary({ label: "mcp-v42-smoke", cmd: "uname -s" }).title, "远程通道连通性自检");
  assert.equal(resolveManagedJobSummary({ label: "omarchy-hello", cmd: "omarchy-version" }).title, "查询 Omarchy 系统版本");
  assert.equal(formatHumanJobDuration(295000), "4 分 55 秒");
  assert.equal(resolveFieldLabel("durationMs"), "耗时(毫秒)");
  assert.equal(resolveFieldLabel("unknown_future_field"), "unknown_future_field");
});
