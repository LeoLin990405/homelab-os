import { useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type {
  FleetNode,
  SpokeHostDetail,
  SpokeNASSnapshot,
  SpokeOpsHost,
} from "../../types/network";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";

const PROTECTED_SERVICES = new Set([
  "sshd",
  "ssh",
  "tailscaled",
  "tailscale",
  "tailscale.ipn",
  "dropbear",
  "dnsmasq",
  "network",
  "winmgmt",
  "rpcss",
]);

function isProtectedService(s: UnifiedServiceRow): boolean {
  if (s.kind === "ops") return true;
  const low = s.name.toLowerCase().replace(/\.service$/i, "");
  if (PROTECTED_SERVICES.has(low)) return true;
  if (low.startsWith("com.apple.")) return true;
  return false;
}

interface ServiceLogState {
  service: string;
  os?: string;
  text: string;
}

function ServiceLogPanel({
  nodeId,
  logPanel,
  onClose,
}: {
  nodeId: string;
  logPanel: ServiceLogState;
  onClose: () => void;
}) {
  return (
    <div className="flex flex-col gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] border-t-2 border-t-[var(--u5-blue)] bg-[var(--u5-surface)] p-3">
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2 u5-mono text-[length:var(--u5-fs-xs)]">
          <span className="shrink-0 font-semibold text-[var(--u5-ink)]">{tr("服务日志")}</span>
          <span className="truncate text-[var(--u5-blue)]">{logPanel.service}</span>
          <span className="shrink-0 text-[var(--u5-ink-3)]">
            {nodeId}
            {logPanel.os ? ` · ${logPanel.os}` : ""}
          </span>
        </div>
        <button
          type="button"
          onClick={onClose}
          className="u5-tactile shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
        >
          {tr("关闭")}
        </button>
      </div>
      <pre className="max-h-[260px] overflow-auto whitespace-pre-wrap break-all rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-2.5 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
        {logPanel.text}
      </pre>
    </div>
  );
}

function ServiceRowItem({
  s,
  canDeepProbe,
  busyKey,
  armedKey,
  onLogs,
  onRestart,
}: {
  s: UnifiedServiceRow;
  canDeepProbe: boolean;
  busyKey: string | null;
  armedKey: string | null;
  onLogs: (s: UnifiedServiceRow) => void;
  onRestart: (s: UnifiedServiceRow) => void;
}) {
  const isProtected = isProtectedService(s);
  const logKey = `logs:${s.key}`;
  const restartKey = `restart:${s.key}`;
  const isArmed = armedKey === restartKey;
  return (
    <div className="flex items-center justify-between gap-2.5 py-2 text-[length:var(--u5-fs-xs)]">
      <div className="flex min-w-0 items-center gap-2">
        <span
          className={`h-2 w-2 shrink-0 rounded-full ${
            s.state === "running"
              ? "bg-[var(--u5-ok)]"
              : s.state === "error"
                ? "bg-[var(--u5-bad)]"
                : s.state === "scheduled"
                  ? "bg-[var(--u5-blue)]"
                  : "bg-[var(--u5-ink-3)]"
          }`}
        />
        <span title={s.title || s.name} className="truncate u5-mono font-medium text-[var(--u5-ink)]">
          {s.name}
        </span>
        <span className="shrink-0 rounded-[4px] bg-[var(--u5-subtle)] px-1.5 py-0.5 u5-mono text-[var(--u5-ink-3)]">
          {s.kind}
        </span>
      </div>
      <div className="flex shrink-0 items-center gap-2 u5-mono whitespace-nowrap">
        {s.meta && <span className="max-w-[120px] truncate text-[var(--u5-ink-3)]">{s.meta}</span>}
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
        {canDeepProbe && (
          <div className="flex items-center gap-1">
            <button
              type="button"
              disabled={busyKey !== null}
              onClick={() => onLogs(s)}
              className="u5-tactile u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-40"
            >
              {busyKey === logKey ? "…" : tr("日志")}
            </button>
            {isProtected ? (
              <span className="u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                {tr("受保护")}
              </span>
            ) : (
              <button
                type="button"
                disabled={busyKey !== null}
                onClick={() => onRestart(s)}
                className={`u5-tactile u5-badge shrink-0 disabled:opacity-40 ${
                  isArmed
                    ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                    : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {busyKey === restartKey ? "…" : isArmed ? tr("确认重启") : tr("重启")}
              </button>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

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
    const parts: string[] = [];
    if (s.port) parts.push(`:${s.port}`);
    if (s.pid) parts.push(`PID ${s.pid}`);
    if (st === "error" && s.exitCode) parts.push(`exit ${s.exitCode}`);
    push({
      key: `hd:${s.name}`,
      name: s.name,
      title: s.label || s.name,
      state: st,
      kind: s.kind || "service",
      meta: parts.join(" · "),
    });
  }

  for (const svc of nas?.services ?? []) {
    push({
      key: `nas-svc:${svc.name}`,
      name: svc.name,
      state: svc.online ? "running" : "error",
      kind: svc.kind || "ai-service",
      meta: typeof svc.latencyMs === "number" ? `${Math.round(svc.latencyMs)}ms` : svc.status || "",
    });
  }

  for (const c of nas?.containers ?? []) {
    push({
      key: `docker:${c.name}`,
      name: c.name,
      state: c.state === "running" ? "running" : "stopped",
      kind: "docker",
      meta: c.status || c.image || "",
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
      meta: s.source || "node_exporter",
    });
  }

  if (ops) {
    const existingTs = byAlias.get("tailscale");
    if (existingTs) {
      if (!ops.sshOk) existingTs.state = "error";
    } else {
      push({
        key: "ops:ssh",
        name: "Tailscale SSH",
        state: ops.sshOk ? "running" : "error",
        kind: "ops",
        meta: ops.sshOk ? "OK" : "OFFLINE",
      });
    }
    if (node.crossdeskId || ops.crossdeskOk || ops.detail?.includes("CrossDesk") || ops.detail?.includes("DUP!")) {
      const dup = Boolean(ops.detail?.includes("DUP!"));
      const existingCd = byAlias.get("crossdesk");
      if (existingCd) {
        if (dup) {
          existingCd.state = "error";
          existingCd.meta = [existingCd.meta, "DUP!"].filter(Boolean).join(" · ");
        } else if (node.crossdeskId && !existingCd.meta.includes(node.crossdeskId)) {
          existingCd.meta = [existingCd.meta, `ID ${node.crossdeskId}`].filter(Boolean).join(" · ");
        }
      } else {
        push({
          key: "ops:crossdesk",
          name: "CrossDesk",
          state: dup ? "error" : ops.crossdeskOk ? "running" : "stopped",
          kind: "ops",
          meta: dup ? "DUP!" : node.crossdeskId ? `ID ${node.crossdeskId}` : "",
        });
      }
    }
    if (typeof ops.egoOk === "boolean") {
      const existingEgo = byAlias.get("ego-lite");
      if (existingEgo) {
        if (ops.locked) {
          existingEgo.state = "error";
          existingEgo.meta = [existingEgo.meta, tr("已锁屏")].filter(Boolean).join(" · ");
        }
      } else {
        push({
          key: "ops:ego",
          name: "Ego-lite Browser",
          state: ops.locked ? "error" : ops.egoOk ? "running" : "stopped",
          kind: "ops",
          meta: ops.locked ? tr("已锁屏") : ops.egoOk ? "CLI Ready" : "IDLE",
        });
      }
    }
  }

  const rank = (st: UnifiedServiceRow["state"]) => (st === "error" ? 0 : st === "running" ? 1 : st === "scheduled" ? 2 : 3);
  out.sort((a, b) => (rank(a.state) !== rank(b.state) ? rank(a.state) - rank(b.state) : a.name.localeCompare(b.name)));
  return out;
}

export function MachineServicesSection({
  node,
  hostDetail,
  nas,
  ops,
  probing,
  onDeepProbe,
}: {
  node: FleetNode;
  hostDetail?: SpokeHostDetail | null;
  nas?: SpokeNASSnapshot;
  ops?: SpokeOpsHost;
  probing: boolean;
  onDeepProbe: () => void;
}) {
  const [filter, setFilter] = useState<"all" | "running" | "error">("all");
  const [query, setQuery] = useState("");
  const [logPanel, setLogPanel] = useState<ServiceLogState | null>(null);
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [armedKey, setArmedKey] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<{ ok: boolean; text: string } | null>(null);

  useEffect(() => {
    setLogPanel(null);
    setArmedKey(null);
    setFeedback(null);
  }, [node.id]);

  useEffect(() => {
    if (!armedKey) return;
    const t = window.setTimeout(() => setArmedKey(null), 5000);
    return () => window.clearTimeout(t);
  }, [armedKey]);

  const fetchServiceLogs = async (s: UnifiedServiceRow) => {
    const key = `logs:${s.key}`;
    setBusyKey(key);
    setFeedback(null);
    try {
      const rec = await runControlPlaneAction("machine.service_logs", {
        host: node.id,
        service: s.name,
        lines: 80,
      });
      const res = rec.result as { logs?: string; output?: string; os?: string } | string | undefined;
      const text =
        typeof res === "string"
          ? res
          : res?.logs || res?.output || (res ? JSON.stringify(res, null, 2) : "");
      setLogPanel({
        service: s.name,
        os: typeof res === "object" && res ? res.os : undefined,
        text: text.trim() ? text : tr("日志为空"),
      });
    } catch (err) {
      setFeedback({ ok: false, text: `${s.name}: ${err instanceof Error ? err.message : tr("操作失败")}` });
    } finally {
      setBusyKey(null);
    }
  };

  const triggerRestart = async (s: UnifiedServiceRow) => {
    const key = `restart:${s.key}`;
    if (armedKey !== key) {
      setArmedKey(key);
      return;
    }
    setArmedKey(null);
    setBusyKey(key);
    setFeedback(null);
    try {
      await runControlPlaneAction("machine.service_control", {
        host: node.id,
        service: s.name,
        action: "restart",
      });
      setFeedback({ ok: true, text: tr("已重启服务 {0}", s.name) });
    } catch (err) {
      setFeedback({ ok: false, text: `${s.name}: ${err instanceof Error ? err.message : tr("操作失败")}` });
    } finally {
      setBusyKey(null);
    }
  };

  const allServices = useMemo(() => buildUnifiedServices(node, hostDetail, nas, ops), [node, hostDetail, nas, ops]);
  const runningCount = allServices.filter((s) => s.state === "running").length;
  const errorCount = allServices.filter((s) => s.state === "error").length;

  const visibleServices = useMemo(() => {
    const q = query.trim().toLowerCase();
    return allServices.filter((s) => {
      if (filter === "running" && s.state !== "running") return false;
      if (filter === "error" && s.state !== "error") return false;
      if (!q) return true;
      return `${s.name} ${s.kind} ${s.meta}`.toLowerCase().includes(q);
    });
  }, [allServices, filter, query]);

  const ports = hostDetail?.ports ?? [];
  const topProcs = hostDetail?.topProcs ?? [];
  const lowId = node.id.toLowerCase();
  const canDeepProbe =
    !(node.tags ?? []).includes("ap") &&
    !["ha500-lancedb", "gatus", "gen8-ilo", "ap-upstairs", "ap-downstairs"].includes(lowId);

  return (
    <div className="flex flex-col gap-6 border-t border-[var(--u5-hairline)] pt-5">
      <section className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2.5">
          <div className="flex items-center gap-2.5">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("本机服务与守护进程监控")} ({allServices.length})
            </span>
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">
              {tr("{0} 运行中", runningCount)}
            </span>
            {errorCount > 0 && (
              <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
                {tr("{0} 异常", errorCount)}
              </span>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={tr("筛选服务名 / 类型")}
              className="u5-input h-[28px] w-[160px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]"
            />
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
            {canDeepProbe && (
              <button
                type="button"
                disabled={probing}
                onClick={onDeepProbe}
                className="u5-btn u5-btn-secondary h-[28px] min-w-[110px] px-2.5 text-[length:var(--u5-fs-xs)]"
              >
                {probing ? tr("拉取中…") : tr("深度拉取服务与端口")}
              </button>
            )}
          </div>
        </div>

        {feedback && (
          <div
            className={`flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] px-3 py-2 text-[length:var(--u5-fs-xs)] ${
              feedback.ok
                ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
            }`}
          >
            <span className="truncate u5-mono">{feedback.text}</span>
            <button
              type="button"
              onClick={() => setFeedback(null)}
              className="u5-tactile shrink-0 hover:underline"
            >
              {tr("关闭")}
            </button>
          </div>
        )}

        {logPanel && (
          <ServiceLogPanel nodeId={node.id} logPanel={logPanel} onClose={() => setLogPanel(null)} />
        )}

        {visibleServices.length === 0 ? (
          <div className="border-y border-[var(--u5-hairline)] py-4 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {allServices.length === 0
              ? canDeepProbe
                ? tr("该节点暂未自动上报服务明细，点击右上角「深度拉取服务与端口」即可按需实时抓取。")
                : tr("该节点为网络/Web 端点监控目标，当前通过 HTTP/TCP 探活监测连通性与延迟。")
              : tr("当前筛选条件下无匹配服务")}
          </div>
        ) : (
          <div className="grid grid-cols-1 gap-x-8 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] md:grid-cols-2">
            {visibleServices.map((s) => (
              <ServiceRowItem
                key={s.key}
                s={s}
                canDeepProbe={canDeepProbe}
                busyKey={busyKey}
                armedKey={armedKey}
                onLogs={(row) => void fetchServiceLogs(row)}
                onRestart={(row) => void triggerRestart(row)}
              />
            ))}
          </div>
        )}
      </section>

      {(ports.length > 0 || topProcs.length > 0) && (
        <section className="grid grid-cols-1 gap-8 lg:grid-cols-12">
          {ports.length > 0 && (
            <div className="flex flex-col gap-2.5 lg:col-span-6">
              <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                {tr("监听 TCP 端口")} ({ports.length})
              </span>
              <div className="grid grid-cols-1 gap-x-6 divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] sm:grid-cols-2">
                {ports.map((p) => (
                  <div key={`${p.port}-${p.process}`} className="flex items-center justify-between gap-2 py-2 u5-mono text-[length:var(--u5-fs-xs)]">
                    <div className="flex min-w-0 items-center gap-2">
                      <span className="font-semibold text-[var(--u5-blue)]">:{p.port}</span>
                      <span className="truncate text-[var(--u5-ink)]">{p.process}</span>
                    </div>
                    <span className="shrink-0 text-[var(--u5-ink-3)]">{p.addr || "*"}</span>
                  </div>
                ))}
              </div>
            </div>
          )}

          {topProcs.length > 0 && (
            <div className={`flex flex-col gap-2.5 ${ports.length > 0 ? "lg:col-span-6 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-7" : "lg:col-span-12"}`}>
              <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                {tr("高负载进程 Top 8")}
              </span>
              <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
                {topProcs.map((proc) => (
                  <div key={`${proc.pid}-${proc.name}`} className="flex items-center justify-between gap-3 py-2 u5-mono text-[length:var(--u5-fs-xs)]">
                    <div className="flex min-w-0 items-center gap-2.5">
                      <span className="w-[46px] shrink-0 text-[var(--u5-ink-3)]">{proc.pid}</span>
                      <span className="truncate font-medium text-[var(--u5-ink)]">{proc.name}</span>
                    </div>
                    <div className="flex shrink-0 items-center gap-3 whitespace-nowrap">
                      <span className={proc.cpuPct >= 50 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"}>
                        CPU {proc.cpuPct.toFixed(1)}%
                      </span>
                      <span className="w-[62px] text-right text-[var(--u5-ink-3)]">MEM {proc.memPct.toFixed(1)}%</span>
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}
        </section>
      )}
    </div>
  );
}
