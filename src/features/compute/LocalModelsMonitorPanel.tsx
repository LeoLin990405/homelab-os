import { useCallback, useEffect, useState } from "react";
import { IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import { tr } from "../../i18n/index.ts";
import {
  evaluateModelRoute,
  fetchManagedModels,
  saveModelRoutingPolicy,
  type ModelComputeGuardrails,
  type ModelConnectedClient,
  type ModelFleetResponse,
  type ModelLaneLiveStatus,
  type ModelNodeSnapshot,
  type ModelRouteDecision,
  type ModelRouteEvent,
  type ModelRoutingPolicy,
} from "../../engine/api/controlPlaneApi";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";

function humanPressureBadge(pressure?: string): { label: string; cls: string } {
  const p = (pressure || "normal").toLowerCase();
  if (p === "critical") return { label: tr("内存高压"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
  if (p === "warn") return { label: tr("内存偏紧"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
  return { label: tr("内存平稳"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
}

function humanThermalBadge(thermal?: string): { label: string; cls: string } | null {
  const t = (thermal || "nominal").toLowerCase();
  if (t === "critical") return { label: tr("严重热节流"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
  if (t === "serious") return { label: tr("触发热节流"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
  if (t === "fair") return { label: tr("温升注意"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
  return null;
}

function humanCallerState(state: string): { label: string; cls: string } {
  if (state === "active") return { label: tr("实时调用"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
  if (state === "tunnel") return { label: tr("跨机隧道"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
  if (state === "preload") return { label: tr("常驻预载"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
  return { label: tr("近期调用"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
}

function humanRouteDecision(decision: string): { label: string; cls: string } {
  if (decision === "local_direct") return { label: tr("本地直连"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
  if (decision === "local_queued") return { label: tr("租约排队"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
  if (decision === "cloud_fallback") return { label: tr("云端降级"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
  return { label: tr("不可用"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
}

function humanNodeTag(nodeId?: string): string {
  const k = (nodeId || "").toLowerCase();
  if (k === "m5") return "M5 Max";
  if (k === "m4a") return "M4a 24x7";
  if (k === "cloud") return tr("云端");
  return nodeId || "—";
}

function humanAgoSec(tsMs: number): string {
  if (!tsMs) return "—";
  const sec = Math.max(0, Math.round((Date.now() - tsMs) / 1000));
  if (sec < 60) return tr("{0} 秒前", sec);
  const min = Math.floor(sec / 60);
  if (min < 60) return tr("{0} 分钟前", min);
  return tr("{0} 小时前", Math.floor(min / 60));
}

function RoutingWorkflowBoard({
  lanes,
  policy,
  onPolicySaved,
}: {
  lanes: ModelLaneLiveStatus[];
  policy?: ModelRoutingPolicy;
  onPolicySaved: () => void;
}) {
  const [simResult, setSimResult] = useState<ModelRouteDecision | null>(null);
  const [simLane, setSimLane] = useState<string>("");
  const [showGuardrails, setShowGuardrails] = useState(false);
  const [savingPolicy, setSavingPolicy] = useState(false);
  const [saveMsg, setSaveMsg] = useState("");
  const [draft, setDraft] = useState<ModelComputeGuardrails | null>(null);

  const openGuardrails = useCallback(() => {
    if (!showGuardrails && policy?.guardrails) {
      setDraft({ ...policy.guardrails });
      setSaveMsg("");
    }
    setShowGuardrails((v) => !v);
  }, [showGuardrails, policy]);

  const handleSaveGuardrails = useCallback(async () => {
    if (!policy || !draft) return;
    setSavingPolicy(true);
    setSaveMsg("");
    try {
      await saveModelRoutingPolicy({ ...policy, guardrails: draft });
      setSaveMsg(tr("保护红线已保存生效"));
      onPolicySaved();
    } catch (err) {
      setSaveMsg(err instanceof Error ? err.message : tr("保存失败"));
    } finally {
      setSavingPolicy(false);
    }
  }, [policy, draft, onPolicySaved]);

  const runProbe = useCallback(async (laneId: string) => {
    setSimLane(laneId);
    try {
      const res = await evaluateModelRoute(laneId, "console-probe");
      setSimResult(res);
    } catch {
      setSimResult(null);
    } finally {
      setSimLane("");
    }
  }, []);

  if (!lanes || lanes.length === 0) return null;

  return (
    <div className="flex flex-col gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-baseline gap-2">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("跨机算力调度线（M5 重算力 × M4a 24×7 轻量）")}
          </span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("按任务意图自动路由 · 过载自动排队/降级")}
          </span>
        </div>
        <div className="flex items-center gap-2">
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            MCP: homelab_models_route
          </span>
          {policy?.guardrails && (
            <button
              type="button"
              onClick={openGuardrails}
              className="u5-btn u5-btn-ghost u5-btn-sm text-[11px]"
            >
              {showGuardrails ? tr("收起红线") : tr("算力红线调参")}
            </button>
          )}
        </div>
      </div>

      {showGuardrails && draft && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/45 px-3 py-2.5 text-[length:var(--u5-fs-xs)]">
          <div className="flex flex-wrap items-center gap-3">
            <label className="flex items-center gap-1.5">
              <span className="text-[var(--u5-ink-2)]">{tr("内存上限 %")}</span>
              <input
                type="number"
                min={50}
                max={98}
                value={draft.maxMemoryUsedPct}
                onChange={(e) => setDraft({ ...draft, maxMemoryUsedPct: Number(e.target.value) || 88 })}
                className="u5-mono w-16 rounded border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-1.5 py-0.5 text-[var(--u5-ink)]"
              />
            </label>
            <label className="flex items-center gap-1.5">
              <span className="text-[var(--u5-ink-2)]">{tr("Swap 红线 GB")}</span>
              <input
                type="number"
                min={1}
                max={32}
                step={0.5}
                value={draft.maxSwapGb}
                onChange={(e) => setDraft({ ...draft, maxSwapGb: Number(e.target.value) || 6 })}
                className="u5-mono w-16 rounded border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-1.5 py-0.5 text-[var(--u5-ink)]"
              />
            </label>
            <label className="flex items-center gap-1.5">
              <input
                type="checkbox"
                checked={draft.blockOnCriticalPressure}
                onChange={(e) => setDraft({ ...draft, blockOnCriticalPressure: e.target.checked })}
              />
              <span className="text-[var(--u5-ink-2)]">{tr("高压自动降级")}</span>
            </label>
            <label className="flex items-center gap-1.5">
              <input
                type="checkbox"
                checked={draft.blockOnSeriousThermal}
                onChange={(e) => setDraft({ ...draft, blockOnSeriousThermal: e.target.checked })}
              />
              <span className="text-[var(--u5-ink-2)]">{tr("热节流自动降级")}</span>
            </label>
          </div>
          <div className="flex items-center gap-2">
            {saveMsg && <span className="text-[11px] text-[var(--u5-ok)]">{saveMsg}</span>}
            <button
              type="button"
              onClick={() => void handleSaveGuardrails()}
              disabled={savingPolicy}
              className="u5-btn u5-btn-primary u5-btn-sm text-[11px]"
            >
              {savingPolicy ? tr("保存中") : tr("保存策略")}
            </button>
          </div>
        </div>
      )}

      <div className="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-3">
        {lanes.map((lane) => {
          const dec = humanRouteDecision(lane.decision);
          const tgt = lane.activeTarget;
          return (
            <div
              key={lane.laneId}
              className="flex min-w-0 flex-col justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 p-2.5"
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5">
                    <span className="u5-mono rounded bg-[var(--u5-surface)] px-1 py-0.5 text-[10px] font-semibold text-[var(--u5-ink-3)]">
                      P{lane.priority}
                    </span>
                    <span className="truncate text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                      {lane.name}
                    </span>
                  </div>
                  <div className="mt-0.5 truncate text-[11px] text-[var(--u5-ink-3)]">
                    {lane.apps.join(" · ")}
                  </div>
                </div>
                <span className={`u5-badge shrink-0 ${dec.cls}`}>{dec.label}</span>
              </div>

              <div className="flex flex-col gap-0.5 rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] px-2 py-1.5 text-[11px]">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-semibold text-[var(--u5-ink)]">
                    {tgt ? humanNodeTag(tgt.nodeId) : tr("无可用节点")}
                  </span>
                  <span className="u5-mono text-[10px] text-[var(--u5-ink-3)]">
                    {tgt?.requireLease ? tr("需 GPU 租约") : tgt?.tier === "L0_resident" ? tr("L0 常驻") : tr("免排队")}
                  </span>
                </div>
                <div className="u5-mono truncate text-[var(--u5-ink-2)]">
                  {tgt ? tgt.model : lane.reason}
                </div>
                {lane.fallbackHint && (
                  <div className="truncate text-[10px] text-[var(--u5-ink-3)]">
                    {tr("备选")}: {lane.fallbackHint}
                  </div>
                )}
              </div>

              <div className="flex items-center justify-between gap-2 text-[11px]">
                <span className="truncate text-[var(--u5-ink-3)]" title={lane.reason}>
                  {lane.reason}
                </span>
                <button
                  type="button"
                  onClick={() => void runProbe(lane.laneId)}
                  disabled={simLane === lane.laneId}
                  className="u5-btn u5-btn-ghost shrink-0 px-1.5 py-0.5 text-[11px]"
                >
                  {simLane === lane.laneId ? tr("测算中") : tr("验证路由")}
                </button>
              </div>
            </div>
          );
        })}
      </div>

      {simResult && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-blue)]/25 bg-[var(--u5-blue-soft)]/50 px-3 py-2 text-[length:var(--u5-fs-xs)]">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="font-semibold text-[var(--u5-ink)]">
              {tr("实测路由")} · {simResult.laneName}:
            </span>
            <span className="u5-mono text-[var(--u5-ink-2)]">
              {simResult.selected
                ? `${humanNodeTag(simResult.selected.nodeId)} → ${simResult.selected.model} (${simResult.selected.endpoint})`
                : simResult.reason}
            </span>
          </div>
          {simResult.leaseCommand && (
            <span className="u5-mono truncate text-[11px] text-[var(--u5-ink-3)]">
              {simResult.leaseCommand}
            </span>
          )}
        </div>
      )}
    </div>
  );
}

function ConnectedClientsAndFeed({
  clients,
  events,
}: {
  clients: ModelConnectedClient[];
  events: ModelRouteEvent[];
}) {
  return (
    <div className="flex flex-col gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-baseline gap-2">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("已接入 AI 客户端与实时调度流水")}
          </span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("Orca · Blurt · CLI 经 MCP / HTTP 实时问路记录")}
          </span>
        </div>
        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("{0} 个客户端 · {1} 条近期调度", clients.length, events.length)}
        </span>
      </div>

      {clients.length === 0 ? (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("尚未收到外部客户端（Orca / Blurt / CLI）的 MCP 调度请求；首次调用 homelab_models_route 后将自动在此展示")}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-3">
          {clients.map((c) => {
            const dec = humanRouteDecision(c.lastDecision || "local_direct");
            return (
              <div
                key={c.callerApp}
                className="flex min-w-0 flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 p-2.5"
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-1.5">
                    <span
                      className={`h-2 w-2 shrink-0 rounded-full ${
                        c.activeRecently ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]"
                      }`}
                    />
                    <span className="truncate text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                      {c.label}
                    </span>
                    {c.sources.map((s) => (
                      <span
                        key={s}
                        className="u5-mono rounded bg-[var(--u5-blue-soft)] px-1 py-0.5 text-[10px] font-semibold uppercase text-[var(--u5-blue)]"
                      >
                        {s}
                      </span>
                    ))}
                  </div>
                  <span className={`u5-badge shrink-0 ${dec.cls}`}>{dec.label}</span>
                </div>
                <div className="u5-mono flex flex-wrap items-center justify-between gap-1 text-[11px] text-[var(--u5-ink-2)]">
                  <span className="truncate">
                    {humanNodeTag(c.lastNodeId)} → {c.lastModel || c.lastLane || "—"}
                  </span>
                  <span className="shrink-0 text-[var(--u5-ink-3)]">{humanAgoSec(c.lastSeenAt)}</span>
                </div>
                <div className="u5-mono flex flex-wrap items-center justify-between gap-1 text-[10px] text-[var(--u5-ink-3)]">
                  <span>
                    {tr("累计 {0} 次（直连 {1} · 排队 {2} · 云端 {3}）", c.totalCalls, c.directCount, c.queuedCount, c.cloudCount)}
                  </span>
                  <span className="truncate">{c.lanes.join(", ")}</span>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {events.length > 0 && (
        <div className="flex flex-col gap-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/25 p-2.5">
          <div className="text-[11px] font-semibold text-[var(--u5-ink-2)]">{tr("近期调度决策流水")}</div>
          <div className="flex flex-col gap-1">
            {events.slice(0, 8).map((ev, idx) => {
              const dec = humanRouteDecision(ev.decision);
              return (
                <div
                  key={`${ev.ts}-${ev.callerApp}-${idx}`}
                  className="flex flex-col gap-0.5 border-b border-[var(--u5-hairline)]/60 pb-1 last:border-b-0 last:pb-0 text-[11px]"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                      <span className="u5-mono shrink-0 text-[10px] text-[var(--u5-ink-3)]">
                        {humanAgoSec(ev.ts)}
                      </span>
                      <span className="u5-mono shrink-0 rounded bg-[var(--u5-surface)] px-1 py-0.5 text-[10px] uppercase text-[var(--u5-ink-2)]">
                        {ev.source}
                      </span>
                      <span className="font-medium text-[var(--u5-ink)]">{ev.callerApp}</span>
                      <span className="text-[var(--u5-ink-3)]">·</span>
                      <span className="u5-mono text-[var(--u5-ink-2)]">{ev.lane}</span>
                      <span className="text-[var(--u5-ink-3)]">→</span>
                      <span className="u5-mono truncate text-[var(--u5-ink)]">
                        {humanNodeTag(ev.nodeId)} / {ev.model || "—"}
                      </span>
                    </div>
                    <span className={`u5-badge shrink-0 ${dec.cls}`}>{dec.label}</span>
                  </div>
                  {ev.reason && (
                    <div className="truncate pl-1 text-[10px] text-[var(--u5-ink-3)]" title={ev.reason}>
                      {ev.reason}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}

function ModelNodeCard({ node }: { node: ModelNodeSnapshot }) {
  const memPct =
    node.memoryTotalGb > 0
      ? Math.max(0, Math.min(100, Math.round((node.memoryUsedGb / node.memoryTotalGb) * 100)))
      : 0;
  const gb = node.gpuBudget;
  const reservedPct =
    node.memoryTotalGb > 0 && gb && gb.reservedTotalGb > 0
      ? Math.min(100, Math.round((gb.reservedTotalGb / node.memoryTotalGb) * 100))
      : 0;
  const dynamicPct =
    node.memoryTotalGb > 0 && gb && gb.activeVramGb > 0
      ? Math.min(Math.max(0, 100 - reservedPct), Math.round((gb.activeVramGb / node.memoryTotalGb) * 100))
      : 0;
  const sysPct = Math.max(0, memPct - reservedPct - dynamicPct);

  const pressure = humanPressureBadge(node.memoryPressure);
  const thermal = humanThermalBadge(node.thermalState);
  const totalVram = node.loadedModels.reduce((acc, m) => acc + (m.vramGb || 0), 0);
  const errCalls = node.recentCalls.filter((e) => e.statusCode >= 500 || Boolean(e.error));

  return (
    <div className="flex min-w-0 flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <span
              className={`h-2 w-2 shrink-0 rounded-full ${
                node.stale
                  ? "bg-[var(--u5-ink-3)]"
                  : node.anomalies.length > 0
                    ? "bg-[var(--u5-warn)]"
                    : "bg-[var(--u5-ok)]"
              }`}
            />
            <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
              {node.hostName}
            </span>
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {node.nodeId}
            </span>
          </div>
          <div className="u5-mono mt-0.5 flex flex-wrap items-center gap-x-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span>
              {tr("统一内存")} {node.memoryUsedGb.toFixed(1)}/{node.memoryTotalGb.toFixed(0)} GB ({memPct}%)
            </span>
            {gb && gb.reservedTotalGb > 0 && (
              <span>· {tr("L0 底座")} {gb.reservedTotalGb.toFixed(0)} GB</span>
            )}
            {node.swapUsedGb > 0 && <span>· Swap {node.swapUsedGb.toFixed(1)} GB</span>}
            {typeof node.cpuLoad1 === "number" && node.cpuLoad1 > 0 && (
              <span>· {tr("负载")} {node.cpuLoad1.toFixed(2)}</span>
            )}
            <span>· {humanAgoSec(node.receivedAt || node.collectedAt)}</span>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {node.stale ? (
            <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{tr("探针离线")}</span>
          ) : (
            <span className={`u5-badge ${pressure.cls}`}>{pressure.label}</span>
          )}
          {thermal && <span className={`u5-badge ${thermal.cls}`}>{thermal.label}</span>}
        </div>
      </div>

      {node.memoryTotalGb > 0 && (
        <div className="flex flex-col gap-1">
          <div className="flex h-2 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
            {reservedPct > 0 && (
              <div
                className="h-full bg-[var(--u5-ok)]"
                style={{ width: `${reservedPct}%` }}
                title={`${tr("L0 常驻底座")}: ${gb?.reservedTotalGb ?? 0} GB`}
              />
            )}
            {dynamicPct > 0 && (
              <div
                className="h-full bg-[var(--u5-warn)]"
                style={{ width: `${dynamicPct}%` }}
                title={`${tr("动态推理租约")}: ${gb?.activeVramGb ?? 0} GB`}
              />
            )}
            {sysPct > 0 && (
              <div
                className={`h-full ${memPct >= 88 ? "bg-[var(--u5-bad)]" : "bg-[var(--u5-blue)]"}`}
                style={{ width: `${sysPct}%` }}
                title={`${tr("系统与工作区占用")}: ${sysPct}%`}
              />
            )}
          </div>
          {gb && (
            <div className="u5-mono flex flex-wrap items-center justify-between gap-2 text-[11px] text-[var(--u5-ink-3)]">
              <span>
                {tr("动态算力池")}: {gb.activeVramGb.toFixed(1)}/{gb.maxTotalVramGb.toFixed(0)} GB ·{" "}
                {tr("重槽")} {gb.activeHeavy}/{gb.maxConcurrentHeavyJobs}
              </span>
              <span>
                {gb.leases.length > 0
                  ? tr("{0} 租约运行 · {1} 排队", gb.leases.length, gb.waiters.length)
                  : tr("租约空闲（可即时调度）")}
              </span>
            </div>
          )}
        </div>
      )}

      {gb && (gb.leases.length > 0 || gb.waiters.length > 0) && (
        <div className="flex flex-col gap-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-warn)]/30 bg-[var(--u5-warn-soft)]/50 px-2.5 py-2 text-[length:var(--u5-fs-xs)]">
          <div className="font-semibold text-[var(--u5-ink)]">{tr("活跃 GPU 租约与排队队列")}</div>
          {gb.leases.map((l) => (
            <div key={l.id} className="u5-mono flex items-center justify-between gap-2 text-[11px]">
              <span className="truncate text-[var(--u5-ink)]">
                [P{l.priority}] {l.owner} → {l.model || l.workload}
              </span>
              <span className="shrink-0 text-[var(--u5-ink-2)]">{l.estimatedVramGb.toFixed(0)} GB</span>
            </div>
          ))}
          {gb.waiters.map((w) => (
            <div key={w.id} className="u5-mono flex items-center justify-between gap-2 text-[11px] text-[var(--u5-ink-3)]">
              <span className="truncate">
                {tr("排队中")} [P{w.priority}] {w.owner} ({w.workload})
              </span>
              <span>PID {w.pid || "—"}</span>
            </div>
          ))}
        </div>
      )}

      {node.anomalies.length > 0 && (
        <div className="flex flex-col gap-1.5">
          {node.anomalies.map((a, idx) => (
            <div
              key={`${a.code}-${a.engineId || idx}`}
              className={`rounded-[var(--u5-r-xs)] border px-3 py-2 text-[length:var(--u5-fs-xs)] ${
                a.severity === "critical"
                  ? "border-[var(--u5-bad)]/30 bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                  : "border-[var(--u5-warn)]/30 bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
              }`}
            >
              <div className="font-semibold">{a.title}</div>
              <div className="mt-0.5 text-[var(--u5-ink-2)]">{a.summary}</div>
            </div>
          ))}
        </div>
      )}

      <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/45 p-2.5">
          <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
            <span className="font-semibold text-[var(--u5-ink)]">{tr("本地推理引擎")}</span>
            <span className="u5-mono text-[var(--u5-ink-3)]">{node.engines.length}</span>
          </div>
          {node.engines.length === 0 ? (
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("未检测到运行中的模型引擎")}</div>
          ) : (
            <div className="flex flex-col gap-1.5">
              {node.engines.map((eng) => {
                const tip = eng.installedModels && eng.installedModels.length > 0
                  ? `${tr("已安装模型")}: ${eng.installedModels.join(", ")}`
                  : eng.endpoint || eng.id;
                return (
                  <ModernTooltip key={eng.id} content={tip}>
                    <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                      <span className="flex min-w-0 items-center gap-1.5">
                        <span
                          className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                            eng.status === "online" ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"
                          }`}
                        />
                        <span className="truncate font-medium text-[var(--u5-ink)]">{eng.label}</span>
                        {eng.port ? (
                          <span className="u5-mono text-[var(--u5-ink-3)]">:{eng.port}</span>
                        ) : null}
                      </span>
                      <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                        {eng.status !== "online"
                          ? tr("异常")
                          : eng.rssMb && eng.rssMb >= 1024
                            ? `${(eng.rssMb / 1024).toFixed(1)}GB · ${eng.installedCount} 模型`
                            : eng.latencyMs
                              ? `${eng.latencyMs}ms · ${eng.installedCount} 模型`
                              : `${Math.round(eng.rssMb || 0)}MB`}
                      </span>
                    </div>
                  </ModernTooltip>
                );
              })}
            </div>
          )}
        </div>

        <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/45 p-2.5">
          <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
            <span className="font-semibold text-[var(--u5-ink)]">{tr("当前驻留模型")}</span>
            <span className="u5-mono text-[var(--u5-ink-3)]">
              {node.loadedModels.length} · {totalVram.toFixed(1)} GB
            </span>
          </div>
          {node.loadedModels.length === 0 ? (
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("当前无大模型常驻显存（按需冷启动）")}
            </div>
          ) : (
            <div className="flex flex-col gap-1.5">
              {node.loadedModels.map((m, idx) => (
                <div key={`${m.engineId}-${m.name}-${idx}`} className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                  <span className="u5-mono truncate font-medium text-[var(--u5-ink)]">{m.name}</span>
                  <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                    {m.vramGb > 0 ? `${m.vramGb.toFixed(1)} GB` : "—"}
                    {m.processor ? ` · ${m.processor}` : ""}
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>

      <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 p-2.5">
        <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
          <span className="font-semibold text-[var(--u5-ink)]">{tr("活跃调用归因（App → 模型）")}</span>
          <span className="u5-mono text-[var(--u5-ink-3)]">
            {tr("{0} 项", node.activeCallers.length)}
            {errCalls.length > 0 ? ` · ${tr("近期 {0} 次报错", errCalls.length)}` : ""}
          </span>
        </div>
        {node.activeCallers.length === 0 ? (
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("当前暂无活跃本地模型调用进程")}
          </div>
        ) : (
          <div className="flex flex-col gap-1">
            {node.activeCallers.slice(0, 6).map((c, idx) => {
              const st = humanCallerState(c.state);
              return (
                <div
                  key={`${c.appName}-${c.engineId}-${idx}`}
                  className="flex flex-wrap items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]"
                >
                  <div className="flex min-w-0 items-center gap-1.5">
                    <span className={`u5-badge shrink-0 ${st.cls}`}>{st.label}</span>
                    <span className="truncate font-medium text-[var(--u5-ink)]">{c.appName}</span>
                    <span className="text-[var(--u5-ink-3)]">→</span>
                    <span className="u5-mono truncate text-[var(--u5-ink-2)]">
                      {c.modelName || c.engineId}
                    </span>
                  </div>
                  <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">
                    {c.rssMb && c.rssMb >= 1024
                      ? `${(c.rssMb / 1024).toFixed(1)} GB`
                      : c.rssMb
                        ? `${Math.round(c.rssMb)}MB`
                        : c.remoteHost || c.engineId}
                  </span>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}

export function LocalModelsMonitorPanel() {
  const [data, setData] = useState<ModelFleetResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [loadErr, setLoadErr] = useState("");

  const load = useCallback(async (manual = false) => {
    if (manual) setRefreshing(true);
    try {
      const res = await fetchManagedModels();
      if (res?.ok) {
        setData(res);
        setLoadErr("");
      }
    } catch (err) {
      setLoadErr(err instanceof Error ? err.message : tr("本地模型实况读取失败"));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    void load(false);
    const id = window.setInterval(() => {
      void load(false);
    }, 15000);
    return () => window.clearInterval(id);
  }, [load]);

  const nodes = data?.nodes ?? [];
  const routing = data?.routing ?? [];
  const connectedClients = data?.connectedClients ?? [];
  const recentRoutes = data?.recentRoutes ?? [];
  const sum = data?.summary;

  return (
    <section className="u5-precision-card flex flex-col gap-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-baseline gap-2">
          <span className="u5-sec-title">{tr("本地模型与跨机算力调度")}</span>
          {sum && (
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr(
                "{0}/{1} 节点在线 · {2} 引擎 · {3} 驻留模型 ({4} GB)",
                sum.onlineNodes,
                sum.totalNodes,
                sum.onlineEngines,
                sum.loadedModels,
                sum.totalVramGb.toFixed(1),
              )}
            </span>
          )}
        </div>
        <div className="flex items-center gap-2">
          {sum && (sum.anomalyCount > 0 || sum.recentErrors > 0) ? (
            <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
              {tr("{0} 项异常 · {1} 次报错", sum.anomalyCount, sum.recentErrors)}
            </span>
          ) : sum && sum.onlineNodes > 0 ? (
            <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
              {tr("算力调度健康")}
            </span>
          ) : null}
          <button
            type="button"
            onClick={() => void load(true)}
            disabled={refreshing}
            className="u5-btn u5-btn-ghost u5-btn-sm inline-flex items-center gap-1"
            aria-label={tr("刷新本地模型监控")}
          >
            <RefreshCw size={13} className={refreshing ? "animate-spin" : ""} />
            <span>{tr("刷新")}</span>
          </button>
        </div>
      </div>

      {routing.length > 0 && (
        <RoutingWorkflowBoard
          lanes={routing}
          policy={data?.policy}
          onPolicySaved={() => void load(true)}
        />
      )}

      <ConnectedClientsAndFeed clients={connectedClients} events={recentRoutes} />

      {loadErr && nodes.length === 0 ? (
        <div className="py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{loadErr}</div>
      ) : loading && nodes.length === 0 ? (
        <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
          {[0, 1].map((i) => (
            <div key={i} className="flex flex-col gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] p-4">
              <span className="u5-skel-line w-40" />
              <span className="u5-skel-line h-16 w-full rounded-[var(--u5-r-xs)]" />
            </div>
          ))}
        </div>
      ) : nodes.length === 0 ? (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-3 py-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          {tr("暂无本地模型节点上报数据，等待 M5 / M4a 采集探针首次推送（15 秒周期）")}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-3 xl:grid-cols-2">
          {nodes.map((n) => (
            <ModelNodeCard key={n.nodeId} node={n} />
          ))}
        </div>
      )}
    </section>
  );
}
