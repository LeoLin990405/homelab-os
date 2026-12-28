import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type {
  FleetNode,
  SpokeHostDetail,
  SpokeNASSnapshot,
  SpokeOpsHost,
} from "../../types/network";
import {
  humanizePortPurpose,
  humanizeServiceOrProcess,
  isNoiseProcess,
} from "./machineHumanize";

interface UnifiedServiceRow {
  key: string;
  name: string;
  title?: string;
  state: "running" | "scheduled" | "stopped" | "error";
  kind: string;
  meta: string;
}

function normalizeServiceAlias(name: string): string {
  const low = name.toLowerCase();
  if (low.includes("crossdesk")) return "crossdesk";
  if (low.includes("tailscale")) return "tailscale";
  if (low === "citrolabs.ego" || low.includes("ego-lite")) return "ego-lite";
  return low;
}

function buildUnifiedServices(
  node: FleetNode,
  hostDetail?: SpokeHostDetail | null,
  nas?: SpokeNASSnapshot,
  ops?: SpokeOpsHost,
): UnifiedServiceRow[] {
  const out: UnifiedServiceRow[] = [];
  const seen = new Set<string>();
  const byAlias = new Map<string, UnifiedServiceRow>();
  const push = (row: UnifiedServiceRow) => {
    const k = `${row.kind}:${row.name.toLowerCase()}`;
    if (seen.has(k)) return;
    seen.add(k);
    const alias = normalizeServiceAlias(row.name);
    if (!byAlias.has(alias)) byAlias.set(alias, row);
    out.push(row);
  };

  for (const s of hostDetail?.services ?? []) {
    const st: UnifiedServiceRow["state"] =
      s.state === "running"
        ? "running"
        : s.state === "error" || s.state === "failed"
          ? "error"
          : s.state === "scheduled"
            ? "scheduled"
            : "stopped";
    push({
      key: `hd:${s.name}`,
      name: s.name,
      title: s.label || s.name,
      state: st,
      kind: s.kind || "service",
      meta: s.port ? `:${s.port}` : "",
    });
  }

  for (const svc of nas?.services ?? []) {
    push({
      key: `nas-svc:${svc.name}`,
      name: svc.name,
      state: svc.online ? "running" : "error",
      kind: svc.kind || "ai-service",
      meta: typeof svc.latencyMs === "number" ? `${Math.round(svc.latencyMs)}ms` : "",
    });
  }

  for (const c of nas?.containers ?? []) {
    push({
      key: `docker:${c.name}`,
      name: c.name,
      state: c.state === "running" ? "running" : "stopped",
      kind: "docker",
      meta: "",
    });
  }

  for (const s of node.services ?? []) {
    const alias = normalizeServiceAlias(s.name);
    if (byAlias.has(alias)) continue;
    push({
      key: `sysd:${s.name}`,
      name: s.name,
      state: s.state === "failed" ? "error" : s.state === "active" ? "running" : "stopped",
      kind: s.kind || "systemd",
      meta: "",
    });
  }

  if (ops) {
    const existingTs = byAlias.get("tailscale");
    if (!existingTs) {
      push({
        key: "ops:tailscale",
        name: "tailscale",
        state: ops.sshOk ? "running" : "error",
        kind: "ops",
        meta: "",
      });
    }
    if (ops.crossdeskOk && !byAlias.has("crossdesk")) {
      push({
        key: "ops:crossdesk",
        name: "crossdesk",
        state: "running",
        kind: "ops",
        meta: "",
      });
    }
    if (ops.egoOk && !byAlias.has("ego-lite")) {
      push({
        key: "ops:ego-lite",
        name: "ego-lite",
        state: "running",
        kind: "ops",
        meta: "",
      });
    }
  }

  const order = { error: 0, running: 1, scheduled: 2, stopped: 3 };
  out.sort((a, b) => order[a.state] - order[b.state] || a.name.localeCompare(b.name));
  return out;
}

