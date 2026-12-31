import { useCallback, useEffect, useRef, useState } from "react";
import { tr } from "../i18n/index.ts";
import type { FleetNode } from "../types/network";
import {
  runControlPlaneAction,
  type MachineMemoryInspectResult,
  type MachineStorageInspectResult,
} from "../engine/api/controlPlaneApi";
import {
  dedupeHumanMounts,
  humanizeServiceOrProcess,
  isNoiseCacheItem,
  isNoiseProcess,
} from "../features/machines/machineHumanize";
import {
  InstrumentPanel,
  SegmentedCapacityBar,
  type CapacitySegment,
} from "./v5/UniFiPrimitives";

function fmtSizeMb(mb: number): string {
  if (!Number.isFinite(mb) || mb <= 0) return "0 MB";
  return mb >= 1024 ? `${(mb / 1024).toFixed(2)} GB` : `${mb >= 100 ? Math.round(mb) : mb.toFixed(1)} MB`;
}

function fmtSizeGb(gb: number): string {
  if (!Number.isFinite(gb) || gb <= 0) return "0 GB";
  return gb >= 1024 ? `${(gb / 1024).toFixed(2)} TB` : `${gb >= 100 ? gb.toFixed(1) : gb.toFixed(1)} GB`;
}

function canInspectResourceHost(node: FleetNode): boolean {
  const lowId = node.id.toLowerCase();
  const tags = (node.tags ?? []).map((t) => t.toLowerCase());
  if (tags.some((t) => ["ap", "ilo", "bmc", "web", "http"].includes(t))) return false;
  if (lowId.startsWith("ap-") || lowId.endsWith("-ilo") || lowId.endsWith("-lancedb") || lowId === "gatus") {
    return false;
  }
  return true;
}

