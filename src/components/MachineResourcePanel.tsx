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

function fmtSizeMb(mb: number): string {
  if (!Number.isFinite(mb) || mb <= 0) return "0 MB";
  return mb >= 1024 ? `${(mb / 1024).toFixed(2)} GB` : `${mb >= 100 ? Math.round(mb) : mb.toFixed(1)} MB`;
}

function fmtSizeGb(gb: number): string {
  if (!Number.isFinite(gb) || gb <= 0) return "0 GB";
  return gb >= 1024 ? `${(gb / 1024).toFixed(2)} TB` : `${gb >= 100 ? Math.round(gb) : gb.toFixed(1)} GB`;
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
  const wired = Math.max(0, memory.wiredGb ?? 0);
  const compressed = Math.max(0, memory.compressedGb ?? 0);
  const cache = Math.max(0, memory.cacheGb ?? 0);
  const active = Math.max(0, (memory.usedGb ?? 0) - wired - compressed);
  const pct = (gb: number) => `${Math.max(0, Math.min(100, (gb / total) * 100)).toFixed(1)}%`;
  const pressureTone =
    memory.pressure === "high"
      ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
      : memory.pressure === "elevated"
        ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
        : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]";
  const pressureLabel =
    memory.pressure === "high" ? tr("高压") : memory.pressure === "elevated" ? tr("偏高") : tr("充裕");

  // Filter out ephemeral shell/probe commands (sh/head/sort/awk) that have zero meaning to humans
  const meaningfulProcs = (memory.topMemProcs ?? []).filter((p) => !isNoiseProcess(p.name)).slice(0, 6);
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
        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          {fmtSizeGb(memory.usedGb)} / {fmtSizeGb(memory.totalGb)}
        </span>
      </div>

      <div className="flex flex-col gap-1.5">
        <div className="flex h-2 w-full overflow-hidden rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)]">
          {wired > 0 && <div className="h-full bg-[var(--u5-bad)]" style={{ width: pct(wired) }} />}
          {compressed > 0 && <div className="h-full bg-[var(--u5-warn)]" style={{ width: pct(compressed) }} />}
          {active > 0 && <div className="h-full bg-[var(--u5-blue)]" style={{ width: pct(active) }} />}
          {cache > 0 && <div className="h-full bg-[var(--u5-ok)]" style={{ width: pct(cache) }} />}
        </div>
        <div className="flex flex-wrap gap-x-3 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          <span className="flex items-center gap-1">
            <span className="h-2 w-2 rounded-[2px] bg-[var(--u5-blue)]" />
            {tr("运行占用")} {active.toFixed(1)}G
          </span>
          {wired > 0 && (
            <span className="flex items-center gap-1">
              <span className="h-2 w-2 rounded-[2px] bg-[var(--u5-bad)]" />
              {tr("系统常驻")} {wired.toFixed(1)}G
            </span>
          )}
          {compressed > 0 && (
            <span className="flex items-center gap-1">
              <span className="h-2 w-2 rounded-[2px] bg-[var(--u5-warn)]" />
              {tr("内存压缩")} {compressed.toFixed(1)}G
            </span>
          )}
          {cache > 0 && (
            <span className="flex items-center gap-1">
              <span className="h-2 w-2 rounded-[2px] bg-[var(--u5-ok)]" />
              {tr("文件缓存")} {cache.toFixed(1)}G
            </span>
          )}
          <span>{tr("剩余可用")} {(memory.availGb ?? 0).toFixed(1)}G</span>
        </div>
      </div>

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
            const human = humanizeServiceOrProcess(proc.name);
            return (
              <div key={`${proc.pid}-${proc.name}`} className="flex items-center justify-between gap-2 py-1.5">
                <div className="flex min-w-0 items-center gap-2">
                  <span title={proc.cmd || proc.name} className="truncate font-medium text-[var(--u5-ink)]">
                    {human.label}
                  </span>
                  {human.technical && human.technical !== human.label && (
                    <span className="u5-mono text-[var(--u5-ink-3)]">{human.technical}</span>
                  )}
                </div>
                <div className="u5-mono flex shrink-0 items-center gap-2.5 whitespace-nowrap">
                  <span className="text-[var(--u5-ink-2)]">{fmtSizeMb(proc.rssMb)}</span>
                  <span className="w-[42px] text-right text-[var(--u5-ink-3)]">{proc.memPct.toFixed(1)}%</span>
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
    <section className="flex flex-col gap-4 border-t border-[var(--u5-hairline)] pt-5">
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
          {tr("内存与存储概况")}
        </span>
        <button
          type="button"
          disabled={loading || !node.online}
          onClick={() => void loadSnapshots(node.id)}
          className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
        >
          {loading ? tr("刷新中…") : tr("刷新")}
        </button>
      </div>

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
    </section>
  );
}