export function MachineServicesSection({
  node,
  hostDetail,
  nas,
  ops,
  probing = false,
  onDeepProbe,
}: {
  node: FleetNode;
  hostDetail?: SpokeHostDetail | null;
  nas?: SpokeNASSnapshot;
  ops?: SpokeOpsHost;
  probing?: boolean;
  onDeepProbe?: () => void;
}) {
  const [filter, setFilter] = useState<"all" | "running" | "error">("all");
  const [showPorts, setShowPorts] = useState(false);

  const allServices = useMemo(
    () => buildUnifiedServices(node, hostDetail, nas, ops),
    [node, hostDetail, nas, ops],
  );
  const visibleServices = useMemo(() => {
    if (filter === "all") return allServices;
    return allServices.filter((s) => s.state === filter);
  }, [allServices, filter]);

  const runningCount = allServices.filter((s) => s.state === "running").length;
  const errorCount = allServices.filter((s) => s.state === "error").length;
  const ports = hostDetail?.ports ?? [];
  const topProcs = (hostDetail?.topProcs ?? []).filter((p) => !isNoiseProcess(p.name)).slice(0, 6);
  const canRefresh = Boolean(onDeepProbe && node.online && !(node.tags ?? []).includes("ap"));

  if (allServices.length === 0 && ports.length === 0 && topProcs.length === 0) {
    return null;
  }

  return (
    <div className="flex flex-col gap-5 border-t border-[var(--u5-hairline)] pt-5">
      {allServices.length > 0 && (
        <section className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-2.5">
            <div className="flex items-center gap-2.5">
              <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                {tr("本机运行服务")} ({allServices.length})
              </span>
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">
                {tr("{0} 运行中", runningCount)}
              </span>
              {errorCount > 0 && (
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
                  {tr("{0} 异常", errorCount)}
                </span>
              )}
            </div>

            <div className="flex items-center gap-2">
              <div className="flex items-center gap-1 text-[length:var(--u5-fs-xs)]">
                {(["all", "running", "error"] as const).map((f) => (
                  <button
                    key={f}
                    type="button"
                    onClick={() => setFilter(f)}
                    className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 ${
                      filter === f
                        ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                        : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                    }`}
                  >
                    {f === "all" ? tr("全部") : f === "running" ? tr("运行中") : tr("异常")}
                  </button>
                ))}
              </div>
              {canRefresh && (
                <button
                  type="button"
                  disabled={probing}
                  onClick={onDeepProbe}
                  className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
                >
                  {probing ? tr("刷新中…") : tr("刷新服务")}
                </button>
              )}
            </div>
          </div>

          <div className="grid grid-cols-1 gap-x-8 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] md:grid-cols-2">
            {visibleServices.map((s) => {
              const human = humanizeServiceOrProcess(s.name);
              return (
                <div key={s.key} className="flex items-center justify-between gap-2.5 py-2 text-[length:var(--u5-fs-xs)]">
                  <div className="flex min-w-0 items-center gap-2">
                    <span
                      className={`h-2 w-2 shrink-0 rounded-full ${
                        s.state === "running"
                          ? "bg-[var(--u5-ok)]"
                          : s.state === "error"
                            ? "bg-[var(--u5-bad)]"
                            : s.state === "scheduled"
                              ? "bg-[var(--u5-blue)]"
                              : "bg-[var(--u5-offline)]"
                      }`}
                    />
                    <span title={s.title || s.name} className="truncate font-medium text-[var(--u5-ink)]">
                      {human.label}
                    </span>
                    {human.technical && human.technical !== human.label && (
                      <span className="u5-mono text-[var(--u5-ink-3)]">{human.technical}</span>
                    )}
                  </div>
                  <div className="flex shrink-0 items-center gap-2 whitespace-nowrap">
                    {s.meta && <span className="u5-mono text-[var(--u5-ink-3)]">{s.meta}</span>}
                    <span
                      className={
                        s.state === "running"
                          ? "text-[var(--u5-ok)]"
                          : s.state === "error"
                            ? "text-[var(--u5-bad)]"
                            : s.state === "scheduled"
                              ? "text-[var(--u5-blue)]"
                              : "text-[var(--u5-ink-3)]"
                      }
                    >
                      {s.state === "running"
                        ? tr("运行中")
                        : s.state === "error"
                          ? tr("异常")
                          : s.state === "scheduled"
                            ? tr("定时")
                            : tr("停止")}
                    </span>
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      )}

      {/* Collapsible Technical Port Inventory (collapsed by default to avoid clutter) */}
      {ports.length > 0 && (
        <section className="flex flex-col gap-2">
          <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
            <span className="text-[var(--u5-ink-3)]">
              {tr("本机共开放 {0} 个监听端口（技术明细默认收起）", ports.length)}
            </span>
            <button
              type="button"
              onClick={() => setShowPorts((v) => !v)}
              className="u5-tactile text-[var(--u5-blue)] hover:underline"
            >
              {showPorts ? tr("收起端口明细") : tr("展开端口明细")}
            </button>
          </div>
          {showPorts && (
            <div className="grid grid-cols-1 gap-x-6 divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] sm:grid-cols-2">
              {ports.map((p) => (
                <div key={`${p.port}-${p.process}`} className="flex items-center justify-between gap-2 py-2 text-[length:var(--u5-fs-xs)]">
                  <div className="flex min-w-0 items-center gap-2">
                    <span className="u5-mono font-semibold text-[var(--u5-blue)]">:{p.port}</span>
                    <span className="truncate font-medium text-[var(--u5-ink)]">
                      {humanizePortPurpose(p.port, p.process)}
                    </span>
                  </div>
                  <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">{p.process}</span>
                </div>
              ))}
            </div>
          )}
        </section>
      )}

      {topProcs.length > 0 && (
        <section className="flex flex-col gap-2">
          <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
            {tr("主要活跃程序")}
          </span>
          <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
            {topProcs.map((proc) => {
              const human = humanizeServiceOrProcess(proc.name);
              return (
                <div key={`${proc.pid}-${proc.name}`} className="flex items-center justify-between gap-3 py-1.5">
                  <span className="truncate font-medium text-[var(--u5-ink)]">{human.label}</span>
                  <div className="u5-mono flex shrink-0 items-center gap-3 whitespace-nowrap">
                    <span className={proc.cpuPct >= 50 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"}>
                      CPU {proc.cpuPct.toFixed(1)}%
                    </span>
                    <span className="w-[62px] text-right text-[var(--u5-ink-3)]">
                      {tr("内存")} {proc.memPct.toFixed(1)}%
                    </span>
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      )}
    </div>
  );
}
