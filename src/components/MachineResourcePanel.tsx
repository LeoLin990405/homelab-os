import { useCallback, useEffect, useRef, useState } from "react";
import { tr } from "../i18n/index.ts";
import type { FleetNode } from "../types/network";
import {
  runAITriage,
  runControlPlaneAction,
  type AITriageRecommendation,
  type AITriageResponse,
  type MachineMemoryInspectResult,
  type MachineStorageInspectResult,
  type MemoryProcItem,
} from "../engine/api/controlPlaneApi";
import { StructuredResultView } from "./v5/StructuredResultView";

const PROTECTED_PROCESSES = new Set([
  "sshd",
  "tailscaled",
  "dropbear",
  "dnsmasq",
  "windowserver",
  "launchd",
  "systemd",
  "init",
  "homelab-agent",
  "homelab-spoke",
  "k3s",
  "containerd",
  "dockerd",
  "csrss",
  "lsass",
  "wininit",
  "services",
  "smss",
  "svchost",
]);

const CLEANABLE_CACHE_TARGETS = new Set([
  "ollama_kv",
  "go_build",
  "pnpm",
  "npm",
  "brew",
  "docker_dangling",
  "journalctl",
]);

function isProtectedProcess(proc: MemoryProcItem): boolean {
  if (proc.pid <= 1) return true;
  const low = proc.name.toLowerCase().replace(/\.exe$/i, "");
  if (PROTECTED_PROCESSES.has(low)) return true;
  if (low.startsWith("systemd-") || low.startsWith("com.apple.")) return true;
  return false;
}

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

