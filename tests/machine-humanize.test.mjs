import assert from "node:assert/strict";
import test from "node:test";
import {
  dedupeHumanMounts,
  humanizeMountLabel,
  humanizePortPurpose,
  humanizeRouterIface,
  humanizeServiceOrProcess,
  isNoiseCacheItem,
  isNoiseProcess,
  isNoiseRouterIface,
} from "../src/features/machines/machineHumanize.ts";

test("noise processes and loopback router interfaces are filtered out", () => {
  assert.equal(isNoiseProcess("head"), true);
  assert.equal(isNoiseProcess("sort"), true);
  assert.equal(isNoiseProcess("sh"), true);
  assert.equal(isNoiseProcess("sing-box"), false);
  assert.equal(isNoiseRouterIface("lo", "127.0.0.1/8"), true);
  assert.equal(isNoiseRouterIface("eth0", "192.168.100.94/24"), false);
});

test("router interfaces, services, mounts, and ports translate into plain Chinese", () => {
  assert.equal(humanizeRouterIface("eth0").label, "上级宽带口 (WAN)");
  assert.equal(humanizeRouterIface("br-lan").label, "局域网桥接 (LAN)");
  assert.equal(humanizeRouterIface("singtun0").label, "智能分流虚拟口");
  assert.equal(humanizeServiceOrProcess("dropbear").label, "SSH 远程登录");
  assert.equal(humanizeServiceOrProcess("dnsmasq").label, "DNS 与局域网分址");
  assert.equal(humanizeServiceOrProcess("sing-box").label, "智能分流引擎");
  assert.equal(humanizeServiceOrProcess("python3.12", "omlx-server").label, "oMLX 本地模型服务");
  assert.equal(humanizeServiceOrProcess("python3.14", "/opt/python /home/u/.blurt/skill/scripts/transcribe.py serve").label, "Blurt 语音听写");
  assert.equal(humanizeServiceOrProcess("python3.14", "/opt/python /home/u/.blurt/skill/scripts/polish.py serve").label, "Blurt 文本润色");
  assert.equal(humanizeServiceOrProcess("llama-omni-server", "/opt/llama-omni-server -m MiniCPM-o.gguf").label, "MiniCPM-o 多模态模型");
  assert.equal(humanizeServiceOrProcess("com.apple.Virtualization.VirtualMachine").label, "OrbStack / 虚拟化容器");
  assert.equal(humanizeServiceOrProcess("WindowServer").label, "macOS 窗口合成器");
  assert.equal(humanizeServiceOrProcess("mds_stores").label, "Spotlight 索引服务");
  assert.equal(humanizeMountLabel("/"), "系统主盘");
  assert.equal(humanizePortPurpose(22, "dropbear"), "SSH 远程登录");
  assert.equal(humanizePortPurpose(9090, "sing-box"), "分流核心控制口");
});

test("dedupeHumanMounts collapses duplicate OpenWrt overlayfs and skips low-usage tmpfs", () => {
  const deduped = dedupeHumanMounts([
    { mount: "/", fs: "overlayfs:/overlay", usedGb: 0.5, totalGb: 105, usedPct: 0.5 },
    { mount: "/overlay", fs: "/dev/mmcblk1p3", usedGb: 0.5, totalGb: 105, usedPct: 0.5 },
    { mount: "/tmp", fs: "tmpfs", usedGb: 0.0, totalGb: 1.9, usedPct: 0.0 },
  ]);
  assert.equal(deduped.length, 1);
  assert.equal(deduped[0].label, "系统主盘");
  assert.equal(isNoiseCacheItem({ target: "tmp", label: "OpenWrt /tmp RAMFS", sizeMb: 0.3, note: "Ephemeral router tmpfs (read-only inventory)" }), true);
  assert.equal(isNoiseCacheItem({ target: "go_build", label: "Go 编译缓存", sizeMb: 420 }), false);
});