function MemoryOverviewBlock({ memory }: { memory: MachineMemoryInspectResult }) {
  const total = Math.max(memory.totalGb || 0, 0.1);
  const used = Math.max(0, Math.min(total, memory.usedGb ?? 0));
  const wired = Math.max(0, Math.min(used, memory.wiredGb ?? 0));
  const compressed = Math.max(0, Math.min(used - wired, memory.compressedGb ?? 0));
  const appMem = Math.max(0, used - wired - compressed);
  // Cached file pages are reclaimable headroom inside (total - used) on both macOS Activity Monitor and Linux MemAvailable
  const rawCache = Math.max(0, memory.cacheGb ?? 0);
  const displayCache = Math.min(rawCache, Math.max(0, total - used));
  const avail = Math.max(0, memory.availGb ?? Math.max(0, total - used));
  const isMac = (memory.os || "").toLowerCase() === "macos";

  const pressureTone =
    memory.pressure === "high"
      ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
      : memory.pressure === "elevated"
        ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
        : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]";
  const pressureLabel =
    memory.pressure === "high" ? tr("高压") : memory.pressure === "elevated" ? tr("偏高") : tr("充裕");

  const segments: CapacitySegment[] = [];
  if (appMem > 0.05) {
    segments.push({ id: "app", label: tr("应用内存"), value: appMem, tone: "blue", displayValue: `${appMem.toFixed(1)}G` });
  }
  if (wired > 0.05) {
    segments.push({
      id: "wired",
      label: isMac ? tr("系统与显存常驻") : tr("系统常驻"),
      value: wired,
      tone: "default",
      displayValue: `${wired.toFixed(1)}G`,
    });
  }
  if (compressed > 0.05) {
    segments.push({
      id: "compressed",
      label: tr("内存压缩"),
      value: compressed,
      tone: "warn",
      displayValue: `${compressed.toFixed(1)}G`,
    });
  }
  if (displayCache > 0.05) {
    segments.push({
      id: "cache",
      label: tr("可回收缓存"),
      value: displayCache,
      tone: "ok",
      displayValue: `${displayCache.toFixed(1)}G`,
    });
  }

  const meaningfulProcs = (memory.topMemProcs ?? []).filter((p) => !isNoiseProcess(p.name)).slice(0, 8);
  const maxProcMb = Math.max(1, ...meaningfulProcs.map((p) => p.rssMb || 0));
  const ollama = memory.ollamaLoaded ?? [];

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
            {tr("内存占用与主要程序")}
          </span>
          <span className={`u5-badge ${pressureTone}`}>{pressureLabel}</span>
          {(memory.oomEvents ?? 0) > 0 && (
            <span className="u5-badge bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]">
              {tr("内存溢出 {0} 次", memory.oomEvents!)}
            </span>
          )}
        </div>
        <div className="u5-mono flex flex-wrap items-center gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          <span>
            {tr("已用")} {fmtSizeGb(used)} / {fmtSizeGb(total)}
          </span>
          <span className="text-[var(--u5-ink-3)]">·</span>
          <span className="text-[var(--u5-ok)]">
            {tr("可用")} {avail.toFixed(1)}G
          </span>
          {(memory.swapUsedGb ?? 0) >= 0.1 && (
            <>
              <span className="text-[var(--u5-ink-3)]">·</span>
              <span className="text-[var(--u5-ink-3)]">Swap {(memory.swapUsedGb ?? 0).toFixed(1)}G</span>
            </>
          )}
        </div>
      </div>

      <SegmentedCapacityBar total={total} segments={segments} unit="G" heightClass="h-2.5" />

      {ollama.length > 0 && (
        <div className="flex flex-col gap-1 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-3 py-2 text-[length:var(--u5-fs-xs)]">
          <span className="font-semibold text-[var(--u5-ink)]">
            {tr("已加载的本地模型")} ({ollama.length})
          </span>
          {ollama.map((m) => (
            <div key={m.name} className="flex items-center justify-between gap-2 u5-mono text-[var(--u5-ink-2)]">
              <span className="truncate font-medium text-[var(--u5-ink)]">{m.name}</span>
              <span className="shrink-0">{[m.size, m.processor].filter(Boolean).join(" / ")}</span>
            </div>
          ))}
        </div>
      )}

      {meaningfulProcs.length > 0 && (
        <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
          {meaningfulProcs.map((proc) => {
            const human = humanizeServiceOrProcess(proc.name, proc.cmd);
            const barRatio = Math.max(0.03, Math.min(1, (proc.rssMb || 0) / maxProcMb));
            const highShare = proc.memPct >= 25;
            return (
              <div key={`${proc.pid}-${proc.name}`} className="flex items-center justify-between gap-3 py-1.5">
                <div className="flex min-w-0 items-center gap-2">
                  <span title={proc.cmd || proc.name} className="truncate font-medium text-[var(--u5-ink)]">
                    {human.label}
                  </span>
                  {human.technical && human.technical !== human.label && (
                    <span className="u5-mono shrink-0 truncate text-[var(--u5-ink-3)]">{human.technical}</span>
                  )}
                </div>
                <div className="u5-mono flex shrink-0 items-center gap-2.5 whitespace-nowrap">
                  <div className="hidden h-1.5 w-[52px] overflow-hidden rounded-full bg-[var(--u5-pill-track)] sm:block">
                    <div
                      className={`h-full rounded-full ${highShare ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-blue)]"}`}
                      style={{ width: `${(barRatio * 100).toFixed(1)}%` }}
                    />
                  </div>
                  <span className="min-w-[66px] text-right text-[var(--u5-ink)]">{fmtSizeMb(proc.rssMb)}</span>
                  <span className="w-[44px] text-right text-[var(--u5-ink-3)]">{proc.memPct.toFixed(1)}%</span>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

function StorageOverviewBlock({ storage }: { storage: MachineStorageInspectResult }) {
  const mounts = dedupeHumanMounts(storage.mounts ?? []);
  const caches = (storage.caches ?? []).filter((c) => !isNoiseCacheItem(c));

  return (
    <div className="flex flex-col gap-3">
      <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
        {tr("磁盘空间与可回收缓存")}
      </span>

      {mounts.length > 0 ? (
        <div className="flex flex-col gap-2.5 border-t border-[var(--u5-hairline)] pt-2.5">
          {mounts.slice(0, 6).map((m) => (
            <div key={m.mount} className="flex flex-col gap-1">
              <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                <span className="truncate font-medium text-[var(--u5-ink)]">{m.label}</span>
                <span className="u5-mono shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">
                  {fmtSizeGb(m.usedGb)} / {fmtSizeGb(m.totalGb)} ({m.usedPct.toFixed(1)}%)
                </span>
              </div>
              <div className="u5-meter-track">
                <div
                  className={`u5-meter-fill ${
                    m.usedPct >= 92 ? "bg-[var(--u5-bad)]" : m.usedPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ok)]"
                  }`}
                  style={{ transform: `scaleX(${Math.max(0.02, Math.min(1, m.usedPct / 100))})` }}
                />
              </div>
            </div>
          ))}
        </div>
      ) : (
        <div className="border-t border-[var(--u5-hairline)] py-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("暂无磁盘空间读数")}
        </div>
      )}

      {caches.length > 0 && (
        <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
          {caches.map((c) => (
            <div key={`${c.target}-${c.path}`} className="flex items-center justify-between gap-2 py-2">
              <span className="truncate text-[var(--u5-ink-2)]">{c.label || c.target}</span>
              <span className="u5-mono shrink-0 text-[var(--u5-ink)]">{fmtSizeMb(c.sizeMb)}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

export function MachineResourcePanel({
  node,
}: {
  node: FleetNode;
  autoTriage?: boolean;
  onConsumedAutoTriage?: () => void;
}) {
  const [memory, setMemory] = useState<MachineMemoryInspectResult | null>(null);
  const [storage, setStorage] = useState<MachineStorageInspectResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [errMsg, setErrMsg] = useState("");
  const activeHostRef = useRef(node.id);
  activeHostRef.current = node.id;

  const inspectable = canInspectResourceHost(node);

  const loadSnapshots = useCallback(async (hostId: string) => {
    setLoading(true);
    setErrMsg("");
    try {
      const [memRes, diskRes] = await Promise.allSettled([
        runControlPlaneAction("machine.memory_inspect", { host: hostId }),
        runControlPlaneAction("machine.storage_inspect", { host: hostId }),
      ]);
      if (activeHostRef.current !== hostId) return;
      if (memRes.status === "fulfilled" && memRes.value.result && typeof memRes.value.result === "object") {
        setMemory(memRes.value.result as MachineMemoryInspectResult);
      }
      if (diskRes.status === "fulfilled" && diskRes.value.result && typeof diskRes.value.result === "object") {
        setStorage(diskRes.value.result as MachineStorageInspectResult);
      }
    } catch (err) {
      if (activeHostRef.current === hostId) {
        setErrMsg(err instanceof Error ? err.message : tr("读取内存与磁盘失败"));
      }
    } finally {
      if (activeHostRef.current === hostId) setLoading(false);
    }
  }, []);

  useEffect(() => {
    setMemory(null);
    setStorage(null);
    setErrMsg("");
    if (inspectable && node.online) {
      void loadSnapshots(node.id);
    }
  }, [node.id, node.online, inspectable, loadSnapshots]);

  if (!inspectable) return null;

  return (
    <InstrumentPanel
      title={tr("内存与存储概况")}
      actions={
        <button
          type="button"
          disabled={loading || !node.online}
          onClick={() => void loadSnapshots(node.id)}
          className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
        >
          {loading ? tr("刷新中…") : tr("刷新")}
        </button>
      }
    >
      {errMsg && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{errMsg}</div>}

      {memory || storage ? (
        <div className="grid grid-cols-1 gap-8 lg:grid-cols-12">
          {memory && (
            <div className={storage ? "lg:col-span-6" : "lg:col-span-12"}>
              <MemoryOverviewBlock memory={memory} />
            </div>
          )}
          {storage && (
            <div className={memory ? "lg:col-span-6 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-7" : "lg:col-span-12"}>
              <StorageOverviewBlock storage={storage} />
            </div>
          )}
        </div>
      ) : (
        <div className="border-y border-[var(--u5-hairline)] py-3.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {node.online ? (loading ? tr("正在读取内存与磁盘概况…") : tr("点击右上角刷新查看内存与磁盘")) : tr("设备当前休眠或离线")}
        </div>
      )}
    </InstrumentPanel>
  );
}