function MemoryGovernanceSection({
  memory,
  busyKey,
  armedKey,
  onUnloadOllama,
  onKillProc,
}: {
  memory: MachineMemoryInspectResult;
  busyKey: string | null;
  armedKey: string | null;
  onUnloadOllama: (model: string) => void;
  onKillProc: (proc: MemoryProcItem) => void;
}) {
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
    memory.pressure === "high" ? tr("高压") : memory.pressure === "elevated" ? tr("偏高") : tr("正常");
  const procs = memory.topMemProcs ?? [];
  const ollama = memory.ollamaLoaded ?? [];

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
            {tr("内存与进程治理")}
          </span>
          <span className={`u5-mono u5-badge ${pressureTone}`}>{pressureLabel}</span>
          {(memory.oomEvents ?? 0) > 0 && (
            <span className="u5-mono u5-badge bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]">
              {tr("OOM {0} 次", memory.oomEvents!)}
            </span>
          )}
        </div>
        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          {fmtSizeGb(memory.usedGb)} / {fmtSizeGb(memory.totalGb)}
        </span>
      </div>

      {/* RAM Composition Stacked Bar */}
      <div className="flex flex-col gap-1.5">
        <div className="flex h-2 w-full overflow-hidden rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)]">
          {wired > 0 && <div className="h-full bg-[var(--u5-bad)]" style={{ width: pct(wired) }} />}
          {compressed > 0 && <div className="h-full bg-[var(--u5-warn)]" style={{ width: pct(compressed) }} />}
          {active > 0 && <div className="h-full bg-[var(--u5-blue)]" style={{ width: pct(active) }} />}
          {cache > 0 && <div className="h-full bg-[var(--u5-ok)]" style={{ width: pct(cache) }} />}
        </div>
        <div className="flex flex-wrap gap-x-3 gap-y-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          <span className="flex items-center gap-1">
            <span className="h-2 w-2 rounded-[2px] bg-[var(--u5-blue)]" />
            {tr("活跃")} {active.toFixed(1)}G
          </span>
          {wired > 0 && (
            <span className="flex items-center gap-1">
              <span className="h-2 w-2 rounded-[2px] bg-[var(--u5-bad)]" />
              {tr("联动")} {wired.toFixed(1)}G
            </span>
          )}
          {compressed > 0 && (
            <span className="flex items-center gap-1">
              <span className="h-2 w-2 rounded-[2px] bg-[var(--u5-warn)]" />
              {tr("压缩")} {compressed.toFixed(1)}G
            </span>
          )}
          {cache > 0 && (
            <span className="flex items-center gap-1">
              <span className="h-2 w-2 rounded-[2px] bg-[var(--u5-ok)]" />
              {tr("缓存")} {cache.toFixed(1)}G
            </span>
          )}
          <span>{tr("可用")} {(memory.availGb ?? 0).toFixed(1)}G</span>
          {(memory.swapTotalGb ?? 0) > 0 && (
            <span>
              Swap {(memory.swapUsedGb ?? 0).toFixed(1)}/{memory.swapTotalGb!.toFixed(1)}G
            </span>
          )}
        </div>
      </div>

      {/* Ollama Loaded Models Strip */}
      {ollama.length > 0 && (
        <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-2.5">
          <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
            {tr("Ollama 常驻内存模型")} ({ollama.length})
          </span>
          <div className="divide-y divide-[var(--u5-hairline)]">
            {ollama.map((m) => {
              const key = `unload:${m.name}`;
              return (
                <div key={m.name} className="flex items-center justify-between gap-2 py-1.5 text-[length:var(--u5-fs-xs)]">
                  <div className="flex min-w-0 items-center gap-2 u5-mono">
                    <span className="truncate font-medium text-[var(--u5-ink)]">{m.name}</span>
                    {m.size && <span className="shrink-0 text-[var(--u5-ink-2)]">{m.size}</span>}
                    {m.processor && <span className="shrink-0 text-[var(--u5-ink-3)]">{m.processor}</span>}
                  </div>
                  <button
                    type="button"
                    disabled={busyKey !== null}
                    onClick={() => onUnloadOllama(m.name)}
                    className="u5-tactile u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-40"
                  >
                    {busyKey === key ? "…" : tr("卸载内存")}
                  </button>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {/* Top Memory Processes Table */}
      {procs.length > 0 && (
        <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
          {procs.slice(0, 10).map((proc) => {
            const key = `kill:${proc.pid}`;
            const isProtected = isProtectedProcess(proc);
            const isArmed = armedKey === key;
            return (
              <div key={`${proc.pid}-${proc.name}`} className="flex items-center justify-between gap-2 py-1.5 u5-mono text-[length:var(--u5-fs-xs)]">
                <div className="flex min-w-0 items-center gap-2">
                  <span className="w-[46px] shrink-0 text-[var(--u5-ink-3)]">{proc.pid}</span>
                  <span title={proc.cmd || proc.name} className="truncate font-medium text-[var(--u5-ink)]">
                    {proc.name}
                  </span>
                </div>
                <div className="flex shrink-0 items-center gap-2 whitespace-nowrap">
                  <span className="text-[var(--u5-ink-2)]">{fmtSizeMb(proc.rssMb)}</span>
                  <span className="w-[42px] text-right text-[var(--u5-ink-3)]">{proc.memPct.toFixed(1)}%</span>
                  {isProtected ? (
                    <span className="u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                      {tr("受保护")}
                    </span>
                  ) : (
                    <button
                      type="button"
                      disabled={busyKey !== null}
                      onClick={() => onKillProc(proc)}
                      className={`u5-tactile u5-badge shrink-0 disabled:opacity-40 ${
                        isArmed
                          ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                          : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                      }`}
                    >
                      {busyKey === key ? "…" : isArmed ? tr("确认终止") : tr("终止")}
                    </button>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

function StorageGovernanceSection({
  storage,
  busyKey,
  onCleanCache,
}: {
  storage: MachineStorageInspectResult;
  busyKey: string | null;
  onCleanCache: (target: string) => void;
}) {
  const mounts = storage.mounts ?? [];
  const caches = storage.caches ?? [];

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
          {tr("存储与安全缓存治理")}
        </span>
        <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
          {tr("仅清理纯缓存，不动模型与个人文件")}
        </span>
      </div>

      {mounts.length > 0 && (
        <div className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-2.5">
          {mounts.slice(0, 6).map((m) => (
            <div key={`${m.mount}-${m.fs || ""}`} className="flex flex-col gap-1">
              <div className="flex items-center justify-between gap-2 u5-mono text-[length:var(--u5-fs-xs)]">
                <span className="truncate text-[var(--u5-ink)]">
                  {m.mount}
                  {m.fs ? <span className="ml-1.5 text-[var(--u5-ink-3)]">{m.fs}</span> : null}
                </span>
                <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">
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
      )}

      {caches.length > 0 ? (
        <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
          {caches.map((c) => {
            const key = `clean:${c.target}`;
            const cleanable = CLEANABLE_CACHE_TARGETS.has(c.target);
            return (
              <div key={`${c.target}-${c.path}`} className="flex items-center justify-between gap-2.5 py-2 text-[length:var(--u5-fs-xs)]">
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5">
                    <span className="truncate font-medium text-[var(--u5-ink)]">{c.label || c.target}</span>
                    <span className="shrink-0 u5-mono text-[var(--u5-ink-2)]">{fmtSizeMb(c.sizeMb)}</span>
                  </div>
                  <div className="truncate u5-mono text-[var(--u5-ink-3)]">
                    {c.path}
                    {c.note ? ` · ${c.note}` : ""}
                  </div>
                </div>
                {cleanable ? (
                  <button
                    type="button"
                    disabled={busyKey !== null}
                    onClick={() => onCleanCache(c.target)}
                    className="u5-tactile u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-40"
                  >
                    {busyKey === key ? "…" : tr("清理缓存")}
                  </button>
                ) : (
                  <span className="u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                    {tr("只读")}
                  </span>
                )}
              </div>
            );
          })}
        </div>
      ) : (
        <div className="border-t border-[var(--u5-hairline)] py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("暂无可清理白名单缓存")}
        </div>
      )}
    </div>
  );
}

function AITriageSection({
  triage,
  busyKey,
  armedKey,
  onExecRec,
}: {
  triage: AITriageResponse;
  busyKey: string | null;
  armedKey: string | null;
  onExecRec: (rec: AITriageRecommendation) => void;
}) {
  const sevTone =
    triage.severity === "critical"
      ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
      : triage.severity === "warn"
        ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
        : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]";
  const findings = triage.findings ?? [];
  const recs = triage.recommendations ?? [];

  return (
    <div className="flex flex-col gap-3 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] border-t-2 border-t-[var(--u5-blue)] bg-[var(--u5-surface)] p-3 text-[length:var(--u5-fs-xs)]">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-semibold text-[var(--u5-ink)]">{tr("AI 诊断与处置建议")}</span>
          <span className={`u5-mono u5-badge ${sevTone}`}>{triage.severity}</span>
          <span className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
            {triage.engine === "llm" ? triage.model || "LLM" : tr("规则引擎")}
          </span>
        </div>
      </div>
      <p className="text-[var(--u5-ink-2)]">{triage.summary}</p>

      {findings.length > 0 && (
        <div className="flex flex-col divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
          {findings.map((f, idx) => (
            <div key={`${f.category}-${idx}`} className="flex items-start justify-between gap-2 py-2">
              <div className="flex min-w-0 items-start gap-2">
                <span
                  className={`mt-1 h-2 w-2 shrink-0 rounded-full ${
                    f.severity === "critical"
                      ? "bg-[var(--u5-bad)]"
                      : f.severity === "warn"
                        ? "bg-[var(--u5-warn)]"
                        : "bg-[var(--u5-ok)]"
                  }`}
                />
                <div className="min-w-0">
                  <div className="font-medium text-[var(--u5-ink)]">{f.title}</div>
                  <div className="u5-mono text-[var(--u5-ink-3)]">{f.detail}</div>
                </div>
              </div>
              <span className="u5-mono u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                {f.category}
              </span>
            </div>
          ))}
        </div>
      )}

      {recs.length > 0 && (
        <div className="flex flex-col divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
          {recs.map((rec) => {
            const key = `rec:${rec.id}`;
            const isL2 = rec.tier === "L2";
            const isArmed = armedKey === key;
            return (
              <div key={rec.id} className="flex items-center justify-between gap-3 py-2">
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="font-medium text-[var(--u5-ink)]">{rec.title}</span>
                    {rec.estimatedReclaim && (
                      <span className="u5-mono text-[var(--u5-ok)]">{rec.estimatedReclaim}</span>
                    )}
                  </div>
                  <div className="u5-mono text-[var(--u5-ink-3)]">{rec.reason}</div>
                </div>
                <button
                  type="button"
                  disabled={busyKey !== null}
                  onClick={() => onExecRec(rec)}
                  className={`u5-tactile u5-badge shrink-0 disabled:opacity-40 ${
                    isL2
                      ? isArmed
                        ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                        : "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                      : "bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
                  }`}
                >
                  {busyKey === key
                    ? "…"
                    : isL2
                      ? isArmed
                        ? tr("确认执行 L2")
                        : tr("准备执行 L2")
                      : tr("执行 L1")}
                </button>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

export function MachineResourcePanel({
  node,
  autoTriage = false,
  onConsumedAutoTriage,
}: {
  node: FleetNode;
  autoTriage?: boolean;
  onConsumedAutoTriage?: () => void;
}) {
  const [memory, setMemory] = useState<MachineMemoryInspectResult | null>(null);
  const [storage, setStorage] = useState<MachineStorageInspectResult | null>(null);
  const [triage, setTriage] = useState<AITriageResponse | null>(null);
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [armedKey, setArmedKey] = useState<string | null>(null);
  const [actionResult, setActionResult] = useState<{ title: string; data: unknown } | null>(null);
  const [errMsg, setErrMsg] = useState("");
  const panelRef = useRef<HTMLElement | null>(null);
  const activeHostRef = useRef(node.id);
  activeHostRef.current = node.id;

  const inspectable = canInspectResourceHost(node);

  const loadSnapshots = useCallback(async (hostId: string) => {
    setBusyKey("inspect");
    setErrMsg("");
    try {
      const [memRes, diskRes] = await Promise.allSettled([
        runControlPlaneAction("machine.memory_inspect", { host: hostId }),
        runControlPlaneAction("machine.storage_inspect", { host: hostId }),
      ]);
      if (activeHostRef.current !== hostId) return;
      const errs: string[] = [];
      if (memRes.status === "fulfilled" && memRes.value.result && typeof memRes.value.result === "object") {
        setMemory(memRes.value.result as MachineMemoryInspectResult);
      } else if (memRes.status === "rejected") {
        errs.push(memRes.reason instanceof Error ? memRes.reason.message : tr("操作失败"));
      }
      if (diskRes.status === "fulfilled" && diskRes.value.result && typeof diskRes.value.result === "object") {
        setStorage(diskRes.value.result as MachineStorageInspectResult);
      } else if (diskRes.status === "rejected") {
        errs.push(diskRes.reason instanceof Error ? diskRes.reason.message : tr("操作失败"));
      }
      if (errs.length > 0) setErrMsg(errs[0]);
    } finally {
      if (activeHostRef.current === hostId) setBusyKey(null);
    }
  }, []);

  const triggerTriage = useCallback(async (hostId: string) => {
    setBusyKey("triage");
    setErrMsg("");
    try {
      const res = await runAITriage(hostId, "all");
      if (activeHostRef.current !== hostId) return;
      setTriage(res);
      if (res.memory) setMemory(res.memory);
      if (res.storage) setStorage(res.storage);
    } catch (err) {
      if (activeHostRef.current === hostId) {
        setErrMsg(err instanceof Error ? err.message : tr("操作失败"));
      }
    } finally {
      if (activeHostRef.current === hostId) setBusyKey(null);
    }
  }, []);

  useEffect(() => {
    setMemory(null);
    setStorage(null);
    setTriage(null);
    setArmedKey(null);
    setActionResult(null);
    setErrMsg("");
    if (!inspectable || !node.online) return;
    if (autoTriage) {
      onConsumedAutoTriage?.();
      panelRef.current?.scrollIntoView({ behavior: "smooth", block: "start" });
      void triggerTriage(node.id);
      return;
    }
    void loadSnapshots(node.id);
  }, [node.id, node.online, inspectable, autoTriage, onConsumedAutoTriage, loadSnapshots, triggerTriage]);

  useEffect(() => {
    if (!armedKey) return;
    const t = window.setTimeout(() => setArmedKey(null), 5000);
    return () => window.clearTimeout(t);
  }, [armedKey]);

  if (!inspectable) return null;

  const execRemediation = async (key: string, action: string, args: Record<string, unknown>, label: string) => {
    setBusyKey(key);
    setErrMsg("");
    try {
      const rec = await runControlPlaneAction(action, args);
      setActionResult({ title: `${label} (${action})`, data: rec.result ?? { ok: true, id: rec.id } });
      await loadSnapshots(node.id);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : tr("操作失败"));
      setBusyKey(null);
    }
  };

  const handleKillProc = (proc: MemoryProcItem) => {
    const key = `kill:${proc.pid}`;
    if (armedKey !== key) {
      setArmedKey(key);
      return;
    }
    setArmedKey(null);
    void execRemediation(key, "machine.process_kill", { host: node.id, pid: proc.pid, confirm: true }, `${proc.name} #${proc.pid}`);
  };

  const handleExecRec = (rec: AITriageRecommendation) => {
    const key = `rec:${rec.id}`;
    if (rec.tier === "L2") {
      if (armedKey !== key) {
        setArmedKey(key);
        return;
      }
      setArmedKey(null);
      void execRemediation(key, rec.action, { ...(rec.args ?? {}), confirm: true }, rec.title);
      return;
    }
    void execRemediation(key, rec.action, rec.args ?? {}, rec.title);
  };

  return (
    <section ref={panelRef} className="flex flex-col gap-4 border-t border-[var(--u5-hairline)] pt-5">
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
          {tr("内存、存储与 AI 治理")}
        </span>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            disabled={busyKey !== null || !node.online}
            onClick={() => void loadSnapshots(node.id)}
            className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
          >
            {busyKey === "inspect" ? tr("拉取中…") : memory || storage ? tr("刷新内存与存储") : tr("拉取内存与存储")}
          </button>
          <button
            type="button"
            disabled={busyKey !== null || !node.online}
            onClick={() => void triggerTriage(node.id)}
            className="u5-btn u5-btn-primary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
          >
            {busyKey === "triage" ? tr("诊断中…") : tr("AI 诊断")}
          </button>
        </div>
      </div>

      {errMsg && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{errMsg}</div>}
      {actionResult && (
        <StructuredResultView
          title={actionResult.title}
          data={actionResult.data}
          onClose={() => setActionResult(null)}
        />
      )}
      {triage && (
        <AITriageSection
          triage={triage}
          busyKey={busyKey}
          armedKey={armedKey}
          onExecRec={handleExecRec}
        />
      )}

      {memory || storage ? (
        <div className="grid grid-cols-1 gap-8 lg:grid-cols-12">
          {memory && (
            <div className={storage ? "lg:col-span-6" : "lg:col-span-12"}>
              <MemoryGovernanceSection
                memory={memory}
                busyKey={busyKey}
                armedKey={armedKey}
                onUnloadOllama={(model) =>
                  void execRemediation(`unload:${model}`, "machine.ollama_unload", { host: node.id, model }, model)
                }
                onKillProc={handleKillProc}
              />
            </div>
          )}
          {storage && (
            <div className={memory ? "lg:col-span-6 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-7" : "lg:col-span-12"}>
              <StorageGovernanceSection
                storage={storage}
                busyKey={busyKey}
                onCleanCache={(target) =>
                  void execRemediation(`clean:${target}`, "machine.cache_clean", { host: node.id, target }, target)
                }
              />
            </div>
          )}
        </div>
      ) : (
        <div className="border-y border-[var(--u5-hairline)] py-3.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {node.online
            ? busyKey === "inspect" || busyKey === "triage"
              ? tr("正在抓取内存构成、可清理缓存与运行态势…")
              : tr("点击右上角「拉取内存与存储」或「AI 诊断」按需体检与治理。")
            : tr("节点当前离线或休眠，唤醒在线后即可执行内存与缓存治理。")}
        </div>
      )}
    </section>
  );
}
